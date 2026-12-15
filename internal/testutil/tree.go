// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package testutil

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

// WriteTree fills root with a small tree (Turkish names, an empty file, an
// empty folder and a file large enough for concurrent writes) and returns
// the files it wrote.
func WriteTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{
		"a.txt":               []byte("merhaba dünya"),
		"empty.bin":           {},
		"sub/b.dat":           RandBytes(70_000),
		"sub/deeper/big.bin":  RandBytes(3 << 20),
		"sub/deeper/çşğ ü.md": []byte("türkçe ad"),
	}
	for rel, data := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(root, "emptydir"), 0o755)
	return files
}

// RandBytes returns n random bytes.
func RandBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// CompareTree checks that root holds the files WriteTree wrote.
func CompareTree(t *testing.T, root string, want map[string][]byte) {
	t.Helper()
	for rel, data := range want {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			continue
		}
		if !bytes.Equal(got, data) {
			t.Errorf("%s: content differs (%d vs %d bytes)", rel, len(got), len(data))
		}
	}
	if st, err := os.Stat(filepath.Join(root, "emptydir")); err != nil || !st.IsDir() {
		t.Errorf("emptydir missing: %v", err)
	}
}
