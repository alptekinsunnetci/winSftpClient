// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/cli"
	"github.com/alptekinsunnetci/winSftpClient/internal/config"
	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/transfer"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// appTitle is the main window title, with the version.
var appTitle = appinfo.Name + " v" + appinfo.ShortVersion()

// App is the main window: saved connections on the left, one tab per open session.
type App struct {
	mw         *walk.MainWindow
	store      *config.Store
	profilesLB *walk.ListBox
	sideTB     *walk.ToolBar
	profileTB  *walk.ToolBar
	tw         *walk.TabWidget
	welcome    *walk.Composite
	welcomePB  *walk.PushButton
	statusItem *walk.StatusBarItem
	appIcon    *walk.Icon
	icons      *iconCache // shell icons for file types
	glyphs     *iconStore // UI icons
	dpi        int

	sessions  []*Session
	editors   []*editor
	nextJobID int64 // atomic

	langActs                                       map[string]*walk.Action
	actSetMaster, actChangeMaster, actRemoveMaster *walk.Action
	// restart starts the program again after the window closes (to apply
	// a new language).
	restart bool
}

var (
	fontTitle   = Font{Family: "Segoe UI Semibold", PointSize: 12}
	fontSection = Font{Family: "Segoe UI Semibold", PointSize: 10}
	fontBig     = Font{Family: "Segoe UI Light", PointSize: 22}
)

