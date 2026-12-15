// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package syncer

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/testutil"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"golang.org/x/sys/windows"
)

// syncHarness runs a Syncer against a local test server.
type syncHarness struct {
	t      *testing.T
	local  string
	remote string // server-side folder that mirrors local
	s      *Syncer

	mu  sync.Mutex
	fs  remote.FS
	log []string
}

func newSyncHarness(t *testing.T, rfs remote.FS, remoteRoot, remoteDir string, rule Rule) *syncHarness {
	h := &syncHarness{t: t, local: t.TempDir(), remote: filepath.Join(remoteRoot, filepath.FromSlash(remoteDir)), fs: rfs}
	rule.LocalDir = h.local
	rule.RemoteDir = remoteDir
	h.s = New(rule, h.getFS, func(f string, a ...any) {
		h.mu.Lock()
		h.log = append(h.log, fmt.Sprintf(f, a...))
		h.mu.Unlock()
	})
	t.Cleanup(func() {
		h.s.Stop()
		<-h.s.Done()
	})
	return h
}

func (h *syncHarness) getFS() remote.FS {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fs
}

func (h *syncHarness) setFS(rfs remote.FS) {
	h.mu.Lock()
	h.fs = rfs
	h.mu.Unlock()
}

func (h *syncHarness) logged(sub string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.log {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func (h *syncHarness) dumpLog() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.log, "\n")
}

