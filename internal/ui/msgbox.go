// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"syscall"
	"unsafe"

	"github.com/lxn/walk"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// The standard Windows message box labels its buttons in the Windows display
// language, not in ours: a German window on Turkish Windows would show
// "Evet/Hayır" under German text, and prompts such as "Yes: overwrite" would
// point at buttons that read differently. msgBox therefore relabels the
// buttons while the box is being shown, through a CBT hook limited to the
// calling (UI) thread.

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")

	msgBoxCallback = syscall.NewCallback(msgBoxHookProc)

	// Only touched on the UI thread: message boxes are modal there.
	msgBoxHook   uintptr
	msgBoxLabels map[int32]string
)

const (
	whCBT        = 5
	hcbtActivate = 5
)

// msgBox is walk.MsgBox with buttons in the application's language.
func msgBox(owner walk.Form, title, message string, style walk.MsgBoxStyle) int {
	return msgBoxLabeled(msgBoxButtonLabels(style), owner, title, message, style)
}

// msgBoxLabeled shows a message box with the given button labels, keyed by
// button id (win.IDYES and so on).
func msgBoxLabeled(labels map[int32]string, owner walk.Form, title, message string, style walk.MsgBoxStyle) int {
	if msgBoxHook == 0 {
		h, _, _ := procSetWindowsHookExW.Call(whCBT, msgBoxCallback, 0, uintptr(windows.GetCurrentThreadId()))
		if h != 0 {
			msgBoxHook, msgBoxLabels = h, labels
			defer func() {
				procUnhookWindowsHookEx.Call(msgBoxHook)
				msgBoxHook, msgBoxLabels = 0, nil
			}()
		}
	}
	return walk.MsgBox(owner, title, message, style)
}

func msgBoxButtonLabels(style walk.MsgBoxStyle) map[int32]string {
	labels := map[int32]string{
		win.IDYES:    T("&Evet"),
		win.IDNO:     T("&Hayır"),
		win.IDCANCEL: T("İptal"),
		win.IDOK:     T("Tamam"),
	}
	// A box with only an OK button gives that button the IDCANCEL id on some
	// Windows versions, so Esc closes it.
	if style&0xF == walk.MsgBoxOK {
		labels[win.IDCANCEL] = labels[win.IDOK]
	}
	return labels
}

func msgBoxHookProc(code, wParam, lParam uintptr) uintptr {
	if int32(code) == hcbtActivate && msgBoxLabels != nil {
		hwnd := win.HWND(wParam)
		if windowClass(hwnd) == "#32770" {
			for id, text := range msgBoxLabels {
				if button := win.GetDlgItem(hwnd, id); button != 0 {
					p, err := syscall.UTF16PtrFromString(text)
					if err == nil {
						win.SendMessage(button, win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(p)))
					}
				}
			}
			// Relabel once; later activations of the same box need nothing.
			msgBoxLabels = nil
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, code, wParam, lParam)
	return r
}

func windowClass(hwnd win.HWND) string {
	buf := make([]uint16, 64)
	n, err := win.GetClassName(hwnd, &buf[0], len(buf))
	if err != nil || n <= 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
