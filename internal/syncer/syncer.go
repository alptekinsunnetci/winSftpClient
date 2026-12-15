// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package syncer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/transfer"
	"golang.org/x/sys/windows"
)

// Rule mirrors a local folder to a remote folder, one way (local → remote).
type Rule struct {
	ID        string `json:"id"`
	LocalDir  string `json:"localDir"`
	RemoteDir string `json:"remoteDir"`
	// DeleteRemote also deletes (and renames) on the server what is deleted
	// (renamed) locally. Without it nothing is ever removed remotely.
	DeleteRemote bool `json:"deleteRemote,omitempty"`
	// Excludes is a ";" separated list of name patterns (e.g. "*.tmp; .git").
	Excludes  string `json:"excludes,omitempty"`
	AutoStart bool   `json:"autoStart,omitempty"`
}

const DefaultExcludes = "~$*; ~*.tmp; *.tmp; *.swp; *.part; *.crdownload; Thumbs.db; desktop.ini; .DS_Store"

type State int

const (
	StateStopped  State = iota
	StateWaiting        // waiting for the connection
	StateScanning       // comparing the whole tree
	StateBusy           // sending changes
	StateIdle           // up to date, watching
	StateError
)

// Status is a snapshot for the UI.
type Status struct {
	State    State
	Detail   string
	LastSync time.Time
	Files    int64 // files sent since start
	Bytes    int64
	Deleted  int64
	Errors   int64
	Pending  int
}

type fileSig struct {
	size  int64
	mtime int64
}

func sigOf(info os.FileInfo) fileSig {
	return fileSig{size: info.Size(), mtime: info.ModTime().UnixNano()}
}

var errFileBusy = i18n.E("dosya başka bir program tarafından kullanılıyor")

// errSyncFatal stops the syncer until the user restarts it.
type errSyncFatal struct{ msg string }

func (e *errSyncFatal) Error() string { return e.msg }

const (
	syncDebounce    = time.Second
	syncMaxDebounce = 10 * time.Second
	syncErrRetries  = 3
	syncErrorRescan = 2 * time.Minute
)

// Waiting for a file another program holds open: quick checks (~2 minutes)
// at first, then less often for as long as it stays open. Variables so that
// tests can shorten them; nothing changes them while syncers run.
var (
	syncRetryDelay  = 3 * time.Second
	syncBusyRetries = 40
	syncBusySlow    = 30 * time.Second
)

// Syncer runs one Rule in the background.
type Syncer struct {
	Rule  Rule
	getFS func() remote.FS
	logf  func(format string, args ...any)

	ctx    context.Context
	cancel context.CancelFunc
	kick   chan struct{}
	done   chan struct{}

	mu       sync.Mutex
	st       Status
	wantFull bool

	bytes atomic.Int64

	// Owned by the syncer goroutine.
	excludes   []string
	remoteRoot string
	precise    bool
	sent       map[string]fileSig // what we know the server has, by rel path
	knownDirs  map[string]bool
	retries    map[string]*syncRetry
}

type syncRetry struct {
	attempts int
	next     time.Time
	deep     bool
}

// LogTag starts the log lines of the rule.
func (r Rule) LogTag() string {
	return i18n.Tf("[Eşitleme · %s]", filepath.Base(r.LocalDir))
}

