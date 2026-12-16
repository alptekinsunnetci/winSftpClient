// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alptekinsunnetci/winSftpClient/internal/config"
	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/syncer"
	"github.com/alptekinsunnetci/winSftpClient/internal/transfer"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

type connState int

const (
	stDisconnected connState = iota
	stConnecting
	stConnected
)

// workersPerSession is how many top-level transfers one session runs at once.
const workersPerSession = 2

// Session is one tab: its own connection, file panes, transfer queue and
// sync rules. Fields without a comment are only touched on the UI goroutine.
type Session struct {
	app     *App
	profile config.Profile
	title   string
	page    *walk.TabPage

	// header
	dotLbl, titleLbl, subLbl, statusLbl *walk.Label
	connTB                              *walk.ToolBar
	actConnect, actDisconnect           *walk.Action
	actTerminal                         *walk.Action

	// terminal windows (terminal.go); the list is shown in SSH sessions
	terms       []*terminal
	termSeq     int
	termModel   *termModel
	termRows    int // rows in the list, to notice a new terminal
	termTV      *walk.TableView
	termTB      *walk.ToolBar
	termActions []*walk.Action

	// file panes
	localPathLE, remotePathLE *walk.LineEdit
	localTV, remoteTV         *walk.TableView
	localInfo, remoteInfo     *walk.Label
	localTB, remoteTB         *walk.ToolBar
	actUpload, actChmod       *walk.Action
	remoteActions             []*walk.Action

	// bottom tabs
	bottomTW                    *walk.TabWidget
	xferPage, syncPage, logPage *walk.TabPage
	xferTV, syncTV              *walk.TableView
	xferTB, syncTB, logTB       *walk.ToolBar
	skipCB                      *walk.CheckBox
	logTE                       *walk.TextEdit
	syncHint                    *walk.Label
	syncActions                 []*walk.Action
	tabTitles                   map[*walk.TabPage]string

	localModel, remoteModel *fileModel
	xferModel               *transferModel
	syncModel               *syncModel

	localDir, remoteDir string
	localSeq, remoteSeq int

	state      connState
	connCancel context.CancelFunc
	lastErr    string

	// Automatic reconnect after an unexpected drop.
	wantConn       bool
	reconnectN     int
	reconnectAt    time.Time
	reconnectTimer *time.Timer

	mu  sync.Mutex // guards rfs (read by transfer workers and syncers)
	rfs remote.FS

	ctx    context.Context
	cancel context.CancelFunc
	queue  *transfer.Queue
	closed bool

	syncers map[string]*syncer.Syncer // by rule ID

	skipSameSize atomic.Bool

	logMu      sync.Mutex
	logBuf     strings.Builder
	logPending bool
}

func newSession(app *App, p config.Profile, title string) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		app:       app,
		profile:   p,
		title:     title,
		ctx:       ctx,
		cancel:    cancel,
		queue:     transfer.NewQueue(),
		syncers:   map[string]*syncer.Syncer{},
		tabTitles: map[*walk.TabPage]string{},
	}
	s.localModel = newFileModel(false, app.icons)
	s.remoteModel = newFileModel(true, app.icons)
	s.xferModel = &transferModel{connected: func() bool { return s.state == stConnected }}
	s.syncModel = &syncModel{s: s}
	s.termModel = &termModel{s: s}
	return s
}

// isTerminal reports whether this is an SSH session: terminals only, no
// file panes, transfers or sync rules.
func (s *Session) isTerminal() bool {
	return remote.NormalizeProtocol(s.profile.Protocol) == remote.ProtoSSH
}

// remote returns the live connection or nil.
func (s *Session) remote() remote.FS {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rfs == nil {
		return nil
	}
	return s.rfs
}

func (s *Session) glyph(r rune, size int, c walk.Color) interface{} {
	if b := s.app.glyphs.get(r, size, c, s.app.dpi); b != nil {
		return b
	}
	return nil
}

// ---------------------------------------------------------------- layout

func (s *Session) build(tw *walk.TabWidget) error {
	card := SolidColorBrush{Color: colCard}
	var main Widget = HSplitter{
		StretchFactor: 3,
		HandleWidth:   8,
		Children:      []Widget{s.localPane(card), s.remotePane(card)},
	}
	if s.isTerminal() {
		main = s.terminalCard(card)
	}
	err := TabPage{
		AssignTo:   &s.page,
		Title:      s.title,
		Background: SolidColorBrush{Color: colWindow},
		Layout:     VBox{Margins: Margins{Top: 8}, Spacing: 8},
		Children: []Widget{
			s.headerCard(card),
			VSplitter{
				HandleWidth: 8,
				Children:    []Widget{main, s.bottomTabs()},
			},
		},
	}.Create(NewBuilder(s.app.mw))
	if err != nil {
		return err
	}
	// The default edit control limit (~32K characters) is far too small for a log.
	s.logTE.SendMessage(win.EM_LIMITTEXT, 0x7FFFFFFE, 0)
	if err := tw.Pages().Add(s.page); err != nil {
		return err
	}
	// The page gets its final font when added to the tab widget; toolbar
	// buttons are sized for the font they have when inserted, so they come after.
	s.buildToolbars()
	s.updateHeader()
	return nil
}

