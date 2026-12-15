// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package textenc

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
)

const turkish = "Şişli'de ığdır ÇÖĞÜŞİ çöğüşı — Merhaba Dünya! ₺100"

func utf16le(s string, bom bool) []byte {
	var b []byte
	if bom {
		b = append(b, 0xFF, 0xFE)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func utf16be(s string, bom bool) []byte {
	var b []byte
	if bom {
		b = append(b, 0xFE, 0xFF)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u>>8), byte(u))
	}
	return b
}

func cp(t *testing.T, cm *charmap.Charmap, s string) []byte {
	t.Helper()
	out, err := cm.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDetectAndRoundTrip(t *testing.T) {
	php := "<?php\n// Türkçe yorum: ığüşöç İĞÜŞÖÇ\necho \"Günaydın\";\n"
	tests := []struct {
		name     string
		data     []byte
		enc      string
		bom      bool
		eol      string
		wantText string
	}{
		{"utf8 lf", []byte(php), UTF8, false, LF, php},
		{"utf8 crlf", []byte(strings.ReplaceAll(php, "\n", "\r\n")), UTF8, false, CRLF, php},
		{"utf8 bom", append([]byte{0xEF, 0xBB, 0xBF}, php...), UTF8, true, LF, php},
		{"utf8 cr", []byte(strings.ReplaceAll(php, "\n", "\r")), UTF8, false, CR, php},
		{"single line no eol", []byte(turkish), UTF8, false, "", turkish},
		{"empty", nil, UTF8, false, "", ""},
		{"utf16le bom", utf16le("a\r\n"+turkish, true), UTF16LE, true, CRLF, "a\n" + turkish},
		{"utf16be bom", utf16be(turkish+"\n", true), UTF16BE, true, LF, turkish + "\n"},
		{"utf16le no bom", utf16le("Dim x = \"ığüşöç\"\r\nEnd\r\n", false), UTF16LE, false, CRLF, "Dim x = \"ığüşöç\"\nEnd\n"},
		{"windows-1254", cp(t, charmap.Windows1254, "Ağaç ışık İzmir\r\n"), "windows-1254", false, CRLF, "Ağaç ışık İzmir\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Detect(tc.data, "windows-1254")
			if err != nil {
				t.Fatal(err)
			}
			if doc.Encoding != tc.enc || doc.BOM != tc.bom || doc.EOL != tc.eol {
				t.Fatalf("got %s bom=%v eol=%q, want %s bom=%v eol=%q", doc.Encoding, doc.BOM, doc.EOL, tc.enc, tc.bom, tc.eol)
			}
			if doc.Text != tc.wantText {
				t.Fatalf("text %q, want %q", doc.Text, tc.wantText)
			}
			if !doc.Lossless {
				t.Fatal("not lossless")
			}
			out, err := doc.Encode()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, tc.data) {
				t.Fatalf("round trip changed the bytes:\n got % x\nwant % x", out, tc.data)
			}
		})
	}
}

// TestEditKeepsFormat: an edit keeps encoding, BOM and line endings, and
// the edit control's CRLF text is accepted as it comes.
func TestEditKeepsFormat(t *testing.T) {
	orig := append([]byte{0xEF, 0xBB, 0xBF}, "satır 1\r\nsatır 2\r\n"...)
	doc, err := Detect(orig, "windows-1254")
	if err != nil {
		t.Fatal(err)
	}
	doc.Text = "satır 1\r\nyeni satır: ĞÜŞİÖÇ ğüşıöç\r\nsatır 2\r\n" // as the edit control returns it
	out, err := doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte{0xEF, 0xBB, 0xBF}, "satır 1\r\nyeni satır: ĞÜŞİÖÇ ğüşıöç\r\nsatır 2\r\n"...)
	if !bytes.Equal(out, want) {
		t.Fatalf("got %q\nwant %q", out, want)
	}
	// Converting to LF.
	doc.EOL = LF
	out, _ = doc.Encode()
	if bytes.Contains(out, []byte("\r")) {
		t.Fatalf("CR left after converting to LF: %q", out)
	}
}

func TestFallbackCodePage(t *testing.T) {
	data := cp(t, charmap.Windows1254, "Şeker ve ğ ı İ")
	doc, err := Detect(data, "windows-1254")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Encoding != "windows-1254" || doc.Text != "Şeker ve ğ ı İ" {
		t.Fatalf("got %s %q", doc.Encoding, doc.Text)
	}
	// Guessed wrong (Western), the user reopens it as Turkish.
	doc, _ = Detect(data, "windows-1252")
	if doc.Text == "Şeker ve ğ ı İ" {
		t.Fatal("expected the wrong code page to garble the text")
	}
	doc, err = DecodeAs(data, "windows-1254")
	if err != nil || doc.Text != "Şeker ve ğ ı İ" || !doc.Lossless {
		t.Fatalf("reopen: %q lossless=%v err=%v", doc.Text, doc.Lossless, err)
	}
	ru := cp(t, charmap.Windows1251, "Привет, мир")
	doc, _ = Detect(ru, "windows-1251")
	if doc.Text != "Привет, мир" {
		t.Fatalf("russian: %q", doc.Text)
	}
}

func TestConvertEncoding(t *testing.T) {
	doc, _ := Detect(cp(t, charmap.Windows1254, "ığüşöç\n"), "windows-1254")
	doc.Encoding, doc.BOM = UTF8, false
	out, err := doc.Encode()
	if err != nil || string(out) != "ığüşöç\n" {
		t.Fatalf("to utf-8: %q %v", out, err)
	}
	// A character the code page lacks is reported with its position.
	doc, _ = Detect([]byte("ilk\nAzərbaycan\n"), "windows-1254")
	doc.Encoding = "windows-1254"
	_, err = doc.Encode()
	var ue *UnencodableError
	if !errors.As(err, &ue) || ue.Char != 'ə' || ue.Line != 2 || ue.Column != 3 {
		t.Fatalf("err = %v (%+v)", err, ue)
	}
}

func TestMixedAndLossy(t *testing.T) {
	doc, err := Detect([]byte("a\r\nb\nc\r\n"), "windows-1254")
	if err != nil {
		t.Fatal(err)
	}
	if !doc.MixedEOL || doc.EOL != CRLF || doc.Lossless {
		t.Fatalf("mixed: %+v", doc)
	}
	// Invalid UTF-8 forced open as UTF-8 cannot be written back as it was.
	doc, err = DecodeAs([]byte("ab\xffc"), UTF8)
	if err != nil || doc.Lossless || doc.Text != "ab�c" {
		t.Fatalf("lossy: %+v %v", doc, err)
	}
}

func TestBinary(t *testing.T) {
	for _, data := range [][]byte{
		{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D, 'I', 'H', 'D', 'R', 0, 0, 1, 0},
		{'M', 'Z', 0x90, 0, 3, 0, 0, 0, 4, 0, 0, 0, 0xFF, 0xFF, 0, 0},
	} {
		if _, err := Detect(data, "windows-1254"); !errors.Is(err, ErrBinary) {
			t.Errorf("% x: err = %v, want ErrBinary", data, err)
		}
	}
}

func TestEveryEncodingRoundTrips(t *testing.T) {
	for _, e := range Encodings {
		doc := Document{Text: "abc 123\nxyz\n", Encoding: e.ID, EOL: CRLF}
		out, err := doc.Encode()
		if err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
		back, err := DecodeAs(out, e.ID)
		if err != nil || back.Text != doc.Text || back.EOL != CRLF {
			t.Fatalf("%s: %+v %v", e.ID, back, err)
		}
	}
}