func New(rule Rule, getFS func() remote.FS, logf func(string, ...any)) *Syncer {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	// Lines name the rule by its folder, and paths in them are relative to it.
	tag := rule.LogTag()
	inner := logf
	logf = func(format string, args ...any) {
		inner("%s %s", tag, fmt.Sprintf(format, args...))
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Syncer{
		Rule:   rule,
		getFS:  getFS,
		logf:   logf,
		ctx:    ctx,
		cancel: cancel,
		kick:   make(chan struct{}, 1),
		done:   make(chan struct{}),
	}
}

func (s *Syncer) Start() { go s.run() }

// Stop asks the syncer to finish; it does not wait (an upload may be stuck
// on the network). Done is closed once it has stopped.
func (s *Syncer) Stop() { s.cancel() }

func (s *Syncer) Done() <-chan struct{} { return s.done }

func (s *Syncer) Running() bool {
	select {
	case <-s.done:
		return false
	default:
		return s.ctx.Err() == nil
	}
}

// Kick wakes the syncer, e.g. after a reconnect. full forces a complete
// comparison of both trees.
func (s *Syncer) Kick(full bool) {
	if full {
		s.mu.Lock()
		s.wantFull = true
		s.mu.Unlock()
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Syncer) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Bytes = s.bytes.Load()
	return st
}

func (s *Syncer) set(state State, detail string) {
	s.mu.Lock()
	s.st.State, s.st.Detail = state, detail
	s.mu.Unlock()
}

func (s *Syncer) update(f func(st *Status)) {
	s.mu.Lock()
	f(&s.st)
	s.mu.Unlock()
}

func (s *Syncer) takeWantFull() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.wantFull
	s.wantFull = false
	return w
}

func (s *Syncer) run() {
	defer close(s.done)
	defer s.set(StateStopped, "")

	s.excludes = parseExcludes(s.Rule.Excludes)
	for s.ctx.Err() == nil {
		err := s.session()
		if s.ctx.Err() != nil {
			return
		}
		// Watching failed or the folder is gone: wait for the user.
		s.set(StateError, err.Error())
		s.logf(i18n.T("Durdu: %s: %v"), s.Rule.LocalDir, err)
		select {
		case <-s.ctx.Done():
			return
		case <-s.kick:
		}
	}
}

// session watches the folder and syncs until a fatal error or Stop.
func (s *Syncer) session() error {
	root := s.Rule.LocalDir
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return &errSyncFatal{i18n.Tf("yerel klasör bulunamadı: %s", root)}
	}
	w, err := watchDir(root)
	if err != nil {
		return &errSyncFatal{i18n.Tf("klasör izlenemiyor: %v", err)}
	}
	defer w.Close()

	var (
		lastFS   remote.FS
		needFull = true
		batch    []fsEvent
		retryAt  time.Time
	)
	for {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		rfs := s.getFS()
		if rfs == nil || remote.IsClosed(rfs) {
			s.set(StateWaiting, i18n.T("Bağlantı bekleniyor"))
			select {
			case <-s.ctx.Done():
				return s.ctx.Err()
			case <-s.kick:
			case <-w.C:
				if _, _, err := w.Take(); err != nil {
					return &errSyncFatal{i18n.Tf("klasör izleme durdu: %v", err)}
				}
				needFull = true // compared in full once connected
			case <-time.After(5 * time.Second):
			}
			continue
		}
		if rfs != lastFS {
			lastFS = rfs
			needFull = true
		}
		if s.takeWantFull() {
			needFull = true
		}

		if needFull {
			// Changes made from here on are picked up by the watcher.
			if _, _, err := w.Take(); err != nil {
				return &errSyncFatal{i18n.Tf("klasör izleme durdu: %v", err)}
			}
			batch = nil
			s.retries = map[string]*syncRetry{}
			err := s.fullSync(rfs)
			switch {
			case s.ctx.Err() != nil:
				return s.ctx.Err()
			case remote.IsClosed(rfs):
				continue // reconnect, then start over
			case err != nil:
				var fatal *errSyncFatal
				if errors.As(err, &fatal) {
					return err
				}
				s.set(StateError, err.Error())
				s.logf(i18n.T("Hata: %v (%s sonra yeniden denenecek)"), err, humanize.Duration(syncErrorRescan))
				select {
				case <-s.ctx.Done():
					return s.ctx.Err()
				case <-s.kick:
				case <-time.After(syncErrorRescan):
				}
				continue
			}
			needFull = false
		}

		if len(batch) > 0 || s.dueRetries(time.Now()) {
			if _, err := os.Stat(root); err != nil {
				return &errSyncFatal{i18n.Tf("yerel klasör bulunamadı: %s", root)}
			}
			s.processBatch(rfs, batch)
			batch = nil
			if remote.IsClosed(rfs) {
				continue
			}
		}

		retryAt = s.nextRetry()
		s.update(func(st *Status) {
			st.State, st.Detail, st.Pending = StateIdle, "", len(s.retries)
			st.LastSync = time.Now()
		})

		var retryC <-chan time.Time
		if !retryAt.IsZero() {
			retryC = time.After(time.Until(retryAt))
		}
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-s.kick:
		case <-retryC:
		case <-w.C:
			evs, overflow, err := s.gather(w)
			if err != nil {
				return &errSyncFatal{i18n.Tf("klasör izleme durdu: %v", err)}
			}
			if overflow {
				needFull = true
				s.logf("%s", i18n.T("Çok sayıda değişiklik: klasör baştan karşılaştırılacak"))
			}
			batch = append(batch, evs...)
		}
	}
}