func (s *Session) subtitle() string {
	cfg := s.profile.Config()
	sub := cfg.User + "@" + cfg.Addr() + "   ·   " + remote.ProtocolLabel(cfg.Protocol)
	switch cfg.Protocol {
	case remote.ProtoFTP:
		sub += " " + T("(şifresiz)")
	case remote.ProtoSFTP, remote.ProtoSSH:
		if cfg.AuthType == remote.AuthKey {
			sub += " · " + T("anahtar ile")
		}
	}
	return sub
}

func (s *Session) headerCard(card Brush) Widget {
	return Composite{
		Background: card,
		Layout:     HBox{Margins: Margins{Left: 14, Top: 6, Right: 6, Bottom: 6}, Spacing: 10},
		Children: []Widget{
			Label{AssignTo: &s.dotLbl, Text: "●", Font: Font{Family: "Segoe UI", PointSize: 18}, TextColor: colGray},
			Composite{
				Layout: VBox{MarginsZero: true, SpacingZero: true},
				Children: []Widget{
					Label{AssignTo: &s.titleLbl, Text: s.title, Font: fontTitle, TextColor: colText},
					Label{AssignTo: &s.subLbl, Text: s.subtitle(), TextColor: colSubtle},
				},
			},
			HSpacer{},
			Label{AssignTo: &s.statusLbl, Text: T("Bağlı değil"), TextColor: colSubtle},
			ToolBar{AssignTo: &s.connTB, ButtonStyle: ToolBarButtonImageBeforeText},
		},
	}
}

func (s *Session) paneHeader(glyph rune, title string, tb **walk.ToolBar) Widget {
	return Composite{
		Layout: HBox{MarginsZero: true, Spacing: 6},
		Children: []Widget{
			ImageView{Image: s.glyph(glyph, 20, colAccent), Mode: ImageViewModeIdeal},
			Label{Text: title, Font: fontSection, TextColor: colText},
			HSpacer{},
			ToolBar{AssignTo: tb, ButtonStyle: ToolBarButtonImageBeforeText},
		},
	}
}

func (s *Session) localPane(card Brush) Widget {
	return Composite{
		Background: card,
		Layout:     VBox{Margins: Margins{Left: 10, Top: 8, Right: 10, Bottom: 6}, Spacing: 6},
		Children: []Widget{
			s.paneHeader(glyphPC, T("Bu bilgisayar"), &s.localTB),
			LineEdit{
				AssignTo:  &s.localPathLE,
				CueBanner: T("Bu bilgisayar"),
				OnKeyDown: func(key walk.Key) {
					if key == walk.KeyReturn {
						s.navigateLocal(strings.TrimSpace(s.localPathLE.Text()), "")
					}
				},
			},
			TableView{
				AssignTo:            &s.localTV,
				Model:               s.localModel,
				MultiSelection:      true,
				LastColumnStretched: true,
				Columns: []TableViewColumn{
					{Title: T("Ad"), Width: 240},
					{Title: T("Boyut"), Width: 80, Alignment: AlignFar},
					{Title: T("Değiştirilme"), Width: 115},
				},
				OnItemActivated: s.localActivated,
				OnKeyDown:       s.localKey,
				ContextMenuItems: []MenuItem{
					Action{Text: T("Sunucuya yükle\tEnter"), OnTriggered: s.uploadSelected},
					Action{Text: T("Aç"), OnTriggered: s.localOpen},
					Action{Text: T("Explorer'da göster"), OnTriggered: s.localReveal},
					Separator{},
					Action{Text: T("Bu klasörü sunucuyla otomatik eşitle..."), OnTriggered: s.syncAddCurrent},
					Separator{},
					Action{Text: T("Yeni klasör...\tF7"), OnTriggered: s.localMkdir},
					Action{Text: T("Yeniden adlandır...\tF2"), OnTriggered: s.localRename},
					Action{Text: T("Sil\tDel"), OnTriggered: s.localDelete},
					Separator{},
					Action{Text: T("Yolu kopyala"), OnTriggered: s.localCopyPath},
					Action{Text: T("Yenile\tF5"), OnTriggered: s.refreshLocal},
				},
			},
			Label{AssignTo: &s.localInfo, TextColor: colSubtle},
		},
	}
}

