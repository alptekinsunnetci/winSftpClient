// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package textenc reads and writes text files in the encoding and line
// ending style they came in, so editing a file does not damage characters
// such as ç ğ ı İ ö ş ü or change bytes nobody touched.
package textenc

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"golang.org/x/sys/windows"
	"golang.org/x/text/encoding/charmap"
)

// Encoding IDs.
const (
	UTF8    = "utf-8"
	UTF16LE = "utf-16le"
	UTF16BE = "utf-16be"
)

// Line endings.
const (
	CRLF = "\r\n"
	LF   = "\n"
	CR   = "\r"
)

// Encoding is one encoding offered by the editor.
type Encoding struct {
	ID    string
	Label string
	// Script names the language group of a legacy code page (translated
	// for display); empty for Unicode encodings.
	Script string
	cm     *charmap.Charmap
}

// Encodings lists the supported encodings, Unicode first.
var Encodings = []Encoding{
	{ID: UTF8, Label: "UTF-8"},
	{ID: UTF16LE, Label: "UTF-16 LE"},
	{ID: UTF16BE, Label: "UTF-16 BE"},
	{ID: "windows-1254", Label: "Windows-1254", Script: i18n.N("Türkçe"), cm: charmap.Windows1254},
	{ID: "iso-8859-9", Label: "ISO-8859-9", Script: i18n.N("Türkçe"), cm: charmap.ISO8859_9},
	{ID: "windows-1252", Label: "Windows-1252", Script: i18n.N("Batı Avrupa"), cm: charmap.Windows1252},
	{ID: "iso-8859-1", Label: "ISO-8859-1", Script: i18n.N("Batı Avrupa"), cm: charmap.ISO8859_1},
	{ID: "iso-8859-15", Label: "ISO-8859-15", Script: i18n.N("Batı Avrupa"), cm: charmap.ISO8859_15},
	{ID: "windows-1251", Label: "Windows-1251", Script: i18n.N("Kiril"), cm: charmap.Windows1251},
	{ID: "koi8-r", Label: "KOI8-R", Script: i18n.N("Kiril"), cm: charmap.KOI8R},
	{ID: "cp866", Label: "CP866", Script: i18n.N("Kiril, DOS"), cm: charmap.CodePage866},
	{ID: "windows-1250", Label: "Windows-1250", Script: i18n.N("Orta Avrupa"), cm: charmap.Windows1250},
	{ID: "windows-1257", Label: "Windows-1257", Script: i18n.N("Baltık"), cm: charmap.Windows1257},
}

// Lookup finds an encoding by ID.
func Lookup(id string) (Encoding, bool) {
	for _, e := range Encodings {
		if e.ID == id {
			return e, true
		}
	}
	return Encoding{}, false
}

// Display is the label shown in menus, e.g. "Windows-1254 (Turkish)".
func (e Encoding) Display() string {
	if e.Script == "" {
		return e.Label
	}
	return e.Label + " (" + i18n.T(e.Script) + ")"
}

// ErrBinary is returned for files that are not text.
var ErrBinary = i18n.E("Bu dosya metin değil (ikili veri içeriyor).")

// Document is a decoded text file.
type Document struct {
	// Text has "\n" line breaks whatever the file used.
	Text     string
	Encoding string
	// BOM is true when the file starts (and will be saved) with a byte order mark.
	BOM bool
	// EOL is the line ending the file uses ("" when it has a single line).
	EOL string
	// MixedEOL is true when the file mixes line ending styles; saving
	// writes EOL everywhere.
	MixedEOL bool
	// Lossless is true when saving the unchanged text gives back exactly
	// the original bytes. It is false for mixed line endings and for bytes
	// the encoding does not define.
	Lossless bool
}

// Detect decodes data, choosing the encoding from a byte order mark,
// otherwise UTF-16 or UTF-8 when the bytes fit, otherwise the fallback
// code page (see Fallback).
func Detect(data []byte, fallback string) (Document, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return DecodeAs(data, UTF8)
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return DecodeAs(data, UTF16LE)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return DecodeAs(data, UTF16BE)
	}
	if enc := guessUTF16(data); enc != "" {
		return DecodeAs(data, enc)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return Document{}, ErrBinary
	}
	if utf8.Valid(data) {
		return DecodeAs(data, UTF8)
	}
	if _, ok := Lookup(fallback); !ok || fallback == UTF8 || fallback == UTF16LE || fallback == UTF16BE {
		fallback = "windows-1252"
	}
	return DecodeAs(data, fallback)
}

// guessUTF16 recognises UTF-16 without a byte order mark by the zero high
// bytes of ASCII characters.
func guessUTF16(data []byte) string {
	n := min(len(data), 4096) &^ 1
	if n < 4 {
		return ""
	}
	var zeroEven, zeroOdd int
	for i := 0; i < n; i += 2 {
		if data[i] == 0 {
			zeroEven++
		}
		if data[i+1] == 0 {
			zeroOdd++
		}
	}
	pairs := n / 2
	switch {
	case zeroOdd*10 >= pairs*4 && zeroEven*20 <= pairs:
		return UTF16LE
	case zeroEven*10 >= pairs*4 && zeroOdd*20 <= pairs:
		return UTF16BE
	}
	return ""
}