func (h *syncHarness) write(rel, content string) {
	h.t.Helper()
	p := filepath.Join(h.local, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// waitIdle waits until the syncer has nothing left to do.
func (h *syncHarness) waitState(want State, timeout time.Duration) {
	h.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if h.s.Status().State == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("state %v, want %v\nlog:\n%s", h.s.Status().State, want, h.dumpLog())
}

// treeOf lists files (with contents) and folders below root.
func treeOf(root string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

func describe(m map[string]string) string {
	var keys []string
	for k, v := range m {
		keys = append(keys, fmt.Sprintf("%s=%q", k, v))
	}
	sort.Strings(keys)
	return strings.Join(keys, "\n")
}

// waitMirror waits until the remote tree equals want.
func (h *syncHarness) waitMirror(want map[string]string, timeout time.Duration) {
	h.t.Helper()
	deadline := time.Now().Add(timeout)
	var got map[string]string
	for time.Now().Before(deadline) {
		got = treeOf(h.remote)
		if describe(got) == describe(want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.t.Fatalf("remote tree:\n%s\n\nwant:\n%s\n\nlog:\n%s", describe(got), describe(want), h.dumpLog())
}

func TestSyncMirrorSFTP(t *testing.T) {
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	rfs := remote.NewSFTPFS(dialInsecure(t, ts))
	testSyncMirror(t, rfs, serverRoot)
}

func TestSyncMirrorFTP(t *testing.T) {
	serverRoot := t.TempDir()
	srv := testutil.StartFTPServer(t, serverRoot, ftpserver.ClearOrEncrypted, nil)
	rfs := openFTP(t, ftpConfig(srv, remote.ProtoFTP), nil)
	testSyncMirror(t, rfs, serverRoot)
}

func testSyncMirror(t *testing.T, rfs remote.FS, serverRoot string) {
	h := newSyncHarness(t, rfs, serverRoot, "site", Rule{DeleteRemote: true, Excludes: DefaultExcludes})
	h.write("index.html", "<h1>merhaba</h1>")
	h.write("css/site.css", "body{}")
	h.write("img/logo.svg", "<svg/>")
	h.write("~$taslak.docx", "kilit dosyası") // excluded
	os.MkdirAll(filepath.Join(h.local, "bos"), 0o755)

	// Remote leftovers: one stale file, one extra file and an extra folder.
	os.MkdirAll(filepath.Join(h.remote, "eski"), 0o755)
	os.WriteFile(filepath.Join(h.remote, "eski", "x.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(h.remote, "fazla.txt"), []byte("silinmeli"), 0o644)
	os.WriteFile(filepath.Join(h.remote, "index.html"), []byte("eski içerik, farklı boyut"), 0o644)

	h.s.Start()
	h.waitState(StateIdle, 20*time.Second)
	want := map[string]string{
		"index.html":   "<h1>merhaba</h1>",
		"css/":         "",
		"css/site.css": "body{}",
		"img/":         "",
		"img/logo.svg": "<svg/>",
		"bos/":         "",
	}
	h.waitMirror(want, 5*time.Second)

	// Live changes.
	h.write("index.html", "<h1>güncellendi</h1>")
	h.write("yeni/sayfa.html", "yeni")
	os.Remove(filepath.Join(h.local, "css", "site.css"))
	if err := os.Rename(filepath.Join(h.local, "img"), filepath.Join(h.local, "gorseller")); err != nil {
		t.Fatal(err)
	}
	h.write("~$baska.docx", "dışlanan")
	delete(want, "css/site.css")
	delete(want, "img/")
	delete(want, "img/logo.svg")
	want["index.html"] = "<h1>güncellendi</h1>"
	want["yeni/"] = ""
	want["yeni/sayfa.html"] = "yeni"
	want["gorseller/"] = ""
	want["gorseller/logo.svg"] = "<svg/>"
	h.waitMirror(want, 15*time.Second)
	if !h.logged("Yeniden adlandırıldı") {
		t.Errorf("folder rename was not done as a remote rename:\n%s", h.dumpLog())
	}

	// A file copied in, then deleted again before syncing: nothing remains.
	h.write("gecici.txt", "x")
	os.Remove(filepath.Join(h.local, "gecici.txt"))
	h.write("son.txt", "son")
	want["son.txt"] = "son"
	h.waitMirror(want, 15*time.Second)

	st := h.s.Status()
	if st.Files == 0 || st.Deleted == 0 || st.Errors != 0 {
		t.Errorf("status %+v\n%s", st, h.dumpLog())
	}
}

func TestSyncKeepsRemoteWithoutDelete(t *testing.T) {
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	rfs := remote.NewSFTPFS(dialInsecure(t, ts))
	h := newSyncHarness(t, rfs, serverRoot, "yedek", Rule{})
	h.write("a.txt", "a")
	h.write("b.txt", "b")
	os.MkdirAll(h.remote, 0o755)
	os.WriteFile(filepath.Join(h.remote, "sunucuda.txt"), []byte("kalmalı"), 0o644)
	h.s.Start()
	h.waitMirror(map[string]string{"a.txt": "a", "b.txt": "b", "sunucuda.txt": "kalmalı"}, 20*time.Second)

	os.Remove(filepath.Join(h.local, "a.txt"))
	os.Rename(filepath.Join(h.local, "b.txt"), filepath.Join(h.local, "c.txt"))
	h.waitMirror(map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "b", "sunucuda.txt": "kalmalı"}, 15*time.Second)
}

func TestSyncEmptyLocalNeverWipesRemote(t *testing.T) {
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	rfs := remote.NewSFTPFS(dialInsecure(t, ts))
	h := newSyncHarness(t, rfs, serverRoot, "site", Rule{DeleteRemote: true})
	os.MkdirAll(h.remote, 0o755)
	os.WriteFile(filepath.Join(h.remote, "onemli.txt"), []byte("önemli"), 0o644)
	h.s.Start()
	h.waitState(StateIdle, 20*time.Second)
	if _, err := os.Stat(filepath.Join(h.remote, "onemli.txt")); err != nil {
		t.Fatalf("remote file deleted for an empty local folder: %v", err)
	}
	if !h.logged("güvenlik için") {
		t.Errorf("no warning logged:\n%s", h.dumpLog())
	}
}

func TestSyncWaitsForConnectionAndLockedFiles(t *testing.T) {
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	rfs := remote.NewSFTPFS(dialInsecure(t, ts))
	h := newSyncHarness(t, nil, serverRoot, "s", Rule{DeleteRemote: true})
	h.write("a.txt", "a")
	h.s.Start()
	h.waitState(StateWaiting, 5*time.Second)

	h.setFS(rfs)
	h.s.Kick(false)
	h.waitMirror(map[string]string{"a.txt": "a"}, 20*time.Second)

	// A file another program holds open without sharing is retried, not lost.
	h.write("kilitli.txt", "kilitli içerik")
	p, _ := windows.UTF16PtrFromString(filepath.Join(h.local, "kilitli.txt"))
	hnd, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !h.logged("dosya kullanımda") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !h.logged("dosya kullanımda") {
		windows.CloseHandle(hnd)
		t.Fatalf("locked file not detected:\n%s", h.dumpLog())
	}
	windows.CloseHandle(hnd)
	h.waitMirror(map[string]string{"a.txt": "a", "kilitli.txt": "kilitli içerik"}, 15*time.Second)

	// Losing the connection makes it wait; a new one triggers a full compare.
	h.setFS(nil)
	rfs.Close()
	h.write("baglanti-yokken.txt", "x")
	h.waitState(StateWaiting, 10*time.Second)
	h.setFS(remote.NewSFTPFS(dialInsecure(t, ts)))
	h.s.Kick(false)
	h.waitMirror(map[string]string{"a.txt": "a", "kilitli.txt": "kilitli içerik", "baglanti-yokken.txt": "x"}, 20*time.Second)
}

// A file held open for longer than the quick checks last is still sent once
// it is released, although closing it produces no change event.
func TestSyncLockedFileOutlastsQuickRetries(t *testing.T) {
	oldDelay, oldRetries, oldSlow := syncRetryDelay, syncBusyRetries, syncBusySlow
	syncRetryDelay, syncBusyRetries, syncBusySlow = 100*time.Millisecond, 3, 400*time.Millisecond
	t.Cleanup(func() { syncRetryDelay, syncBusyRetries, syncBusySlow = oldDelay, oldRetries, oldSlow })

	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	rfs := remote.NewSFTPFS(dialInsecure(t, ts))
	h := newSyncHarness(t, rfs, serverRoot, "s", Rule{})
	h.s.Start()
	h.waitState(StateIdle, 20*time.Second)

	h.write("belge.xlsx", "ilk")
	p, _ := windows.UTF16PtrFromString(filepath.Join(h.local, "belge.xlsx"))
	hnd, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Well past the quick checks (3 × 100 ms), into the slow ones.
	time.Sleep(3 * time.Second)
	if st := h.s.Status(); st.Pending == 0 {
		windows.CloseHandle(hnd)
		t.Fatalf("locked file no longer pending: %+v\n%s", st, h.dumpLog())
	}
	if h.logged("HATA") {
		windows.CloseHandle(hnd)
		t.Fatalf("locked file given up:\n%s", h.dumpLog())
	}
	windows.CloseHandle(hnd)
	h.waitMirror(map[string]string{"belge.xlsx": "ilk"}, 10*time.Second)
}

func TestSyncMissingLocalFolderStops(t *testing.T) {
	serverRoot := t.TempDir()
	ts := testutil.StartSFTPServer(t, serverRoot, nil, "")
	rfs := remote.NewSFTPFS(dialInsecure(t, ts))
	h := newSyncHarness(t, rfs, serverRoot, "s", Rule{DeleteRemote: true})
	h.s.Rule.LocalDir = filepath.Join(h.local, "yok")
	h.s.Start()
	h.waitState(StateError, 5*time.Second)
	if !strings.Contains(h.s.Status().Detail, "bulunamadı") {
		t.Fatalf("detail %q", h.s.Status().Detail)
	}
}

func TestExcludes(t *testing.T) {
	s := &Syncer{excludes: parseExcludes(DefaultExcludes + "; .git ;node_modules")}
	for rel, want := range map[string]bool{
		"a.txt":                 false,
		"~$rapor.docx":          true,
		"klasor/~$rapor.docx":   true,
		"x.TMP":                 true,
		".git/config":           true,
		"src/node_modules/a.js": true,
		"src/main.go":           false,
		"Thumbs.db":             true,
		"thumbs.db.bak":         false,
	} {
		if got := s.excluded(rel); got != want {
			t.Errorf("excluded(%q) = %v, want %v", rel, got, want)
		}
	}
}
