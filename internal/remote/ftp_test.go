// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package remote

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"

	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
)

func TestFTPWrongPassword(t *testing.T) {
	srv := testutil.StartFTPServer(t, t.TempDir(), ftpserver.ClearOrEncrypted, nil)
	cfg := ftpConfig(srv, ProtoFTP)
	cfg.Password = "yanlis"
	_, err := Open(context.Background(), cfg, DialOptions{})
	if err == nil || !IsAuthError(err) {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestFTPSExplicitTrustOnFirstUse(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	cert := testutil.SelfSignedCert(t)
	root := t.TempDir()
	srv := testutil.StartFTPServer(t, root, ftpserver.MandatoryEncryption, &cert)
	cfg := ftpConfig(srv, ProtoFTPS)

	// Unknown certificate: the user is asked once, even with data connections.
	asked := 0
	rfs := openFTP(t, cfg, func(info CertInfo) bool {
		asked++
		if info.Changed || info.Fingerprint == "" || info.Problem == "" {
			t.Errorf("unexpected info %+v", info)
		}
		return true
	})
	src := t.TempDir()
	files := testutil.WriteTree(t, src)
	putTree(t, rfs, "/tls", files) // also proves TLS session reuse on data connections works
	testutil.CompareTree(t, filepath.Join(root, "tls"), files)
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	rfs.Close()

	// Now pinned: no prompt needed.
	rfs2 := openFTP(t, cfg, nil)
	if _, err := rfs2.ReadDir("/tls"); err != nil {
		t.Fatal(err)
	}
	rfs2.Close()

	// A different certificate is reported as changed and can be refused.
	if err := saveKnownCert(cfg.Addr(), "AA:BB"); err != nil {
		t.Fatal(err)
	}
	var changed bool
	_, err := Open(context.Background(), cfg, DialOptions{CertDecider: func(info CertInfo) bool {
		changed = info.Changed
		return false
	}})
	if !errors.Is(err, ErrCertRejected) || !changed {
		t.Fatalf("want rejected changed cert, got err=%v changed=%v", err, changed)
	}
}

func TestFTPSImplicit(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	cert := testutil.SelfSignedCert(t)
	root := t.TempDir()
	srv := testutil.StartFTPServer(t, root, ftpserver.ImplicitEncryption, &cert)
	rfs := openFTP(t, ftpConfig(srv, ProtoFTPSImplicit), func(CertInfo) bool { return true })
	src := filepath.Join(t.TempDir(), "x.bin")
	data := testutil.RandBytes(1 << 20)
	os.WriteFile(src, data, 0o644)
	if err := rfs.Upload(context.Background(), "/x.bin", bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := rfs.Download(context.Background(), "/x.bin", &buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), data) {
		t.Fatal("implicit FTPS round trip corrupted data")
	}
}

func TestFTPServerGoneClosesSession(t *testing.T) {
	srv := testutil.StartFTPServer(t, t.TempDir(), ftpserver.ClearOrEncrypted, nil)
	proxy := testutil.StartProxy(t, srv.Addr)
	cfg := ftpConfig(srv, ProtoFTP)
	host, port, _ := net.SplitHostPort(proxy.Addr())
	cfg.Host = host
	cfg.Port, _ = strconv.Atoi(port)
	rfs := openFTP(t, cfg, nil)
	if _, err := rfs.ReadDir("/"); err != nil {
		t.Fatal(err)
	}
	proxy.Kill()
	for i := 0; i < 3 && !IsClosed(rfs); i++ {
		if _, err := rfs.ReadDir("/"); err == nil {
			t.Fatal("listing worked without a server")
		}
	}
	select {
	case <-rfs.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session not closed after the server went away")
	}
}

// putTree uploads files below dst, plus the empty folder WriteTree makes.
func putTree(t *testing.T, rfs FS, dst string, files map[string][]byte) {
	t.Helper()
	ctx := context.Background()
	for rel, data := range files {
		p := path.Join(dst, rel)
		if err := MkdirAll(rfs, path.Dir(p)); err != nil {
			t.Fatal(err)
		}
		if err := rfs.Upload(ctx, p, bytes.NewReader(data), int64(len(data))); err != nil {
			t.Fatal(err)
		}
	}
	if err := MkdirAll(rfs, path.Join(dst, "emptydir")); err != nil {
		t.Fatal(err)
	}
}
