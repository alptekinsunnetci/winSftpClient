// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"context"
	"io"
	"os"
	"path"
	"time"

	"github.com/pkg/sftp"
)

// sftpFS adapts an SSH/SFTP connection to FS.
type sftpFS struct {
	conn *SSHConn
	c    *sftp.Client
}

func NewSFTPFS(conn *SSHConn) *sftpFS { return &sftpFS{conn: conn, c: conn.SFTP} }

func (s *sftpFS) Protocol() string { return ProtoSFTP }

func (s *sftpFS) Caps() Caps {
	return Caps{Chmod: true, Perms: true, PreciseTimes: true}
}

func (s *sftpFS) ServerInfo() string { return string(s.conn.SSH.ServerVersion()) }

func (s *sftpFS) Getwd() (string, error) { return s.c.Getwd() }

func (s *sftpFS) RealPath(p string) (string, error) {
	if p == "" {
		p = "."
	}
	real, err := s.c.RealPath(p)
	if err != nil {
		return path.Clean(p), nil
	}
	return real, nil
}

func (s *sftpFS) ReadDir(p string) ([]os.FileInfo, error) { return s.c.ReadDir(p) }
func (s *sftpFS) Stat(p string) (os.FileInfo, error)      { return s.c.Stat(p) }
func (s *sftpFS) Lstat(p string) (os.FileInfo, error)     { return s.c.Lstat(p) }
func (s *sftpFS) Mkdir(p string) error                    { return s.c.Mkdir(p) }
func (s *sftpFS) Remove(p string) error                   { return s.c.Remove(p) }
func (s *sftpFS) RemoveDir(p string) error                { return s.c.RemoveDirectory(p) }
func (s *sftpFS) Rename(from, to string) error            { return s.c.Rename(from, to) }
func (s *sftpFS) Chmod(p string, mode os.FileMode) error  { return s.c.Chmod(p, mode) }
func (s *sftpFS) SetModTime(p string, t time.Time) error  { return s.c.Chtimes(p, t, t) }
func (s *sftpFS) Close() error                            { return s.conn.Close() }
func (s *sftpFS) Done() <-chan struct{}                   { return s.conn.Done() }

func (s *sftpFS) Upload(ctx context.Context, p string, r io.Reader, size int64) error {
	f, err := s.c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	// File.ReadFrom pipelines writes when r reports its Size().
	_, err = f.ReadFrom(r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (s *sftpFS) Download(ctx context.Context, p string, w io.Writer) error {
	f, err := s.c.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteTo(w)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