func (s *Session) remotePane(card Brush) Widget {
	return Composite{
		Background: card,
		Layout:     VBox{Margins: Margins{Left: 10, Top: 8, Right: 10, Bottom: 6}, Spacing: 6},
		Children: []Widget{
			s.paneHeader(glyphServer, T("Sunucu"), &s.remoteTB),
			LineEdit{
				AssignTo:  &s.remotePathLE,
				CueBanner: T("Bağlı değil"),
				OnKeyDown: func(key walk.Key) {
					if key == walk.KeyReturn {
						s.navigateRemote(strings.TrimSpace(s.remotePathLE.Text()), "")
					}
				},
			},
			TableView{
				AssignTo:            &s.remoteTV,
				Model:               s.remoteModel,
				MultiSelection:      true,
				LastColumnStretched: true,
				Columns: []TableViewColumn{
					{Title: T("Ad"), Width: 200},
					{Title: T("Boyut"), Width: 80, Alignment: AlignFar},
					{Title: T("Değiştirilme"), Width: 115},
					{Title: T("İzinler"), Width: 80},
				},
				OnItemActivated: s.remoteActivated,
				OnKeyDown:       s.remoteKey,
				ContextMenuItems: []MenuItem{
					Action{Text: T("Bilgisayara indir\tEnter"), OnTriggered: s.downloadSelected},
					Action{Text: T("Düzenle\tF4"), OnTriggered: s.editSelected},
					Separator{},
					Action{Text: T("Bilgisayardaki açık klasörü buraya otomatik eşitle..."), OnTriggered: s.syncAddCurrent},
					Separator{},
					Action{Text: T("Yeni klasör...\tF7"), OnTriggered: s.remoteMkdir},
					Action{Text: T("Yeniden adlandır...\tF2"), OnTriggered: s.remoteRename},
					Action{Text: T("Sil\tDel"), OnTriggered: s.remoteDelete},
					Action{AssignTo: &s.actChmod, Text: T("İzinler (chmod)..."), OnTriggered: s.remoteChmod},
					Separator{},
					Action{Text: T("Yolu kopyala"), OnTriggered: s.remoteCopyPath},
					Action{Text: T("Yenile\tF5"), OnTriggered: s.refreshRemote},
				},
			},
			Label{AssignTo: &s.remoteInfo, Text: T("Bağlı değil"), TextColor: colSubtle},
		},
	}
}

