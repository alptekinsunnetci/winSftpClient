// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package termwin

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The test binary is also the terminal window (Start runs os.Executable)
// and the probe that types into it.
func TestMain(m *testing.M) {
	if IsInvocation(os.Args[1:]) {
		os.Exit(RunRelay())
	}
	if pid := os.Getenv("TERMWIN_PROBE"); pid != "" {
		os.Exit(probe(pid, os.Getenv("TERMWIN_PROBE_WAIT")))
	}
	os.Exit(m.Run())
}

func TestFrames(t *testing.T) {
	var buf bytes.Buffer
	big := bytes.Repeat([]byte("ab"), maxFrame) // two frames
	for _, f := range []struct {
		typ byte
		p   []byte
	}{{frameOutput, []byte("merhaba dünya")}, {frameFront, nil}, {frameSize, sizePayload(132, 43)}, {frameOutput, big}} {
		if err := writeFrame(&buf, f.typ, f.p); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"o merhaba dünya", "f ", "s ", "o " + string(big[:maxFrame]), "o " + string(big[maxFrame:])}
	for i, w := range want {
		typ, p, err := readFrame(&buf)
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if typ == frameSize {
			if c, r, ok := parseSize(p); !ok || c != 132 || r != 43 {
				t.Errorf("size = %d %d %v", c, r, ok)
			}
			p = nil
		}
		if got := string(typ) + " " + string(p); got != w {
			t.Errorf("frame %d = %.40q, want %.40q", i, got, w)
		}
	}
	if _, _, err := readFrame(&buf); err == nil {
		t.Error("read past the end")
	}
	// A cut frame is an error, not a short payload.
	writeFrame(&buf, frameOutput, []byte("abc"))
	buf.Truncate(buf.Len() - 1)
	if _, _, err := readFrame(&buf); err == nil {
		t.Error("cut frame accepted")
	}
}

func TestDecodeUTF16(t *testing.T) {
	u := utf16.Encode([]rune("aş😀b"))
	var carry uint16
	var got []byte
	// Split inside the surrogate pair of the emoji.
	for _, part := range [][]uint16{u[:3], u[3:4], u[4:]} {
		got = append(got, decodeUTF16(&carry, part)...)
	}
	if string(got) != "aş😀b" || carry != 0 {
		t.Errorf("got %q, carry %x", got, carry)
	}
}

// TestWindow opens a real console window, shows text in it, types into it
// and resizes it from a probe process attached to its console.
func TestWindow(t *testing.T) {
	w, err := Start("termwin test")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	events := make(chan Event, 100)
	go func() {
		defer close(events)
		for {
			ev, err := w.Next()
			if err != nil {
				return
			}
			events <- ev
		}
	}()
	first := waitEvent(t, events, func(ev Event) bool { return ev.Cols > 0 })
	if first.Cols < 20 || first.Rows < 5 {
		t.Fatalf("first size %dx%d", first.Cols, first.Rows)
	}
	w.Write([]byte("hello \x1b[1;32mgreen\x1b[0m dün"))
	w.Write([]byte("ya\r\n"))
	w.Write([]byte{0xc3}) // "ç" split between two writes
	w.Write([]byte{0xa7, '!', '\r', '\n'})
	w.SetTitle("termwin test 2")

	probeCmd := exec.Command(os.Args[0])
	probeCmd.Env = append(os.Environ(), "TERMWIN_PROBE="+strconv.Itoa(w.Pid()), "TERMWIN_PROBE_WAIT=ç!")
	out, err := probeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("probe: %v\n%s", err, out)
	}
	screen := string(out)
	if !strings.Contains(screen, "hello green dünya") || !strings.Contains(screen, "ç!") {
		t.Errorf("screen:\n%s", screen)
	}
	if !strings.Contains(screen, "TITLE termwin test 2") {
		t.Errorf("title not set:\n%s", screen)
	}

	var typed []byte
	const want = "xğ😀\x03\r\x1b[A"
	resized := false
	deadline := time.After(10 * time.Second)
	for !resized || !bytes.Contains(typed, []byte(want)) {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("window closed")
			}
			typed = append(typed, ev.Input...)
			if ev.Cols == 70 && ev.Rows == 20 {
				resized = true
			}
		case <-deadline:
			t.Fatalf("typed %q (want %q), resized %v", typed, want, resized)
		}
	}

	w.Close()
	select {
	case <-w.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("window still open after Close")
	}
	for range events {
	}
	if _, err := w.Write([]byte("x")); err != ErrClosed {
		t.Errorf("write after close: %v", err)
	}
}

