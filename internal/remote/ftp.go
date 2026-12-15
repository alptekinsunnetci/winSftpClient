// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/jlaffaye/ftp"
)

type ftpTLSMode int

const (
	ftpPlain ftpTLSMode = iota
	ftpExplicit
	ftpImplicit
)

const (
	// ftpMaxConns bounds the control connections one session opens: FTP
	// cannot run commands in parallel on one connection, so transfers and
	// browsing each take their own.
	ftpMaxConns = 4
	// ftpOpTimeout is how long a single control command may take.
	ftpOpTimeout = 60 * time.Second
	// ftpLoginTimeout covers connect, greeting, TLS and login.
	ftpLoginTimeout = 45 * time.Second
	ftpKeepAlive    = 30 * time.Second
	// ftpIdleCheck: an idle connection older than this is pinged before use.
	ftpIdleCheck = 20 * time.Second
)

var (
	errFTPClosed  = i18n.E("bağlantı kapalı")
	ErrFTPTimeout = i18n.E("sunucu yanıt vermedi (zaman aşımı)")
)

// LoginError marks a rejected user name or password.
type LoginError struct{ err error }

func (e *LoginError) Error() string { return i18n.Tf("kimlik doğrulama başarısız: %v", e.err) }
func (e *LoginError) Unwrap() error { return e.err }

// ftpFS implements FS on a small pool of FTP control connections.
type ftpFS struct {
	cfg    Config
	mode   ftpTLSMode
	tlsCfg *tls.Config

	home       string
	mlst       bool // MLST/MLSD: exact listings and cheap Stat
	canSetTime bool // MFMT

	prompting atomic.Int32 // a certificate prompt is open: do not time out

	mu     sync.Mutex
	idle   []*ftpConn
	all    map[*ftpConn]struct{}
	inUse  int
	limit  int
	wake   chan struct{} // closed and replaced whenever a connection is released
	closed bool
	done   chan struct{}
}

// ftpConn is one control connection plus the network connections it opened.
type ftpConn struct {
	sc       *ftp.ServerConn
	lastUsed time.Time // guarded by ftpFS.mu while idle

	mu     sync.Mutex
	nets   map[net.Conn]struct{}
	dials  int
	killed bool
}

// kill closes every socket of the connection at once. It unblocks any
// goroutine stuck in a read or write and makes the connection unusable.
func (c *ftpConn) kill() {
	c.mu.Lock()
	c.killed = true
	nets := c.nets
	c.nets = map[net.Conn]struct{}{}
	c.mu.Unlock()
	for n := range nets {
		n.Close()
	}
}

func (c *ftpConn) isKilled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.killed
}

func (c *ftpConn) track(n net.Conn) (net.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.killed {
		n.Close()
		return nil, errFTPClosed
	}
	t := &trackedConn{Conn: n, owner: c}
	c.nets[t] = struct{}{}
	return t, nil
}

type trackedConn struct {
	net.Conn
	owner *ftpConn
}

func (t *trackedConn) Close() error {
	t.owner.mu.Lock()
	delete(t.owner.nets, t)
	t.owner.mu.Unlock()
	return t.Conn.Close()
}

func dialFTP(ctx context.Context, cfg Config, opts DialOptions) (*ftpFS, error) {
	f := &ftpFS{
		cfg:   cfg,
		limit: ftpMaxConns,
		all:   map[*ftpConn]struct{}{},
		wake:  make(chan struct{}),
		done:  make(chan struct{}),
	}
	switch NormalizeProtocol(cfg.Protocol) {
	case ProtoFTPS:
		f.mode = ftpExplicit
	case ProtoFTPSImplicit:
		f.mode = ftpImplicit
	}
	if f.mode != ftpPlain {
		f.tlsCfg = newFTPTLSConfig(cfg, f, opts.CertDecider)
	}

	c, err := f.dialConn(ctx)
	if err != nil {
		return nil, err
	}
	home, err := c.sc.CurrentDir()
	if err != nil || home == "" {
		home = "/"
	}
	f.home = path.Clean(home)
	f.mlst = c.sc.IsTimePreciseInList()
	f.canSetTime = c.sc.IsSetTimeSupported()
	c.lastUsed = time.Now()
	f.all[c] = struct{}{}
	f.idle = append(f.idle, c)
	go f.keepAlive()
	return f, nil
}

