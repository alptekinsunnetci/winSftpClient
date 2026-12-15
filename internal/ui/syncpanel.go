// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"os"
	"path"
	"strings"

	"github.com/alptekinsunnetci/winSftpClient/internal/config"
	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/syncer"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

// ---------------------------------------------------------------- table

// syncModel lists the session's sync rules with their live status.
type syncModel struct {
	walk.TableModelBase
	s    *Session
	rows int // row count last published
}

func (m *syncModel) RowCount() int { return len(m.s.profile.SyncRules) }

func (m *syncModel) status(row int) (syncer.Rule, syncer.Status, bool) {
	r := m.s.profile.SyncRules[row]
	sy := m.s.syncers[r.ID]
	if sy == nil {
		return r, syncer.Status{}, false
	}
	return r, sy.Status(), sy.Running()
}

func syncStateText(st syncer.Status, running bool) (string, walk.Color) {
	if !running {
		if st.State == syncer.StateError {
			return T("Hata"), colRed
		}
		return T("Durduruldu"), colGray
	}
	switch st.State {
	case syncer.StateWaiting:
		return T("Bağlantı bekleniyor"), colOrange
	case syncer.StateScanning:
		return T("Karşılaştırılıyor"), colAccent
	case syncer.StateBusy:
		return T("Gönderiliyor"), colAccent
	case syncer.StateIdle:
		if st.Pending > 0 {
			return T("İzleniyor (bekleyen var)"), colOrange
		}
		return T("Güncel · izleniyor"), colGreen
	case syncer.StateError:
		return T("Hata"), colRed
	}
	return T("Başlatılıyor"), colAccent
}

func displayRemote(dir string) string {
	if strings.TrimSpace(dir) == "" || dir == "." {
		return T("(giriş klasörü)")
	}
	return dir
}

func (m *syncModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.s.profile.SyncRules) {
		return ""
	}
	r, st, running := m.status(row)
	switch col {
	case 0:
		text, _ := syncStateText(st, running)
		return text
	case 1:
		return r.LocalDir
	case 2:
		return displayRemote(r.RemoteDir)
	case 3:
		if r.DeleteRemote {
			return T("Sunucuda da silinir")
		}
		return T("Sunucuda kalır")
	case 4:
		if st.LastSync.IsZero() {
			return "—"
		}
		return st.LastSync.Format("15:04:05")
	case 5:
		if st.Files == 0 && st.Deleted == 0 {
			return "—"
		}
		if st.Deleted > 0 {
			return Tf("%d dosya · %s · %d silindi", st.Files, humanize.Size(st.Bytes), st.Deleted)
		}
		return Tf("%d dosya · %s", st.Files, humanize.Size(st.Bytes))
	case 6:
		switch {
		case !running && st.State != syncer.StateError:
			if r.AutoStart {
				return T("Bağlantı açılınca kendiliğinden başlar")
			}
			return T("Başlatmak için \"Başlat\"a tıklayın")
		case st.State == syncer.StateBusy:
			return Tf("Gönderiliyor: %s", st.Detail)
		case st.State == syncer.StateScanning, st.State == syncer.StateError:
			return st.Detail
		case st.State == syncer.StateWaiting:
			return T("Bağlantı kurulunca kaldığı yerden devam eder")
		}
		var parts []string
		if st.Pending > 0 {
			parts = append(parts, Tf("%d öğe yeniden denenecek", st.Pending))
		}
		if st.Errors > 0 {
			parts = append(parts, Tf("%d hata (ayrıntılar Günlük sekmesinde)", st.Errors))
		}
		if !r.AutoStart {
			parts = append(parts, T("elle başlatılır"))
		}
		return strings.Join(parts, " · ")
	}
	return ""
}

func (m *syncModel) reset() {
	m.rows = m.RowCount()
	m.PublishRowsReset()
}

// refresh repaints the live columns.
func (m *syncModel) refresh() {
	if n := m.RowCount(); n != m.rows {
		m.reset()
	} else if n > 0 {
		m.PublishRowsChanged(0, n-1)
	}
}

// syncStatusPainter colours the status column and adds a status dot.
type syncStatusPainter struct{ s *Session }

func (p *syncStatusPainter) StyleCell(style *walk.CellStyle) {
	row := style.Row()
	if row < 0 || row >= len(p.s.profile.SyncRules) {
		return
	}
	_, st, running := p.s.syncModel.status(row)
	_, col := syncStateText(st, running)
	style.TextColor = col
	if img := p.s.app.glyphs.dot(col, p.s.syncTV.DPI()); img != nil {
		style.Image = img
	}
}

