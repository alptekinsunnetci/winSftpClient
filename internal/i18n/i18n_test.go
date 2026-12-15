// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package i18n

import (
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n/extract"
)

func scan(t *testing.T) extract.Result {
	t.Helper()
	files, err := extract.Files(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	res, err := extract.Scan(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Problems {
		t.Error(p)
	}
	if len(res.Messages) == 0 {
		t.Fatal("no messages found")
	}
	return res
}

// TestCatalogsComplete fails on missing or unused translations and on
// translations whose format verbs differ from the source.
func TestCatalogsComplete(t *testing.T) {
	keys := map[string]string{}
	for _, m := range scan(t).Keys() {
		keys[m.Text] = m.Pos
	}
	for code, cat := range catalogs {
		var missing []string
		for k, pos := range keys {
			tr, ok := cat[k]
			if !ok || tr == "" {
				missing = append(missing, pos+": "+strconv.Quote(k))
				continue
			}
			if a, b := extract.Verbs(k), extract.Verbs(tr); !slices.Equal(a, b) {
				t.Errorf("%s: %q: verbs %v, translation %q has %v", code, k, a, tr, b)
			}
			if strings.HasSuffix(k, "...") != strings.HasSuffix(tr, "...") {
				t.Errorf("%s: %q: \"...\" (opens a dialog) not kept in %q", code, k, tr)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s: %d messages missing (go run ./tools/i18n missing %s), e.g.\n%s", code, len(missing), code,
				strings.Join(missing[:min(len(missing), 10)], "\n"))
		}
		for k := range cat {
			if _, ok := keys[k]; !ok {
				t.Errorf("%s: unused entry %q", code, k)
			}
		}
	}
}

// TestNoUnmarkedText fails on Turkish UI text that is not wrapped in T, Tf,
// N or E and so would not be translated.
func TestNoUnmarkedText(t *testing.T) {
	for _, m := range scan(t).Unmarked {
		t.Errorf("%s: not marked for translation: %q", m.Pos, m.Text)
	}
}

func TestFallback(t *testing.T) {
	defer Set(Source)
	Set("en")
	if got := T("bu metin kataloğda yok"); got != "bu metin kataloğda yok" {
		t.Errorf("missing message: got %q", got)
	}
	Set("xx")
	if Current() != "en" {
		t.Errorf("unknown code selected %q, want en", Current())
	}
	Set(Source)
	if got := Tf("%d dosya", 3); got != "3 dosya" {
		t.Errorf("Tf: got %q", got)
	}
}

func TestLazyError(t *testing.T) {
	defer Set(Source)
	err := E("Ana parola yanlış.")
	Set(Source)
	if err.Error() != "Ana parola yanlış." {
		t.Fatal(err)
	}
}
