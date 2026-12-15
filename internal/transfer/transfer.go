// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
)

type Direction int

const (
	Upload Direction = iota
	Download
)

type JobState int

const (
	JobQueued JobState = iota
	JobRunning
	JobDone
	JobFailed
	JobCanceled
)

// Job is one top-level transfer: a file or a whole directory tree.
// Byte/file counters are atomic so the UI can poll them while a worker runs.
type Job struct {
	ID     int64
	Dir    Direction
	Local  string // local source (upload) or destination (download)
	Remote string // remote destination (upload) or source (download)
	Name   string

	ctx    context.Context
	cancel context.CancelFunc

	Total     atomic.Int64
	Done      atomic.Int64
	Files     atomic.Int64
	FilesDone atomic.Int64
	Failed    atomic.Int64
	current   atomic.Pointer[string]

	mu       sync.Mutex
	state    JobState
	err      error
	started  time.Time
	finished time.Time

	// Speed estimate, updated by SampleSpeed from a single goroutine (the UI).
	speedLastBytes int64
	speedLastTime  time.Time
	speed          float64
}

// SampleSpeed updates the speed estimate (bytes per second) from the bytes
// done since the previous call and returns it. Call it periodically from
// one goroutine only.
func (j *Job) SampleSpeed(now time.Time) float64 {
	done := j.Done.Load()
	if !j.speedLastTime.IsZero() {
		if dt := now.Sub(j.speedLastTime).Seconds(); dt > 0 {
			inst := float64(done-j.speedLastBytes) / dt
			if j.speed == 0 {
				j.speed = inst
			} else {
				j.speed = 0.7*j.speed + 0.3*inst
			}
		}
	}
	j.speedLastBytes, j.speedLastTime = done, now
	return j.speed
}

// Speed is the last estimate of SampleSpeed, on the same goroutine.
func (j *Job) Speed() float64 { return j.speed }

func NewJob(parent context.Context, id int64, dir Direction, local, remote string) *Job {
	ctx, cancel := context.WithCancel(parent)
	name := filepath.Base(local)
	if dir == Download {
		name = path.Base(remote)
	}
	return &Job{ID: id, Dir: dir, Local: local, Remote: remote, Name: name, ctx: ctx, cancel: cancel}
}

func (j *Job) State() (JobState, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state, j.err
}

func (j *Job) setState(s JobState, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.state, j.err = s, err
	switch s {
	case JobRunning:
		j.started = time.Now()
	case JobDone, JobFailed, JobCanceled:
		j.finished = time.Now()
	}
}

func (j *Job) Times() (started, finished time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.started, j.finished
}

func (j *Job) Current() string {
	if p := j.current.Load(); p != nil {
		return *p
	}
	return ""
}

// Cancel stops a queued or running job.
func (j *Job) Cancel() {
	j.mu.Lock()
	if j.state == JobQueued {
		j.state = JobCanceled
		j.finished = time.Now()
	}
	j.mu.Unlock()
	j.cancel()
}

func (j *Job) Active() bool {
	s, _ := j.State()
	return s == JobQueued || s == JobRunning
}

// Options tune how files are copied.
type Options struct {
	// SkipSameSize skips files whose target already exists with the same size.
	SkipSameSize bool
	// StopOnError aborts the whole job at the first failing file (CLI
	// behaviour); otherwise the remaining files are still transferred.
	StopOnError bool
	// Log receives human readable progress lines. May be nil.
	Log func(format string, args ...any)
}

func (o Options) logf(format string, args ...any) {
	if o.Log != nil {
		o.Log(format, args...)
	}
}

type planItem struct {
	src, dst string
	isDir    bool
	size     int64
	mtime    time.Time
}

// RunJob executes a job synchronously on the given connection.
func RunJob(rfs remote.FS, job *Job, opt Options) error {
	if job.ctx.Err() != nil {
		job.setState(JobCanceled, nil)
		return job.ctx.Err()
	}
	job.setState(JobRunning, nil)

	var err error
	if job.Dir == Upload {
		err = uploadTree(job.ctx, rfs, job, opt)
	} else {
		err = downloadTree(job.ctx, rfs, job, opt)
	}
	job.current.Store(nil)

	switch {
	case job.ctx.Err() != nil:
		job.setState(JobCanceled, nil)
		return context.Canceled
	case err != nil:
		job.setState(JobFailed, err)
	case job.Failed.Load() > 0:
		err = fmt.Errorf(i18n.T("%d dosya aktarılamadı"), job.Failed.Load())
		job.setState(JobFailed, err)
	default:
		job.setState(JobDone, nil)
	}
	return err
}