func Run() int {
	lang := config.LoadSettings().Language
	if !i18n.Supported(lang) {
		lang = i18n.Detect()
	}
	i18n.Set(lang)

	a := &App{icons: newIconCache(), glyphs: newIconStore(), dpi: systemDPI(), langActs: map[string]*walk.Action{}}
	store, storeErr := config.Load()
	a.store = store
	if storeErr == nil && store.Locked() {
		icon, _ := walk.NewIconFromResourceId(2)
		if !unlockStore(store, icon) {
			return 0
		}
	}
	styler := &profileStyler{a: a}

	langActs := make([]*walk.Action, len(i18n.Languages))
	var langItems []MenuItem
	for i, l := range i18n.Languages {
		code := l.Code
		langItems = append(langItems, Action{AssignTo: &langActs[i], Text: l.Name, Checkable: true, Checked: code == lang,
			OnTriggered: func() { a.setLanguage(code) }})
	}

	err := MainWindow{
		AssignTo:   &a.mw,
		Title:      appTitle,
		Font:       uiFont,
		Size:       Size{Width: 1360, Height: 860},
		MinSize:    Size{Width: 960, Height: 600},
		Background: SolidColorBrush{Color: colWindow},
		Layout:     HBox{MarginsZero: true, SpacingZero: true},
		MenuItems: []MenuItem{
			Menu{
				Text: T("&Bağlantı"),
				Items: []MenuItem{
					Action{Text: T("&Yeni bağlantı..."), Shortcut: Shortcut{Modifiers: walk.ModControl, Key: walk.KeyN}, OnTriggered: a.newProfile},
					Action{Text: T("Seçili bağlantıyı &aç"), OnTriggered: a.connectSelectedProfile},
					Action{Text: T("Seçili bağlantıyı &düzenle..."), OnTriggered: a.editSelectedProfile},
					Action{Text: T("Seçili bağlantıyı ç&oğalt..."), OnTriggered: a.duplicateSelectedProfile},
					Action{Text: T("Seçili bağlantıyı s&il"), OnTriggered: a.deleteSelectedProfile},
					Separator{},
					Action{Text: T("&Terminal aç"), Shortcut: Shortcut{Modifiers: walk.ModControl, Key: walk.KeyT}, OnTriggered: a.openTerminal},
					Action{Text: T("Sekmeyi &kapat"), Shortcut: Shortcut{Modifiers: walk.ModControl, Key: walk.KeyW}, OnTriggered: a.closeCurrentSession},
					Separator{},
					Action{Text: T("Çı&kış"), OnTriggered: func() { a.mw.Close() }},
				},
			},
			Menu{
				Text: T("&Ayarlar"),
				Items: []MenuItem{
					Menu{Text: languageMenuText(), Items: langItems},
					Separator{},
					Action{AssignTo: &a.actSetMaster, Text: T("Ana parola &belirle..."), OnTriggered: a.setMasterPassword},
					Action{AssignTo: &a.actChangeMaster, Text: T("Ana parolayı değiş&tir..."), OnTriggered: a.changeMasterPassword},
					Action{AssignTo: &a.actRemoveMaster, Text: T("Ana parolayı &kaldır..."), OnTriggered: a.removeMasterPassword},
					Action{Text: T("Kayıtlı &parolaları sil..."), OnTriggered: a.forgetSavedPasswords},
					Separator{},
					Action{Text: T("Ayar klasörünü &aç"), OnTriggered: a.openConfigDir},
				},
			},
			Menu{
				Text: T("&Yardım"),
				Items: []MenuItem{
					Action{Text: T("&Güvenlik ve gizlilik"), OnTriggered: a.securityInfo},
					Action{Text: T("&Proje sayfası"), OnTriggered: func() { shellOpen(a.mw, appinfo.Website, "") }},
					Separator{},
					Action{Text: T("&Hakkında"), OnTriggered: a.about},
				},
			},
		},
		OnDropFiles: a.dropFiles,
		StatusBarItems: []StatusBarItem{
			{AssignTo: &a.statusItem, Width: 900},
		},
		Children: []Widget{
			HSplitter{
				HandleWidth: 1,
				Children: []Widget{
					Composite{
						StretchFactor: 1,
						MinSize:       Size{Width: 230},
						MaxSize:       Size{Width: 420},
						Background:    SolidColorBrush{Color: colCard},
						Layout:        VBox{Margins: Margins{Left: 12, Top: 12, Right: 8, Bottom: 10}, Spacing: 8},
						Children: []Widget{
							Composite{
								Layout: HBox{MarginsZero: true, Spacing: 4},
								Children: []Widget{
									Label{Text: T("Bağlantılar"), Font: fontSection, TextColor: colText},
									HSpacer{},
									ToolBar{AssignTo: &a.sideTB, ButtonStyle: ToolBarButtonImageBeforeText},
								},
							},
							ListBox{
								AssignTo:        &a.profilesLB,
								ItemStyler:      styler,
								Model:           []string{}, // walk crashes on a styled ListBox without a model
								OnItemActivated: a.connectSelectedProfile,
								ContextMenuItems: []MenuItem{
									Action{Text: T("Aç (yeni sekmede)"), OnTriggered: a.connectSelectedProfile},
									Action{Text: T("Düzenle..."), OnTriggered: a.editSelectedProfile},
									Action{Text: T("Çoğalt..."), OnTriggered: a.duplicateSelectedProfile},
									Separator{},
									Action{Text: T("Sil"), OnTriggered: a.deleteSelectedProfile},
								},
							},
							Composite{
								Layout:   HBox{MarginsZero: true},
								Children: []Widget{ToolBar{AssignTo: &a.profileTB, ButtonStyle: ToolBarButtonImageBeforeText}, HSpacer{}},
							},
						},
					},
					Composite{
						StretchFactor: 5,
						Layout:        VBox{Margins: Margins{Left: 8, Top: 8, Right: 8, Bottom: 4}},
						Children: []Widget{
							TabWidget{AssignTo: &a.tw, Visible: false},
							Composite{
								AssignTo:   &a.welcome,
								Background: SolidColorBrush{Color: colCard},
								Layout:     VBox{Margins: Margins{Left: 40, Top: 30, Right: 40, Bottom: 30}, Spacing: 10},
								Children:   a.welcomeChildren(),
							},
						},
					},
				},
			},
		},
	}.Create()
	if err != nil {
		msgBox(nil, appTitle, Tf("Pencere oluşturulamadı: %v", err), walk.MsgBoxIconError)
		return 1
	}
	a.dpi = a.mw.DPI()
	for i, l := range i18n.Languages {
		a.langActs[l.Code] = langActs[i]
	}
	a.updateSecurityActions()

	if ic, err := walk.NewIconFromResourceId(2); err == nil {
		a.appIcon = ic
		a.mw.SetIcon(ic)
	}
	a.buildToolbars()
	flatten(a.profilesLB)
	allowDropFromExplorer(a.mw.Handle())
	a.mw.Closing().Attach(a.onClosing)
	a.reloadProfiles("")
	a.updateStatus()

	if storeErr != nil {
		msgBox(a.mw, appTitle, Tf("Kayıtlı bağlantılar okunamadı:\n%v", storeErr), walk.MsgBoxIconWarning)
	}

	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			a.mw.Synchronize(a.tick)
		}
	}()

	if len(a.store.Profiles) == 0 {
		a.mw.Synchronize(a.newProfile)
	}
	code := a.mw.Run()
	if a.restart {
		restartSelf()
	}
	return code
}