func (f *ftpFS) dialConn(ctx context.Context) (*ftpConn, error) {
	c := &ftpConn{nets: map[net.Conn]struct{}{}}
	dialFn := func(network, addr string) (net.Conn, error) {
		c.mu.Lock()
		c.dials++
		first := c.dials == 1
		c.mu.Unlock()
		dctx := context.Background()
		if first {
			dctx = ctx
		}
		d := net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
		raw, err := d.DialContext(dctx, network, addr)
		if err != nil {
			return nil, err
		}
		n, err := c.track(raw)
		if err != nil {
			return nil, err
		}
		// With a custom dial function the library leaves TLS to us, except
		// for the control connection of explicit FTPS (AUTH TLS).
		if f.mode == ftpImplicit || (f.mode == ftpExplicit && !first) {
			tc := tls.Client(n, f.tlsCfg)
			if first {
				if err := tc.HandshakeContext(ctx); err != nil {
					tc.Close()
					return nil, err
				}
			}
			return tc, nil
		}
		return n, nil
	}

	options := []ftp.DialOption{
		ftp.DialWithDialFunc(dialFn),
		ftp.DialWithShutTimeout(30 * time.Second),
	}
	switch f.mode {
	case ftpExplicit:
		options = append(options, ftp.DialWithExplicitTLS(f.tlsCfg))
	case ftpImplicit:
		// Makes the library send PBSZ/PROT P; the TLS itself is done above.
		options = append(options, ftp.DialWithTLS(f.tlsCfg))
	}

	// Neither the greeting nor the login have a timeout of their own.
	stopCtx := context.AfterFunc(ctx, c.kill)
	stopDog := f.watchdog(c, ftpLoginTimeout)
	sc, err := ftp.Dial(f.cfg.Addr(), options...)
	if err == nil {
		user := f.cfg.User
		if user == "" {
			user = "anonymous"
		}
		if err = sc.Login(user, f.cfg.Password); err != nil {
			err = classifyLoginErr(err)
		}
	}
	stopDog()
	stopCtx()
	killedByUs := c.isKilled()
	if err == nil && killedByUs {
		err = ErrFTPTimeout
	}
	if err != nil {
		c.kill()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var le *LoginError
		if killedByUs && !errors.As(err, &le) && !errors.Is(err, ErrCertRejected) {
			// The watchdog closed the sockets under the library.
			return nil, ErrFTPTimeout
		}
		return nil, err
	}
	c.sc = sc
	return c, nil
}

// watchdog kills c unless stop is called within d. An open certificate
// prompt postpones it, as the user may take a while to decide.
func (f *ftpFS) watchdog(c *ftpConn, d time.Duration) (stop func()) {
	var mu sync.Mutex
	stopped := false
	var t *time.Timer
	var fire func()
	fire = func() {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return
		}
		if f.prompting.Load() > 0 {
			t = time.AfterFunc(d, fire)
			return
		}
		c.kill()
	}
	mu.Lock()
	t = time.AfterFunc(d, fire)
	mu.Unlock()
	return func() {
		mu.Lock()
		stopped = true
		t.Stop()
		mu.Unlock()
	}
}

// classifyLoginErr marks credential rejections so the UI can ask again.
func classifyLoginErr(err error) error {
	var te *textproto.Error
	if errors.As(err, &te) {
		if te.Code == ftp.StatusNotLoggedIn {
			return &LoginError{err}
		}
		return err
	}
	var ne net.Error
	if errors.As(err, &ne) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return err
	}
	// The library turns an unexpected reply to USER into a plain error.
	return &LoginError{err}
}

// isFTPReply reports whether err is only made of server replies, i.e. the
// control connection itself is still fine.
func isFTPReply(err error) bool {
	switch e := err.(type) {
	case nil:
		return true
	case *textproto.Error:
		return e.Code != ftp.StatusNotAvailable // 421: the server is closing us
	case interface{ Unwrap() []error }:
		for _, x := range e.Unwrap() {
			if !isFTPReply(x) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return isFTPReply(e.Unwrap())
	}
	return false
}

func ftpReplyCode(err error) int {
	var te *textproto.Error
	if errors.As(err, &te) {
		return te.Code
	}
	return 0
}

func (f *ftpFS) notifyLocked() {
	close(f.wake)
	f.wake = make(chan struct{})
}

// acquire hands out an exclusive control connection, dialing a new one when
// all are busy and the limit allows it.
func (f *ftpFS) acquire(ctx context.Context) (*ftpConn, error) {
	for {
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			return nil, errFTPClosed
		}
		if n := len(f.idle); n > 0 {
			c := f.idle[n-1]
			f.idle = f.idle[:n-1]
			f.inUse++
			stale := time.Since(c.lastUsed) > ftpIdleCheck
			f.mu.Unlock()
			if stale {
				// Servers drop idle control connections; find out now.
				if err := f.run(c, func() error { return c.sc.NoOp() }); err != nil {
					f.release(c, errFTPClosed)
					continue
				}
			}
			return c, nil
		}
		if f.inUse < f.limit {
			f.inUse++
			f.mu.Unlock()
			c, err := f.dialConn(ctx)
			f.mu.Lock()
			if err != nil {
				f.inUse--
				busy := f.inUse > 0
				f.notifyLocked()
				if busy && isTooManyConns(err) {
					// Server-side connection limit: make do with what we have.
					f.limit = f.inUse
					f.mu.Unlock()
					continue
				}
				f.mu.Unlock()
				if !busy && ctx.Err() == nil {
					// Not even one connection works: the session is lost.
					f.Close()
				}
				return nil, err
			}
			if f.closed {
				f.inUse--
				f.mu.Unlock()
				c.kill()
				return nil, errFTPClosed
			}
			f.all[c] = struct{}{}
			f.mu.Unlock()
			return c, nil
		}
		wait := f.wake
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.done:
			return nil, errFTPClosed
		case <-wait:
		}
	}
}

