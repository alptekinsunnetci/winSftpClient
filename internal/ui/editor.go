// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unsafe"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/textenc"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

// maxEditSize is the largest file the editor opens. The Windows edit
// control gets slow well before its own limit.
const maxEditSize = 10 << 20

// editor is a window editing one remote text file. The file is read into
// memory, decoded with textenc (keeping its encoding, byte order mark and
// line endings) and written back in place, so its permissions stay as they
// were.
type editor struct {
	app  *App
	s    *Session
	path string // remote path

	mw                                 *walk.MainWindow
	te                                 *walk.TextEdit
	encItem, eolItem, posItem, msgItem *walk.StatusBarItem
	actSave                            *walk.Action
	saveEncActs                        map[string]*walk.Action // by encoding ID, "+bom" for UTF-8 with BOM
	eolActs                            map[string]*walk.Action

	orig []byte           // the file as last read or written
	doc  textenc.Document // encoding, BOM and line ending used for saving
	// size and mtime of the remote file when last read or written, to notice
	// changes made by someone else in the meantime.
	size  int64
	mtime time.Time

	busy     bool
	forced   bool // close without asking
	findText string
	replText string
	findCase bool
}

// editSelected opens the selected remote file in an editor window.
func (s *Session) editSelected() {
	c := s.requireConnection()
	if c == nil {
		return
	}
	sel := selectedEntries(s.remoteTV, s.remoteModel)
	if len(sel) != 1 || sel[0].IsDir || sel[0].Kind == kindParent {
		msgBox(s.app.mw, T("Düzenle"), T("Düzenlemek için sunucudaki bir dosyayı seçin."), walk.MsgBoxIconInformation)
		return
	}
	p := path.Join(s.remoteDir, sel[0].Name)
	for _, e := range s.app.editors {
		if e.s == s && e.path == p {
			e.activate()
			return
		}
	}
	if !sel[0].IsLink && sel[0].Size > maxEditSize {
		msgBox(s.app.mw, T("Düzenle"), Tf("%s düzenlemek için çok büyük (%s). En fazla %s olan dosyalar açılabilir.",
			sel[0].Name, humanize.Size(sel[0].Size), humanize.Size(maxEditSize)), walk.MsgBoxIconInformation)
		return
	}
	s.logf(T("Düzenlemek için açılıyor: %s"), p)
	ctx := s.ctx
	go func() {
		data, fi, err := readRemoteText(ctx, c, p)
		s.app.mw.Synchronize(func() {
			if s.closed {
				return
			}
			if err != nil {
				s.logf(T("Açılamadı: %s: %v"), p, err)
				msgBox(s.app.mw, T("Düzenle"), Tf("%s açılamadı:\n%v", p, err), walk.MsgBoxIconError)
				return
			}
			doc, err := textenc.Detect(data, textenc.Fallback(i18n.Current()))
			if err != nil {
				msgBox(s.app.mw, T("Düzenle"), Tf("%s açılamadı:\n%v", p, err), walk.MsgBoxIconWarning)
				return
			}
			if err := s.app.openEditor(s, p, data, doc, fi); err != nil {
				msgBox(s.app.mw, T("Düzenle"), err.Error(), walk.MsgBoxIconError)
			}
		})
	}()
}

// errTooBig stops a download that grew past maxEditSize.
var errTooBig = i18n.E("dosya düzenlemek için çok büyük")

type cappedBuffer struct{ bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxEditSize {
		return 0, errTooBig
	}
	return b.Buffer.Write(p)
}

func readRemoteText(ctx context.Context, c remote.FS, p string) ([]byte, os.FileInfo, error) {
	fi, err := c.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	if fi.IsDir() {
		return nil, nil, errors.New(T("bu bir klasör"))
	}
	if fi.Size() > maxEditSize {
		return nil, nil, errTooBig
	}
	var buf cappedBuffer
	if err := c.Download(ctx, p, &buf); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), fi, nil
}

func (a *App) openEditor(s *Session, p string, data []byte, doc textenc.Document, fi os.FileInfo) error {
	e := &editor{app: a, s: s, path: p, orig: data, doc: doc, size: fi.Size(), mtime: fi.ModTime(),
		saveEncActs: map[string]*walk.Action{}, eolActs: map[string]*walk.Action{}}
	if e.doc.EOL == "" {
		e.doc.EOL = defaultEOL(p)
	}
	if err := e.create(); err != nil {
		return err
	}
	a.editors = append(a.editors, e)
	e.load(doc)
	e.mw.Show()
	e.te.SetFocus()
	s.logf(T("Düzenleniyor: %s (%s, %s)"), p, encodingLabel(doc), humanize.Size(int64(len(data))))
	return nil
}

