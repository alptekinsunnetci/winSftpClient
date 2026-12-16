// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package termwin

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

var procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")

// Window is a console window started by Start. Next is called from one
// goroutine; the other methods from any.
type Window struct {
	cmd    *exec.Cmd
	to     *os.File // frames to the window
	from   *os.File
	r      *bufio.Reader
	mu     sync.Mutex // serializes frames to the window
	closed atomic.Bool
	exited chan struct{}
}

// Event is what the window reports: typed keys, or its size when that
// changed (the first event is always the size).
type Event struct {
	Input      []byte
	Cols, Rows int
}

// ErrClosed is returned by Next once the window is gone.
var ErrClosed = errors.New("termwin: window closed")

// Start opens a console window with title. The window stays until Close,
// or until the user closes it, after which Next returns ErrClosed.
func Start(title string) (*Window, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	toR, toW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	fromR, fromW, err := os.Pipe()
	if err != nil {
		toR.Close()
		toW.Close()
		return nil, err
	}
	cmd := exec.Command(exe, Flag)
	cmd.Stdin, cmd.Stdout = toR, fromW
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	err = cmd.Start()
	toR.Close()
	fromW.Close()
	if err != nil {
		toW.Close()
		fromR.Close()
		return nil, err
	}
	w := &Window{cmd: cmd, to: toW, from: fromR, r: bufio.NewReaderSize(fromR, 64<<10), exited: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(w.exited)
	}()
	w.SetTitle(title)
	return w, nil
}

// Pid is the process ID of the window.
func (w *Window) Pid() int { return w.cmd.Process.Pid }

// Next waits for the next event.
func (w *Window) Next() (Event, error) {
	for {
		typ, payload, err := readFrame(w.r)
		if err != nil {
			return Event{}, ErrClosed
		}
		switch typ {
		case frameInput:
			return Event{Input: payload}, nil
		case frameSize:
			if cols, rows, ok := parseSize(payload); ok {
				return Event{Cols: cols, Rows: rows}, nil
			}
		}
	}
}

func (w *Window) send(typ byte, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed.Load() {
		return ErrClosed
	}
	if err := writeFrame(w.to, typ, payload); err != nil {
		return ErrClosed
	}
	return nil
}

// Write shows shell output in the window.
func (w *Window) Write(p []byte) (int, error) {
	if err := w.send(frameOutput, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// SetTitle changes the window title.
func (w *Window) SetTitle(title string) error { return w.send(frameTitle, []byte(title)) }

// Front brings the window to the front. Call it while this program is in
// the foreground, e.g. from a click.
func (w *Window) Front() error {
	procAllowSetForegroundWindow.Call(uintptr(w.Pid()))
	return w.send(frameFront, nil)
}

// Close closes the window. It does not wait for the window to go away.
func (w *Window) Close() {
	if w.closed.Swap(true) {
		return
	}
	go func() {
		// The window exits when the pipe ends. Closing it is not done under
		// mu: it also ends a write that waits for the window (a console
		// stops reading while text is selected in it).
		closed := make(chan struct{})
		go func() {
			w.to.Close()
			close(closed)
		}()
		select {
		case <-w.exited:
		case <-time.After(3 * time.Second):
			w.cmd.Process.Kill()
			<-w.exited
		}
		<-closed
		w.from.Close()
	}()
}

// Done is closed when the window process has exited.
func (w *Window) Done() <-chan struct{} { return w.exited }