func isTooManyConns(err error) bool {
	if ftpReplyCode(err) == ftp.StatusNotAvailable {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "too many")
}

// release returns c to the pool, or drops it when err shows it is broken.
func (f *ftpFS) release(c *ftpConn, err error) {
	broken := c.isKilled() || !isFTPReply(err)
	f.mu.Lock()
	f.inUse--
	if broken || f.closed {
		delete(f.all, c)
		f.notifyLocked()
		f.mu.Unlock()
		c.kill()
		return
	}
	c.lastUsed = time.Now()
	f.idle = append(f.idle, c)
	f.notifyLocked()
	f.mu.Unlock()
}

// run executes control commands on c with a timeout.
func (f *ftpFS) run(c *ftpConn, fn func() error) error {
	stop := f.watchdog(c, ftpOpTimeout)
	err := fn()
	stop()
	if err != nil && c.isKilled() && !IsClosed(f) {
		return fmt.Errorf("%w: %v", ErrFTPTimeout, err)
	}
	return err
}

// do runs fn on a pooled connection. fn must return the library's error
// unchanged so the connection can be judged reusable or not.
func (f *ftpFS) do(fn func(sc *ftp.ServerConn) error) error {
	c, err := f.acquire(context.Background())
	if err != nil {
		return err
	}
	err = f.run(c, func() error { return fn(c.sc) })
	f.release(c, err)
	return err
}

func (f *ftpFS) keepAlive() {
	t := time.NewTicker(ftpKeepAlive)
	defer t.Stop()
	for {
		select {
		case <-f.done:
			return
		case <-t.C:
		}
		f.mu.Lock()
		// Give back spare connections nobody used for a while.
		var spare []*ftpConn
		if len(f.idle) > 1 {
			keep := f.idle[:0]
			for i, c := range f.idle {
				if i < len(f.idle)-1 && time.Since(c.lastUsed) > 2*time.Minute {
					spare = append(spare, c)
					delete(f.all, c)
					continue
				}
				keep = append(keep, c)
			}
			f.idle = keep
		}
		skip := len(f.idle) == 0 && f.inUse > 0 // everything busy: alive anyway
		f.mu.Unlock()
		for _, c := range spare {
			go quitConn(c)
		}
		if skip {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), ftpOpTimeout)
		c, err := f.acquire(ctx) // pings an idle connection or dials a new one
		cancel()
		if err == nil {
			f.release(c, nil)
		}
	}
}

func quitConn(c *ftpConn) {
	t := time.AfterFunc(3*time.Second, c.kill)
	c.sc.Quit()
	t.Stop()
	c.kill()
}

// ---------------------------------------------------------------- FS

func (f *ftpFS) Protocol() string { return NormalizeProtocol(f.cfg.Protocol) }

func (f *ftpFS) Caps() Caps {
	return Caps{PreciseTimes: f.mlst && f.canSetTime}
}

func (f *ftpFS) ServerInfo() string {
	parts := []string{ProtocolLabel(f.cfg.Protocol)}
	if f.mlst {
		parts = append(parts, i18n.T("MLSD listeleme"))
	} else {
		parts = append(parts, i18n.T("LIST listeleme"))
	}
	if f.canSetTime {
		parts = append(parts, i18n.T("tarih koruma var"))
	}
	return strings.Join(parts, ", ")
}

func (f *ftpFS) Getwd() (string, error) { return f.home, nil }