// TestWindowClosedByUser: the window going away ends Next.
func TestWindowClosedByUser(t *testing.T) {
	w, err := Start("termwin test")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Next(); err != nil {
		t.Fatal(err)
	}
	w.cmd.Process.Kill()
	done := make(chan error, 1)
	go func() {
		for {
			if _, err := w.Next(); err != nil {
				done <- err
				return
			}
		}
	}()
	select {
	case err := <-done:
		if err != ErrClosed {
			t.Errorf("Next: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Next still waiting")
	}
}

func waitEvent(t *testing.T, events <-chan Event, ok func(Event) bool) Event {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev, open := <-events:
			if !open {
				t.Fatal("window closed")
			}
			if ok(ev) {
				return ev
			}
		case <-deadline:
			t.Fatal("no event")
		}
	}
}

// ---------------------------------------------------------------- probe

var (
	procFreeConsole                 = kernel32.NewProc("FreeConsole")
	procAttachConsole               = kernel32.NewProc("AttachConsole")
	procReadConsoleOutputCharacterW = kernel32.NewProc("ReadConsoleOutputCharacterW")
	procWriteConsoleInputW          = kernel32.NewProc("WriteConsoleInputW")
	procSetConsoleWindowInfo        = kernel32.NewProc("SetConsoleWindowInfo")
	procGetConsoleTitleW            = kernel32.NewProc("GetConsoleTitleW")
)

type keyRecord struct {
	eventType uint16
	_         uint16
	keyDown   int32
	repeat    uint16
	vk        uint16
	scan      uint16
	char      uint16
	ctrl      uint32
}

// probe attaches to the console of process pid, prints its screen once it
// shows wait, then types keys and resizes the window.
func probe(pid, wait string) int {
	n, _ := strconv.Atoi(pid)
	procFreeConsole.Call()
	if r, _, err := procAttachConsole.Call(uintptr(n)); r == 0 {
		fmt.Println("attach:", err)
		return 1
	}
	open := func(name string) windows.Handle {
		p, _ := windows.UTF16PtrFromString(name)
		h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			fmt.Println(name, err)
			os.Exit(1)
		}
		return h
	}
	in, out := open("CONIN$"), open("CONOUT$")

	screen := ""
	for i := 0; i < 50 && !strings.Contains(screen, wait); i++ {
		time.Sleep(100 * time.Millisecond)
		screen = readScreen(out)
	}
	title := make([]uint16, 256)
	procGetConsoleTitleW.Call(uintptr(unsafe.Pointer(&title[0])), 256)
	fmt.Println(screen)
	fmt.Println("TITLE", windows.UTF16ToString(title))

	var recs []keyRecord
	key := func(vk uint16, char uint16, ctrl uint32) {
		for _, down := range []int32{1, 0} {
			recs = append(recs, keyRecord{eventType: 1, keyDown: down, repeat: 1, vk: vk, char: char, ctrl: ctrl})
		}
	}
	for _, c := range utf16.Encode([]rune("xğ😀")) {
		key(0, c, 0)
	}
	const leftCtrl = 0x0008
	key('C', 3, leftCtrl)
	key(windows.VK_RETURN, '\r', 0)
	key(windows.VK_UP, 0, 0)
	var written uint32
	if r, _, err := procWriteConsoleInputW.Call(uintptr(in), uintptr(unsafe.Pointer(&recs[0])), uintptr(len(recs)),
		uintptr(unsafe.Pointer(&written))); r == 0 {
		fmt.Println("input:", err)
		return 1
	}

	var info windows.ConsoleScreenBufferInfo
	windows.GetConsoleScreenBufferInfo(out, &info)
	rect := windows.SmallRect{Left: 0, Top: info.Window.Top, Right: 69, Bottom: info.Window.Top + 19}
	if r, _, err := procSetConsoleWindowInfo.Call(uintptr(out), 1, uintptr(unsafe.Pointer(&rect))); r == 0 {
		fmt.Println("resize:", err)
		return 1
	}
	return 0
}

func readScreen(out windows.Handle) string {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(out, &info) != nil {
		return ""
	}
	width := int(info.Size.X)
	buf := make([]uint16, width)
	var lines []string
	for y := int16(0); y <= info.CursorPosition.Y; y++ {
		var n uint32
		procReadConsoleOutputCharacterW.Call(uintptr(out), uintptr(unsafe.Pointer(&buf[0])), uintptr(width),
			uintptr(*(*uint32)(unsafe.Pointer(&windows.Coord{X: 0, Y: y}))), uintptr(unsafe.Pointer(&n)))
		lines = append(lines, strings.TrimRight(string(utf16.Decode(buf[:n])), " "))
	}
	return strings.Join(lines, "\n")
}