// gather collects events until the folder has been quiet for a moment, so
// a file being written is sent once, when it is complete.
func (s *Syncer) gather(w *dirWatcher) (evs []fsEvent, overflow bool, err error) {
	deadline := time.Now().Add(syncMaxDebounce)
	for {
		e, of, werr := w.Take()
		evs = append(evs, e...)
		overflow = overflow || of
		if werr != nil {
			return evs, overflow, werr
		}
		s.update(func(st *Status) { st.Pending = len(evs) })
		quiet := time.NewTimer(syncDebounce)
		select {
		case <-s.ctx.Done():
			quiet.Stop()
			return evs, overflow, nil
		case <-quiet.C:
			e, of, werr := w.Take()
			return append(evs, e...), overflow || of, werr
		case <-w.C:
			quiet.Stop()
			if time.Now().After(deadline) {
				e, of, werr := w.Take()
				return append(evs, e...), overflow || of, werr
			}
		}
	}
}

// ---------------------------------------------------------------- full sync

type localItem struct {
	isDir bool
	size  int64
	mtime time.Time
	sig   fileSig
}

func (s *Syncer) fullSync(rfs remote.FS) error {
	start := time.Now()
	s.set(StateScanning, i18n.T("Karşılaştırılıyor…"))
	root, err := rfs.RealPath(s.Rule.RemoteDir)
	if err != nil {
		return err
	}
	s.remoteRoot = root
	s.precise = rfs.Caps().PreciseTimes
	s.knownDirs = map[string]bool{}
	if s.sent == nil {
		s.sent = map[string]fileSig{}
	}

	before := s.Status()
	err = s.syncTree(rfs, "", true)
	after := s.Status()
	if err == nil {
		s.logf(i18n.T("Karşılaştırma bitti: %d dosya gönderildi, %d öğe silindi (%s)"),
			after.Files-before.Files, after.Deleted-before.Deleted, humanize.Duration(time.Since(start)))
	}
	return err
}