func uploadTree(ctx context.Context, rfs remote.FS, job *Job, opt Options) error {
	root := filepath.Clean(job.Local)
	var plan []planItem
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		dst := job.Remote
		if rel != "." {
			dst = path.Join(job.Remote, filepath.ToSlash(rel))
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !d.IsDir() && !info.Mode().IsRegular() {
			// Follow symlinks/junctions to files; skip anything else.
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				info = st
			} else {
				opt.logf(i18n.T("Atlandı (normal dosya değil): %s"), p)
				return nil
			}
		}
		it := planItem{src: p, dst: dst, isDir: d.IsDir(), size: info.Size(), mtime: info.ModTime()}
		if !it.isDir {
			job.Total.Add(it.size)
			job.Files.Add(1)
		}
		plan = append(plan, it)
		return nil
	})
	if err != nil {
		return err
	}

	madeDirs := map[string]bool{}
	mkdir := func(dir string) error {
		if madeDirs[dir] {
			return nil
		}
		if err := remote.MkdirAll(rfs, dir); err != nil {
			return fmt.Errorf(i18n.T("uzak klasör %s oluşturulamadı: %w"), dir, err)
		}
		madeDirs[dir] = true
		return nil
	}

	for _, it := range plan {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if it.isDir {
			opt.logf(i18n.T("Klasör oluşturuluyor: %s"), it.dst)
			if err := mkdir(it.dst); err != nil {
				if opt.StopOnError {
					return err
				}
				opt.logf(i18n.T("HATA: %v"), err)
			}
			continue
		}
		name := it.dst
		job.current.Store(&name)
		err := mkdir(path.Dir(it.dst))
		if err == nil {
			err = uploadFile(ctx, rfs, it, job, opt)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			job.Failed.Add(1)
			if opt.StopOnError {
				return err
			}
			opt.logf(i18n.T("HATA: %s: %v"), it.src, err)
			continue
		}
		job.FilesDone.Add(1)
	}
	return nil
}

func uploadFile(ctx context.Context, rfs remote.FS, it planItem, job *Job, opt Options) error {
	if opt.SkipSameSize {
		if st, err := rfs.Stat(it.dst); err == nil && !st.IsDir() && st.Size() == it.size {
			opt.logf(i18n.T("Atlandı (aynı boyut): %s"), it.dst)
			job.Done.Add(it.size)
			return nil
		}
	}
	opt.logf(i18n.T("Yükleniyor: %s → %s"), it.src, it.dst)

	src, err := os.Open(it.src)
	if err != nil {
		return fmt.Errorf(i18n.T("yerel dosya açılamadı: %w"), err)
	}
	defer src.Close()

	// ProgressReader reports Size() so SFTP can pipeline concurrent writes.
	pr := &ProgressReader{ctx: ctx, r: src, size: it.size, onRead: func(n int) { job.Done.Add(int64(n)) }}
	if err := rfs.Upload(ctx, it.dst, pr, it.size); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf(i18n.T("aktarım hatası: %w"), err)
	}
	// Keep the original modification time; some servers refuse, which is fine.
	_ = rfs.SetModTime(it.dst, it.mtime)
	return nil
}

func downloadTree(ctx context.Context, rfs remote.FS, job *Job, opt Options) error {
	root := job.Remote
	rootInfo, err := rfs.Stat(root)
	if err != nil {
		return fmt.Errorf(i18n.T("uzak öğe okunamadı: %w"), err)
	}

	var plan []planItem
	add := func(src, dst string, info os.FileInfo) {
		it := planItem{src: src, dst: dst, isDir: info.IsDir(), size: info.Size(), mtime: info.ModTime()}
		if !it.isDir {
			job.Total.Add(it.size)
			job.Files.Add(1)
		}
		plan = append(plan, it)
	}

	if !rootInfo.IsDir() {
		add(root, job.Local, rootInfo)
	} else {
		err := remote.Walk(rfs, root, func(p string, info os.FileInfo, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if opt.StopOnError {
					return err
				}
				opt.logf(i18n.T("HATA: %s: %v"), p, err)
				job.Failed.Add(1)
				return nil
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
			dst := job.Local
			if rel != "" {
				parts := strings.Split(rel, "/")
				for i := range parts {
					parts[i] = SanitizeWindowsName(parts[i])
				}
				dst = filepath.Join(job.Local, filepath.Join(parts...))
			}
			if info.Mode()&os.ModeSymlink != 0 {
				st, err := rfs.Stat(p)
				if err != nil || st.IsDir() {
					// Not following directory links avoids endless loops.
					opt.logf(i18n.T("Atlandı (sembolik bağlantı): %s"), p)
					return nil
				}
				info = st
			} else if !info.IsDir() && !info.Mode().IsRegular() {
				opt.logf(i18n.T("Atlandı (normal dosya değil): %s"), p)
				return nil
			}
			add(p, dst, info)
			return nil
		})
		if err != nil {
			return err
		}
	}

	for _, it := range plan {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if it.isDir {
			if err := os.MkdirAll(it.dst, 0o755); err != nil {
				if opt.StopOnError {
					return err
				}
				opt.logf(i18n.T("HATA: %v"), err)
			}
			continue
		}
		name := it.src
		job.current.Store(&name)
		if err := downloadFile(ctx, rfs, it, job, opt); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			job.Failed.Add(1)
			if opt.StopOnError {
				return err
			}
			opt.logf(i18n.T("HATA: %s: %v"), it.src, err)
			continue
		}
		job.FilesDone.Add(1)
	}
	return nil
}

