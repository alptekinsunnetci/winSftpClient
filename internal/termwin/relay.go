// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package termwin

import (
	"os"
	"os/signal"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Flag starts the program as a terminal window (see RunRelay). It is only
// used by Start, never typed by a user.
const Flag = "--terminal-window"

// IsInvocation reports whether args start a terminal window.
func IsInvocation(args []string) bool { return len(args) == 1 && args[0] == Flag }

var (
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procAllocConsole        = kernel32.NewProc("AllocConsole")
	procGetConsoleWindow    = kernel32.NewProc("GetConsoleWindow")
	procSetConsoleTitleW    = kernel32.NewProc("SetConsoleTitleW")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procIsIconic            = user32.NewProc("IsIconic")
)

// cpUTF8 is the UTF-8 code page.
const cpUTF8 = 65001

// sizePoll is how often the window checks whether it was resized.
const sizePoll = 150 * time.Millisecond

// RunRelay is the terminal window: it relays between its console and the
// program that started it (Start) until that program closes the pipe or
// the user closes the window. It returns the exit code.
func RunRelay() int {
	// Start passes the pipes as standard input and output; keep them
	// before a console of our own replaces the standard handles.
	from, to := os.Stdin, os.Stdout
	con, err := openConsole()
	if err != nil {
		return 1
	}
	// Ctrl+C reaches the shell as a key (processed input is off); Ctrl+Break
	// would still end the program, so it is swallowed here.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)

	var mu sync.Mutex
	send := func(typ byte, payload []byte) error {
		mu.Lock()
		defer mu.Unlock()
		return writeFrame(to, typ, payload)
	}
	hwnd, _, _ := procGetConsoleWindow.Call()
	cols, rows := con.size()
	if send(frameSize, sizePayload(cols, rows)) != nil {
		return 1
	}

	go func() {
		buf := make([]uint16, 4096)
		var carry uint16
		for {
			n, err := con.read(buf)
			if err != nil {
				os.Exit(0)
			}
			if b := decodeUTF16(&carry, buf[:n]); len(b) > 0 && send(frameInput, b) != nil {
				os.Exit(0)
			}
		}
	}()
	go func() {
		for range time.Tick(sizePoll) {
			c, r := con.size()
			if c == cols && r == rows {
				continue
			}
			cols, rows = c, r
			if send(frameSize, sizePayload(c, r)) != nil {
				os.Exit(0)
			}
		}
	}()

	for {
		typ, payload, err := readFrame(from)
		if err != nil {
			return 0 // the program closed the window
		}
		switch typ {
		case frameOutput:
			con.out.Write(payload)
		case frameTitle:
			if t, err := windows.UTF16PtrFromString(string(payload)); err == nil {
				procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(t)))
			}
		case frameFront:
			if hwnd != 0 {
				if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
					const swRestore = 9
					procShowWindow.Call(hwnd, swRestore)
				}
				procSetForegroundWindow.Call(hwnd)
			}
		}
	}
}

type console struct {
	in  windows.Handle
	out *os.File // os writes UTF-8 to a console as UTF-16, across split characters
}

func openConsole() (*console, error) {
	if hwnd, _, _ := procGetConsoleWindow.Call(); hwnd == 0 {
		// A GUI program gets no console of its own.
		if r, _, err := procAllocConsole.Call(); r == 0 {
			return nil, err
		}
	}
	open := func(name string) (windows.Handle, error) {
		p, _ := windows.UTF16PtrFromString(name)
		return windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	}
	in, err := open("CONIN$")
	if err != nil {
		return nil, err
	}
	outH, err := open("CONOUT$")
	if err != nil {
		windows.CloseHandle(in)
		return nil, err
	}
	// Keys arrive as the escape sequences of a terminal, one by one, with
	// no echo; Ctrl+C is a key. Quick edit keeps selecting with the mouse.
	if err := windows.SetConsoleMode(in, windows.ENABLE_VIRTUAL_TERMINAL_INPUT|
		windows.ENABLE_EXTENDED_FLAGS|windows.ENABLE_QUICK_EDIT_MODE); err != nil {
		return nil, err
	}
	if err := windows.SetConsoleMode(outH, windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_WRAP_AT_EOL_OUTPUT|
		windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN); err != nil {
		return nil, err
	}
	windows.SetConsoleCP(cpUTF8)
	windows.SetConsoleOutputCP(cpUTF8)
	return &console{in: in, out: os.NewFile(uintptr(outH), "CONOUT$")}, nil
}

func (c *console) read(buf []uint16) (int, error) {
	var n uint32
	if err := windows.ReadConsole(c.in, &buf[0], uint32(len(buf)), &n, nil); err != nil {
		return 0, err
	}
	return int(n), nil
}

// size returns the visible part of the console, which is what the shell sees.
func (c *console) size() (cols, rows int) {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(c.out.Fd()), &info) != nil {
		return 80, 24
	}
	w := info.Window
	return int(w.Right-w.Left) + 1, int(w.Bottom-w.Top) + 1
}

// decodeUTF16 converts what the console read to UTF-8; a character split
// between two reads (a surrogate pair) is kept in carry.
func decodeUTF16(carry *uint16, u []uint16) []byte {
	if *carry != 0 {
		u = append([]uint16{*carry}, u...)
		*carry = 0
	}
	if n := len(u); n > 0 && u[n-1] >= 0xD800 && u[n-1] < 0xDC00 {
		*carry = u[n-1]
		u = u[:n-1]
	}
	return []byte(string(utf16.Decode(u)))
}