// setLanguage saves the UI language and offers to restart, since every
// window is built in the language chosen at start-up.
func (a *App) setLanguage(code string) {
	for c, act := range a.langActs {
		act.SetChecked(c == code)
	}
	settings := config.LoadSettings()
	if settings.Language == code || (settings.Language == "" && code == i18n.Current()) {
		return
	}
	settings.Language = code
	if err := config.SaveSettings(settings); err != nil {
		msgBox(a.mw, appTitle, err.Error(), walk.MsgBoxIconError)
		return
	}
	if code == i18n.Current() {
		return
	}
	// Ask in the language just picked.
	old := i18n.Current()
	i18n.Set(code)
	style := walk.MsgBoxYesNo | walk.MsgBoxIconQuestion
	title, msg := T("Dil"), T("Yeni dil, program yeniden başlatılınca kullanılacak. Şimdi yeniden başlatılsın mı?")
	labels := msgBoxButtonLabels(style)
	i18n.Set(old)
	if msgBoxLabeled(labels, a.mw, title, msg, style) != win.IDYES {
		return
	}
	a.restart = true
	a.mw.Close()
	if !a.mw.IsDisposed() {
		a.restart = false // closing was canceled
	}
}

// languageMenuText names the language menu, with "Language" added in other
// languages so it can be found by someone who cannot read the current one.
func languageMenuText() string {
	if i18n.Current() == "en" {
		return T("&Dil")
	}
	return T("&Dil") + " (Language)"
}

func restartSelf() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	exec.Command(exe).Start()
}

func (a *App) welcomeChildren() []Widget {
	center := func(w Widget) Widget {
		return Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{HSpacer{}, w, HSpacer{}}}
	}
	return []Widget{
		VSpacer{},
		Label{Text: appinfo.Name, Font: fontBig, TextColor: colText, Alignment: AlignHCenterVCenter},
		Label{Text: Tf("sürüm %s", appinfo.ShortVersion()), TextColor: colSubtle, Alignment: AlignHCenterVCenter},
		Label{Text: "SFTP · FTP · FTPS · SSH   —   " + T("çoklu oturum, aktarım kuyruğu ve otomatik klasör eşitleme"),
			TextColor: colSubtle, Alignment: AlignHCenterVCenter},
		VSpacer{Size: 10},
		center(PushButton{AssignTo: &a.welcomePB, Text: "  " + T("Yeni bağlantı...") + "  ", MinSize: Size{Width: 180, Height: 34}, OnClicked: a.newProfile}),
		VSpacer{Size: 10},
		Label{
			Text: T("Soldaki listeden bir bağlantıya çift tıklayarak açın.\n" +
				"Her bağlantı kendi sekmesinde, kendi aktarım kuyruğu ve eşitleme kurallarıyla çalışır.\n" +
				"Bir klasörü sunucuyla sürekli eşitlemek için bağlantıyı açıp \"Otomatik eşitleme\" sekmesini kullanın."),
			TextColor: colSubtle,
			Alignment: AlignHCenterVCenter,
		},
		VSpacer{},
	}
}

func (a *App) buildToolbars() {
	g, dpi := a.glyphs, a.dpi
	addActions(a.sideTB,
		newToolAction(g, dpi, glyphAdd, colAccent, "", T("Yeni bağlantı")+" (Ctrl+N)", a.newProfile),
	)
	addActions(a.profileTB,
		newToolAction(g, dpi, glyphLink, colAccent, T("Aç"), T("Seçili bağlantıyı yeni sekmede aç"), a.connectSelectedProfile),
		newToolAction(g, dpi, glyphEdit, colText, T("Düzenle"), T("Seçili bağlantıyı düzenle"), a.editSelectedProfile),
		newToolAction(g, dpi, glyphDelete, colText, "", T("Seçili bağlantıyı sil"), a.deleteSelectedProfile),
	)
	if img := g.get(glyphAdd, 16, colAccent, dpi); img != nil && a.welcomePB != nil {
		a.welcomePB.SetImage(img)
	}
}