// defaultEOL is used for files without any line break yet: CRLF for
// Windows-flavoured files (ASP, batch, PowerShell...), LF otherwise.
func defaultEOL(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".asp", ".aspx", ".ascx", ".asax", ".ashx", ".asmx", ".config", ".cs", ".vb", ".bat", ".cmd", ".ps1", ".psm1", ".reg", ".ini", ".sln", ".csproj", ".vbs":
		return textenc.CRLF
	}
	return textenc.LF
}

func encodingLabel(doc textenc.Document) string {
	enc, _ := textenc.Lookup(doc.Encoding)
	label := enc.Display()
	if doc.BOM {
		label += " " + T("(BOM)")
	}
	return label
}

func eolLabel(eol string) string {
	switch eol {
	case textenc.CRLF:
		return "Windows (CRLF)"
	case textenc.CR:
		return T("Eski Mac (CR)")
	}
	return "Unix (LF)"
}

func (e *editor) create() error {
	ctrl := walk.ModControl
	var reopenItems, saveItems, eolItems []MenuItem
	reopenActs := make([]*walk.Action, len(textenc.Encodings))
	for i, enc := range textenc.Encodings {
		id := enc.ID
		if i == 3 { // Unicode above, code pages below
			reopenItems = append(reopenItems, Separator{})
		}
		reopenItems = append(reopenItems, Action{AssignTo: &reopenActs[i], Text: enc.Display(), OnTriggered: func() { e.reopenAs(id) }})
	}
	saveChoices := []struct {
		key, id string
		bom     bool
	}{{"utf-8", textenc.UTF8, false}, {"utf-8+bom", textenc.UTF8, true}, {"utf-16le", textenc.UTF16LE, true}, {"utf-16be", textenc.UTF16BE, true}}
	for _, enc := range textenc.Encodings[3:] {
		saveChoices = append(saveChoices, struct {
			key, id string
			bom     bool
		}{enc.ID, enc.ID, false})
	}
	saveActs := make([]*walk.Action, len(saveChoices))
	for i, ch := range saveChoices {
		ch := ch
		enc, _ := textenc.Lookup(ch.id)
		text := enc.Display()
		if ch.bom {
			text += " " + T("(BOM)")
		}
		if i == 4 {
			saveItems = append(saveItems, Separator{})
		}
		saveItems = append(saveItems, Action{AssignTo: &saveActs[i], Text: text, Checkable: true, OnTriggered: func() { e.convertTo(ch.id, ch.bom) }})
	}
	eols := []string{textenc.CRLF, textenc.LF, textenc.CR}
	eolActs := make([]*walk.Action, len(eols))
	for i, eol := range eols {
		eol := eol
		eolItems = append(eolItems, Action{AssignTo: &eolActs[i], Text: eolLabel(eol), Checkable: true, OnTriggered: func() { e.setEOL(eol) }})
	}

	var actReload, actFind, actFindNext, actGoto *walk.Action
	err := MainWindow{
		AssignTo: &e.mw,
		Title:    e.title(),
		Font:     uiFont,
		Size:     Size{Width: 1000, Height: 720},
		MinSize:  Size{Width: 480, Height: 320},
		Layout:   VBox{MarginsZero: true, SpacingZero: true},
		MenuItems: []MenuItem{
			Menu{
				Text: T("&Dosya"),
				Items: []MenuItem{
					Action{AssignTo: &e.actSave, Text: T("&Kaydet"), Shortcut: Shortcut{Modifiers: ctrl, Key: walk.KeyS}, OnTriggered: func() { e.save(nil) }},
					Action{AssignTo: &actReload, Text: T("Sunucudan &yeniden yükle"), Shortcut: Shortcut{Modifiers: ctrl, Key: walk.KeyR}, OnTriggered: e.reload},
					Separator{},
					Action{Text: T("Yolu kopyala"), OnTriggered: func() { walk.Clipboard().SetText(e.path) }},
					Separator{},
					Action{Text: T("&Kapat"), OnTriggered: func() { e.mw.Close() }},
				},
			},
			Menu{
				Text: T("Dü&zen"),
				Items: []MenuItem{
					Action{Text: T("&Geri al") + "\tCtrl+Z", OnTriggered: func() { e.te.SendMessage(win.EM_UNDO, 0, 0) }},
					Separator{},
					Action{Text: T("&Tümünü seç") + "\tCtrl+A", OnTriggered: func() { e.te.SetTextSelection(0, -1) }},
					Separator{},
					Action{AssignTo: &actFind, Text: T("&Bul / değiştir..."), Shortcut: Shortcut{Modifiers: ctrl, Key: walk.KeyF}, OnTriggered: e.find},
					Action{AssignTo: &actFindNext, Text: T("&Sonrakini bul"), Shortcut: Shortcut{Key: walk.KeyF3}, OnTriggered: func() { e.findNext(true) }},
					Action{AssignTo: &actGoto, Text: T("Satıra &git..."), Shortcut: Shortcut{Modifiers: ctrl, Key: walk.KeyG}, OnTriggered: e.gotoLine},
				},
			},
			Menu{
				Text: T("K&odlama"),
				Items: []MenuItem{
					Menu{Text: T("Farklı kodlamayla &yeniden aç"), Items: reopenItems},
					Menu{Text: T("Kaydederken kullanılacak &kodlama"), Items: saveItems},
					Menu{Text: T("&Satır sonu"), Items: eolItems},
				},
			},
		},
		StatusBarItems: []StatusBarItem{
			{AssignTo: &e.encItem, Width: 210},
			{AssignTo: &e.eolItem, Width: 120},
			{AssignTo: &e.posItem, Width: 150},
			{AssignTo: &e.msgItem, Width: 600},
		},
		Children: []Widget{
			TextEdit{
				AssignTo: &e.te,
				Font:     Font{Family: "Consolas", PointSize: 10},
				VScroll:  true,
				HScroll:  true,
			},
		},
	}.Create()
	if err != nil {
		return err
	}
	for i, ch := range saveChoices {
		e.saveEncActs[ch.key] = saveActs[i]
	}
	for i, eol := range eols {
		e.eolActs[eol] = eolActs[i]
	}
	// The main window's message loop serves this window too, but walk
	// matches menu shortcuts through one global table; registering them on
	// the window itself keeps Ctrl+S working in every open editor.
	for _, a := range []*walk.Action{e.actSave, actReload, actFind, actFindNext, actGoto} {
		e.mw.ShortcutActions().Add(a)
	}
	if e.app.appIcon != nil {
		e.mw.SetIcon(e.app.appIcon)
	}
	e.te.SendMessage(win.EM_LIMITTEXT, 0x7FFFFFFE, 0)
	e.te.TextChanged().Attach(e.updateTitle)
	e.te.KeyUp().Attach(func(walk.Key) { e.updatePos() })
	e.te.MouseUp().Attach(func(x, y int, b walk.MouseButton) { e.updatePos() })
	e.mw.Closing().Attach(e.onClosing)
	e.mw.Disposing().Attach(func() { e.app.removeEditor(e) })

	// Open near the main window.
	if b := e.app.mw.BoundsPixels(); b.Width > 0 {
		dpi := e.mw.DPI()
		w, h := 1000*dpi/96, 720*dpi/96
		e.mw.SetBoundsPixels(walk.Rectangle{X: b.X + (b.Width-w)/2 + 30*len(e.app.editors)%150, Y: b.Y + (b.Height-h)/2 + 30*len(e.app.editors)%150, Width: w, Height: h})
	}
	return nil
}