func (s *Session) bottomTabs() Widget {
	painter := newProgressPainter(s.xferModel, &s.xferTV)
	statusPainter := &syncStatusPainter{s: s}
	pages := []TabPage{
		{
			AssignTo: &s.xferPage,
			Title:    T("Aktarımlar"),
			Layout:   VBox{Margins: Margins{Left: 6, Top: 4, Right: 6, Bottom: 6}, Spacing: 4},
			Children: []Widget{
				Composite{
					Layout: HBox{MarginsZero: true},
					Children: []Widget{
						ToolBar{AssignTo: &s.xferTB, ButtonStyle: ToolBarButtonImageBeforeText},
						HSpacer{},
						CheckBox{
							AssignTo:         &s.skipCB,
							Text:             T("Hedefte aynı boyutta olan dosyaları atla"),
							ToolTipText:      T("Yarıda kalmış klasör aktarımlarını sürdürmek için kullanışlıdır"),
							OnCheckedChanged: func() { s.skipSameSize.Store(s.skipCB.Checked()) },
						},
					},
				},
				TableView{
					AssignTo:            &s.xferTV,
					Model:               s.xferModel,
					MultiSelection:      true,
					AlternatingRowBG:    true,
					LastColumnStretched: true,
					Columns: []TableViewColumn{
						{Title: T("Yön"), Width: 80},
						{Title: T("Ad"), Width: 170},
						{Title: T("Hedef"), Width: 220},
						{Title: T("Boyut"), Width: 130, Alignment: AlignFar},
						{Title: T("İlerleme"), Width: 120, StyleCell: painter.StyleCell},
						{Title: T("Hız (kalan)"), Width: 120, Alignment: AlignFar},
						{Title: T("Durum"), Width: 200},
					},
					OnKeyDown: func(key walk.Key) {
						if key == walk.KeyDelete {
							s.cancelSelectedJobs()
						}
					},
					ContextMenuItems: []MenuItem{
						Action{Text: T("Seçilenleri iptal et\tDel"), OnTriggered: s.cancelSelectedJobs},
						Action{Text: T("Seçilenleri tekrar dene"), OnTriggered: s.retrySelectedJobs},
						Separator{},
						Action{Text: T("Tümünü iptal et"), OnTriggered: s.cancelAllJobs},
						Action{Text: T("Bitenleri temizle"), OnTriggered: func() { s.xferModel.removeFinished(false) }},
						Action{Text: T("Bitenlerin tümünü temizle (hatalılar dahil)"), OnTriggered: func() { s.xferModel.removeFinished(true) }},
					},
				},
			},
		},
		{
			AssignTo: &s.syncPage,
			Title:    T("Otomatik eşitleme"),
			Layout:   VBox{Margins: Margins{Left: 6, Top: 4, Right: 6, Bottom: 6}, Spacing: 4},
			Children: []Widget{
				Composite{
					Layout: HBox{MarginsZero: true},
					Children: []Widget{
						ToolBar{AssignTo: &s.syncTB, ButtonStyle: ToolBarButtonImageBeforeText},
						HSpacer{},
						Label{
							AssignTo:  &s.syncHint,
							Text:      T("Bilgisayardaki klasörde yapılan değişiklikler sunucudaki klasöre kendiliğinden gönderilir."),
							TextColor: colSubtle,
						},
					},
				},
				TableView{
					AssignTo:            &s.syncTV,
					Model:               s.syncModel,
					LastColumnStretched: true,
					Columns: []TableViewColumn{
						{Title: T("Durum"), Width: 150, StyleCell: statusPainter.StyleCell},
						{Title: T("Bilgisayardaki klasör"), Width: 220},
						{Title: T("Sunucudaki klasör"), Width: 200},
						{Title: T("Silmeler"), Width: 125},
						{Title: T("Son eşitleme"), Width: 90},
						{Title: T("Gönderilen"), Width: 115},
						{Title: T("Ayrıntı"), Width: 100},
					},
					OnItemActivated:       s.syncEdit,
					OnCurrentIndexChanged: s.updateSyncActions,
					ContextMenuItems: []MenuItem{
						Action{Text: T("Başlat"), OnTriggered: s.syncStartSelected},
						Action{Text: T("Durdur"), OnTriggered: s.syncStopSelected},
						Action{Text: T("Şimdi baştan karşılaştır"), OnTriggered: s.syncNowSelected},
						Separator{},
						Action{Text: T("Düzenle..."), OnTriggered: s.syncEdit},
						Action{Text: T("Kaldır"), OnTriggered: s.syncRemove},
						Separator{},
						Action{Text: T("Bilgisayardaki klasörü aç"), OnTriggered: s.syncOpenLocal},
					},
				},
			},
		},
	}
	if s.isTerminal() {
		pages = nil // no transfers or sync rules
	}
	pages = append(pages,
		TabPage{
			AssignTo: &s.logPage,
			Title:    T("Günlük"),
			Layout:   VBox{Margins: Margins{Left: 6, Top: 4, Right: 6, Bottom: 6}, Spacing: 4},
			Children: []Widget{
				Composite{
					Layout:   HBox{MarginsZero: true},
					Children: []Widget{ToolBar{AssignTo: &s.logTB, ButtonStyle: ToolBarButtonImageBeforeText}, HSpacer{}},
				},
				TextEdit{
					AssignTo: &s.logTE,
					ReadOnly: true,
					VScroll:  true,
					Font:     Font{Family: "Consolas", PointSize: 9},
				},
			},
		})
	return TabWidget{
		AssignTo:      &s.bottomTW,
		StretchFactor: 2,
		Pages:         pages,
	}
}

