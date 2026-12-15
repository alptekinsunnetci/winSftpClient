// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"fmt"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
)

// T and Tf translate UI text; the Turkish source text is the key (see
// package i18n). The language is fixed before the first window is built,
// so text can be translated where widgets are declared.
func T(msg string) string { return i18n.T(msg) }

func Tf(format string, args ...any) string { return fmt.Sprintf(i18n.T(format), args...) }