func (e *editor) name() string { return path.Base(e.path) }

func (e *editor) dirty() bool {
	return e.te != nil && e.te.SendMessage(win.EM_GETMODIFY, 0, 0) != 0
}

func (e *editor) setDirty(v bool) {
	flag := uintptr(0)
	if v {
		flag = 1
	}
	e.te.SendMessage(win.EM_SETMODIFY, flag, 0)
	e.updateTitle()
}

func (e *editor) title() string {
	t := e.name() + " — " + e.s.profile.Host + ":" + path.Dir(e.path) + " — " + appinfo.Name
	if e.te != nil && e.dirty() {
		t = "● " + t
	}
	return t
}

func (e *editor) updateTitle() {
	if e.mw == nil || e.mw.IsDisposed() {
		return
	}
	e.mw.SetTitle(e.title())
	e.actSave.SetEnabled(!e.busy)
}

// load puts doc into the edit control.
func (e *editor) load(doc textenc.Document) {
	eol := e.doc.EOL
	e.doc = doc
	if e.doc.EOL == "" {
		e.doc.EOL = eol
	}
	e.te.SetText(strings.ReplaceAll(doc.Text, "\n", "\r\n"))
	e.te.SetTextSelection(0, 0)
	e.te.SendMessage(win.EM_SCROLLCARET, 0, 0)
	e.setDirty(false)
	e.updateFormat()
	e.updatePos()
	switch {
	case doc.MixedEOL:
		e.setMessage(Tf("Dosyada karışık satır sonları var; kaydederken tümü %s olacak.", eolLabel(e.doc.EOL)))
	case !doc.Lossless:
		e.setMessage(T("Dikkat: dosya bu kodlamayla birebir okunamadı. Kaydetmeden önce doğru kodlamayla yeniden açın."))
	default:
		e.setMessage("")
	}
}