func (s *Session) buildToolbars() {
	g, dpi := s.app.glyphs, s.app.dpi
	act := func(glyph rune, col walk.Color, text, tip string, fn func()) *walk.Action {
		return newToolAction(g, dpi, glyph, col, text, tip, fn)
	}

	s.actConnect = act(glyphLink, colGreen, T("Bağlan"), T("Sunucuya bağlan"), s.connect)
	s.actDisconnect = act(glyphPower, colRed, T("Bağlantıyı kes"), T("Bağlantıyı kes"), s.disconnect)
	s.actTerminal = act(glyphTerminal, colText, T("Terminal"), T("Bu bağlantıda yeni bir terminal penceresi aç (Ctrl+T)"), s.openTerminal)
	addActions(s.connTB, s.actTerminal, nil, s.actConnect, s.actDisconnect, nil,
		act(glyphCancel, colText, "", T("Sekmeyi kapat (Ctrl+W)"), func() { s.app.closeSession(s) }))
	// An SSH session has its own "Yeni terminal" button above the list.
	s.actTerminal.SetVisible(!s.isTerminal())

	addActions(s.logTB,
		act(glyphCopy, colText, T("Kopyala"), T("Günlüğü panoya kopyala"), func() { walk.Clipboard().SetText(s.logTE.Text()) }),
		act(glyphClear, colText, T("Temizle"), T("Günlüğü temizle"), func() { s.logTE.SetText("") }),
	)
	if img := g.get(glyphDocument, 16, colText, dpi); img != nil {
		s.logPage.SetImage(img)
	}
	if s.isTerminal() {
		s.buildTerminalToolbar()
		s.updateTerminalActions()
		return
	}

	s.actUpload = act(glyphUpload, colAccent, T("Yükle"), T("Seçilenleri sunucudaki açık klasöre yükle (Enter)"), s.uploadSelected)
	addActions(s.localTB,
		act(glyphUp, colText, "", T("Üst klasör (Backspace)"), s.localUp),
		act(glyphRefresh, colText, "", T("Yenile (F5)"), s.refreshLocal),
		act(glyphHome, colText, "", T("Kullanıcı klasörü"), func() {
			if home, err := os.UserHomeDir(); err == nil {
				s.navigateLocal(home, "")
			}
		}),
		act(glyphOpenFolder, colText, "", T("Klasör seç..."), s.browseLocal),
		act(glyphNewFolder, colText, "", T("Yeni klasör (F7)"), s.localMkdir),
		nil,
		s.actUpload,
	)

	s.remoteActions = []*walk.Action{
		act(glyphUp, colText, "", T("Üst klasör (Backspace)"), s.remoteUp),
		act(glyphRefresh, colText, "", T("Yenile (F5)"), s.refreshRemote),
		act(glyphHome, colText, "", T("Giriş klasörü"), func() { s.navigateRemote(".", "") }),
		act(glyphNewFolder, colText, "", T("Yeni klasör (F7)"), s.remoteMkdir),
		nil,
		act(glyphEdit, colText, T("Düzenle"), T("Seçili metin dosyasını düzenle (F4)"), s.editSelected),
		act(glyphDownload, colAccent, T("İndir"), T("Seçilenleri bilgisayardaki açık klasöre indir (Enter)"), s.downloadSelected),
	}
	addActions(s.remoteTB, s.remoteActions...)

	addActions(s.xferTB,
		act(glyphCancel, colText, T("İptal et"), T("Seçili aktarımları iptal et (Del)"), s.cancelSelectedJobs),
		act(glyphRefresh, colText, T("Tekrar dene"), T("Başarısız ya da iptal edilen seçili aktarımları yeniden kuyruğa al"), s.retrySelectedJobs),
		nil,
		act(glyphClear, colText, T("Bitenleri temizle"), T("Tamamlanan ve iptal edilen aktarımları listeden kaldır"), func() { s.xferModel.removeFinished(false) }),
	)

	s.syncActions = []*walk.Action{
		act(glyphAdd, colAccent, T("Kural ekle"), T("Yeni otomatik eşitleme kuralı"), s.syncAddCurrent),
		act(glyphEdit, colText, "", T("Seçili kuralı düzenle"), s.syncEdit),
		act(glyphDelete, colText, "", T("Seçili kuralı kaldır"), s.syncRemove),
		nil,
		act(glyphPlay, colGreen, T("Başlat"), T("Seçili kuralı başlat"), s.syncStartSelected),
		act(glyphStop, colRed, T("Durdur"), T("Seçili kuralı durdur"), s.syncStopSelected),
		act(glyphSync, colAccent, T("Şimdi eşitle"), T("İki klasörü baştan karşılaştır ve eksikleri gönder"), s.syncNowSelected),
	}
	addActions(s.syncTB, s.syncActions...)

	for page, glyph := range map[*walk.TabPage]rune{s.xferPage: glyphList, s.syncPage: glyphSync} {
		if img := g.get(glyph, 16, colText, dpi); img != nil {
			page.SetImage(img)
		}
	}
	s.updateRemoteActions()
	s.updateSyncActions()
}

// start begins the session: transfer workers, local listing, sync rules and connecting.
func (s *Session) start() {
	if s.isTerminal() {
		s.connect()
		return
	}
	s.queue.RunWorkers(s.ctx, workersPerSession, s.remote,
		func() transfer.Options {
			return transfer.Options{SkipSameSize: s.skipSameSize.Load(), Log: s.logf}
		},
		func(j *transfer.Job, err error) {
			s.app.mw.Synchronize(func() { s.jobFinished(j) })
		})

	dir := s.profile.LocalDir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	s.navigateLocal(dir, "")
	s.syncModel.reset()
	s.startAutoSyncs()
	s.connect()
}

// tick refreshes live values; called twice a second.
func (s *Session) tick(now time.Time) {
	if s.closed {
		return
	}
	if s.isTerminal() {
		if !s.reconnectAt.IsZero() {
			s.updateHeader()
		}
		return
	}
	active, _ := s.xferModel.tick(now)
	s.syncModel.refresh()
	if !s.reconnectAt.IsZero() {
		s.updateHeader()
	}
	xfer := T("Aktarımlar")
	if active > 0 {
		xfer = Tf("Aktarımlar (%d)", active)
	}
	s.setTabTitle(s.xferPage, xfer)
	syncTitle := T("Otomatik eşitleme")
	if n := s.runningSyncs(); n > 0 {
		syncTitle = Tf("Otomatik eşitleme (%d etkin)", n)
	}
	s.setTabTitle(s.syncPage, syncTitle)
}

func (s *Session) setTabTitle(page *walk.TabPage, title string) {
	if s.tabTitles[page] != title {
		s.tabTitles[page] = title
		page.SetTitle(title)
	}
}

// ---------------------------------------------------------------- logging