// uiCall runs f on the UI goroutine and waits for it. Never call it from the
// UI goroutine itself.
func (a *App) uiCall(f func()) {
	done := make(chan struct{})
	a.mw.Synchronize(func() {
		defer close(done)
		f()
	})
	<-done
}

func (a *App) tick() {
	now := time.Now()
	for _, s := range a.sessions {
		s.tick(now)
	}
	a.updateStatus()
}

func (a *App) updateStatus() {
	if a.statusItem == nil {
		return
	}
	connected, active, syncing := 0, 0, 0
	var speed float64
	for _, s := range a.sessions {
		if s.state == stConnected {
			connected++
		}
		for _, j := range s.xferModel.jobs {
			if st, _ := j.State(); st == transfer.JobQueued || st == transfer.JobRunning {
				active++
				if st == transfer.JobRunning {
					speed += j.Speed()
				}
			}
		}
		syncing += s.runningSyncs()
	}
	parts := []string{
		Tf("Oturum: %d", len(a.sessions)),
		Tf("Bağlı: %d", connected),
		Tf("Aktarım: %d", active),
	}
	if speed > 0 {
		parts = append(parts, Tf("Hız: %s", humanize.Speed(speed)))
	}
	if syncing > 0 {
		parts = append(parts, Tf("Otomatik eşitleme: %d etkin", syncing))
	}
	a.statusItem.SetText("  " + strings.Join(parts, "     •     "))
}

// ---------------------------------------------------------------- profiles

func (a *App) reloadProfiles(selectID string) {
	names := make([]string, len(a.store.Profiles))
	sel := -1
	for i, p := range a.store.Profiles {
		names[i] = p.DisplayName()
		if p.ID == selectID {
			sel = i
		}
	}
	a.profilesLB.SetModel(names)
	if sel >= 0 {
		a.profilesLB.SetCurrentIndex(sel)
	}
}

// repaintProfiles redraws the list, e.g. when a session connects.
func (a *App) repaintProfiles() {
	if a.profilesLB != nil {
		a.profilesLB.Invalidate()
	}
}

func (a *App) selectedProfile() *config.Profile {
	i := a.profilesLB.CurrentIndex()
	if i < 0 || i >= len(a.store.Profiles) {
		return nil
	}
	return a.store.Profiles[i]
}

func (a *App) newProfile() {
	act, p := runProfileDialog(a.mw, a.appIcon, T("Yeni bağlantı"), config.Profile{Protocol: remote.ProtoSFTP, AuthType: remote.AuthPassword})
	a.handleProfileAction(act, p)
}

func (a *App) editSelectedProfile() {
	sel := a.selectedProfile()
	if sel == nil {
		return
	}
	act, p := runProfileDialog(a.mw, a.appIcon, Tf("Bağlantıyı düzenle — %s", sel.DisplayName()), sel.Clone())
	a.handleProfileAction(act, p)
}

func (a *App) duplicateSelectedProfile() {
	sel := a.selectedProfile()
	if sel == nil {
		return
	}
	cp := sel.Clone()
	cp.ID = ""
	cp.Name = Tf("%s (kopya)", sel.DisplayName())
	cp.SyncRules = nil // two profiles syncing the same folders would fight
	act, p := runProfileDialog(a.mw, a.appIcon, T("Yeni bağlantı"), cp)
	a.handleProfileAction(act, p)
}

func (a *App) handleProfileAction(act profileAction, p config.Profile) {
	switch act {
	case actSave, actSaveConnect:
		stored := p.Clone()
		if !stored.SavePassword {
			stored.Password, stored.Passphrase = "", ""
		}
		if err := a.store.Put(&stored); err != nil {
			msgBox(a.mw, T("Kaydedilemedi"), err.Error(), walk.MsgBoxIconError)
		}
		p.ID = stored.ID
		a.reloadProfiles(stored.ID)
		if act == actSaveConnect {
			a.openSession(p)
		}
	case actConnect:
		a.openSession(p)
	}
}