func (e *editor) updateFormat() {
	e.encItem.SetText(" " + encodingLabel(e.doc))
	e.eolItem.SetText(" " + eolLabel(e.doc.EOL))
	key := e.doc.Encoding
	if key == textenc.UTF8 && e.doc.BOM {
		key = "utf-8+bom"
	}
	for k, a := range e.saveEncActs {
		a.SetChecked(k == key)
	}
	for k, a := range e.eolActs {
		a.SetChecked(k == e.doc.EOL)
	}
}

func (e *editor) setMessage(msg string) {
	e.msgItem.SetText(" " + msg)
}

func (e *editor) updatePos() {
	var start, end uint32
	e.te.SendMessage(win.EM_GETSEL, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end)))
	line := e.te.SendMessage(win.EM_LINEFROMCHAR, uintptr(end), 0)
	lineStart := e.te.SendMessage(win.EM_LINEINDEX, line, 0)
	e.posItem.SetText(" " + Tf("Satır %d, Sütun %d", line+1, uintptr(end)-lineStart+1))
}

func (e *editor) activate() {
	if win.IsIconic(e.mw.Handle()) {
		win.ShowWindow(e.mw.Handle(), win.SW_RESTORE)
	}
	win.SetForegroundWindow(e.mw.Handle())
	e.te.SetFocus()
}

func (e *editor) setBusy(busy bool, msg string) {
	e.busy = busy
	e.te.SetReadOnly(busy)
	e.setMessage(msg)
	e.updateTitle()
}

func (e *editor) onClosing(canceled *bool, reason walk.CloseReason) {
	if e.forced {
		return
	}
	if e.busy {
		*canceled = true
		e.setMessage(T("Lütfen kaydetmenin bitmesini bekleyin."))
		return
	}
	if !e.dirty() {
		return
	}
	switch msgBox(e.mw, appinfo.Name, Tf("%s dosyasındaki değişiklikler sunucuya kaydedilsin mi?", e.name()),
		walk.MsgBoxYesNoCancel|walk.MsgBoxIconQuestion) {
	case win.IDYES:
		*canceled = true
		e.save(func() { e.forceClose() })
	case win.IDNO:
	default:
		*canceled = true
	}
}

// forceClose closes the window without asking about unsaved changes.
func (e *editor) forceClose() {
	if e.mw == nil || e.mw.IsDisposed() {
		return
	}
	e.forced = true
	e.mw.Close()
}

func (a *App) removeEditor(e *editor) {
	for i, x := range a.editors {
		if x == e {
			a.editors = append(a.editors[:i], a.editors[i+1:]...)
			return
		}
	}
}

// dirtyEditors lists the editors with unsaved changes, for s or (s == nil) all.
func (a *App) dirtyEditors(s *Session) []*editor {
	var out []*editor
	for _, e := range a.editors {
		if (s == nil || e.s == s) && e.dirty() {
			out = append(out, e)
		}
	}
	return out
}

// closeEditors closes the editors of s (or all) without asking.
func (a *App) closeEditors(s *Session) {
	for _, e := range append([]*editor(nil), a.editors...) {
		if s == nil || e.s == s {
			e.forceClose()
		}
	}
}

// ---------------------------------------------------------------- saving

