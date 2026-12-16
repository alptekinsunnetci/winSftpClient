// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
	"golang.org/x/crypto/ssh"
)

// shellReader collects the output of a shell in the background.
type shellReader struct {
	t    *testing.T
	out  chan []byte
	done chan error
	buf  bytes.Buffer
}

func readShell(t *testing.T, sh *Shell) *shellReader {
	r := &shellReader{t: t, out: make(chan []byte, 64), done: make(chan error, 1)}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := sh.Read(b)
			if n > 0 {
				r.out <- bytes.Clone(b[:n])
			}
			if err != nil {
				r.done <- err
				return
			}
		}
	}()
	return r
}

// waitFor reads until the output contains want and returns everything read.
func (r *shellReader) waitFor(want string) string {
	r.t.Helper()
	deadline := time.After(10 * time.Second)
	for !strings.Contains(r.buf.String(), want) {
		select {
		case b := <-r.out:
			r.buf.Write(b)
		case err := <-r.done:
			r.t.Fatalf("shell ended (%v) before %q; output %q", err, want, r.buf.String())
		case <-deadline:
			r.t.Fatalf("timed out waiting for %q; output %q", want, r.buf.String())
		}
	}
	// Keep what came after want for the next wait.
	s := r.buf.String()
	i := strings.Index(s, want) + len(want)
	r.buf.Reset()
	r.buf.WriteString(s[i:])
	return s[:i]
}

// end waits for the end of the output.
func (r *shellReader) end() error {
	r.t.Helper()
	for {
		select {
		case b := <-r.out:
			r.buf.Write(b)
		case err := <-r.done:
			return err
		case <-time.After(10 * time.Second):
			r.t.Fatal("shell did not end")
			return nil
		}
	}
}

func TestShellOverSFTPConnection(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notlar.txt"), []byte("ilk satır\nikinci\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := testutil.StartSFTPServer(t, root, nil, "")
	conn := dialInsecure(t, ts)
	fs := NewSFTPFS(conn)

	host, ok := any(fs).(ShellHost)
	if !ok {
		t.Fatal("an SFTP connection must open shells")
	}
	sh, err := host.OpenShell(90, 30)
	if err != nil {
		t.Fatal(err)
	}
	r := readShell(t, sh)
	r.waitFor("$ ")

	// The shell runs next to SFTP on the same connection.
	if _, err := fs.Stat("notlar.txt"); err != nil {
		t.Fatal(err)
	}
	sh.Write([]byte("cat notlar.txt\r"))
	if out := r.waitFor("ikinci\r\n"); !strings.Contains(out, "ilk satır\r\n") {
		t.Fatalf("cat output %q", out)
	}
	r.waitFor("$ ")

	sh.Write([]byte("stty size\r"))
	if out := r.waitFor("$ "); !strings.Contains(out, "30 90\r\n") {
		t.Fatalf("size at start: %q", out)
	}
	if err := sh.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // window-change has no reply
	sh.Write([]byte("stty size\r"))
	if out := r.waitFor("$ "); !strings.Contains(out, "40 120\r\n") {
		t.Fatalf("size after resize: %q", out)
	}

	sh.Write([]byte("exit 3\r"))
	if err := r.end(); err != io.EOF {
		t.Fatalf("end: %v", err)
	}
	if code, ok := sh.ExitStatus(); !ok || code != 3 {
		t.Fatalf("exit status %d %v", code, ok)
	}
	sh.Close()
	if _, err := fs.Stat("notlar.txt"); err != nil {
		t.Fatalf("SFTP after the shell ended: %v", err)
	}
}

func TestSSHConnectionWithoutSFTP(t *testing.T) {
	ts := testutil.StartSFTPServer(t, t.TempDir(), nil, "")
	cfg := sshConfig(ts)
	cfg.Protocol = ProtoSSH
	fs, err := Open(context.Background(), cfg, DialOptions{HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Close()
	if fs.Protocol() != ProtoSSH || fs.Caps() != (Caps{}) || !strings.HasPrefix(fs.ServerInfo(), "SSH-2.0-") {
		t.Fatalf("ssh fs: %s %+v %q", fs.Protocol(), fs.Caps(), fs.ServerInfo())
	}
	if _, err := fs.ReadDir("/"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ReadDir: %v", err)
	}
	sh, err := fs.(ShellHost).OpenShell(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	r := readShell(t, sh)
	r.waitFor("$ ")
	sh.Write([]byte("echo merhaba dünya\r"))
	r.waitFor("merhaba dünya\r\n")
	sh.Close()
	if err := r.end(); err != io.EOF {
		t.Fatalf("after Close: %v", err)
	}
	if IsClosed(fs) {
		t.Fatal("closing a shell must keep the connection")
	}

	fs.Close()
	select {
	case <-fs.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
}

func TestShellEndsWithConnection(t *testing.T) {
	ts := testutil.StartSFTPServer(t, t.TempDir(), nil, "")
	conn := dialInsecure(t, ts)
	sh, err := NewSFTPFS(conn).OpenShell(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	r := readShell(t, sh)
	r.waitFor("$ ")
	conn.Close()
	if err := r.end(); err != io.EOF {
		t.Fatalf("end: %v", err)
	}
	if _, ok := sh.ExitStatus(); ok {
		t.Fatal("a lost connection has no exit status")
	}
}

func TestProtocolSSH(t *testing.T) {
	if NormalizeProtocol("SSH") != ProtoSSH || DefaultPort(ProtoSSH) != 22 || ProtocolLabel(ProtoSSH) != "SSH" {
		t.Fatal("ssh protocol basics")
	}
	if !IsSSH(ProtoSSH) || !IsSSH(ProtoSFTP) || !IsSSH("") || IsSSH(ProtoFTP) || IsSSH(ProtoFTPS) {
		t.Fatal("IsSSH")
	}
}
