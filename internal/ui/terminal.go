// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"sync"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/termwin"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

type termPhase int

const (
	termWaiting  termPhase = iota // the window has not told its size yet
	termStarting                  // the shell is being opened
	termRunning
	termEnded
)

// terminal is a shell of a session in a console window of its own (package
// termwin). The window outlives the shell: when the shell ends the window
// says why, Enter opens a new shell and Esc closes the window. A shell that
// ended with the connection is opened again when the session reconnects.
type terminal struct {
	s      *Session
	n      int // number within the session
	title  string
	win    *termwin.Window
	opened time.Time

	mu         sync.Mutex
	shell      *remote.Shell
	phase      termPhase
	reason     string // why the shell ended
	lost       bool   // the shell ended with the connection
	cols, rows int
	gen        int // counts shells, so an old pump leaves a new shell alone
	closed     bool
}

// terminalTitle is the window title of terminal n of the session.
func (s *Session) terminalTitle(n int) string {
	cfg := s.profile.Config()
	who := cfg.User + "@" + cfg.Host
	if n > 1 {
		return Tf("%s — Terminal %d", who, n)
	}
	return Tf("%s — Terminal", who)
}

// canOpenTerminal reports whether the connection can run a shell.
func (s *Session) canOpenTerminal() bool {
	_, ok := s.remote().(remote.ShellHost)
	return s.state == stConnected && ok
}

// openTerminal opens a new terminal window on this session's connection.
func (s *Session) openTerminal() {
	if s.closed {
		return
	}
	if s.state != stConnected {
		msgBox(s.app.mw, T("Terminal"), T("Terminal açmak için önce bağlanın."), walk.MsgBoxIconInformation)
		return
	}
	if !s.canOpenTerminal() {
		msgBox(s.app.mw, T("Terminal"), T("Terminal yalnızca SFTP ve SSH bağlantılarında açılabilir."), walk.MsgBoxIconInformation)
		return
	}
	s.termSeq++
	t := &terminal{s: s, n: s.termSeq, title: s.terminalTitle(s.termSeq), opened: time.Now()}
	win, err := termwin.Start(t.title)
	if err != nil {
		msgBox(s.app.mw, T("Terminal"), Tf("Terminal penceresi açılamadı: %v", err), walk.MsgBoxIconError)
		return
	}
	t.win = win
	s.terms = append(s.terms, t)
	s.logf(T("Terminal %d açıldı."), t.n)
	s.terminalsChanged()
	go t.run()
}

// run handles what the window reports until it is closed.
func (t *terminal) run() {
	for {
		ev, err := t.win.Next()
		if err != nil {
			break
		}
		if ev.Cols > 0 {
			t.resize(ev.Cols, ev.Rows)
		} else {
			t.input(ev.Input)
		}
	}
	t.stop()
	t.s.app.mw.Synchronize(func() { t.s.removeTerminal(t) })
}

func (t *terminal) resize(cols, rows int) {
	t.mu.Lock()
	first := t.phase == termWaiting
	t.cols, t.rows = cols, rows
	sh := t.shell
	t.mu.Unlock()
	if first {
		t.start()
	} else if sh != nil {
		sh.Resize(cols, rows)
	}
}

func (t *terminal) input(b []byte) {
	t.mu.Lock()
	phase, sh := t.phase, t.shell
	t.mu.Unlock()
	switch phase {
	case termRunning:
		sh.Write(b) // an error ends the shell, which the pump reports
	case termEnded:
		switch string(b) {
		case "\r":
			if t.s.remote() != nil {
				t.start()
			}
		case "\x1b":
			t.win.Close()
		}
	}
}

// start opens a shell; it does network I/O, so never on the UI goroutine.
func (t *terminal) start() {
	t.mu.Lock()
	if t.closed || t.phase == termStarting || t.phase == termRunning {
		t.mu.Unlock()
		return
	}
	t.phase = termStarting
	cols, rows := t.cols, t.rows
	t.mu.Unlock()
	t.changed()

	rfs := t.s.remote()
	host, ok := rfs.(remote.ShellHost)
	if !ok {
		t.ended(T("Bağlı değil."), true)
		return
	}
	sh, err := host.OpenShell(cols, rows)
	if err != nil {
		lost := false
		select {
		case <-rfs.Done():
			lost = true
		default:
		}
		t.ended(Tf("Terminal açılamadı: %v", err), lost)
		return
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		sh.Close()
		return
	}
	t.gen++
	gen := t.gen
	t.shell, t.phase, t.reason, t.lost = sh, termRunning, "", false
	t.mu.Unlock()
	t.changed()
	go t.pump(sh, gen, rfs)
}