func (a *App) deleteSelectedProfile() {
	sel := a.selectedProfile()
	if sel == nil {
		return
	}
	msg := Tf("\"%s\" kayıtlı bağlantısı silinsin mi?", sel.DisplayName())
	if len(sel.SyncRules) > 0 {
		msg += "\n\n" + Tf("Bağlantıya ait %d otomatik eşitleme kuralı da silinecek (dosyalar silinmez).", len(sel.SyncRules))
	}
	if msgBox(a.mw, T("Bağlantıyı sil"), msg, walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		return
	}
	if err := a.store.Delete(sel.ID); err != nil {
		msgBox(a.mw, T("Silinemedi"), err.Error(), walk.MsgBoxIconError)
	}
	a.reloadProfiles("")
}

func (a *App) connectSelectedProfile() {
	if sel := a.selectedProfile(); sel != nil {
		a.openSession(sel.Clone())
	}
}

// storedProfile returns the saved profile with id, or nil.
func (a *App) storedProfile(id string) *config.Profile {
	if id == "" {
		return nil
	}
	for _, p := range a.store.Profiles {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// ---------------------------------------------------------------- sessions

func (a *App) openSession(p config.Profile) {
	title := p.DisplayName()
	same := 0
	for _, s := range a.sessions {
		if s.profile.DisplayName() == p.DisplayName() {
			same++
		}
	}
	if same > 0 {
		title = fmt.Sprintf("%s (%d)", title, same+1)
	}

	s := newSession(a, p, title)
	if err := s.build(a.tw); err != nil {
		msgBox(a.mw, T("Hata"), Tf("Oturum sekmesi oluşturulamadı: %v", err), walk.MsgBoxIconError)
		return
	}
	a.sessions = append(a.sessions, s)
	a.updateTabsVisibility()
	a.tw.SetCurrentIndex(a.tw.Pages().Index(s.page))
	s.start()
	a.updateStatus()
	a.repaintProfiles()
}

func (a *App) currentSession() *Session {
	i := a.tw.CurrentIndex()
	if i < 0 {
		return nil
	}
	page := a.tw.Pages().At(i)
	for _, s := range a.sessions {
		if s.page == page {
			return s
		}
	}
	return nil
}

// openTerminal opens a terminal window on the active session.
func (a *App) openTerminal() {
	if s := a.currentSession(); s != nil {
		s.openTerminal()
	} else {
		msgBox(a.mw, T("Terminal"), T("Terminal açmak için önce bir SFTP veya SSH bağlantısı açın."), walk.MsgBoxIconInformation)
	}
}

func (a *App) closeCurrentSession() {
	if s := a.currentSession(); s != nil {
		a.closeSession(s)
	}
}

func (a *App) closeSession(s *Session) {
	var warn []string
	if n := s.runningJobs(); n > 0 {
		warn = append(warn, Tf("%d aktarım bekliyor veya sürüyor; iptal edilecek.", n))
	}
	if n := s.runningSyncs(); n > 0 {
		warn = append(warn, Tf("%d otomatik eşitleme duracak.", n))
	}
	if n := s.runningTerminals(); n > 0 {
		warn = append(warn, Tf("%d terminal penceresi kapanacak.", n))
	}
	if eds := a.dirtyEditors(s); len(eds) > 0 {
		warn = append(warn, Tf("%d düzenleyici penceresinde kaydedilmemiş değişiklik var; kaybolacak.", len(eds)))
	}
	if len(warn) > 0 && msgBox(a.mw, T("Sekmeyi kapat"),
		Tf("\"%s\" oturumunda:\n\n%s\n\nKapatılsın mı?", s.title, strings.Join(warn, "\n")),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		return
	}
	a.closeEditors(s)
	s.Close()
	for i, x := range a.sessions {
		if x == s {
			a.sessions = append(a.sessions[:i], a.sessions[i+1:]...)
			break
		}
	}
	a.tw.Pages().Remove(s.page)
	s.page.Dispose()
	a.updateTabsVisibility()
	a.updateStatus()
	a.repaintProfiles()
}

func (a *App) updateTabsVisibility() {
	has := len(a.sessions) > 0
	a.tw.SetVisible(has)
	a.welcome.SetVisible(!has)
}

// sessionSyncing returns the session already running rule id, if any.
func (a *App) sessionSyncing(id string) *Session {
	for _, s := range a.sessions {
		if sy := s.syncers[id]; sy != nil && sy.Running() {
			return s
		}
	}
	return nil
}

func (a *App) onClosing(canceled *bool, reason walk.CloseReason) {
	active, syncing, terms := 0, 0, 0
	for _, s := range a.sessions {
		active += s.runningJobs()
		syncing += s.runningSyncs()
		terms += s.runningTerminals()
	}
	var warn []string
	if active > 0 {
		warn = append(warn, Tf("%d aktarım bekliyor veya sürüyor; iptal edilecek.", active))
	}
	if syncing > 0 {
		warn = append(warn, Tf("%d otomatik eşitleme duracak; program kapalıyken yapılan değişiklikler bir sonraki açılışta gönderilir.", syncing))
	}
	if terms > 0 {
		warn = append(warn, Tf("%d terminal penceresi kapanacak.", terms))
	}
	if eds := a.dirtyEditors(nil); len(eds) > 0 {
		warn = append(warn, Tf("%d düzenleyici penceresinde kaydedilmemiş değişiklik var; kaybolacak.", len(eds)))
	}
	if len(warn) > 0 && msgBox(a.mw, T("Çıkış"), Tf("%s\n\nÇıkılsın mı?", strings.Join(warn, "\n")),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		*canceled = true
		return
	}
	a.closeEditors(nil)
	for _, s := range a.sessions {
		s.Close()
	}
}

// dropFiles uploads files dragged from Explorer into the active session's
// current remote folder.
func (a *App) dropFiles(files []string) {
	s := a.currentSession()
	if s == nil {
		msgBox(a.mw, appTitle, T("Dosya yüklemek için önce bir bağlantı açın."), walk.MsgBoxIconInformation)
		return
	}
	if s.isTerminal() {
		msgBox(a.mw, appTitle, T("Bu bir SSH (terminal) bağlantısı; dosya yüklemek için SFTP bağlantısı kullanın."), walk.MsgBoxIconInformation)
		return
	}
	s.uploadPaths(files)
}

func (a *App) openConfigDir() {
	if dir, err := appinfo.DataDir(); err == nil {
		shellOpen(a.mw, dir, "")
	}
}

func (a *App) about() {
	dir, _ := appinfo.DataDir()
	msgBox(a.mw, T("Hakkında"),
		appinfo.Name+"  —  "+Tf("sürüm %s", appinfo.Version)+"\n"+appinfo.Website+"\n\n"+
			T("Çoklu oturum destekli SFTP / FTP / FTPS istemcisi ve SSH terminali: aktarım kuyruğu, uzak dosya düzenleme ve otomatik klasör eşitleme.")+"\n\n"+
			T("Kayıtlı bağlantılar, bilinen sunucu anahtarları ve sertifikalar:")+"\n"+dir+"\n\n"+
			T("Komut satırı kullanımı (eski sürümle uyumlu):")+"\n"+cli.Usage+"\n\n"+
			"Copyright (c) 2026 Alptekin Sünnetci — https://alptekin.sunnetci.net",
		walk.MsgBoxIconInformation)
}

// allowDropFromExplorer lets a non-elevated Explorer drop files on us even
// when we run as administrator (UIPI would block WM_DROPFILES otherwise).
func allowDropFromExplorer(hwnd win.HWND) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	proc := user32.NewProc("ChangeWindowMessageFilterEx")
	if proc.Find() != nil {
		return
	}
	const msgfltAllow = 1
	for _, msg := range []uintptr{win.WM_DROPFILES, win.WM_COPYDATA, 0x0049 /* WM_COPYGLOBALDATA */} {
		proc.Call(uintptr(hwnd), msg, msgfltAllow, 0)
	}
}

// ---------------------------------------------------------------- profile list

// profileStyler draws the saved connections as two-line cards with a
// protocol badge and a bar showing open sessions.
type profileStyler struct {
	a                 *App
	nameFont, subFont *walk.Font
	badgeFont         *walk.Font
	barOn, barOff     *walk.SolidColorBrush
	badgeBrushes      map[string]*walk.SolidColorBrush
	initDone          bool
}

func (ps *profileStyler) init() {
	if ps.initDone {
		return
	}
	ps.initDone = true
	ps.nameFont, _ = walk.NewFont("Segoe UI Semibold", 10, 0)
	ps.subFont, _ = walk.NewFont("Segoe UI", 9, 0)
	ps.badgeFont, _ = walk.NewFont("Segoe UI Semibold", 7, 0)
	ps.barOn, _ = walk.NewSolidColorBrush(colGreen)
	ps.barOff, _ = walk.NewSolidColorBrush(colGray)
	ps.badgeBrushes = map[string]*walk.SolidColorBrush{}
	for proto, c := range map[string]walk.Color{
		remote.ProtoSFTP:         colAccent,
		remote.ProtoFTPS:         colGreen,
		remote.ProtoFTPSImplicit: colGreen,
		remote.ProtoFTP:          colOrange,
		remote.ProtoSSH:          walk.RGB(84, 94, 110),
	} {
		ps.badgeBrushes[proto], _ = walk.NewSolidColorBrush(c)
	}
}

func (ps *profileStyler) dpi() int {
	if ps.a.profilesLB != nil {
		return ps.a.profilesLB.DPI()
	}
	return ps.a.dpi
}

func (ps *profileStyler) ItemHeightDependsOnWidth() bool { return false }
func (ps *profileStyler) DefaultItemHeight() int         { return 50 * ps.dpi() / 96 }
func (ps *profileStyler) ItemHeight(index, width int) int {
	return ps.DefaultItemHeight()
}

func (ps *profileStyler) StyleItem(style *walk.ListItemStyle) {
	ps.init()
	i := style.Index()
	profiles := ps.a.store.Profiles
	if i < 0 || i >= len(profiles) {
		return
	}
	p := profiles[i]
	canvas := style.Canvas()
	if canvas == nil {
		return
	}
	dpi := canvas.DPI()
	px := func(v int) int { return v * dpi / 96 }
	b := style.BoundsPixels()

	// Bar on the left: green while a session of this profile is connected,
	// grey while one is open but not connected.
	open, connected := false, false
	for _, s := range ps.a.sessions {
		if s.profile.ID != "" && s.profile.ID == p.ID {
			open = true
			connected = connected || s.state == stConnected
		}
	}
	if open {
		brush := ps.barOff
		if connected {
			brush = ps.barOn
		}
		canvas.FillRectanglePixels(brush, walk.Rectangle{X: b.X + px(2), Y: b.Y + px(8), Width: px(3), Height: b.Height - px(16)})
	}

	proto := remote.NormalizeProtocol(p.Protocol)
	label := map[string]string{remote.ProtoSFTP: "SFTP", remote.ProtoFTP: "FTP", remote.ProtoFTPS: "FTPS", remote.ProtoFTPSImplicit: "FTPS", remote.ProtoSSH: "SSH"}[proto]
	badgeW := px(40)
	badge := walk.Rectangle{X: b.X + b.Width - badgeW - px(8), Y: b.Y + px(9), Width: badgeW, Height: px(16)}
	if brush := ps.badgeBrushes[proto]; brush != nil {
		canvas.FillRoundedRectanglePixels(brush, badge, walk.Size{Width: px(6), Height: px(6)})
	}
	canvas.DrawTextPixels(label, ps.badgeFont, walk.RGB(255, 255, 255), badge, walk.TextCenter|walk.TextVCenter|walk.TextSingleLine)

	textX := b.X + px(12)
	textW := badge.X - textX - px(6)
	canvas.DrawTextPixels(p.DisplayName(), ps.nameFont, colText,
		walk.Rectangle{X: textX, Y: b.Y + px(6), Width: textW, Height: px(20)},
		walk.TextLeft|walk.TextVCenter|walk.TextSingleLine|walk.TextEndEllipsis)
	sub := p.User + "@" + p.Host
	if p.Port != 0 && p.Port != remote.DefaultPort(proto) {
		sub += fmt.Sprintf(":%d", p.Port)
	}
	if n := len(p.SyncRules); n > 0 {
		sub += "  ·  " + Tf("%d eşitleme", n)
	}
	canvas.DrawTextPixels(sub, ps.subFont, colSubtle,
		walk.Rectangle{X: textX, Y: b.Y + px(26), Width: b.Width - textX + b.X - px(8), Height: px(18)},
		walk.TextLeft|walk.TextVCenter|walk.TextSingleLine|walk.TextEndEllipsis)
}
