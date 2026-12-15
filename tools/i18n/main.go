// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Command i18n helps maintain the translation catalogs in internal/i18n.
//
//	go run ./tools/i18n missing en   # messages without an English translation, as JSON
//	go run ./tools/i18n keys         # every message, as JSON
//
// The JSON lists {"key", "pos", "code"} objects; "code" is the source line,
// as context. Add the translations to internal/i18n/catalog_<code>.go and
// run go test ./internal/i18n.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n/extract"
)

type entry struct {
	Key  string `json:"key"`
	Pos  string `json:"pos"`
	Code string `json:"code"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: i18n keys | missing <lang>")
		os.Exit(2)
	}
	_, self, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(self), "..", "..")
	files, err := extract.Files(root)
	if err != nil {
		fail(err)
	}
	res, err := extract.Scan(files)
	if err != nil {
		fail(err)
	}
	var out []entry
	switch os.Args[1] {
	case "keys":
		for _, m := range res.Keys() {
			out = append(out, entry{m.Text, rel(root, m.Pos), m.Code})
		}
	case "missing":
		if len(os.Args) < 3 {
			fail(fmt.Errorf("missing: language code required"))
		}
		for _, m := range res.Keys() {
			if !i18n.Has(os.Args[2], m.Text) {
				out = append(out, entry{m.Text, rel(root, m.Pos), m.Code})
			}
		}
	default:
		fail(fmt.Errorf("unknown command %q", os.Args[1]))
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fail(err)
	}
}

func rel(root, pos string) string {
	if r, err := filepath.Rel(root, pos); err == nil {
		return filepath.ToSlash(r)
	}
	return pos
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