// ---------------------------------------------------------------- actions

func (s *Session) runningSyncs() int {
	n := 0
	for _, sy := range s.syncers {
		if sy.Running() {
			n++
		}
	}
	return n
}

func (s *Session) selectedRule() int {
	if s.syncTV == nil {
		return -1
	}
	i := s.syncTV.CurrentIndex()
	if i < 0 || i >= len(s.profile.SyncRules) {
		return -1
	}
	return i
}

func (s *Session) updateSyncActions() {
	if len(s.syncActions) < 7 {
		return
	}
	i := s.selectedRule()
	has := i >= 0
	running := false
	if has {
		if sy := s.syncers[s.profile.SyncRules[i].ID]; sy != nil {
			running = sy.Running()
		}
	}
	s.syncActions[1].SetEnabled(has)
	s.syncActions[2].SetEnabled(has)
	s.syncActions[4].SetEnabled(has && !running)
	s.syncActions[5].SetEnabled(has && running)
	s.syncActions[6].SetEnabled(has)
	s.syncHint.SetVisible(len(s.profile.SyncRules) == 0)
}

func (s *Session) startAutoSyncs() {
	for _, r := range s.profile.SyncRules {
		if r.AutoStart {
			s.startSync(r, true)
		}
	}
}

// startSync runs rule r; quiet reports problems in the log instead of a box.
func (s *Session) startSync(r syncer.Rule, quiet bool) bool {
	if sy := s.syncers[r.ID]; sy != nil && sy.Running() {
		return true
	}
	if other := s.app.sessionSyncing(r.ID); other != nil && other != s {
		msg := Tf("Bu eşitleme kuralı \"%s\" sekmesinde zaten çalışıyor.", other.title)
		if quiet {
			s.logf("%s %s", r.LogTag(), msg)
		} else {
			msgBox(s.app.mw, T("Otomatik eşitleme"), msg, walk.MsgBoxIconInformation)
		}
		return false
	}
	s.logf(T("%s Başlatıldı: %s → %s"), r.LogTag(), r.LocalDir, displayRemote(r.RemoteDir))
	sy := syncer.New(r, s.remote, s.logf)
	s.syncers[r.ID] = sy
	sy.Start()
	s.afterSyncChange()
	return true
}

func (s *Session) stopSync(id string) {
	if sy := s.syncers[id]; sy != nil && sy.Running() {
		sy.Stop()
		s.logf(T("%s Durduruldu"), sy.Rule.LogTag())
	}
	s.afterSyncChange()
}

func (s *Session) afterSyncChange() {
	if s.closed {
		return
	}
	s.syncModel.refresh()
	s.updateSyncActions()
	s.app.updateStatus()
}

// saveRules writes the rules into the saved profile, if there is one.
func (s *Session) saveRules() {
	p := s.app.storedProfile(s.profile.ID)
	if p == nil {
		s.logf("%s", T("Not: Bu bağlantı kayıtlı olmadığından eşitleme kuralları yalnızca bu oturum boyunca geçerli."))
		return
	}
	p.SyncRules = append([]syncer.Rule(nil), s.profile.SyncRules...)
	if err := s.app.store.Save(); err != nil {
		msgBox(s.app.mw, T("Kaydedilemedi"), err.Error(), walk.MsgBoxIconError)
	}
	s.app.repaintProfiles()
}

// syncAddCurrent proposes a rule for the folders open in the two panes.
func (s *Session) syncAddCurrent() {
	r := syncer.Rule{
		ID:        config.NewID(),
		LocalDir:  s.localDir,
		RemoteDir: s.profile.RemoteDir,
		Excludes:  syncer.DefaultExcludes,
		AutoStart: true,
	}
	if s.state == stConnected && s.remoteDir != "" {
		r.RemoteDir = s.remoteDir
		if s.localDir != "" {
			// Suggest a same-named folder below the remote one, unless it is open already.
			if base := filepathBase(s.localDir); base != "" && path.Base(s.remoteDir) != base {
				if _, ok := s.remoteModel.has(base); ok {
					r.RemoteDir = path.Join(s.remoteDir, base)
				}
			}
		}
	}
	ok, start, r := runSyncRuleDialog(s.app.mw, s.app.appIcon, T("Yeni otomatik eşitleme"), r)
	if !ok {
		return
	}
	s.profile.SyncRules = append(s.profile.SyncRules, r)
	s.saveRules()
	s.syncModel.reset()
	s.syncTV.SetCurrentIndex(len(s.profile.SyncRules) - 1)
	s.bottomTW.SetCurrentIndex(s.bottomTW.Pages().Index(s.syncPage))
	if start {
		s.startSync(r, false)
	}
	s.updateSyncActions()
}