// DecodeAs decodes data with the given encoding (used to reopen a file
// whose encoding was guessed wrong). A byte order mark that belongs to the
// encoding is removed and remembered.
func DecodeAs(data []byte, id string) (Document, error) {
	enc, ok := Lookup(id)
	if !ok {
		return Document{}, fmt.Errorf(i18n.T("bilinmeyen kodlama: %s"), id)
	}
	doc := Document{Encoding: id}
	body := data
	var text string
	switch id {
	case UTF8:
		if bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}) {
			doc.BOM, body = true, body[3:]
		}
		text = strings.ToValidUTF8(string(body), "�")
	case UTF16LE, UTF16BE:
		var order binary.ByteOrder = binary.LittleEndian
		bom := []byte{0xFF, 0xFE}
		if id == UTF16BE {
			order, bom = binary.BigEndian, []byte{0xFE, 0xFF}
		}
		if bytes.HasPrefix(body, bom) {
			doc.BOM, body = true, body[2:]
		}
		units := make([]uint16, len(body)/2)
		for i := range units {
			units[i] = order.Uint16(body[2*i:])
		}
		text = string(utf16.Decode(units))
		if len(body)%2 != 0 {
			text += "�"
		}
	default:
		var b strings.Builder
		b.Grow(len(body))
		for _, c := range body {
			b.WriteRune(enc.cm.DecodeByte(c))
		}
		text = b.String()
	}
	if strings.ContainsRune(text, 0) {
		return Document{}, ErrBinary
	}
	doc.Text, doc.EOL, doc.MixedEOL = splitEOL(text)
	if !doc.MixedEOL {
		if out, err := doc.Encode(); err == nil && bytes.Equal(out, data) {
			doc.Lossless = true
		}
	}
	return doc, nil
}

// splitEOL normalises line breaks to "\n" and reports the style used most.
func splitEOL(s string) (text, eol string, mixed bool) {
	crlf := strings.Count(s, "\r\n")
	cr := strings.Count(s, "\r") - crlf
	lf := strings.Count(s, "\n") - crlf
	kinds := 0
	for _, n := range []int{crlf, cr, lf} {
		if n > 0 {
			kinds++
		}
	}
	switch {
	case crlf == 0 && cr == 0 && lf == 0:
		eol = ""
	case crlf >= lf && crlf >= cr:
		eol = CRLF
	case lf >= cr:
		eol = LF
	default:
		eol = CR
	}
	if crlf > 0 || cr > 0 {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return s, eol, kinds > 1
}

// UnencodableError reports a character the target encoding cannot hold.
type UnencodableError struct {
	Char     rune
	Line     int // 1-based
	Column   int // 1-based, in characters
	Encoding string
}

func (e *UnencodableError) Error() string {
	return i18n.Tf("'%c' karakteri (satır %d, sütun %d) %s kodlamasında yazılamıyor. Dosyayı UTF-8 olarak kaydedin ya da karakteri değiştirin.",
		e.Char, e.Line, e.Column, e.Encoding)
}

// Encode converts d.Text back to bytes with d's encoding, BOM and line
// ending (EOL "" writes "\n").
func (d Document) Encode() ([]byte, error) {
	enc, ok := Lookup(d.Encoding)
	if !ok {
		return nil, fmt.Errorf(i18n.T("bilinmeyen kodlama: %s"), d.Encoding)
	}
	norm := strings.ReplaceAll(d.Text, "\r\n", "\n")
	eol := d.EOL
	if eol == "" {
		eol = LF
	}
	text := norm
	if eol != LF {
		text = strings.ReplaceAll(norm, "\n", eol)
	}
	var out bytes.Buffer
	switch d.Encoding {
	case UTF8:
		if d.BOM {
			out.Write([]byte{0xEF, 0xBB, 0xBF})
		}
		out.WriteString(text)
	case UTF16LE, UTF16BE:
		var order binary.AppendByteOrder = binary.LittleEndian
		if d.Encoding == UTF16BE {
			order = binary.BigEndian
		}
		if d.BOM {
			out.Write(order.AppendUint16(nil, 0xFEFF))
		}
		for _, u := range utf16.Encode([]rune(text)) {
			out.Write(order.AppendUint16(nil, u))
		}
	default:
		line, col := 1, 0
		for _, r := range norm {
			if r == '\n' {
				out.WriteString(eol) // ASCII in every supported code page
				line, col = line+1, 0
				continue
			}
			col++
			b, ok := enc.cm.EncodeRune(r)
			if !ok {
				return nil, &UnencodableError{Char: r, Line: line, Column: col, Encoding: enc.Label}
			}
			out.WriteByte(b)
		}
	}
	return out.Bytes(), nil
}

// Fallback picks the code page for files that are not valid UTF-8: the
// Windows ANSI code page when it is a non-Western one we support (a
// Turkish Windows uses 1254), otherwise one that suits the UI language.
func Fallback(lang string) string {
	if acp := windows.GetACP(); acp != 1252 {
		if _, ok := Lookup(fmt.Sprintf("windows-%d", acp)); ok {
			return fmt.Sprintf("windows-%d", acp)
		}
	}
	switch lang {
	case "tr", "az":
		return "windows-1254"
	case "ru":
		return "windows-1251"
	}
	return "windows-1252"
}
