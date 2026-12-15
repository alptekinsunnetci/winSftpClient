// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/transfer"
	"github.com/lxn/walk"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// ---------------------------------------------------------------- local pane

func (s *Session) navigateLocal(dir, selectName string) {
	s.localSeq++
	seq := s.localSeq
	go func() {
		items, real, err := listLocal(dir)
		s.app.mw.Synchronize(func() {
			if s.closed || seq != s.localSeq {
				return
			}
			if err != nil {
				s.localPathLE.SetText(s.localDir)
				s.logf(T("Yerel klasör açılamadı: %v"), err)
				msgBox(s.app.mw, T("Klasör açılamadı"), err.Error(), walk.MsgBoxIconWarning)
				return
			}
			s.localDir = real
			s.localPathLE.SetText(real)
			s.localModel.setItems(items)
			selectRow(s.localTV, s.localModel, selectName)
			if real == "" {
				s.localInfo.SetText(Tf("%d sürücü", len(items)))
			} else {
				d, f, size := s.localModel.counts()
				s.localInfo.SetText(Tf("%d klasör, %d dosya (%s)", d, f, humanize.Size(size)))
			}
		})
	}()
}

func listLocal(dir string) ([]fileEntry, string, error) {
	if dir == "" {
		return listDrives(), "", nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	if len(abs) == 2 && abs[1] == ':' {
		abs += `\`
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, "", err
	}
	if !st.IsDir() {
		return nil, "", fmt.Errorf(T("%s bir klasör değil"), abs)
	}
	ents, err := os.ReadDir(abs)
	if err != nil {
		return nil, "", err
	}
	items := []fileEntry{{Name: "..", Kind: kindParent}}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if a, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
			const hiddenSystem = windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM
			if a.FileAttributes&hiddenSystem == hiddenSystem {
				continue // OS-protected files, hidden by Explorer too
			}
		}
		fe := fileEntry{Name: e.Name(), Size: info.Size(), ModTime: info.ModTime(), Mode: info.Mode(), IsDir: e.IsDir()}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			fe.IsLink = true
			if t, err := os.Stat(filepath.Join(abs, e.Name())); err == nil {
				fe.IsDir = t.IsDir()
				fe.Size = t.Size()
			}
		}
		items = append(items, fe)
	}
	return items, abs, nil
}

func listDrives() []fileEntry {
	var items []fileEntry
	mask, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		label := root
		var volName [windows.MAX_PATH + 1]uint16
		p, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(p) != windows.DRIVE_NO_ROOT_DIR {
			if err := windows.GetVolumeInformation(p, &volName[0], uint32(len(volName)), nil, nil, nil, nil, 0); err == nil {
				if v := windows.UTF16ToString(volName[:]); v != "" {
					label = root + "  (" + v + ")"
				}
			}
		}
		items = append(items, fileEntry{Name: root, Label: label, IsDir: true, Kind: kindDrive})
	}
	return items
}

func selectRow(tv *walk.TableView, m *fileModel, name string) {
	if name == "" || len(m.items) == 0 {
		return
	}
	if i := m.indexOf(name); i >= 0 {
		tv.SetCurrentIndex(i)
		tv.EnsureItemVisible(i)
	}
}

func (s *Session) refreshLocal() { s.navigateLocal(s.localDir, s.currentName(s.localTV, s.localModel)) }

func (s *Session) currentName(tv *walk.TableView, m *fileModel) string {
	if i := tv.CurrentIndex(); i >= 0 && i < len(m.items) {
		return m.items[i].Name
	}
	return ""
}

func (s *Session) localUp() {
	if s.localDir == "" {
		return
	}
	parent := filepath.Dir(s.localDir)
	if parent == s.localDir {
		s.navigateLocal("", s.localDir) // drive root → drive list
		return
	}
	s.navigateLocal(parent, filepath.Base(s.localDir))
}

func (s *Session) browseLocal() {
	fd := walk.FileDialog{Title: T("Yerel klasör seçin"), FilePath: s.localDir}
	if ok, _ := fd.ShowBrowseFolder(s.app.mw); ok {
		s.navigateLocal(fd.FilePath, "")
	}
}

func (s *Session) localActivated() {
	i := s.localTV.CurrentIndex()
	if i < 0 || i >= len(s.localModel.items) {
		return
	}
	e := s.localModel.items[i]
	switch {
	case e.Kind == kindParent:
		s.localUp()
	case e.Kind == kindDrive:
		s.navigateLocal(e.Name, "")
	case e.IsDir:
		s.navigateLocal(filepath.Join(s.localDir, e.Name), "")
	default:
		s.uploadSelected()
	}
}

func (s *Session) localKey(key walk.Key) {
	switch key {
	case walk.KeyF5:
		s.refreshLocal()
	case walk.KeyDelete:
		s.localDelete()
	case walk.KeyF2:
		s.localRename()
	case walk.KeyF7:
		s.localMkdir()
	case walk.KeyBack:
		s.localUp()
	}
}

func (s *Session) localSelected() []fileEntry {
	if s.localDir == "" {
		return nil
	}
	return selectedEntries(s.localTV, s.localModel)
}

func (s *Session) localOpen() {
	for _, e := range s.localSelected() {
		shellOpen(s.app.mw, filepath.Join(s.localDir, e.Name), "")
	}
}

func (s *Session) localReveal() {
	sel := s.localSelected()
	if len(sel) == 0 {
		if s.localDir != "" {
			shellOpen(s.app.mw, s.localDir, "")
		}
		return
	}
	shellOpen(s.app.mw, "explorer.exe", `/select,"`+filepath.Join(s.localDir, sel[0].Name)+`"`)
}

func (s *Session) localCopyPath() {
	sel := s.localSelected()
	var paths []string
	for _, e := range sel {
		paths = append(paths, filepath.Join(s.localDir, e.Name))
	}
	if len(paths) == 0 {
		paths = []string{s.localDir}
	}
	walk.Clipboard().SetText(strings.Join(paths, "\r\n"))
}

func (s *Session) localMkdir() {
	if s.localDir == "" {
		return
	}
	name, ok := askText(s.app.mw, T("Yeni klasör"), T("Klasör adı:"), "", false)
	if !ok || strings.TrimSpace(name) == "" {
		return
	}
	name = strings.TrimSpace(name)
	if err := os.Mkdir(filepath.Join(s.localDir, name), 0o755); err != nil {
		msgBox(s.app.mw, T("Klasör oluşturulamadı"), err.Error(), walk.MsgBoxIconError)
		return
	}
	s.navigateLocal(s.localDir, name)
}

func (s *Session) localRename() {
	sel := s.localSelected()
	if len(sel) != 1 {
		return
	}
	name, ok := askText(s.app.mw, T("Yeniden adlandır"), T("Yeni ad:"), sel[0].Name, false)
	name = strings.TrimSpace(name)
	if !ok || name == "" || name == sel[0].Name {
		return
	}
	if err := os.Rename(filepath.Join(s.localDir, sel[0].Name), filepath.Join(s.localDir, name)); err != nil {
		msgBox(s.app.mw, T("Yeniden adlandırılamadı"), err.Error(), walk.MsgBoxIconError)
		return
	}
	s.navigateLocal(s.localDir, name)
}

func (s *Session) localDelete() {
	sel := s.localSelected()
	if len(sel) == 0 {
		return
	}
	if msgBox(s.app.mw, T("Sil"), deletePrompt(sel, false), walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) != win.IDYES {
		return
	}
	dir := s.localDir
	go func() {
		for _, e := range sel {
			p := filepath.Join(dir, e.Name)
			var err error
			if e.IsDir && !e.IsLink {
				err = os.RemoveAll(p)
			} else {
				err = os.Remove(p)
			}
			if err != nil {
				s.logf(T("Silinemedi: %s: %v"), p, err)
			} else {
				s.logf(T("Silindi: %s"), p)
			}
		}
		s.app.mw.Synchronize(func() {
			if !s.closed && s.localDir == dir {
				s.refreshLocal()
			}
		})
	}()
}

// deletePrompt asks whether sel is to be deleted from the server (onServer)
// or from this computer.
func deletePrompt(sel []fileEntry, onServer bool) string {
	if len(sel) == 1 {
		name := sel[0].Name
		switch {
		case sel[0].IsDir && onServer:
			return Tf("\"%s\" klasörü (içindekilerle birlikte) sunucudan kalıcı olarak silinsin mi?", name)
		case sel[0].IsDir:
			return Tf("\"%s\" klasörü (içindekilerle birlikte) bilgisayardan kalıcı olarak silinsin mi?", name)
		case onServer:
			return Tf("\"%s\" dosyası sunucudan kalıcı olarak silinsin mi?", name)
		default:
			return Tf("\"%s\" dosyası bilgisayardan kalıcı olarak silinsin mi?", name)
		}
	}
	if onServer {
		return Tf("Seçilen %d öğe sunucudan kalıcı olarak silinsin mi? Klasörler içindekilerle birlikte silinir.", len(sel))
	}
	return Tf("Seçilen %d öğe bilgisayardan kalıcı olarak silinsin mi? Klasörler içindekilerle birlikte silinir.", len(sel))
}

// ---------------------------------------------------------------- remote pane

func (s *Session) navigateRemote(dir, selectName string) {
	c := s.remote()
	if c == nil {
		return
	}
	s.remoteSeq++
	seq := s.remoteSeq
	s.remoteInfo.SetText(T("Yükleniyor…"))
	go func() {
		items, real, err := listRemote(c, dir)
		s.app.mw.Synchronize(func() {
			if s.closed || seq != s.remoteSeq {
				return
			}
			if err != nil {
				s.remotePathLE.SetText(s.remoteDir)
				s.remoteInfo.SetText("")
				s.logf(T("Uzak klasör açılamadı: %s: %v"), dir, err)
				if s.state == stConnected {
					msgBox(s.app.mw, T("Uzak klasör açılamadı"), dir+"\n\n"+err.Error(), walk.MsgBoxIconWarning)
				}
				return
			}
			s.remoteDir = real
			s.remotePathLE.SetText(real)
			s.remoteModel.setItems(items)
			selectRow(s.remoteTV, s.remoteModel, selectName)
			d, f, size := s.remoteModel.counts()
			s.remoteInfo.SetText(Tf("%d klasör, %d dosya (%s)", d, f, humanize.Size(size)))
		})
	}()
}

func listRemote(c remote.FS, dir string) ([]fileEntry, string, error) {
	if dir == "" {
		dir = "."
	}
	real, err := c.RealPath(dir)
	if err != nil {
		real = path.Clean(dir)
	}
	infos, err := c.ReadDir(real)
	if err != nil {
		return nil, "", err
	}
	var items []fileEntry
	if real != "/" {
		items = append(items, fileEntry{Name: "..", Kind: kindParent})
	}
	for _, fi := range infos {
		e := fileEntry{Name: fi.Name(), Size: fi.Size(), ModTime: fi.ModTime(), Mode: fi.Mode(), IsDir: fi.IsDir()}
		if fi.Mode()&os.ModeSymlink != 0 {
			e.IsLink = true
			if st, err := c.Stat(path.Join(real, fi.Name())); err == nil {
				e.IsDir = st.IsDir()
				if !e.IsDir {
					e.Size = st.Size()
				}
			}
		}
		items = append(items, e)
	}
	return items, real, nil
}

func (s *Session) refreshRemote() {
	if s.remoteDir == "" {
		return
	}
	s.navigateRemote(s.remoteDir, s.currentName(s.remoteTV, s.remoteModel))
}

func (s *Session) remoteUp() {
	if s.remoteDir == "" || s.remoteDir == "/" {
		return
	}
	s.navigateRemote(path.Dir(s.remoteDir), path.Base(s.remoteDir))
}

func (s *Session) remoteActivated() {
	i := s.remoteTV.CurrentIndex()
	if i < 0 || i >= len(s.remoteModel.items) {
		return
	}
	e := s.remoteModel.items[i]
	switch {
	case e.Kind == kindParent:
		s.remoteUp()
	case e.IsDir:
		s.navigateRemote(path.Join(s.remoteDir, e.Name), "")
	default:
		s.downloadSelected()
	}
}

// refreshRemoteIfShowing reloads the remote list if it shows dir, keeping
// the selection (or selecting name).
func (s *Session) refreshRemoteIfShowing(dir, name string) {
	if s.closed || s.remoteDir != dir {
		return
	}
	if sel := selectedEntries(s.remoteTV, s.remoteModel); len(sel) > 0 {
		name = sel[0].Name
	}
	s.navigateRemote(dir, name)
}

func (s *Session) remoteKey(key walk.Key) {
	switch key {
	case walk.KeyF4:
		s.editSelected()
	case walk.KeyF5:
		s.refreshRemote()
	case walk.KeyDelete:
		s.remoteDelete()
	case walk.KeyF2:
		s.remoteRename()
	case walk.KeyF7:
		s.remoteMkdir()
	case walk.KeyBack:
		s.remoteUp()
	}
}

func (s *Session) requireConnection() remote.FS {
	c := s.remote()
	if c == nil || s.remoteDir == "" {
		msgBox(s.app.mw, T("Bağlı değil"), T("Bu işlem için önce sunucuya bağlanın."), walk.MsgBoxIconInformation)
		return nil
	}
	return c
}

func (s *Session) remoteCopyPath() {
	var paths []string
	for _, e := range selectedEntries(s.remoteTV, s.remoteModel) {
		paths = append(paths, path.Join(s.remoteDir, e.Name))
	}
	if len(paths) == 0 && s.remoteDir != "" {
		paths = []string{s.remoteDir}
	}
	if len(paths) > 0 {
		walk.Clipboard().SetText(strings.Join(paths, "\r\n"))
	}
}

// remoteOp runs fn in the background and refreshes the remote pane afterwards.
// failed is the (translated) title shown when fn returns an error.
func (s *Session) remoteOp(failed string, fn func(c remote.FS) error, selectAfter string) {
	c := s.requireConnection()
	if c == nil {
		return
	}
	dir := s.remoteDir
	go func() {
		err := fn(c)
		s.app.mw.Synchronize(func() {
			if s.closed {
				return
			}
			if err != nil {
				s.logf("%s: %v", failed, err)
				msgBox(s.app.mw, failed, err.Error(), walk.MsgBoxIconError)
			}
			if s.remoteDir == dir {
				s.navigateRemote(dir, selectAfter)
			}
		})
	}()
}

func (s *Session) remoteMkdir() {
	if s.requireConnection() == nil {
		return
	}
	name, ok := askText(s.app.mw, T("Yeni uzak klasör"), T("Klasör adı:"), "", false)
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return
	}
	target := path.Join(s.remoteDir, name)
	s.remoteOp(T("Klasör oluşturma başarısız"), func(c remote.FS) error {
		if err := c.Mkdir(target); err != nil {
			return err
		}
		s.logf(T("Uzak klasör oluşturuldu: %s"), target)
		return nil
	}, name)
}

func (s *Session) remoteRename() {
	if s.requireConnection() == nil {
		return
	}
	sel := selectedEntries(s.remoteTV, s.remoteModel)
	if len(sel) != 1 {
		return
	}
	name, ok := askText(s.app.mw, T("Yeniden adlandır"), T("Yeni ad:"), sel[0].Name, false)
	name = strings.TrimSpace(name)
	if !ok || name == "" || name == sel[0].Name {
		return
	}
	from, to := path.Join(s.remoteDir, sel[0].Name), path.Join(s.remoteDir, name)
	s.remoteOp(T("Yeniden adlandırma başarısız"), func(c remote.FS) error {
		if err := c.Rename(from, to); err != nil {
			return err
		}
		s.logf(T("Yeniden adlandırıldı: %s → %s"), from, to)
		return nil
	}, name)
}

func (s *Session) remoteDelete() {
	if s.requireConnection() == nil {
		return
	}
	sel := selectedEntries(s.remoteTV, s.remoteModel)
	if len(sel) == 0 {
		return
	}
	if msgBox(s.app.mw, T("Sil"), deletePrompt(sel, true), walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) != win.IDYES {
		return
	}
	dir := s.remoteDir
	s.remoteOp(T("Silme başarısız"), func(c remote.FS) error {
		var errs []string
		for _, e := range sel {
			p := path.Join(dir, e.Name)
			var err error
			if e.IsDir && !e.IsLink {
				err = remote.RemoveAll(c, p)
			} else {
				err = c.Remove(p)
			}
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", p, err))
			} else {
				s.logf(T("Silindi: %s"), p)
			}
		}
		if len(errs) > 0 {
			return errors.New(strings.Join(errs, "\n"))
		}
		return nil
	}, "")
}

func (s *Session) remoteChmod() {
	if s.requireConnection() == nil {
		return
	}
	sel := selectedEntries(s.remoteTV, s.remoteModel)
	if len(sel) == 0 {
		return
	}
	initial := fmt.Sprintf("%04o", uint32(sel[0].Mode.Perm()))
	text, ok := askText(s.app.mw, T("İzinler"), T("Sekizlik izin değeri (ör. 0644, 0755):"), initial, false)
	if !ok {
		return
	}
	mode, err := strconv.ParseUint(strings.TrimSpace(text), 8, 32)
	if err != nil || mode > 0o7777 {
		msgBox(s.app.mw, T("Geçersiz değer"), T("İzin değeri 0000 ile 7777 arasında sekizlik bir sayı olmalı."), walk.MsgBoxIconWarning)
		return
	}
	dir := s.remoteDir
	s.remoteOp(T("İzin değiştirme başarısız"), func(c remote.FS) error {
		for _, e := range sel {
			p := path.Join(dir, e.Name)
			if err := c.Chmod(p, os.FileMode(mode)); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			s.logf(T("İzinler %04o yapıldı: %s"), mode, p)
		}
		return nil
	}, sel[0].Name)
}

// ---------------------------------------------------------------- transfers

func (s *Session) uploadSelected() {
	sel := s.localSelected()
	if len(sel) == 0 {
		return
	}
	var paths []string
	for _, e := range sel {
		paths = append(paths, filepath.Join(s.localDir, e.Name))
	}
	s.uploadPaths(paths)
}

// uploadPaths queues local files/folders for upload into the current remote folder.
func (s *Session) uploadPaths(paths []string) {
	if s.requireConnection() == nil || len(paths) == 0 {
		return
	}
	var conflicts []string
	for _, p := range paths {
		if e, ok := s.remoteModel.has(filepath.Base(p)); ok && !e.IsDir {
			conflicts = append(conflicts, e.Name)
		}
	}
	skip := map[string]bool{}
	if len(conflicts) > 0 {
		switch overwritePrompt(s.app.mw, conflicts, true) {
		case win.IDCANCEL:
			return
		case win.IDNO:
			for _, n := range conflicts {
				skip[n] = true
			}
		}
	}
	for _, p := range paths {
		name := filepath.Base(p)
		if skip[name] {
			continue
		}
		s.enqueue(transfer.Upload, p, path.Join(s.remoteDir, name))
	}
}

func (s *Session) downloadSelected() {
	if s.requireConnection() == nil {
		return
	}
	if s.localDir == "" {
		msgBox(s.app.mw, T("Yerel klasör seçin"), T("İndirmek için sol tarafta bir klasör açın."), walk.MsgBoxIconInformation)
		return
	}
	sel := selectedEntries(s.remoteTV, s.remoteModel)
	if len(sel) == 0 {
		return
	}
	var conflicts []string
	for _, e := range sel {
		if le, ok := s.localModel.has(transfer.SanitizeWindowsName(e.Name)); ok && !le.IsDir {
			conflicts = append(conflicts, le.Name)
		}
	}
	skip := map[string]bool{}
	if len(conflicts) > 0 {
		switch overwritePrompt(s.app.mw, conflicts, false) {
		case win.IDCANCEL:
			return
		case win.IDNO:
			for _, n := range conflicts {
				skip[n] = true
			}
		}
	}
	for _, e := range sel {
		local := transfer.SanitizeWindowsName(e.Name)
		if skip[local] {
			continue
		}
		s.enqueue(transfer.Download, filepath.Join(s.localDir, local), path.Join(s.remoteDir, e.Name))
	}
}

// overwritePrompt asks whether names, which already exist on the server
// (onServer) or on this computer, are to be overwritten.
func overwritePrompt(owner walk.Form, names []string, onServer bool) int {
	list := names
	more := ""
	if len(list) > 8 {
		more = "\n" + Tf("... ve %d dosya daha", len(list)-8)
		list = list[:8]
	}
	var msg string
	if onServer {
		msg = Tf("Şu dosyalar sunucuda zaten var:\n\n%s%s\n\nÜzerlerine yazılsın mı?\n\nEvet: üzerine yaz    Hayır: bunları atla    İptal: vazgeç",
			strings.Join(list, "\n"), more)
	} else {
		msg = Tf("Şu dosyalar bilgisayarda zaten var:\n\n%s%s\n\nÜzerlerine yazılsın mı?\n\nEvet: üzerine yaz    Hayır: bunları atla    İptal: vazgeç",
			strings.Join(list, "\n"), more)
	}
	return msgBox(owner, T("Dosyalar zaten var"), msg, walk.MsgBoxYesNoCancel|walk.MsgBoxIconQuestion)
}

func (s *Session) enqueue(dir transfer.Direction, local, remote string) *transfer.Job {
	j := transfer.NewJob(s.ctx, atomic.AddInt64(&s.app.nextJobID, 1), dir, local, remote)
	s.xferModel.add(j)
	s.xferTV.EnsureItemVisible(len(s.xferModel.jobs) - 1)
	s.queue.Push(j)
	s.app.updateStatus()
	return j
}

func (s *Session) jobFinished(j *transfer.Job) {
	if s.closed {
		return
	}
	s.xferModel.jobChanged(j)
	state, err := j.State()
	started, finished := j.Times()
	switch state {
	case transfer.JobDone:
		s.logf(T("Tamamlandı: %s (%d dosya, %s, %s)"), j.Name, j.FilesDone.Load(), humanize.Size(j.Total.Load()), humanize.Duration(finished.Sub(started)))
	case transfer.JobFailed:
		s.logf(T("BAŞARISIZ: %s: %v"), j.Name, err)
	case transfer.JobCanceled:
		s.logf(T("İptal edildi: %s"), j.Name)
	}
	// Show the result if the user is looking at the target folder.
	if j.Dir == transfer.Upload && path.Dir(j.Remote) == s.remoteDir {
		s.refreshRemote()
	}
	if j.Dir == transfer.Download && filepath.Dir(j.Local) == s.localDir {
		s.refreshLocal()
	}
	s.app.updateStatus()
}

func (s *Session) selectedJobs() []*transfer.Job {
	var out []*transfer.Job
	for _, i := range s.xferTV.SelectedIndexes() {
		if i >= 0 && i < len(s.xferModel.jobs) {
			out = append(out, s.xferModel.jobs[i])
		}
	}
	return out
}

func (s *Session) cancelSelectedJobs() {
	for _, j := range s.selectedJobs() {
		if j.Active() {
			j.Cancel()
			s.xferModel.jobChanged(j)
		}
	}
	s.app.updateStatus()
}

func (s *Session) cancelAllJobs() {
	for _, j := range s.xferModel.jobs {
		if j.Active() {
			j.Cancel()
		}
	}
	s.xferModel.PublishRowsReset()
	s.app.updateStatus()
}

func (s *Session) retrySelectedJobs() {
	for _, j := range s.selectedJobs() {
		if st, _ := j.State(); st == transfer.JobFailed || st == transfer.JobCanceled {
			s.enqueue(j.Dir, j.Local, j.Remote)
		}
	}
}

func (s *Session) runningJobs() int { return s.xferModel.activeCount() }

// shellOpen opens a file/folder with its default handler.
func shellOpen(owner walk.Form, file, args string) {
	f, _ := syscall.UTF16PtrFromString(file)
	var a *uint16
	if args != "" {
		a, _ = syscall.UTF16PtrFromString(args)
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	var hwnd win.HWND
	if owner != nil {
		hwnd = owner.Handle()
	}
	win.ShellExecute(hwnd, verb, f, a, nil, win.SW_SHOWNORMAL)
}
