// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package i18n translates the user interface.
//
// The Turkish text in the source code is the message key, gettext style:
//
//	label := i18n.T("Bağlan")
//	msg := i18n.Tf("%d dosya gönderildi", n)
//
// Turkish needs no catalog; the other languages have one map each
// (catalog_<code>.go). A message missing from a catalog falls back to the
// Turkish text, and TestCatalogsComplete fails, so a missing translation is
// caught before release. Text that must be marked for translation but is
// translated later (a table built at start-up, say) is wrapped in N.
package i18n

import (
	"fmt"
	"strings"
	"sync/atomic"

	"golang.org/x/sys/windows"
)

// Source is the language the message keys are written in.
const Source = "tr"

// Language is one selectable UI language.
type Language struct {
	Code string // ISO 639-1
	Name string // its own name, as shown in the language menu
}

// Languages lists the UI languages in menu order.
var Languages = []Language{
	{"tr", "Türkçe"},
	{"en", "English"},
	{"de", "Deutsch"},
	{"ru", "Русский"},
	{"az", "Azərbaycanca"},
}

var catalogs = map[string]map[string]string{
	"en": catalogEN,
	"de": catalogDE,
	"ru": catalogRU,
	"az": catalogAZ,
}

type state struct {
	code string
	cat  map[string]string
}

var current atomic.Pointer[state]

func init() { current.Store(&state{code: Source}) }

// Supported reports whether code is one of Languages.
func Supported(code string) bool {
	for _, l := range Languages {
		if l.Code == code {
			return true
		}
	}
	return false
}

// Set switches the language. Unknown codes select English.
func Set(code string) {
	code = strings.ToLower(strings.TrimSpace(code))
	if !Supported(code) {
		code = "en"
	}
	current.Store(&state{code: code, cat: catalogs[code]})
}

// Current returns the active language code.
func Current() string { return current.Load().code }

// T translates a message.
func T(msg string) string {
	if s := current.Load(); s.cat != nil {
		if t, ok := s.cat[msg]; ok && t != "" {
			return t
		}
	}
	return msg
}

// Tf translates a format string and formats it.
func Tf(format string, args ...any) string {
	return fmt.Sprintf(T(format), args...)
}

// Has reports whether the catalog of code translates msg (always true for
// the source language).
func Has(code, msg string) bool {
	if code == Source {
		return true
	}
	t, ok := catalogs[code][msg]
	return ok && t != ""
}

// N marks msg for translation without translating it; pass the value to T
// where it is shown.
func N(msg string) string { return msg }

// E returns an error whose message is translated each time it is read, for
// package-level sentinel errors created before the language is chosen.
// Compare it with errors.Is as usual.
func E(msg string) error { return &lazyError{msg} }

type lazyError struct{ msg string }

func (e *lazyError) Error() string { return T(e.msg) }

// Primary language IDs (the low 10 bits of a LANGID).
const (
	langAzeri   = 0x2c
	langEnglish = 0x09
	langGerman  = 0x07
	langRussian = 0x19
	langTurkish = 0x1f
)

var (
	kernel32                   = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultUILang   = kernel32.NewProc("GetUserDefaultUILanguage")
	procGetUserDefaultLangID   = kernel32.NewProc("GetUserDefaultLangID")
	procGetSystemDefaultLangID = kernel32.NewProc("GetSystemDefaultLangID")
)

func fromLangID(id uintptr) string {
	switch id & 0x3ff {
	case langTurkish:
		return "tr"
	case langGerman:
		return "de"
	case langRussian:
		return "ru"
	case langAzeri:
		return "az"
	case langEnglish:
		return "en"
	}
	return ""
}

// Detect picks the language for a first start: the Windows display
// language if it is one of ours and not English, else the regional format
// (a Turkish user on an English Windows usually has Turkish regional
// settings), else English.
func Detect() string {
	ui := ""
	if procGetUserDefaultUILang.Find() == nil {
		id, _, _ := procGetUserDefaultUILang.Call()
		ui = fromLangID(id)
	}
	if ui != "" && ui != "en" {
		return ui
	}
	for _, p := range []*windows.LazyProc{procGetUserDefaultLangID, procGetSystemDefaultLangID} {
		if p.Find() != nil {
			continue
		}
		id, _, _ := p.Call()
		if l := fromLangID(id); l != "" && l != "en" {
			return l
		}
	}
	return "en"
}