func (f *ftpFS) RealPath(p string) (string, error) {
	if p == "" || p == "." {
		return f.home, nil
	}
	if !strings.HasPrefix(p, "/") {
		p = path.Join(f.home, p)
	}
	return path.Clean(p), nil
}

func ftpEntryInfo(e *ftp.Entry) *remoteInfo {
	ri := &remoteInfo{name: e.Name, size: int64(e.Size), mtime: e.Time}
	switch e.Type {
	case ftp.EntryTypeFolder:
		ri.mode = os.ModeDir
		ri.size = 0
	case ftp.EntryTypeLink:
		ri.mode = os.ModeSymlink
	}
	return ri
}

func (f *ftpFS) ReadDir(p string) ([]os.FileInfo, error) {
	var ents []*ftp.Entry
	err := f.do(func(sc *ftp.ServerConn) error {
		var err error
		ents, err = sc.List(p)
		return err
	})
	if err != nil {
		return nil, mapFTPErr(i18n.T("listele"), p, err)
	}
	out := make([]os.FileInfo, 0, len(ents))
	for _, e := range ents {
		// MLSD also reports the directory itself and its parent.
		if isDotName(e.Name) || strings.Contains(e.Name, "/") {
			continue
		}
		out = append(out, ftpEntryInfo(e))
	}
	return out, nil
}

func (f *ftpFS) Stat(p string) (os.FileInfo, error)  { return f.stat(p, true) }
func (f *ftpFS) Lstat(p string) (os.FileInfo, error) { return f.stat(p, false) }

func (f *ftpFS) stat(p string, follow bool) (os.FileInfo, error) {
	p = path.Clean(p)
	if p == "/" {
		return &remoteInfo{name: "/", mode: os.ModeDir}, nil
	}
	base := path.Base(p)
	var info *remoteInfo
	err := f.do(func(sc *ftp.ServerConn) error {
		if f.mlst && follow {
			e, err := sc.GetEntry(p)
			if err != nil {
				return err
			}
			e.Name = base
			info = ftpEntryInfo(e)
			return nil
		}
		// SIZE answers for regular files only. Lstat skips it: links must
		// show up as links, which only the listing tells.
		if follow {
			size, err := sc.FileSize(p)
			if err == nil {
				info = &remoteInfo{name: base, size: size}
				if sc.IsGetTimeSupported() {
					if t, err := sc.GetTime(p); err == nil {
						info.mtime = t
					}
				}
				return nil
			}
			if !isFTPReply(err) {
				return err
			}
		}
		// A directory, a link or nothing: look in the parent listing.
		ents, err := sc.List(path.Dir(p))
		if err != nil {
			return err
		}
		for _, e := range ents {
			if e.Name != base {
				continue
			}
			info = ftpEntryInfo(e)
			if e.Type == ftp.EntryTypeLink && follow {
				// Follow the link the only way FTP allows: try entering it.
				if sc.ChangeDir(p) == nil {
					info.mode = os.ModeDir
				} else {
					info.mode = 0
				}
			}
			return nil
		}
		return nil
	})
	if err != nil {
		return nil, mapFTPErr("stat", p, err)
	}
	if info == nil {
		return nil, &os.PathError{Op: "stat", Path: p, Err: os.ErrNotExist}
	}
	return info, nil
}

// mapFTPErr turns "file unavailable" replies into os.ErrNotExist.
func mapFTPErr(op, p string, err error) error {
	if ftpReplyCode(err) == ftp.StatusFileUnavailable {
		return &os.PathError{Op: op, Path: p, Err: fmt.Errorf("%w (%v)", os.ErrNotExist, err)}
	}
	return err
}

func (f *ftpFS) Mkdir(p string) error {
	return f.do(func(sc *ftp.ServerConn) error { return sc.MakeDir(p) })
}

func (f *ftpFS) Remove(p string) error {
	return f.do(func(sc *ftp.ServerConn) error { return sc.Delete(p) })
}

func (f *ftpFS) RemoveDir(p string) error {
	return f.do(func(sc *ftp.ServerConn) error { return sc.RemoveDir(p) })
}

func (f *ftpFS) Rename(from, to string) error {
	return f.do(func(sc *ftp.ServerConn) error { return sc.Rename(from, to) })
}

func (f *ftpFS) Chmod(string, os.FileMode) error { return ErrUnsupported }

func (f *ftpFS) SetModTime(p string, t time.Time) error {
	if !f.canSetTime {
		return ErrUnsupported
	}
	return f.do(func(sc *ftp.ServerConn) error { return sc.SetTime(p, t) })
}

