// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// TermType is the terminal type announced to the server. The app's terminal
// (SwiftTerm) emulates xterm with 256 colors.
const TermType = "xterm-256color"

// ShellHost is a connection that can run interactive shells: SFTP and SSH
// connections, not FTP.
type ShellHost interface {
	OpenShell(cols, rows int) (*Shell, error)
}

func (s *sftpFS) OpenShell(cols, rows int) (*Shell, error) { return openShell(s.conn.SSH, cols, rows) }

// shellFS is the FS of an SSH (terminal) connection. It has no files: every
// file operation fails with ErrUnsupported.
type shellFS struct{ conn *SSHConn }

func (s *shellFS) OpenShell(cols, rows int) (*Shell, error) { return openShell(s.conn.SSH, cols, rows) }

func (s *shellFS) Protocol() string         { return ProtoSSH }
func (s *shellFS) Caps() Caps               { return Caps{} }
func (s *shellFS) ServerInfo() string       { return string(s.conn.SSH.ServerVersion()) }
func (s *shellFS) Getwd() (string, error)   { return "", ErrUnsupported }
func (s *shellFS) Close() error             { return s.conn.Close() }
func (s *shellFS) Done() <-chan struct{}    { return s.conn.Done() }
func (s *shellFS) Mkdir(string) error       { return ErrUnsupported }
func (s *shellFS) Remove(string) error      { return ErrUnsupported }
func (s *shellFS) RemoveDir(string) error   { return ErrUnsupported }
func (s *shellFS) Rename(_, _ string) error { return ErrUnsupported }

func (s *shellFS) RealPath(string) (string, error)       { return "", ErrUnsupported }
func (s *shellFS) ReadDir(string) ([]os.FileInfo, error) { return nil, ErrUnsupported }
func (s *shellFS) Stat(string) (os.FileInfo, error)      { return nil, ErrUnsupported }
func (s *shellFS) Lstat(string) (os.FileInfo, error)     { return nil, ErrUnsupported }
func (s *shellFS) Chmod(string, os.FileMode) error       { return ErrUnsupported }
func (s *shellFS) SetModTime(string, time.Time) error    { return ErrUnsupported }

func (s *shellFS) Upload(context.Context, string, io.Reader, int64) error {
	return ErrUnsupported
}

func (s *shellFS) Download(context.Context, string, io.Writer) error {
	return ErrUnsupported
}

// Shell is an interactive login shell on a pseudo terminal. Read returns
// what the shell prints (stdout and stderr together, as on a terminal);
// Write sends keystrokes. Read returns io.EOF after the shell exits, or an
// error when the connection is lost.
type Shell struct {
	sess  *ssh.Session
	stdin io.WriteCloser
	out   *io.PipeReader
	outW  *io.PipeWriter

	mu       sync.Mutex
	exitCode int  // valid when exited
	exited   bool // the server sent an exit status
	closed   bool
}

func openShell(client *ssh.Client, cols, rows int) (*Shell, error) {
	cols, rows = clampSize(cols, rows)
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	pr, pw := io.Pipe()
	// With a pseudo terminal the server merges stderr into stdout; a
	// server that still sends stderr gets it shown in the same place.
	// io.PipeWriter serializes the writes of the two copy goroutines.
	sess.Stdout = pw
	sess.Stderr = pw

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.IUTF8:         1,
		ssh.TTY_OP_ISPEED: 38400,
		ssh.TTY_OP_OSPEED: 38400,
	}
	if err := sess.RequestPty(TermType, rows, cols, modes); err != nil {
		sess.Close()
		return nil, err
	}
	if err := sess.Shell(); err != nil {
		sess.Close()
		return nil, err
	}
	sh := &Shell{sess: sess, stdin: stdin, out: pr, outW: pw}
	go func() {
		// Wait also waits for the output copies, which end once the
		// reader has taken everything (or Close cut the pipe).
		err := sess.Wait()
		var exit *ssh.ExitError
		sh.mu.Lock()
		switch {
		case err == nil:
			sh.exited = true
		case errors.As(err, &exit):
			sh.exited, sh.exitCode = true, exit.ExitStatus()
		}
		// Otherwise (*ssh.ExitMissingError) the channel closed without an
		// exit status: the shell was killed, or the connection is gone.
		sh.mu.Unlock()
		pw.Close() // io.EOF for the reader after the last output
	}()
	return sh, nil
}

// clampSize keeps the window size within what servers accept.
func clampSize(cols, rows int) (int, int) {
	return min(max(cols, 2), 1000), min(max(rows, 1), 1000)
}

func (s *Shell) Read(p []byte) (int, error) { return s.out.Read(p) }

func (s *Shell) Write(p []byte) (int, error) { return s.stdin.Write(p) }

// Resize tells the server the new window size.
func (s *Shell) Resize(cols, rows int) error {
	cols, rows = clampSize(cols, rows)
	return s.sess.WindowChange(rows, cols)
}

// ExitStatus returns the shell's exit code once Read has returned io.EOF.
// ok is false when the server sent none (the connection was lost, or the
// shell was killed by a signal).
func (s *Shell) ExitStatus() (code int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode, s.exited
}

// Close ends the shell without waiting for the server.
func (s *Shell) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	err := s.sess.Close()
	// Read returns io.EOF from now on, and output copies blocked on the
	// pipe give up, so that the session's goroutines end.
	s.outW.Close()
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return err
}