// logf is safe to call from any goroutine; lines are batched into the UI.
func (s *Session) logf(format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...) + "\r\n"
	s.logMu.Lock()
	s.logBuf.WriteString(line)
	schedule := !s.logPending
	s.logPending = true
	s.logMu.Unlock()
	if schedule {
		s.app.mw.Synchronize(s.flushLog)
	}
}

func (s *Session) flushLog() {
	s.logMu.Lock()
	text := s.logBuf.String()
	s.logBuf.Reset()
	s.logPending = false
	s.logMu.Unlock()
	if s.closed || text == "" {
		return
	}
	const maxLog = 1 << 20
	if s.logTE.TextLength() > maxLog {
		old := s.logTE.Text()
		s.logTE.SetText(old[len(old)-maxLog/2:])
	}
	s.logTE.AppendText(text)
}

// ---------------------------------------------------------------- connection

func (s *Session) setState(st connState, detail string) {
	s.state = st
	s.lastErr = detail
	if s.closed {
		return
	}
	s.updateHeader()
	s.updateRemoteActions()
	s.app.updateStatus()
	s.app.repaintProfiles()
}

func (s *Session) updateHeader() {
	var dot, textCol walk.Color
	var text string
	waiting := s.state == stDisconnected && !s.reconnectAt.IsZero()
	switch {
	case s.state == stConnected:
		dot, textCol, text = colGreen, colGreen, T("Bağlı")
	case s.state == stConnecting:
		dot, textCol, text = colOrange, colOrange, T("Bağlanıyor…")
		if s.reconnectN > 0 {
			text = Tf("Yeniden bağlanıyor (%d. deneme)…", s.reconnectN)
		}
	case waiting:
		left := int(time.Until(s.reconnectAt).Seconds() + 0.5)
		if left < 0 {
			left = 0
		}
		dot, textCol = colOrange, colOrange
		text = Tf("Bağlantı koptu — %d sn sonra yeniden denenecek", left)
	case s.lastErr != "":
		dot, textCol = colRed, colRed
		text = Tf("Bağlı değil: %s", s.lastErr)
		if r := []rune(text); len(r) > 90 {
			text = string(r[:87]) + "…"
		}
	default:
		dot, textCol, text = colGray, colSubtle, T("Bağlı değil")
	}
	if n := s.runningTerminals(); n > 0 && s.state == stConnected {
		text += "  ·  " + Tf("%d terminal", n)
	}
	s.dotLbl.SetTextColor(dot)
	s.statusLbl.SetTextColor(textCol)
	if s.statusLbl.Text() != text {
		s.statusLbl.SetText(text)
	}

	// Only the action that applies is shown.
	s.actConnect.SetVisible(s.state == stDisconnected)
	if waiting {
		s.actConnect.SetText(T("Şimdi bağlan"))
	} else {
		s.actConnect.SetText(T("Bağlan"))
	}
	s.actDisconnect.SetVisible(s.state != stDisconnected || waiting)
	if s.state == stConnecting || waiting {
		s.actDisconnect.SetText(T("Vazgeç"))
	} else {
		s.actDisconnect.SetText(T("Bağlantıyı kes"))
	}
	if img := s.app.glyphs.dot(dot, s.app.dpi); img != nil {
		s.page.SetImage(img)
	}
	s.updateTerminalActions()
}

func (s *Session) updateRemoteActions() {
	connected := s.state == stConnected
	for _, a := range s.remoteActions {
		if a != nil {
			a.SetEnabled(connected)
		}
	}
	if s.actUpload != nil {
		s.actUpload.SetEnabled(connected)
	}
	if s.actChmod != nil {
		rfs := s.remote()
		s.actChmod.SetEnabled(connected && rfs != nil && rfs.Caps().Chmod)
	}
}

// connect is the user's "Bağlan": connect now and keep reconnecting if the
// connection drops later.
func (s *Session) connect() {
	if s.closed {
		return
	}
	s.wantConn = true
	s.stopReconnect()
	s.reconnectN = 0
	if s.state == stDisconnected {
		s.doConnect(true)
	}
}

