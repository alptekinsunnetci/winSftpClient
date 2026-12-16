// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
)

// Supported Protocols, as stored in Profile.Protocol.
const (
	ProtoSFTP         = "sftp"
	ProtoFTP          = "ftp"
	ProtoFTPS         = "ftps"          // explicit TLS (AUTH TLS), usually port 21
	ProtoFTPSImplicit = "ftps-implicit" // implicit TLS, usually port 990
	ProtoSSH          = "ssh"           // SSH terminal only: no SFTP, no file panes
)

var Protocols = []string{ProtoSFTP, ProtoFTP, ProtoFTPS, ProtoFTPSImplicit, ProtoSSH}

func NormalizeProtocol(p string) string {
	for _, x := range Protocols {
		if strings.EqualFold(p, x) {
			return x
		}
	}
	return ProtoSFTP
}

func DefaultPort(proto string) int {
	switch NormalizeProtocol(proto) {
	case ProtoFTP, ProtoFTPS:
		return 21
	case ProtoFTPSImplicit:
		return 990
	}
	return 22
}

// ProtocolLabel is the short name shown in the UI.
func ProtocolLabel(proto string) string {
	switch NormalizeProtocol(proto) {
	case ProtoFTP:
		return "FTP"
	case ProtoFTPS:
		return "FTPS"
	case ProtoFTPSImplicit:
		return i18n.T("FTPS (örtük)")
	case ProtoSSH:
		return "SSH"
	}
	return "SFTP"
}

var ErrUnsupported = i18n.E("bu işlem bu protokolde desteklenmiyor")

// Caps tells the UI and the sync engine what a server can do.
type Caps struct {
	// Chmod: permissions can be changed.
	Chmod bool
	// Perms: listings carry permission bits.
	Perms bool
	// PreciseTimes: listings report modification times to the second (UTC)
	// and SetModTime works, so times can be compared with local files.
	PreciseTimes bool
}

// FS is a connected remote file system (SFTP or FTP/FTPS). All paths are
// slash separated; methods are safe for concurrent use.
type FS interface {
	Protocol() string
	Caps() Caps
	// ServerInfo is a one-line description of the server (banner/version).
	ServerInfo() string

	// Getwd returns the login (home) directory.
	Getwd() (string, error)
	// RealPath makes p absolute and clean.
	RealPath(p string) (string, error)
	// ReadDir lists a directory without following symlinks.
	ReadDir(p string) ([]os.FileInfo, error)
	// Stat follows symlinks where the protocol allows it.
	Stat(p string) (os.FileInfo, error)
	// Lstat describes a symlink itself.
	Lstat(p string) (os.FileInfo, error)

	Mkdir(p string) error
	// Remove deletes a file or symlink.
	Remove(p string) error
	// RemoveDir deletes an empty directory.
	RemoveDir(p string) error
	Rename(from, to string) error
	Chmod(p string, mode os.FileMode) error
	SetModTime(p string, t time.Time) error

	// Upload creates or truncates p and copies r into it.
	Upload(ctx context.Context, p string, r io.Reader, size int64) error
	// Download copies the contents of p into w.
	Download(ctx context.Context, p string, w io.Writer) error

	// Close drops the connection without waiting for the server.
	Close() error
	// Done is closed once the connection is gone, for any reason.
	Done() <-chan struct{}
}

// IsSSH reports whether proto runs over SSH (SFTP or an SSH terminal), so
// that keys can be used and shells opened.
func IsSSH(proto string) bool {
	switch NormalizeProtocol(proto) {
	case ProtoSFTP, ProtoSSH:
		return true
	}
	return false
}