// save writes the text back to the server. then runs after a successful save.
func (e *editor) save(then func()) {
	if e.busy {
		return
	}
	c := e.s.remote()
	if c == nil {
		msgBox(e.mw, T("Kaydedilemedi"), T("Sunucu bağlantısı yok. Oturum yeniden bağlandığında tekrar kaydedin; değişiklikleriniz bu pencerede duruyor."), walk.MsgBoxIconWarning)
		return
	}
	doc := e.doc
	doc.Text = e.te.Text()
	data, err := doc.Encode()
	if err != nil {
		var ue *textenc.UnencodableError
		if errors.As(err, &ue) {
			e.selectLineCol(ue.Line, ue.Column)
		}
		msgBox(e.mw, T("Kaydedilemedi"), err.Error(), walk.MsgBoxIconWarning)
		return
	}
	e.setBusy(true, T("Kaydediliyor…"))
	wantSize, wantTime := e.size, e.mtime
	ctx := e.s.ctx
	go func() {
		// Someone else may have changed the file since it was opened.
		fi, statErr := c.Stat(e.path)
		var question string
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			question = Tf("%s sunucuda artık yok (silinmiş ya da taşınmış olabilir). Yeniden oluşturulsun mu?", e.path)
		case statErr == nil && (fi.Size() != wantSize || (!wantTime.IsZero() && !fi.ModTime().Equal(wantTime))):
			question = Tf("%s siz açtıktan sonra sunucuda değiştirilmiş (%s, %s).\n\nÜzerine yazılırsa o değişiklikler kaybolur. Yine de kaydedilsin mi?",
				e.path, humanize.Time(fi.ModTime()), humanize.Size(fi.Size()))
		}
		if question != "" {
			ok := false
			e.app.uiCall(func() {
				ok = msgBox(e.mw, T("Kaydet"), question, walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) == win.IDYES
			})
			if !ok {
				e.app.mw.Synchronize(func() { e.setBusy(false, T("Kaydetme iptal edildi.")) })
				return
			}
		}
		err := c.Upload(ctx, e.path, bytes.NewReader(data), int64(len(data)))
		var after os.FileInfo
		if err == nil {
			after, _ = c.Stat(e.path)
		}
		e.app.mw.Synchronize(func() {
			if e.mw.IsDisposed() {
				return
			}
			if err != nil {
				e.setBusy(false, T("Kaydedilemedi."))
				e.s.logf(T("Kaydedilemedi: %s: %v"), e.path, err)
				msgBox(e.mw, T("Kaydedilemedi"), Tf("%s kaydedilemedi:\n%v\n\nDeğişiklikleriniz bu pencerede duruyor; yeniden deneyebilirsiniz.", e.path, err), walk.MsgBoxIconError)
				return
			}
			e.orig = data
			e.size, e.mtime = int64(len(data)), time.Time{}
			if after != nil {
				e.size, e.mtime = after.Size(), after.ModTime()
			}
			// Text typed while saving is not in data; the control was read-only.
			e.setDirty(false)
			e.setBusy(false, Tf("Kaydedildi: %s", time.Now().Format("15:04:05")))
			e.s.logf(T("Kaydedildi: %s (%s, %s)"), e.path, encodingLabel(e.doc), humanize.Size(int64(len(data))))
			e.s.refreshRemoteIfShowing(path.Dir(e.path), path.Base(e.path))
			if then != nil {
				then()
			}
		})
	}()
}

// reload reads the file from the server again.
func (e *editor) reload() {
	if e.busy {
		return
	}
	if e.dirty() && msgBox(e.mw, T("Yeniden yükle"), T("Kaydedilmemiş değişiklikler kaybolacak. Dosya sunucudan yeniden yüklensin mi?"),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		return
	}
	c := e.s.remote()
	if c == nil {
		msgBox(e.mw, T("Yeniden yükle"), T("Sunucu bağlantısı yok."), walk.MsgBoxIconWarning)
		return
	}
	e.setBusy(true, T("Yükleniyor…"))
	ctx := e.s.ctx
	go func() {
		data, fi, err := readRemoteText(ctx, c, e.path)
		e.app.mw.Synchronize(func() {
			if e.mw.IsDisposed() {
				return
			}
			if err != nil {
				e.setBusy(false, "")
				msgBox(e.mw, T("Yeniden yükle"), Tf("%s açılamadı:\n%v", e.path, err), walk.MsgBoxIconError)
				return
			}
			// Keep a manually chosen encoding if it still decodes cleanly.
			doc, derr := textenc.DecodeAs(data, e.doc.Encoding)
			if derr != nil || !doc.Lossless {
				doc, derr = textenc.Detect(data, textenc.Fallback(i18n.Current()))
			}
			e.setBusy(false, "")
			if derr != nil {
				msgBox(e.mw, T("Yeniden yükle"), derr.Error(), walk.MsgBoxIconWarning)
				return
			}
			e.orig, e.size, e.mtime = data, fi.Size(), fi.ModTime()
			e.load(doc)
		})
	}()
}