// pump shows the shell's output until it ends.
func (t *terminal) pump(sh *remote.Shell, gen int, rfs remote.FS) {
	buf := make([]byte, 32<<10)
	for {
		n, err := sh.Read(buf)
		if n > 0 {
			if _, werr := t.win.Write(buf[:n]); werr != nil {
				sh.Close()
				return
			}
		}
		if err != nil {
			break
		}
	}
	reason, lost := T("Oturum sona erdi."), false
	if code, ok := sh.ExitStatus(); ok {
		if code != 0 {
			reason = Tf("Oturum sona erdi (çıkış kodu %d).", code)
		}
	} else {
		// No exit status: the connection may be going away.
		select {
		case <-rfs.Done():
			reason, lost = T("Bağlantı kesildi."), true
		case <-time.After(500 * time.Millisecond):
		}
	}
	sh.Close()
	t.mu.Lock()
	current := t.gen == gen && !t.closed
	t.mu.Unlock()
	if current {
		t.ended(reason, lost)
	}
}

func (t *terminal) ended(reason string, lost bool) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.phase, t.reason, t.lost, t.shell = termEnded, reason, lost, nil
	t.mu.Unlock()
	hint := T("Yeni bir kabuk için Enter'a, pencereyi kapatmak için Esc'ye basın.")
	if lost {
		hint = T("Bağlantı yeniden kurulunca yeni bir kabuk açılır. Pencereyi kapatmak için Esc'ye basın.")
	}
	t.win.Write([]byte("\x1b[0m\r\n\x1b[90m[" + reason + "]\x1b[0m\r\n" + hint + "\r\n"))
	t.s.logf(T("Terminal %d: %s"), t.n, reason)
	t.changed()
}

// reconnected opens a new shell in a window whose shell ended with the
// connection.
func (t *terminal) reconnected() {
	t.mu.Lock()
	again := t.phase == termEnded && t.lost && !t.closed
	t.mu.Unlock()
	if again {
		go func() { // writing to the window may wait: not on the UI goroutine
			t.win.Write([]byte("\r\n"))
			t.start()
		}()
	}
}

// stop ends the shell and closes the window; safe on the UI goroutine.
func (t *terminal) stop() {
	t.mu.Lock()
	t.closed = true
	sh := t.shell
	t.shell = nil
	t.mu.Unlock()
	if sh != nil {
		go sh.Close() // never block the UI on the network
	}
	t.win.Close()
}

func (t *terminal) changed() {
	t.s.app.mw.Synchronize(t.s.terminalsChanged)
}

// status is the text of the status column and its colour.
func (t *terminal) status() (string, walk.Color) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch t.phase {
	case termRunning:
		return T("Açık"), colGreen
	case termEnded:
		return t.reason, colGray
	}
	return T("Açılıyor…"), colOrange
}

func (t *terminal) running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.phase == termRunning
}

// ---------------------------------------------------------------- session

// runningTerminals counts the terminal windows with a shell.
func (s *Session) runningTerminals() int {
	n := 0
	for _, t := range s.terms {
		if t.running() {
			n++
		}
	}
	return n
}

func (s *Session) removeTerminal(t *terminal) {
	for i, x := range s.terms {
		if x == t {
			s.terms = append(s.terms[:i], s.terms[i+1:]...)
			s.logf(T("Terminal %d kapatıldı."), t.n)
			break
		}
	}
	s.terminalsChanged()
}

// closeTerminals closes every terminal window of the session.
func (s *Session) closeTerminals() {
	for _, t := range s.terms {
		t.stop()
	}
	s.terms = nil
}

// terminalsConnected runs after connecting: windows whose shell ended with
// the connection get a new one, and a terminal session the user connects
// gets its first window.
func (s *Session) terminalsConnected(interactive bool) {
	for _, t := range s.terms {
		t.reconnected()
	}
	if s.isTerminal() && interactive && len(s.terms) == 0 {
		s.openTerminal()
	}
}