func (s *Session) syncEdit() {
	i := s.selectedRule()
	if i < 0 {
		return
	}
	old := s.profile.SyncRules[i]
	ok, start, r := runSyncRuleDialog(s.app.mw, s.app.appIcon, T("Otomatik eşitlemeyi düzenle"), old)
	if !ok {
		return
	}
	wasRunning := false
	if sy := s.syncers[old.ID]; sy != nil && sy.Running() {
		wasRunning = true
		sy.Stop()
	}
	delete(s.syncers, old.ID)
	s.profile.SyncRules[i] = r
	s.saveRules()
	s.syncModel.reset()
	s.syncTV.SetCurrentIndex(i)
	if start || wasRunning {
		s.startSync(r, false)
	}
	s.afterSyncChange()
}

func (s *Session) syncRemove() {
	i := s.selectedRule()
	if i < 0 {
		return
	}
	r := s.profile.SyncRules[i]
	if msgBox(s.app.mw, T("Eşitleme kuralını kaldır"),
		Tf("%s → %s\n\nBu otomatik eşitleme kuralı kaldırılsın mı? (Dosyalar silinmez.)", r.LocalDir, displayRemote(r.RemoteDir)),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		return
	}
	if sy := s.syncers[r.ID]; sy != nil {
		sy.Stop()
		delete(s.syncers, r.ID)
	}
	s.profile.SyncRules = append(s.profile.SyncRules[:i:i], s.profile.SyncRules[i+1:]...)
	s.saveRules()
	s.syncModel.reset()
	s.afterSyncChange()
}

func (s *Session) syncStartSelected() {
	if i := s.selectedRule(); i >= 0 {
		s.startSync(s.profile.SyncRules[i], false)
	}
}

func (s *Session) syncStopSelected() {
	if i := s.selectedRule(); i >= 0 {
		s.stopSync(s.profile.SyncRules[i].ID)
	}
}

func (s *Session) syncNowSelected() {
	i := s.selectedRule()
	if i < 0 {
		return
	}
	r := s.profile.SyncRules[i]
	if sy := s.syncers[r.ID]; sy != nil && sy.Running() {
		sy.Kick(true)
		s.logf(T("%s Baştan karşılaştırma istendi"), r.LogTag())
		return
	}
	s.startSync(r, false)
}

func (s *Session) syncOpenLocal() {
	if i := s.selectedRule(); i >= 0 {
		shellOpen(s.app.mw, s.profile.SyncRules[i].LocalDir, "")
	}
}

func filepathBase(p string) string {
	p = strings.TrimRight(p, `\/`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		p = p[i+1:]
	}
	if strings.HasSuffix(p, ":") {
		return ""
	}
	return p
}

// ---------------------------------------------------------------- dialog