func (s *Session) doConnect(interactive bool) {
	if s.closed || s.state != stDisconnected {
		return
	}
	s.reconnectAt = time.Time{}
	cfg := s.profile.Config()
	if cfg.AuthType != remote.AuthKey && cfg.Password == "" {
		if !interactive {
			s.wantConn = false
			s.setState(stDisconnected, T("parola gerekli"))
			return
		}
		pw, ok := askText(s.app.mw, T("Parola"), Tf("%s@%s için parola:", cfg.User, cfg.Addr()), "", true)
		if !ok {
			s.wantConn = false
			s.setState(stDisconnected, "")
			return
		}
		cfg.Password = pw
	}

	ctx, cancel := context.WithCancel(s.ctx)
	s.connCancel = cancel
	s.setState(stConnecting, "")
	if s.reconnectN > 0 {
		s.logf(T("Yeniden bağlanılıyor (%d. deneme): %s@%s (%s)"), s.reconnectN, cfg.User, cfg.Addr(), remote.ProtocolLabel(cfg.Protocol))
	} else {
		s.logf(T("Bağlanılıyor: %s@%s (%s)"), cfg.User, cfg.Addr(), remote.ProtocolLabel(cfg.Protocol))
	}

	go func() {
		rfs, cfg, err := s.dial(ctx, cfg, interactive)
		var home string
		if err == nil {
			home, _ = rfs.Getwd()
		}
		s.app.mw.Synchronize(func() {
			cancel()
			s.connCancel = nil
			if s.closed {
				if rfs != nil {
					go rfs.Close() // never block the UI on the network
				}
				return
			}
			if err != nil {
				s.connectFailed(err, interactive)
				return
			}
			// Remember secrets typed during this session so reconnects do not ask again.
			s.profile.Password, s.profile.Passphrase = cfg.Password, cfg.Passphrase
			s.reconnectN = 0

			s.mu.Lock()
			s.rfs = rfs
			s.mu.Unlock()
			s.logf(T("Bağlandı. Sunucu: %s"), rfs.ServerInfo())
			s.remoteModel.showPerms = rfs.Caps().Perms
			s.setState(stConnected, "")
			go s.watch(rfs)
			s.terminalsConnected(interactive)
			if s.isTerminal() {
				return
			}

			start := s.profile.RemoteDir
			if start == "" {
				start = home
			}
			if start == "" {
				start = "."
			}
			if s.remoteDir != "" {
				start = s.remoteDir // reconnect: stay where we were
			}
			s.navigateRemote(start, "")
			s.queue.Notify()
			for _, sy := range s.syncers {
				sy.Kick(false)
			}
		})
	}()
}

func (s *Session) connectFailed(err error, interactive bool) {
	msg := friendlyConnError(err)
	canceled := errors.Is(err, context.Canceled)
	if canceled {
		msg = T("iptal edildi")
	}
	s.logf(T("Bağlantı kurulamadı: %s"), msg)
	if remote.IsAuthError(err) {
		// Ask again next time instead of retrying a wrong secret.
		s.profile.Password, s.profile.Passphrase = "", ""
	}
	rejected := errors.Is(err, remote.ErrHostKeyRejected) || errors.Is(err, remote.ErrCertRejected)
	permanent := canceled || rejected || remote.IsAuthError(err)
	if interactive || permanent || !s.wantConn {
		s.wantConn = false
		if canceled {
			msg = ""
		}
		s.setState(stDisconnected, msg)
		if interactive && !canceled && !rejected {
			msgBox(s.app.mw, T("Bağlantı hatası"), s.title+"\n\n"+friendlyConnError(err), walk.MsgBoxIconError)
		}
		return
	}
	s.setState(stDisconnected, msg)
	s.scheduleReconnect()
}

// scheduleReconnect retries with a growing delay (2 s ... 1 min).
func (s *Session) scheduleReconnect() {
	s.stopReconnect()
	s.reconnectN++
	delay := 2 * time.Second << min(s.reconnectN-1, 5)
	if delay > time.Minute {
		delay = time.Minute
	}
	s.reconnectAt = time.Now().Add(delay)
	s.logf(T("%s sonra yeniden bağlanılacak."), humanize.Duration(delay))
	n := s.reconnectN
	s.reconnectTimer = time.AfterFunc(delay, func() {
		s.app.mw.Synchronize(func() {
			if s.closed || !s.wantConn || s.reconnectN != n || s.state != stDisconnected {
				return
			}
			s.doConnect(false)
		})
	})
	s.updateHeader()
}

func (s *Session) stopReconnect() {
	if s.reconnectTimer != nil {
		s.reconnectTimer.Stop()
		s.reconnectTimer = nil
	}
	s.reconnectAt = time.Time{}
}

// dial runs on a background goroutine; prompts are marshalled to the UI.
func (s *Session) dial(ctx context.Context, cfg remote.Config, interactive bool) (remote.FS, remote.Config, error) {
	for attempt := 0; ; attempt++ {
		conn, err := remote.Open(ctx, cfg, remote.DialOptions{
			HostKeyCallback:     remote.NewHostKeyCallback(s.askHostKey),
			HostKeyAlgorithms:   remote.KnownHostKeyAlgorithms(cfg.Addr()),
			KeyboardInteractive: s.askChallenge,
			CertDecider:         s.askCert,
		})
		if errors.Is(err, remote.ErrPassphraseRequired) && attempt == 0 && interactive {
			var pp string
			var ok bool
			s.app.uiCall(func() {
				pp, ok = askText(s.app.mw, T("Anahtar parolası"), Tf("Özel anahtarın parolası:\n%s", cfg.KeyPath), "", true)
			})
			if !ok {
				return nil, cfg, context.Canceled
			}
			cfg.Passphrase = pp
			continue
		}
		return conn, cfg, err
	}
}