func downloadFile(ctx context.Context, rfs remote.FS, it planItem, job *Job, opt Options) error {
	if opt.SkipSameSize {
		if st, err := os.Stat(it.dst); err == nil && !st.IsDir() && st.Size() == it.size {
			opt.logf(i18n.T("Atlandı (aynı boyut): %s"), it.dst)
			job.Done.Add(it.size)
			return nil
		}
	}
	opt.logf(i18n.T("İndiriliyor: %s → %s"), it.src, it.dst)

	if err := os.MkdirAll(filepath.Dir(it.dst), 0o755); err != nil {
		return err
	}
	dst, err := os.OpenFile(it.dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf(i18n.T("yerel dosya oluşturulamadı: %w"), err)
	}
	pw := &progressWriter{ctx: ctx, w: dst, onWrite: func(n int) { job.Done.Add(int64(n)) }}
	err = rfs.Download(ctx, it.src, pw)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if ctx.Err() != nil {
			os.Remove(it.dst) // do not leave a truncated file behind
			return ctx.Err()
		}
		return fmt.Errorf(i18n.T("aktarım hatası: %w"), err)
	}
	_ = os.Chtimes(it.dst, it.mtime, it.mtime)
	return nil
}

// ProgressReader reports read progress and stops on cancellation.
type ProgressReader struct {
	ctx    context.Context
	r      io.Reader
	size   int64
	onRead func(int)
}

// NewProgressReader reads r (of the given size), calling onRead with the
// number of bytes after each read and failing once ctx is canceled.
func NewProgressReader(ctx context.Context, r io.Reader, size int64, onRead func(int)) *ProgressReader {
	return &ProgressReader{ctx: ctx, r: r, size: size, onRead: onRead}
}

// Size lets uploads know the length in advance (pkg/sftp pipelines writes then).
func (p *ProgressReader) Size() int64 { return p.size }

func (p *ProgressReader) Read(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.r.Read(b)
	if n > 0 {
		p.onRead(n)
	}
	return n, err
}

type progressWriter struct {
	ctx     context.Context
	w       io.Writer
	onWrite func(int)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.w.Write(b)
	if n > 0 {
		p.onWrite(n)
	}
	return n, err
}

// SanitizeWindowsName makes a remote file name usable on NTFS.
func SanitizeWindowsName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 32, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimRight(b.String(), ". ")
	if s == "" {
		s = "_"
	}
	base := strings.ToUpper(strings.SplitN(s, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		s = "_" + s
	}
	return s
}

// Queue is an unbounded FIFO consumed by a fixed number of workers.
type Queue struct {
	mu      sync.Mutex
	pending []*Job
	changed chan struct{} // closed (and replaced) on every Notify
}

func NewQueue() *Queue {
	return &Queue{changed: make(chan struct{})}
}

func (q *Queue) Push(j *Job) {
	q.mu.Lock()
	q.pending = append(q.pending, j)
	q.mu.Unlock()
	q.Notify()
}

// Notify wakes every idle worker (new job, reconnect, ...).
func (q *Queue) Notify() {
	q.mu.Lock()
	close(q.changed)
	q.changed = make(chan struct{})
	q.mu.Unlock()
}

func (q *Queue) waitCh() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.changed
}

// pop returns the next job that is still queued, or nil.
func (q *Queue) pop() *Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.pending) > 0 {
		j := q.pending[0]
		q.pending = q.pending[1:]
		if s, _ := j.State(); s == JobQueued {
			return j
		}
	}
	return nil
}

// RunWorkers starts n workers. getFS returns the current connection or nil
// while disconnected; queued jobs then wait until Notify is called.
func (q *Queue) RunWorkers(ctx context.Context, n int, getFS func() remote.FS, opt func() Options, onDone func(*Job, error)) {
	for i := 0; i < n; i++ {
		go func() {
			for {
				// Grab the wake channel before looking at the state so a
				// Notify in between is never lost.
				wake := q.waitCh()
				var job *Job
				rfs := getFS()
				if rfs != nil {
					job = q.pop()
				}
				if job == nil {
					select {
					case <-ctx.Done():
						return
					case <-wake:
					}
					continue
				}
				err := RunJob(rfs, job, opt())
				if onDone != nil {
					onDone(job, err)
				}
			}
		}()
	}
}

// IsCanceled reports whether err stems from a user cancel.
func IsCanceled(err error) bool {
	return errors.Is(err, context.Canceled)
}