// runSyncRuleDialog edits r. start reports "Kaydet ve başlat".
func runSyncRuleDialog(owner walk.Form, icon *walk.Icon, title string, r syncer.Rule) (ok, start bool, out syncer.Rule) {
	var (
		dlg                       *walk.Dialog
		localLE, remoteLE, exclLE *walk.LineEdit
		deleteCB, autoCB          *walk.CheckBox
		warnLbl                   *walk.Label
		startPB, savePB, cancelPB *walk.PushButton
	)
	collect := func() bool {
		local := strings.TrimSpace(localLE.Text())
		remote := strings.TrimSpace(remoteLE.Text())
		if st, err := os.Stat(local); local == "" || err != nil || !st.IsDir() {
			msgBox(dlg, T("Klasör bulunamadı"), T("Bilgisayarda var olan bir klasör seçin."), walk.MsgBoxIconWarning)
			localLE.SetFocus()
			return false
		}
		if remote == "" {
			msgBox(dlg, T("Eksik bilgi"), T("Sunucudaki klasörü yazın (ör. /var/www/site). Klasör yoksa oluşturulur."), walk.MsgBoxIconWarning)
			remoteLE.SetFocus()
			return false
		}
		if deleteCB.Checked() && (path.Clean(remote) == "/" || remote == "." || remote == "~") {
			msgBox(dlg, T("Güvenli değil"),
				T("Silmeleri de yansıtan bir eşitleme, sunucunun kök ya da giriş klasörüne yapılamaz: oradaki başka her şey silinirdi.\n\nBir alt klasör yazın."),
				walk.MsgBoxIconWarning)
			remoteLE.SetFocus()
			return false
		}
		r.LocalDir = local
		r.RemoteDir = remote
		r.DeleteRemote = deleteCB.Checked()
		r.Excludes = strings.TrimSpace(exclLE.Text())
		r.AutoStart = autoCB.Checked()
		if r.ID == "" {
			r.ID = config.NewID()
		}
		return true
	}
	finish := func(withStart bool) func() {
		return func() {
			if collect() {
				ok, start = true, withStart
				dlg.Accept()
			}
		}
	}

	err := Dialog{
		AssignTo:      &dlg,
		Title:         title,
		Font:          uiFont,
		DefaultButton: &startPB,
		CancelButton:  &cancelPB,
		MinSize:       Size{Width: 640},
		Layout:        VBox{Margins: Margins{Left: 12, Top: 12, Right: 12, Bottom: 12}, Spacing: 10},
		Children: []Widget{
			Label{
				Text:      T("Bilgisayardaki klasörde oluşturulan, değiştirilen ve taşınan dosyalar birkaç saniye içinde sunucuya gönderilir.\nEşitleme tek yönlüdür: sunucuda yapılan değişiklikler bilgisayara getirilmez."),
				TextColor: colSubtle,
			},
			GroupBox{
				Title:  T("Klasörler"),
				Layout: Grid{Columns: 3, Spacing: 6},
				Children: []Widget{
					Label{Text: T("Bilgisayardaki klasör:")},
					LineEdit{AssignTo: &localLE, Text: r.LocalDir, CueBanner: T(`ör. C:\Projeler\site`)},
					PushButton{Text: T("Gözat..."), OnClicked: func() {
						fd := walk.FileDialog{Title: T("Eşitlenecek klasör"), FilePath: localLE.Text()}
						if ok, _ := fd.ShowBrowseFolder(dlg); ok {
							localLE.SetText(fd.FilePath)
						}
					}},
					Label{Text: T("Sunucudaki klasör:")},
					LineEdit{AssignTo: &remoteLE, Text: r.RemoteDir, CueBanner: T("ör. /var/www/site (yoksa oluşturulur)"), ColumnSpan: 2},
				},
			},
			GroupBox{
				Title:  T("Davranış"),
				Layout: Grid{Columns: 2, Spacing: 6},
				Children: []Widget{
					CheckBox{
						AssignTo:   &deleteCB,
						Text:       T("Bilgisayarda silinen ve yeniden adlandırılan öğeleri sunucuda da sil / yeniden adlandır (tam yansı)"),
						Checked:    r.DeleteRemote,
						ColumnSpan: 2,
						OnCheckedChanged: func() {
							warnLbl.SetVisible(deleteCB.Checked())
						},
					},
					Label{
						AssignTo:   &warnLbl,
						Text:       T("⚠ Sunucudaki klasörde olup bilgisayardaki klasörde olmayan dosyalar da silinir."),
						TextColor:  colOrange,
						ColumnSpan: 2,
					},
					Label{Text: T("Hariç tutulanlar:")},
					LineEdit{
						AssignTo:    &exclLE,
						Text:        r.Excludes,
						ToolTipText: T("Ad kalıpları, ; ile ayrılır. ör. *.tmp; .git; node_modules"),
					},
					Label{Text: "", ColumnSpan: 1},
					Label{Text: T("Ad kalıpları, \";\" ile ayrılır (ör. *.tmp; .git; node_modules). Eşleşen klasörlerin içi de atlanır."), TextColor: colSubtle},
					CheckBox{
						AssignTo:   &autoCB,
						Text:       T("Bu bağlantı açıldığında kendiliğinden başlat"),
						Checked:    r.AutoStart,
						ColumnSpan: 2,
					},
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					PushButton{AssignTo: &startPB, Text: T("Kaydet ve başlat"), OnClicked: finish(true)},
					PushButton{AssignTo: &savePB, Text: T("Kaydet"), OnClicked: finish(false)},
					PushButton{AssignTo: &cancelPB, Text: T("İptal"), OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(owner)
	if err != nil {
		msgBox(owner, T("Hata"), err.Error(), walk.MsgBoxIconError)
		return false, false, r
	}
	if icon != nil {
		dlg.SetIcon(icon)
	}
	warnLbl.SetVisible(r.DeleteRemote)
	if r.LocalDir == "" {
		localLE.SetFocus()
	}
	dlg.Run()
	return ok, start, r
}