// reopenAs decodes the original bytes again with another encoding, for
// files whose encoding was guessed wrong.
func (e *editor) reopenAs(id string) {
	if e.busy {
		return
	}
	if e.dirty() && msgBox(e.mw, T("Farklı kodlamayla yeniden aç"), T("Kaydedilmemiş değişiklikler kaybolacak. Devam edilsin mi?"),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		return
	}
	doc, err := textenc.DecodeAs(e.orig, id)
	if err != nil {
		msgBox(e.mw, T("Farklı kodlamayla yeniden aç"), err.Error(), walk.MsgBoxIconWarning)
		return
	}
	e.load(doc)
}

// convertTo changes the encoding the next save writes.
func (e *editor) convertTo(id string, bom bool) {
	if e.doc.Encoding == id && e.doc.BOM == bom {
		e.updateFormat()
		return
	}
	e.doc.Encoding, e.doc.BOM = id, bom
	e.updateFormat()
	e.setDirty(true)
	e.setMessage(Tf("Kaydedince dosya %s olarak yazılacak.", encodingLabel(e.doc)))
}

func (e *editor) setEOL(eol string) {
	if e.doc.EOL == eol {
		e.updateFormat()
		return
	}
	e.doc.EOL = eol
	e.updateFormat()
	e.setDirty(true)
	e.setMessage(Tf("Kaydedince satır sonları %s olacak.", eolLabel(eol)))
}

// ---------------------------------------------------------------- find

// fold lower-cases r for case-insensitive search, with the Turkish dotted
// and dotless i rules when the UI is Turkish or Azerbaijani.
func fold(r rune) rune {
	switch i18n.Current() {
	case "tr", "az":
		return unicode.TurkishCase.ToLower(r)
	}
	return unicode.ToLower(r)
}

// utf16Len is the length of rs in UTF-16 units, the edit control's positions.
func utf16Len(rs []rune) int {
	n := 0
	for _, r := range rs {
		n += utf16.RuneLen(r)
	}
	return n
}

// indexRunes finds needle in hay starting at rune index from; -1 if absent.
func indexRunes(hay, needle []rune, from int, matchCase bool) int {
	if len(needle) == 0 {
		return -1
	}
	eq := func(a, b rune) bool {
		if matchCase {
			return a == b
		}
		return a == b || fold(a) == fold(b)
	}
outer:
	for i := max(from, 0); i+len(needle) <= len(hay); i++ {
		for j, r := range needle {
			if !eq(hay[i+j], r) {
				continue outer
			}
		}
		return i
	}
	return -1
}

// runeIndexAt converts a UTF-16 position of the edit control to a rune index.
func runeIndexAt(rs []rune, pos int) int {
	n := 0
	for i, r := range rs {
		if n >= pos {
			return i
		}
		n += utf16.RuneLen(r)
	}
	return len(rs)
}

