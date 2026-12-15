// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package syncer

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fsEvent is one change below the watched folder. Rel uses "/" separators.
type fsEvent struct {
	Rel    string
	Action uint32 // windows.FILE_ACTION_*
}

// dirWatcher reports changes below a folder (recursively) using
// ReadDirectoryChangesW. Events are buffered until Take is called; C gets a
// signal whenever new ones arrive.
type dirWatcher struct {
	root string
	h    windows.Handle
	stop windows.Handle
	ev   windows.Handle
	ov   *windows.Overlapped
	buf  []byte // heap allocated, so it never moves while the kernel writes to it

	C chan struct{}

	mu        sync.Mutex
	events    []fsEvent
	overflow  bool
	err       error
	done      chan struct{}
	closeOnce sync.Once
}

const watchFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE

func watchDir(root string) (*dirWatcher, error) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		windows.CloseHandle(ev)
		return nil, err
	}
	w := &dirWatcher{
		root: root,
		h:    h,
		ev:   ev,
		stop: stop,
		ov:   &windows.Overlapped{HEvent: ev},
		buf:  make([]byte, 64*1024), // the maximum for network shares
		C:    make(chan struct{}, 1),
		done: make(chan struct{}),
	}
	go w.loop()
	return w, nil
}

func (w *dirWatcher) loop() {
	defer close(w.done)
	for {
		windows.ResetEvent(w.ev)
		err := windows.ReadDirectoryChanges(w.h, &w.buf[0], uint32(len(w.buf)), true, watchFilter, nil, w.ov, 0)
		if err != nil {
			w.fail(err)
			return
		}
		r, err := windows.WaitForMultipleObjects([]windows.Handle{w.ev, w.stop}, false, windows.INFINITE)
		if err != nil || r != windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(w.h, w.ov)
			var n uint32
			windows.GetOverlappedResult(w.h, w.ov, &n, true) // wait until the kernel lets go of buf
			return
		}
		var n uint32
		if err := windows.GetOverlappedResult(w.h, w.ov, &n, false); err != nil {
			if errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
				w.setOverflow()
				continue
			}
			w.fail(err)
			return
		}
		if n == 0 {
			w.setOverflow() // too many changes at once: a rescan is needed
			continue
		}
		w.parse(w.buf[:n])
	}
}

func (w *dirWatcher) parse(b []byte) {
	var evs []fsEvent
	off := 0
	for off+12 <= len(b) {
		info := (*windows.FileNotifyInformation)(unsafe.Pointer(&b[off]))
		nameLen := int(info.FileNameLength) / 2
		if off+12+nameLen*2 > len(b) {
			break
		}
		name := windows.UTF16ToString(unsafe.Slice(&info.FileName, nameLen))
		if info.Action != windows.FILE_ACTION_REMOVED && info.Action != windows.FILE_ACTION_RENAMED_OLD_NAME {
			name = longName(w.root, name)
		}
		evs = append(evs, fsEvent{Rel: filepath.ToSlash(name), Action: info.Action})
		if info.NextEntryOffset == 0 {
			break
		}
		off += int(info.NextEntryOffset)
	}
	w.mu.Lock()
	w.events = append(w.events, evs...)
	w.mu.Unlock()
	w.signal()
}

// longName expands 8.3 short names, which the API reports now and then.
func longName(root, rel string) string {
	if !strings.Contains(rel, "~") {
		return rel
	}
	full := filepath.Join(root, rel)
	p, err := windows.UTF16PtrFromString(full)
	if err != nil {
		return rel
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return rel
	}
	long := windows.UTF16ToString(buf[:n])
	if r, err := filepath.Rel(root, long); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return rel
}

func (w *dirWatcher) setOverflow() {
	w.mu.Lock()
	w.overflow = true
	w.mu.Unlock()
	w.signal()
}

func (w *dirWatcher) fail(err error) {
	w.mu.Lock()
	w.err = err
	w.mu.Unlock()
	w.signal()
}

func (w *dirWatcher) signal() {
	select {
	case w.C <- struct{}{}:
	default:
	}
}

// Take returns and clears the pending events. overflow means some events
// were lost and the whole tree must be rescanned; err means watching stopped.
func (w *dirWatcher) Take() (events []fsEvent, overflow bool, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	events, overflow, err = w.events, w.overflow, w.err
	w.events, w.overflow = nil, false
	return
}

// Close stops watching and waits for the watcher goroutine.
func (w *dirWatcher) Close() {
	w.closeOnce.Do(func() {
		windows.SetEvent(w.stop)
		<-w.done
		windows.CloseHandle(w.h)
		windows.CloseHandle(w.ev)
		windows.CloseHandle(w.stop)
	})
}
