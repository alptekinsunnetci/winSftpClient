// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
	"golang.org/x/crypto/ssh"
)

func TestCLIUpload(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	src := t.TempDir()
	files := testutil.WriteTree(t, src)
	code := Run([]string{"-u", "test", "-p", "secret", "-s", ts.Addr, "-l", src, "-r", "cli/out", "-debug"})
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	testutil.CompareTree(t, filepath.Join(serverRoot, "cli", "out"), files)

	if code := Run([]string{"-u", "test", "-p", "wrong", "-s", ts.Addr, "-l", src, "-r", "x"}); code != 1 {
		t.Fatalf("bad password exit code %d, want 1", code)
	}
	if code := Run([]string{"-u", "test"}); code != 0 {
		t.Fatalf("usage exit code %d, want 0 (as before)", code)
	}
	if code := Run([]string{"-version"}); code != 0 {
		t.Fatalf("-version exit code %d", code)
	}
}

func TestCLIPasswordFromEnvironment(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	src := t.TempDir()
	files := testutil.WriteTree(t, src)
	t.Setenv(PasswordEnv, "secret")
	if code := Run([]string{"-u", "test", "-s", ts.Addr, "-l", src, "-r", "env"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	testutil.CompareTree(t, filepath.Join(serverRoot, "env"), files)
}

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestCLIHostKeyChecks: a server is trusted on first use, a changed key is
// refused, and -hostkey accepts exactly the given key.
func TestCLIHostKeyChecks(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	root := t.TempDir()
	src := t.TempDir()
	testutil.WriteTree(t, src)
	run := func(addr string, extra ...string) int {
		args := append([]string{"-u", "test", "-p", "secret", "-s", addr, "-l", src, "-r", "out"}, extra...)
		return Run(args)
	}

	first := newSigner(t)
	ts := testutil.StartSFTPServer(t, root, first, "")
	addr := ts.Addr
	if code := run(addr); code != 0 {
		t.Fatalf("first use: exit code %d", code)
	}
	if code := run(addr); code != 0 {
		t.Fatalf("known key: exit code %d", code)
	}
	ts.Stop()

	// Same address, different key: an impostor or a reinstalled server.
	other := newSigner(t)
	ts = testutil.StartSFTPServer(t, root, other, addr)
	if code := run(addr); code != 1 {
		t.Fatalf("changed key accepted: exit code %d", code)
	}
	if code := run(addr, "-hostkey", ssh.FingerprintSHA256(first.PublicKey())); code != 1 {
		t.Fatalf("wrong pinned key accepted: exit code %d", code)
	}
	if code := run(addr, "-hostkey", ssh.FingerprintSHA256(other.PublicKey())); code != 0 {
		t.Fatalf("pinned key refused: exit code %d", code)
	}
	if code := run(addr); code != 0 {
		t.Fatalf("pinned key not remembered: exit code %d", code)
	}
	// A pin is checked even when the presented key is already known.
	if code := run(addr, "-hostkey", ssh.FingerprintSHA256(first.PublicKey())); code != 1 {
		t.Fatalf("pin ignored for a known key: exit code %d", code)
	}
	ts.Stop()
}
