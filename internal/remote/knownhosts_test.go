// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func newHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func dataFile(t *testing.T, name string) string {
	t.Helper()
	dir, err := appinfo.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

func TestKnownHostsAreHashed(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	addr := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 7), Port: 2222}
	key1, key2 := newHostKey(t), newHostKey(t)

	asked := 0
	cb := NewHostKeyCallback(func(info HostKeyInfo) bool { asked++; return true })
	if err := cb("sunucu.example.com:2222", addr, key1); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(dataFile(t, "known_hosts"))
	if strings.Contains(string(raw), "sunucu") || !strings.HasPrefix(string(raw), "|1|") {
		t.Fatalf("host name not hashed:\n%s", raw)
	}
	// Known key: accepted without asking.
	if err := cb("sunucu.example.com:2222", addr, key1); err != nil || asked != 1 {
		t.Fatalf("known key: err=%v asked=%d", err, asked)
	}
	if algos := KnownHostKeyAlgorithms("sunucu.example.com:2222"); len(algos) != 1 || algos[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("KnownHostKeyAlgorithms = %v", algos)
	}
	// Changed key: reported as a change, and the old entry is replaced.
	var changed bool
	cb = NewHostKeyCallback(func(info HostKeyInfo) bool { changed = info.Changed; return true })
	if err := cb("sunucu.example.com:2222", addr, key2); err != nil || !changed {
		t.Fatalf("changed key: err=%v changed=%v", err, changed)
	}
	raw, _ = os.ReadFile(dataFile(t, "known_hosts"))
	if n := strings.Count(strings.TrimSpace(string(raw)), "\n") + 1; n != 1 {
		t.Fatalf("%d entries after the key change, want 1:\n%s", n, raw)
	}
	// Rejected: error, nothing stored.
	cb = NewHostKeyCallback(func(HostKeyInfo) bool { return false })
	if err := cb("baska.example.com:22", addr, key1); !errors.Is(err, ErrHostKeyRejected) {
		t.Fatalf("rejected: %v", err)
	}
}

func TestPlainKnownHostsAreConverted(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	key := newHostKey(t)
	path := dataFile(t, "known_hosts")
	plain := knownhosts.Line([]string{"eski.example.com", "[eski2.example.com]:2222"}, key) + "\n" +
		"# yorum\n" +
		knownhosts.Line([]string{"*.joker.example.com"}, key) + "\n"
	if err := os.WriteFile(path, []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	cb := NewHostKeyCallback(func(HostKeyInfo) bool { t.Error("asked about a known host"); return false })
	addr := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 8), Port: 22}
	if err := cb("eski.example.com:22", addr, key); err != nil {
		t.Fatal(err)
	}
	if err := cb("eski2.example.com:2222", addr, key); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	s := string(raw)
	if strings.Contains(s, "eski") {
		t.Fatalf("plain names left:\n%s", s)
	}
	if !strings.Contains(s, "# yorum") || !strings.Contains(s, "*.joker.example.com") {
		t.Fatalf("comment or pattern lost:\n%s", s)
	}
}

func TestKnownCertsAreHashed(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	path := dataFile(t, "known_certs")
	// A file from version 1.0, in plain text.
	if err := os.WriteFile(path, []byte("eski.example.com:21 AA:BB\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := lookupKnownCert("ESKI.example.com:21"); got != "AA:BB" {
		t.Fatalf("plain entry: %q", got)
	}
	if err := saveKnownCert("ftp.example.com:990", "CC:DD"); err != nil {
		t.Fatal(err)
	}
	if err := saveKnownCert("ftp.example.com:990", "EE:FF"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "example") {
		t.Fatalf("host names readable:\n%s", raw)
	}
	if n := strings.Count(string(raw), "\n"); n != 2 {
		t.Fatalf("%d lines, want 2:\n%s", n, raw)
	}
	if got := lookupKnownCert("ftp.example.com:990"); got != "EE:FF" {
		t.Fatalf("replaced entry: %q", got)
	}
	if got := lookupKnownCert("eski.example.com:21"); got != "AA:BB" {
		t.Fatalf("converted entry: %q", got)
	}
	if got := lookupKnownCert("yok.example.com:21"); got != "" {
		t.Fatalf("unknown host matched: %q", got)
	}
}