// Open connects with the protocol selected in cfg.
func Open(ctx context.Context, cfg Config, opts DialOptions) (FS, error) {
	switch NormalizeProtocol(cfg.Protocol) {
	case ProtoFTP, ProtoFTPS, ProtoFTPSImplicit:
		return dialFTP(ctx, cfg, opts)
	case ProtoSSH:
		conn, err := DialShell(ctx, cfg, opts)
		if err != nil {
			return nil, err
		}
		return &shellFS{conn: conn}, nil
	}
	conn, err := DialSSH(ctx, cfg, opts)
	if err != nil {
		return nil, err
	}
	return NewSFTPFS(conn), nil
}

// IsClosed reports whether fs has lost its connection.
func IsClosed(fs FS) bool {
	select {
	case <-fs.Done():
		return true
	default:
		return false
	}
}

// remoteInfo is a plain os.FileInfo for Protocols without their own.
type remoteInfo struct {
	name  string
	size  int64
	mode  os.FileMode
	mtime time.Time
}

func (i *remoteInfo) Name() string       { return i.name }
func (i *remoteInfo) Size() int64        { return i.size }
func (i *remoteInfo) Mode() os.FileMode  { return i.mode }
func (i *remoteInfo) ModTime() time.Time { return i.mtime }
func (i *remoteInfo) IsDir() bool        { return i.mode.IsDir() }
func (i *remoteInfo) Sys() any           { return nil }

func isDotName(name string) bool { return name == "." || name == ".." || name == "" }

// MkdirAll creates p and any missing parents.
func MkdirAll(fs FS, p string) error {
	p = path.Clean(p)
	if st, err := fs.Stat(p); err == nil {
		if st.IsDir() {
			return nil
		}
		return fmt.Errorf(i18n.T("%s bir klasör değil"), p)
	}
	if parent := path.Dir(p); parent != p && parent != "." && parent != "/" {
		if err := MkdirAll(fs, parent); err != nil {
			return err
		}
	}
	if err := fs.Mkdir(p); err != nil {
		// Someone (another worker) may have created it in the meantime.
		if st, serr := fs.Stat(p); serr == nil && st.IsDir() {
			return nil
		}
		return err
	}
	return nil
}

// RemoveAll deletes a directory tree. Symlinks inside it are removed,
// never followed.
func RemoveAll(fs FS, p string) error {
	ents, err := fs.ReadDir(p)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if isDotName(e.Name()) {
			continue
		}
		child := path.Join(p, e.Name())
		if e.IsDir() {
			err = RemoveAll(fs, child)
		} else {
			err = fs.Remove(child)
		}
		if err != nil {
			return err
		}
	}
	return fs.RemoveDir(p)
}

// remoteWalkFunc is called for every entry; err is set when a directory could
// not be listed (info then describes that directory). Returning
// filepath.SkipDir for a directory skips its contents.
type remoteWalkFunc func(p string, info os.FileInfo, err error) error

// Walk visits root and everything below it, parents first. Symlinks
// are reported but not followed (except root itself).
func Walk(fs FS, root string, fn remoteWalkFunc) error {
	info, err := fs.Stat(root)
	if err != nil {
		return fn(root, nil, err)
	}
	err = walkRemote(fs, root, info, fn)
	if errors.Is(err, filepath.SkipDir) {
		return nil
	}
	return err
}

func walkRemote(fs FS, p string, info os.FileInfo, fn remoteWalkFunc) error {
	if err := fn(p, info, nil); err != nil {
		if errors.Is(err, filepath.SkipDir) && info.IsDir() {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	ents, err := fs.ReadDir(p)
	if err != nil {
		if err := fn(p, info, err); err != nil && !errors.Is(err, filepath.SkipDir) {
			return err
		}
		return nil
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents {
		if isDotName(e.Name()) {
			continue
		}
		if err := walkRemote(fs, path.Join(p, e.Name()), e, fn); err != nil {
			return err
		}
	}
	return nil
}

// IsAuthError reports whether err means the server refused the user name,
// password or key, so that trying again with the same ones is pointless.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	var le *LoginError
	return errors.As(err, &le) || strings.Contains(err.Error(), "unable to authenticate")
}