func (s *Session) askHostKey(info remote.HostKeyInfo) bool {
	ok := false
	s.app.uiCall(func() {
		if !s.closed {
			ok = confirmHostKey(s.app.mw, info)
		}
	})
	if ok {
		s.logf(T("Sunucu anahtarı kaydedildi: %s %s"), info.KeyType, info.Fingerprint)
	}
	return ok
}

func (s *Session) askCert(info remote.CertInfo) bool {
	ok := false
	s.app.uiCall(func() {
		if !s.closed {
			ok = confirmCert(s.app.mw, info)
		}
	})
	if ok {
		s.logf(T("Sunucu sertifikası kaydedildi: %s"), info.Fingerprint)
	}
	return ok
}

func (s *Session) askChallenge(name, instruction string, questions []string, echos []bool) ([]string, error) {
	var answers []string
	ok := false
	s.app.uiCall(func() {
		if s.closed {
			return
		}
		title := name
		if title == "" {
			title = Tf("Sunucu doğrulaması — %s", s.title)
		}
		answers, ok = askPrompts(s.app.mw, title, instruction, questions, echos)
	})
	if !ok {
		return nil, context.Canceled
	}
	return answers, nil
}

func (s *Session) watch(c remote.FS) {
	<-c.Done()
	s.app.mw.Synchronize(func() {
		s.mu.Lock()
		current := s.rfs == c
		if current {
			s.rfs = nil
		}
		s.mu.Unlock()
		if !current || s.closed {
			return
		}
		if s.wantConn {
			s.logf("%s", T("Bağlantı beklenmedik biçimde koptu."))
			s.setState(stDisconnected, T("bağlantı koptu"))
			s.scheduleReconnect()
		} else {
			s.logf("%s", T("Bağlantı kapatıldı."))
			s.setState(stDisconnected, "")
		}
		if s.remoteInfo != nil {
			s.remoteInfo.SetText(T("Bağlı değil"))
		}
	})
}

func (s *Session) disconnect() {
	switch {
	case s.state == stConnecting:
		s.wantConn = false
		if s.connCancel != nil {
			s.connCancel()
		}
	case s.state == stConnected:
		var warn []string
		if n := s.runningJobs(); n > 0 {
			warn = append(warn, Tf("%d aktarım yarıda kalacak.", n))
		}
		if n := s.runningSyncs(); n > 0 {
			warn = append(warn, Tf("%d otomatik eşitleme, yeniden bağlanana kadar bekleyecek.", n))
		}
		if len(warn) > 0 && msgBox(s.app.mw, T("Bağlantıyı kes"),
			strings.Join(warn, "\n")+"\n\n"+T("Bağlantı kesilsin mi?"),
			walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
			return
		}
		s.wantConn = false
		s.mu.Lock()
		c := s.rfs
		s.mu.Unlock()
		if c != nil {
			go c.Close() // never block the UI on the network
		}
	default: // waiting to reconnect
		s.wantConn = false
		s.stopReconnect()
		s.logf("%s", T("Yeniden bağlanma durduruldu."))
		s.setState(stDisconnected, "")
	}
}

// Close tears the session down; the tab is removed by the caller.
func (s *Session) Close() {
	s.closed = true
	s.wantConn = false
	s.stopReconnect()
	if s.connCancel != nil {
		s.connCancel()
	}
	s.closeTerminals()
	for _, sy := range s.syncers {
		sy.Stop()
	}
	s.cancel() // stops workers and cancels every job
	s.mu.Lock()
	c := s.rfs
	s.rfs = nil
	s.mu.Unlock()
	if c != nil {
		go c.Close() // never block the UI on the network
	}
}

func friendlyConnError(err error) string {
	msg := err.Error()
	switch {
	case remote.IsAuthError(err):
		return T("kimlik doğrulama başarısız (kullanıcı adı, parola veya anahtar hatalı)")
	case errors.Is(err, remote.ErrFTPTimeout), strings.Contains(msg, "i/o timeout"):
		return T("zaman aşımı: sunucuya ulaşılamadı")
	case strings.Contains(msg, "actively refused"), strings.Contains(msg, "connection refused"):
		return T("bağlantı reddedildi (port kapalı olabilir)")
	case strings.Contains(msg, "no such host"):
		return T("sunucu adı çözümlenemedi")
	case errors.Is(err, remote.ErrHostKeyRejected):
		return T("sunucu anahtarı reddedildi")
	case errors.Is(err, remote.ErrCertRejected):
		return T("sunucu sertifikası reddedildi")
	case strings.Contains(msg, "first record does not look like a TLS handshake"),
		strings.Contains(msg, "tls: "):
		return Tf("TLS hatası (sunucu bu FTPS türünü desteklemiyor olabilir; diğer FTPS seçeneğini deneyin): %s", msg)
	}
	return msg
}
