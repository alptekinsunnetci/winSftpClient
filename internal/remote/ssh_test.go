// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
	"golang.org/x/crypto/ssh"
)

func TestWrongPassword(t *testing.T) {
	ts := testutil.StartSFTPServer(t, t.TempDir(), nil, "")
	cfg := sshConfig(ts)
	cfg.Password = "wrong"
	_, err := DialSSH(context.Background(), cfg, DialOptions{HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err == nil || !IsAuthError(err) {
		t.Fatalf("got %v", err)
	}
}

func TestHostKeyTrustOnFirstUse(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	root := t.TempDir()
	ts := testutil.StartSFTPServer(t, root, nil, "")
	cfg := sshConfig(ts)

	var prompts []HostKeyInfo
	answer := true
	dial := func() error {
		c, err := DialSSH(context.Background(), cfg, DialOptions{
			HostKeyCallback: NewHostKeyCallback(func(info HostKeyInfo) bool {
				prompts = append(prompts, info)
				return answer
			}),
			HostKeyAlgorithms: KnownHostKeyAlgorithms(cfg.Addr()),
		})
		if c != nil {
			c.Close()
		}
		return err
	}

	if err := dial(); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 1 || prompts[0].Changed || !strings.HasPrefix(prompts[0].Fingerprint, "SHA256:") {
		t.Fatalf("first connect prompts: %+v", prompts)
	}
	if err := dial(); err != nil || len(prompts) != 1 {
		t.Fatalf("known key should connect silently: err=%v prompts=%d", err, len(prompts))
	}

	// Same address, new key: must be reported as changed and refused.
	ts.Stop()
	testutil.StartSFTPServer(t, root, nil, ts.Addr)
	answer = false
	err := dial()
	if !errors.Is(err, ErrHostKeyRejected) && (err == nil || !strings.Contains(err.Error(), ErrHostKeyRejected.Error())) {
		t.Fatalf("want rejection, got %v", err)
	}
	if len(prompts) != 2 || !prompts[1].Changed {
		t.Fatalf("changed key prompt: %+v", prompts)
	}
	// Accepting replaces the stored key; afterwards it connects silently.
	answer = true
	if err := dial(); err != nil {
		t.Fatal(err)
	}
	if err := dial(); err != nil || len(prompts) != 3 {
		t.Fatalf("after replace: err=%v prompts=%d", err, len(prompts))
	}
}

func TestSplitHostPort(t *testing.T) {
	cases := []struct {
		in   string
		host string
		port int
	}{
		{"example.com", "example.com", 22},
		{"example.com:2222", "example.com", 2222},
		{"[::1]:23", "::1", 23},
		{"::1", "::1", 22},
	}
	for _, c := range cases {
		h, p := SplitHostPort(c.in)
		if h != c.host || p != c.port {
			t.Errorf("%q → %s %d", c.in, h, p)
		}
	}
}

func TestCloseDoesNotWaitForServer(t *testing.T) {
	ts := testutil.StartSFTPServer(t, t.TempDir(), nil, "")
	ts.KeepChannelOpen = true
	c, err := DialSSH(context.Background(), sshConfig(ts), DialOptions{HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SFTP.Getwd(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { c.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close blocked waiting for the server")
	}
}