func (f *ftpFS) Upload(ctx context.Context, p string, r io.Reader, size int64) error {
	c, err := f.acquire(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, c.kill)
	err = c.sc.Stor(p, r)
	stop()
	f.release(c, err)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (f *ftpFS) Download(ctx context.Context, p string, w io.Writer) error {
	c, err := f.acquire(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, c.kill)
	resp, err := c.sc.Retr(p)
	if err == nil {
		_, err = io.Copy(w, resp)
		if cerr := resp.Close(); err == nil {
			err = cerr
		}
	}
	stop()
	f.release(c, err)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return mapFTPErr(i18n.T("indir"), p, err)
}

func (f *ftpFS) Done() <-chan struct{} { return f.done }

func (f *ftpFS) Close() error {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	f.closed = true
	idle := map[*ftpConn]bool{}
	for _, c := range f.idle {
		idle[c] = true
	}
	all := f.all
	f.all = map[*ftpConn]struct{}{}
	f.idle = nil
	close(f.done)
	f.notifyLocked()
	f.mu.Unlock()
	for c := range all {
		if idle[c] {
			go quitConn(c) // say goodbye politely, but never wait for it
		} else {
			c.kill()
		}
	}
	return nil
}

// ---------------------------------------------------------------- TLS

// CertInfo describes a TLS certificate the system does not trust.
type CertInfo struct {
	Host        string
	Subject     string
	Issuer      string
	NotAfter    time.Time
	Fingerprint string
	Problem     string // why the system rejected it
	Changed     bool   // a different certificate was trusted for this server before
}

// CertDecider asks the user whether to trust a certificate. It runs on a
// background goroutine and may block.
type CertDecider func(info CertInfo) bool

var ErrCertRejected = i18n.E("sunucu sertifikası reddedildi")

func newFTPTLSConfig(cfg Config, f *ftpFS, decide CertDecider) *tls.Config {
	addr := cfg.Addr()
	host := cfg.Host
	var mu sync.Mutex
	accepted := ""
	tc := &tls.Config{
		ServerName: host,
		// Verified in VerifyConnection: system roots first, then the
		// certificates the user chose to trust (trust on first use).
		InsecureSkipVerify: true,
		// Many servers require data connections to resume the control
		// connection's TLS session.
		ClientSessionCache: tls.NewLRUClientSessionCache(64),
		MinVersion:         tls.VersionTLS12,
	}
	tc.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New(i18n.T("sunucu sertifika göndermedi"))
		}
		leaf := cs.PeerCertificates[0]
		fp := certFingerprint(leaf)

		mu.Lock()
		defer mu.Unlock()
		if accepted == fp {
			return nil
		}
		inter := x509.NewCertPool()
		for _, c := range cs.PeerCertificates[1:] {
			inter.AddCert(c)
		}
		_, verr := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter})
		if verr == nil {
			accepted = fp
			return nil
		}
		known := lookupKnownCert(addr)
		if known == fp {
			accepted = fp
			return nil
		}
		info := CertInfo{
			Host:        addr,
			Subject:     leaf.Subject.String(),
			Issuer:      leaf.Issuer.String(),
			NotAfter:    leaf.NotAfter,
			Fingerprint: fp,
			Problem:     certProblem(verr),
			Changed:     known != "",
		}
		if decide == nil {
			return ErrCertRejected
		}
		f.prompting.Add(1)
		ok := decide(info)
		f.prompting.Add(-1)
		if !ok {
			return ErrCertRejected
		}
		if err := saveKnownCert(addr, fp); err != nil {
			return err
		}
		accepted = fp
		return nil
	}
	return tc
}

func certFingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	var b strings.Builder
	for i, x := range sum {
		if i > 0 {
			b.WriteByte(':')
		}
		fmt.Fprintf(&b, "%02X", x)
	}
	return b.String()
}

func certProblem(err error) string {
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	var ci x509.CertificateInvalidError
	switch {
	case errors.As(err, &ua):
		return i18n.T("Sertifika güvenilen bir sertifika kuruluşu tarafından imzalanmamış (kendinden imzalı olabilir).")
	case errors.As(err, &hn):
		return i18n.T("Sertifika bu sunucu adı için verilmemiş.")
	case errors.As(err, &ci):
		if ci.Reason == x509.Expired {
			return i18n.T("Sertifikanın geçerlilik süresi dolmuş ya da henüz başlamamış.")
		}
		return i18n.Tf("Sertifika geçersiz: %s", ci.Error())
	}
	return err.Error()
}