func (e *editor) find() {
	if sel := e.selectedText(); sel != "" && !strings.ContainsAny(sel, "\r\n") {
		e.findText = sel
	}
	var dlg *walk.Dialog
	var findLE, replLE *walk.LineEdit
	var caseCB *walk.CheckBox
	var findPB, closePB *walk.PushButton
	read := func() {
		e.findText, e.replText, e.findCase = findLE.Text(), replLE.Text(), caseCB.Checked()
	}
	err := Dialog{
		AssignTo:      &dlg,
		Title:         T("Bul / değiştir"),
		Font:          uiFont,
		DefaultButton: &findPB,
		CancelButton:  &closePB,
		MinSize:       Size{Width: 460},
		Layout:        Grid{Columns: 2},
		Children: []Widget{
			Label{Text: T("Aranan:")},
			LineEdit{AssignTo: &findLE, Text: e.findText},
			Label{Text: T("Yeni metin:")},
			LineEdit{AssignTo: &replLE, Text: e.replText},
			Label{},
			CheckBox{AssignTo: &caseCB, Text: T("Büyük/küçük harf duyarlı"), Checked: e.findCase},
			Label{},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					PushButton{AssignTo: &findPB, Text: T("Sonrakini bul"), OnClicked: func() {
						read()
						dlg.Accept()
					}},
					PushButton{Text: T("Tümünü değiştir"), OnClicked: func() {
						read()
						dlg.Close(cmdReplaceAll)
					}},
					PushButton{AssignTo: &closePB, Text: T("Kapat"), OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(e.mw)
	if err != nil {
		return
	}
	inheritIcon(dlg, e.mw)
	findLE.SetFocus()
	findLE.SetTextSelection(0, -1)
	switch dlg.Run() {
	case walk.DlgCmdOK:
		e.findNext(true)
	case cmdReplaceAll:
		e.replaceAll()
	}
}

// cmdReplaceAll is the find dialog's result for "replace all".
const cmdReplaceAll = 100

func (e *editor) selectedText() string {
	start, end := e.te.TextSelection()
	if start == end {
		return ""
	}
	rs := []rune(e.te.Text())
	a, b := runeIndexAt(rs, start), runeIndexAt(rs, end)
	return string(rs[a:b])
}

// findNext selects the next match after the selection, wrapping at the end.
func (e *editor) findNext(showDialogIfEmpty bool) {
	if e.findText == "" {
		if showDialogIfEmpty {
			e.find()
		}
		return
	}
	text := []rune(e.te.Text())
	needle := []rune(strings.ReplaceAll(e.findText, "\n", "\r\n"))
	_, end := e.te.TextSelection()
	from := runeIndexAt(text, end)
	i := indexRunes(text, needle, from, e.findCase)
	wrapped := false
	if i < 0 {
		i = indexRunes(text, needle, 0, e.findCase)
		wrapped = true
	}
	if i < 0 {
		e.setMessage(Tf("Bulunamadı: %s", e.findText))
		return
	}
	start := utf16Len(text[:i])
	e.te.SetTextSelection(start, start+utf16Len(needle))
	e.te.SendMessage(win.EM_SCROLLCARET, 0, 0)
	e.te.SetFocus()
	e.updatePos()
	if wrapped {
		e.setMessage(T("Arama baştan sürdürüldü."))
	} else {
		e.setMessage("")
	}
}

func (e *editor) replaceAll() {
	if e.findText == "" {
		return
	}
	text := []rune(e.te.Text())
	needle := []rune(strings.ReplaceAll(e.findText, "\n", "\r\n"))
	repl := []rune(strings.ReplaceAll(e.replText, "\n", "\r\n"))
	var out []rune
	n, last := 0, 0
	for i := indexRunes(text, needle, 0, e.findCase); i >= 0; i = indexRunes(text, needle, last, e.findCase) {
		out = append(out, text[last:i]...)
		out = append(out, repl...)
		last = i + len(needle)
		n++
	}
	if n == 0 {
		e.setMessage(Tf("Bulunamadı: %s", e.findText))
		return
	}
	out = append(out, text[last:]...)
	// Replace through the selection so Ctrl+Z can undo it.
	e.te.SetTextSelection(0, -1)
	s16 := utf16.Encode(append(out, 0))
	e.te.SendMessage(win.EM_REPLACESEL, 1, uintptr(unsafe.Pointer(&s16[0])))
	e.te.SetTextSelection(0, 0)
	e.updatePos()
	e.setMessage(Tf("%d eşleşme değiştirildi.", n))
}

func (e *editor) gotoLine() {
	lines := int(e.te.SendMessage(win.EM_GETLINECOUNT, 0, 0))
	text, ok := askText(e.mw, T("Satıra git"), Tf("Satır numarası (1 - %d):", lines), "", false)
	if !ok {
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 1 {
		return
	}
	e.selectLineCol(min(n, lines), 1)
}

// selectLineCol moves the caret to a 1-based line and column (in characters).
func (e *editor) selectLineCol(line, col int) {
	start := int(e.te.SendMessage(win.EM_LINEINDEX, uintptr(line-1), 0))
	if start < 0 {
		return
	}
	length := int(e.te.SendMessage(win.EM_LINELENGTH, uintptr(start), 0))
	pos := start + min(max(col-1, 0), length)
	sel := pos
	if col > 1 && pos < start+length {
		sel = pos + 1
	}
	e.te.SetTextSelection(pos, sel)
	e.te.SendMessage(win.EM_SCROLLCARET, 0, 0)
	e.te.SetFocus()
	e.updatePos()
}