// syncTree makes remoteRoot/rel match localRoot/rel.
func (s *Syncer) syncTree(rfs remote.FS, rel string, top bool) error {
	localDir := filepath.Join(s.Rule.LocalDir, filepath.FromSlash(rel))
	remoteDir := path.Join(s.remoteRoot, rel)

	local := map[string]localItem{}
	err := filepath.WalkDir(localDir, func(p string, d fs.DirEntry, err error) error {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if err != nil {
			if p == localDir {
				return err
			}
			s.logf(i18n.T("Okunamadı: %s: %v"), p, err)
			s.update(func(st *Status) { st.Errors++ })
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		r, err := filepath.Rel(localDir, p)
		if err != nil || r == "." {
			return nil
		}
		r = filepath.ToSlash(r)
		if s.excluded(path.Join(rel, r)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			// Follow links to files; never links to folders (loops).
			st, err := os.Stat(p)
			if err != nil || !st.Mode().IsRegular() {
				return nil
			}
			info = st
		} else if !d.IsDir() && !info.Mode().IsRegular() {
			return nil
		}
		local[r] = localItem{isDir: info.IsDir(), size: info.Size(), mtime: info.ModTime(), sig: sigOf(info)}
		return nil
	})
	if err != nil {
		if top {
			return &errSyncFatal{i18n.Tf("yerel klasör okunamadı: %v", err)}
		}
		return err
	}

	remoteItems := map[string]os.FileInfo{}
	st, err := rfs.Stat(remoteDir)
	switch {
	case err != nil && errors.Is(err, os.ErrNotExist):
		if err := remote.MkdirAll(rfs, remoteDir); err != nil {
			return fmt.Errorf(i18n.T("uzak klasör %s oluşturulamadı: %w"), remoteDir, err)
		}
	case err != nil:
		return err
	case !st.IsDir():
		if !s.Rule.DeleteRemote {
			return fmt.Errorf(i18n.T("sunucuda %s bir dosya; klasör olması gerekiyor"), remoteDir)
		}
		if err := rfs.Remove(remoteDir); err != nil {
			return err
		}
		if err := rfs.Mkdir(remoteDir); err != nil {
			return err
		}
	default:
		err := remote.Walk(rfs, remoteDir, func(p string, info os.FileInfo, err error) error {
			if s.ctx.Err() != nil {
				return s.ctx.Err()
			}
			if err != nil {
				if p == remoteDir {
					return err
				}
				s.logf(i18n.T("Uzak klasör okunamadı: %s: %v"), p, err)
				return nil
			}
			if p == remoteDir {
				return nil
			}
			r := strings.TrimPrefix(strings.TrimPrefix(p, remoteDir), "/")
			if s.excluded(path.Join(rel, r)) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			remoteItems[r] = info
			return nil
		})
		if err != nil {
			return err
		}
	}
	s.knownDirs[rel] = true

	keys := make([]string, 0, len(local))
	for k := range local {
		keys = append(keys, k)
	}
	sort.Strings(keys) // parents before children

	// Folders and files.
	blocked := relSet{}
	for _, k := range keys {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if blocked.covers(k) {
			continue
		}
		l := local[k]
		full := path.Join(rel, k)
		r := remoteItems[k]
		if l.isDir {
			if r != nil && !r.IsDir() {
				if !s.Rule.DeleteRemote {
					s.logf(i18n.T("Atlandı: sunucuda %s bir dosya, burada klasör"), full)
					blocked[k] = true
					continue
				}
				if err := s.removeRemote(rfs, full, false); err != nil {
					if remote.IsClosed(rfs) {
						return err
					}
					blocked[k] = true
					continue
				}
				r = nil
			}
			if r == nil {
				if err := rfs.Mkdir(path.Join(s.remoteRoot, full)); err != nil {
					if remote.IsClosed(rfs) {
						return err
					}
					s.fail(full, fmt.Errorf(i18n.T("klasör oluşturulamadı: %w"), err))
					blocked[k] = true
					continue
				}
			}
			s.knownDirs[full] = true
			continue
		}
		if r != nil && r.IsDir() {
			if !s.Rule.DeleteRemote {
				s.logf(i18n.T("Atlandı: sunucuda %s bir klasör, burada dosya"), full)
				continue
			}
			if err := s.removeRemote(rfs, full, true); err != nil {
				if remote.IsClosed(rfs) {
					return err
				}
				continue
			}
			r = nil
		}
		if r != nil && !s.needsUpload(full, l, r) {
			s.sent[full] = l.sig
			continue
		}
		if err := s.upload(rfs, full); err != nil {
			if remote.IsClosed(rfs) || s.ctx.Err() != nil {
				return err
			}
			s.fail(full, err)
		}
	}

	// Deletions.
	if !s.Rule.DeleteRemote {
		return nil
	}
	if top && len(local) == 0 && len(remoteItems) > 0 {
		s.logf(i18n.T("UYARI: %s boş; güvenlik için sunucudaki %d öğe silinmedi"), s.Rule.LocalDir, len(remoteItems))
		return nil
	}
	var gone []string
	for k := range remoteItems {
		if _, ok := local[k]; !ok {
			gone = append(gone, k)
		}
	}
	sort.Strings(gone)
	removed := relSet{}
	for _, k := range gone {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if removed.covers(k) {
			continue
		}
		if err := s.removeRemote(rfs, path.Join(rel, k), remoteItems[k].IsDir()); err != nil {
			if remote.IsClosed(rfs) {
				return err
			}
			continue
		}
		removed[k] = true
	}
	return nil
}

// relSet is a set of slash separated relative paths.
type relSet map[string]bool

// covers reports whether p or one of its parents is in the set.
func (rs relSet) covers(p string) bool {
	for q := p; q != "." && q != "/" && q != ""; q = path.Dir(q) {
		if rs[q] {
			return true
		}
	}
	return false
}

// isRelUnder reports whether p is dir or below it.
func isRelUnder(p, dir string) bool {
	if dir == "" {
		return false
	}
	return p == dir || strings.HasPrefix(p, dir+"/")
}

func (s *Syncer) needsUpload(rel string, l localItem, r os.FileInfo) bool {
	if r.Size() != l.size {
		return true
	}
	if old, ok := s.sent[rel]; ok && old != l.sig {
		return true // changed since we sent it
	}
	if s.precise {
		return l.mtime.Truncate(time.Second).After(r.ModTime().Truncate(time.Second))
	}
	return false
}

// ---------------------------------------------------------------- events

func (s *Syncer) processBatch(rfs remote.FS, events []fsEvent) {
	type change struct{ deep bool }
	touched := map[string]*change{}
	touch := func(rel string, deep bool) {
		if rel == "" || rel == "." {
			return
		}
		c := touched[rel]
		if c == nil {
			c = &change{}
			touched[rel] = c
		}
		c.deep = c.deep || deep
	}

	// Renames: with DeleteRemote the server copy is renamed instead of being
	// uploaded again (and the old one deleted).
	for i := 0; i < len(events); i++ {
		e := events[i]
		if e.Action == windows.FILE_ACTION_RENAMED_OLD_NAME && i+1 < len(events) &&
			events[i+1].Action == windows.FILE_ACTION_RENAMED_NEW_NAME {
			from, to := e.Rel, events[i+1].Rel
			i++
			touch(from, false)
			touch(to, true)
			if s.Rule.DeleteRemote {
				s.tryRemoteRename(rfs, from, to)
			}
			continue
		}
		switch e.Action {
		case windows.FILE_ACTION_ADDED, windows.FILE_ACTION_RENAMED_NEW_NAME:
			touch(e.Rel, true)
		default:
			touch(e.Rel, false)
		}
	}
	now := time.Now()
	for rel, r := range s.retries {
		if !r.next.After(now) {
			touch(rel, r.deep)
		}
	}

	keys := make([]string, 0, len(touched))
	for k := range touched {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	s.update(func(st *Status) { st.State, st.Pending = StateBusy, len(keys) })

	covered := relSet{}
	for i, rel := range keys {
		if s.ctx.Err() != nil || remote.IsClosed(rfs) {
			return
		}
		if covered.covers(rel) {
			delete(s.retries, rel)
			continue
		}
		s.update(func(st *Status) { st.Pending = len(keys) - i })
		deep := touched[rel].deep
		if r := s.retries[rel]; r != nil {
			deep = deep || r.deep
		}
		if s.reconcile(rfs, rel, deep) {
			covered[rel] = true
		}
	}
}

// reconcile brings one path up to date. It returns true when everything
// below rel was handled too.
func (s *Syncer) reconcile(rfs remote.FS, rel string, deep bool) bool {
	if s.excluded(rel) {
		delete(s.retries, rel)
		return true
	}
	lp := filepath.Join(s.Rule.LocalDir, filepath.FromSlash(rel))
	info, err := os.Lstat(lp)
	if errors.Is(err, os.ErrNotExist) {
		delete(s.retries, rel)
		if s.Rule.DeleteRemote {
			rp := path.Join(s.remoteRoot, rel)
			// Lstat: a link is removed itself, never what it points to.
			if st, err := rfs.Lstat(rp); err == nil {
				s.removeRemote(rfs, rel, st.IsDir())
			}
		} else {
			s.forget(rel)
		}
		return true
	}
	if err != nil {
		s.fail(rel, err)
		return false
	}
	if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		st, err := os.Stat(lp)
		if err != nil || !st.Mode().IsRegular() {
			delete(s.retries, rel)
			return true // links to folders are not followed
		}
		info = st
	}
	if info.IsDir() {
		delete(s.retries, rel)
		if !deep {
			return false // contents changed: each file has its own event
		}
		s.set(StateBusy, rel)
		if err := s.syncTree(rfs, rel, false); err != nil && !remote.IsClosed(rfs) {
			s.fail(rel, err)
		}
		return true
	}
	if !info.Mode().IsRegular() {
		return true
	}
	if old, ok := s.sent[rel]; ok && old == sigOf(info) {
		delete(s.retries, rel)
		return true // already sent (duplicate event)
	}
	if err := s.upload(rfs, rel); err != nil {
		if !remote.IsClosed(rfs) && s.ctx.Err() == nil {
			s.fail(rel, err)
		}
		return true
	}
	delete(s.retries, rel)
	return true
}

func (s *Syncer) tryRemoteRename(rfs remote.FS, from, to string) {
	if s.excluded(from) || s.excluded(to) {
		return
	}
	if _, err := os.Lstat(filepath.Join(s.Rule.LocalDir, filepath.FromSlash(from))); err == nil {
		return // the old name exists again: not a plain rename
	}
	newInfo, err := os.Stat(filepath.Join(s.Rule.LocalDir, filepath.FromSlash(to)))
	if err != nil {
		return
	}
	rfrom, rto := path.Join(s.remoteRoot, from), path.Join(s.remoteRoot, to)
	if _, err := rfs.Stat(rfrom); err != nil {
		return
	}
	if _, err := rfs.Stat(rto); err == nil {
		return // target exists: let the normal path overwrite it
	}
	if err := s.ensureRemoteDir(rfs, path.Dir(to)); err != nil {
		return
	}
	if err := rfs.Rename(rfrom, rto); err != nil {
		return // fall back to uploading
	}
	s.logf(i18n.T("Yeniden adlandırıldı: %s → %s"), from, to)
	// Carry over what we know about the renamed tree.
	for k, v := range s.sent {
		if isRelUnder(k, from) {
			delete(s.sent, k)
			s.sent[to+strings.TrimPrefix(k, from)] = v
		}
	}
	for k := range s.knownDirs {
		if isRelUnder(k, from) {
			delete(s.knownDirs, k)
		}
	}
	if newInfo.IsDir() {
		s.knownDirs[to] = true
	}
}

// ---------------------------------------------------------------- operations

func (s *Syncer) upload(rfs remote.FS, rel string) error {
	lp := filepath.Join(s.Rule.LocalDir, filepath.FromSlash(rel))
	rp := path.Join(s.remoteRoot, rel)
	f, err := os.Open(lp)
	if err != nil {
		if isSharingViolation(err) {
			return errFileBusy
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := s.ensureRemoteDir(rfs, path.Dir(rel)); err != nil {
		return err
	}
	s.set(StateBusy, rel)
	pr := transfer.NewProgressReader(s.ctx, f, info.Size(), func(n int) { s.bytes.Add(int64(n)) })
	if err := rfs.Upload(s.ctx, rp, pr, info.Size()); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return errFileBusy
		}
		return err
	}
	_ = rfs.SetModTime(rp, info.ModTime())
	s.sent[rel] = sigOf(info)
	s.update(func(st *Status) { st.Files++ })
	s.logf(i18n.T("Gönderildi: %s (%s)"), rel, humanize.Size(info.Size()))
	return nil
}

func (s *Syncer) ensureRemoteDir(rfs remote.FS, rel string) error {
	if rel == "." || rel == "" || rel == "/" {
		rel = ""
	}
	if s.knownDirs[rel] {
		return nil
	}
	if err := remote.MkdirAll(rfs, path.Join(s.remoteRoot, rel)); err != nil {
		return fmt.Errorf(i18n.T("uzak klasör oluşturulamadı: %w"), err)
	}
	s.knownDirs[rel] = true
	return nil
}

func (s *Syncer) removeRemote(rfs remote.FS, rel string, isDir bool) error {
	rp := path.Join(s.remoteRoot, rel)
	if rp == s.remoteRoot || rel == "" {
		return errors.New(i18n.T("eşitleme kökü silinemez"))
	}
	var err error
	if isDir {
		err = remote.RemoveAll(rfs, rp)
	} else {
		err = rfs.Remove(rp)
	}
	if err != nil {
		if !remote.IsClosed(rfs) {
			s.fail(rel, fmt.Errorf(i18n.T("silinemedi: %w"), err))
		}
		return err
	}
	s.forget(rel)
	s.update(func(st *Status) { st.Deleted++ })
	s.logf(i18n.T("Sunucudan silindi: %s"), rel)
	return nil
}

func (s *Syncer) forget(rel string) {
	for k := range s.sent {
		if isRelUnder(k, rel) {
			delete(s.sent, k)
		}
	}
	for k := range s.knownDirs {
		if isRelUnder(k, rel) {
			delete(s.knownDirs, k)
		}
	}
}

// fail records a failed path and schedules a retry.
func (s *Syncer) fail(rel string, err error) {
	r := s.retries[rel]
	if r == nil {
		r = &syncRetry{}
		s.retries[rel] = r
	}
	r.attempts++
	if errors.Is(err, errFileBusy) {
		// A file kept open by another program (e.g. a document being edited)
		// is sent once it is released, however long that takes: closing it
		// may not produce another change event to wait for.
		if r.attempts == 1 {
			s.logf(i18n.T("Bekleniyor (dosya kullanımda): %s"), rel)
		}
		delay := syncRetryDelay
		if r.attempts > syncBusyRetries {
			delay = syncBusySlow
		}
		r.next = time.Now().Add(delay)
		return
	}
	limit, delay := syncErrRetries, 10*time.Second
	if r.attempts > limit {
		delete(s.retries, rel)
		s.logf(i18n.T("HATA: %s: %v"), rel, err)
		s.update(func(st *Status) { st.Errors++ })
		return
	}
	r.next = time.Now().Add(delay)
	s.logf(i18n.T("Hata, yeniden denenecek: %s: %v"), rel, err)
}

func (s *Syncer) dueRetries(now time.Time) bool {
	for _, r := range s.retries {
		if !r.next.After(now) {
			return true
		}
	}
	return false
}

func (s *Syncer) nextRetry() time.Time {
	var t time.Time
	for _, r := range s.retries {
		if t.IsZero() || r.next.Before(t) {
			t = r.next
		}
	}
	return t
}

func isSharingViolation(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// ---------------------------------------------------------------- excludes

func parseExcludes(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '\n' || r == '\r' }) {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// excluded reports whether any component of rel matches an exclude pattern.
func (s *Syncer) excluded(rel string) bool {
	if len(s.excludes) == 0 || rel == "" {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(rel), "/") {
		for _, pat := range s.excludes {
			if ok, _ := path.Match(pat, part); ok {
				return true
			}
		}
	}
	return false
}
