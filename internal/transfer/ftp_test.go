// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package transfer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"

	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
)

func TestFTPRoundTrip(t *testing.T) {
	root := t.TempDir()
	srv := testutil.StartFTPServer(t, root, ftpserver.ClearOrEncrypted, nil)
	rfs := openFTP(t, ftpConfig(srv, remote.ProtoFTP), nil)
	if !rfs.Caps().PreciseTimes {
		t.Fatal("MLSD+MFMT server should report precise times")
	}

	src := t.TempDir()
	files := testutil.WriteTree(t, src)
	if err := RunJob(rfs, NewJob(context.Background(), 1, Upload, src, "up/tree"), Options{}); err != nil {
		t.Fatal(err)
	}
	testutil.CompareTree(t, filepath.Join(root, "up", "tree"), files)

	// Modification times survive the upload (MFMT).
	lst, _ := os.Stat(filepath.Join(src, "a.txt"))
	rst, err := rfs.Stat("/up/tree/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if d := lst.ModTime().Sub(rst.ModTime()); d < 0 || d >= time.Second {
		t.Errorf("mtime not kept: local %v remote %v", lst.ModTime(), rst.ModTime())
	}
	if rst.Size() != int64(len(files["a.txt"])) || rst.IsDir() {
		t.Errorf("stat: size %d dir %v", rst.Size(), rst.IsDir())
	}

	dst := filepath.Join(t.TempDir(), "down")
	if err := RunJob(rfs, NewJob(context.Background(), 2, Download, dst, "/up/tree"), Options{}); err != nil {
		t.Fatal(err)
	}
	testutil.CompareTree(t, dst, files)

	// Directory operations.
	if home, _ := rfs.Getwd(); home != "/" {
		t.Errorf("home %q", home)
	}
	if p, _ := rfs.RealPath("up"); p != "/up" {
		t.Errorf("RealPath %q", p)
	}
	if err := rfs.Rename("/up/tree/sub", "/up/tree/sub2"); err != nil {
		t.Fatal(err)
	}
	if _, err := rfs.Stat("/up/tree/sub"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old name still there: %v", err)
	}
	if st, err := rfs.Stat("/up/tree/sub2"); err != nil || !st.IsDir() {
		t.Errorf("renamed dir: %v", err)
	}
	if err := remote.RemoveAll(rfs, "/up"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "up")); !os.IsNotExist(err) {
		t.Errorf("RemoveAll left %v", err)
	}
	if err := rfs.Chmod("/x", 0o644); !errors.Is(err, remote.ErrUnsupported) {
		t.Errorf("chmod: %v", err)
	}
}

func TestFTPConcurrentUseAndCancel(t *testing.T) {
	root := t.TempDir()
	srv := testutil.StartFTPServer(t, root, ftpserver.ClearOrEncrypted, nil)
	rfs := openFTP(t, ftpConfig(srv, remote.ProtoFTP), nil)

	// More parallel users than pooled connections.
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "/p" + strconv.Itoa(i) + ".txt"
			if err := rfs.Upload(context.Background(), name, bytes.NewReader([]byte(name)), int64(len(name))); err != nil {
				errs <- err
				return
			}
			if _, err := rfs.ReadDir("/"); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	// Cancel a long upload; the session must stay usable.
	big := filepath.Join(t.TempDir(), "big.bin")
	f, _ := os.Create(big)
	f.Truncate(1 << 30)
	f.Close()
	job := NewJob(context.Background(), 1, Upload, big, "/big.bin")
	done := make(chan error, 1)
	go func() { done <- RunJob(rfs, job, Options{}) }()
	for deadline := time.Now().Add(10 * time.Second); job.Done.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	job.Cancel()
	select {
	case err := <-done:
		if !IsCanceled(err) {
			t.Fatalf("want canceled, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not stop the FTP upload")
	}
	if _, err := rfs.ReadDir("/"); err != nil {
		t.Fatalf("session unusable after cancel: %v", err)
	}
}