// terminalsChanged refreshes everything that shows the terminals.
func (s *Session) terminalsChanged() {
	if s.closed {
		return
	}
	if s.termTV != nil { // the list exists in SSH sessions only
		sel := s.selectedTerminal()
		s.termModel.PublishRowsReset()
		// Keep the selection; select a new terminal.
		if n := len(s.terms); n > s.termRows {
			sel = s.terms[n-1]
		}
		s.termRows = len(s.terms)
		for i, t := range s.terms {
			if t == sel {
				s.termTV.SetCurrentIndex(i)
			}
		}
		s.updateTerminalActions()
	}
	s.updateHeader()
}

func (s *Session) selectedTerminal() *terminal {
	if s.termTV == nil {
		return nil
	}
	if i := s.termTV.CurrentIndex(); i >= 0 && i < len(s.terms) {
		return s.terms[i]
	}
	return nil
}

func (s *Session) frontSelectedTerminal() {
	if t := s.selectedTerminal(); t != nil {
		go t.win.Front() // may wait behind output: not on the UI goroutine
	}
}

func (s *Session) closeSelectedTerminal() {
	if t := s.selectedTerminal(); t != nil {
		t.win.Close() // run removes it once the window is gone
	}
}

func (s *Session) updateTerminalActions() {
	can := s.canOpenTerminal()
	if s.actTerminal != nil {
		s.actTerminal.SetEnabled(can)
	}
	if len(s.termActions) == 3 {
		has := s.selectedTerminal() != nil
		s.termActions[0].SetEnabled(can)
		s.termActions[1].SetEnabled(has)
		s.termActions[2].SetEnabled(has)
	}
}

// terminalCard is the main card of an SSH (terminal only) session.
func (s *Session) terminalCard(card Brush) Widget {
	painter := &termStatusPainter{s: s}
	return Composite{
		Background:    card,
		StretchFactor: 3,
		Layout:        VBox{Margins: Margins{Left: 10, Top: 8, Right: 10, Bottom: 6}, Spacing: 6},
		Children: []Widget{
			s.paneHeader(glyphTerminal, T("Terminaller"), &s.termTB),
			Label{
				Text:      T("Her terminal kendi konsol penceresinde açılır. Pencereyi kapatmak kabuğu da kapatır."),
				TextColor: colSubtle,
			},
			TableView{
				AssignTo:              &s.termTV,
				Model:                 s.termModel,
				LastColumnStretched:   true,
				OnItemActivated:       s.frontSelectedTerminal,
				OnCurrentIndexChanged: s.updateTerminalActions,
				Columns: []TableViewColumn{
					{Title: T("Terminal"), Width: 260},
					{Title: T("Açıldı"), Width: 90},
					{Title: T("Durum"), Width: 300, StyleCell: painter.StyleCell},
				},
				ContextMenuItems: []MenuItem{
					Action{Text: T("Öne getir"), OnTriggered: s.frontSelectedTerminal},
					Action{Text: T("Kapat"), OnTriggered: s.closeSelectedTerminal},
					Separator{},
					Action{Text: T("Yeni terminal\tCtrl+T"), OnTriggered: s.openTerminal},
				},
			},
		},
	}
}

func (s *Session) buildTerminalToolbar() {
	g, dpi := s.app.glyphs, s.app.dpi
	s.termActions = []*walk.Action{
		newToolAction(g, dpi, glyphAdd, colAccent, T("Yeni terminal"), T("Yeni terminal penceresi (Ctrl+T)"), s.openTerminal),
		newToolAction(g, dpi, glyphNewWindow, colText, T("Öne getir"), T("Seçili terminal penceresini öne getir"), s.frontSelectedTerminal),
		newToolAction(g, dpi, glyphCancel, colText, "", T("Seçili terminal penceresini kapat"), s.closeSelectedTerminal),
	}
	addActions(s.termTB, s.termActions...)
}

// termModel lists the terminal windows of a session.
type termModel struct {
	walk.TableModelBase
	s *Session
}

func (m *termModel) RowCount() int { return len(m.s.terms) }

func (m *termModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.s.terms) {
		return ""
	}
	t := m.s.terms[row]
	switch col {
	case 0:
		return t.title
	case 1:
		return t.opened.Format("15:04:05")
	default:
		text, _ := t.status()
		return text
	}
}

type termStatusPainter struct{ s *Session }

func (p *termStatusPainter) StyleCell(style *walk.CellStyle) {
	if row := style.Row(); row >= 0 && row < len(p.s.terms) {
		_, c := p.s.terms[row].status()
		style.TextColor = c
	}
}
