// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/alptekinsunnetci/winSftpClient/internal/config"
	"github.com/alptekinsunnetci/winSftpClient/internal/humanize"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

var uiFont = Font{Family: "Segoe UI", PointSize: 9}

type profileAction int

const (
	actCancel profileAction = iota
	actConnect
	actSave
	actSaveConnect
)

// protocolChoices are the protocol combo box entries, in protocols order.
func protocolChoices() []string {
	return []string{
		T("SFTP — SSH üzerinden güvenli aktarım"),
		T("FTP — şifrelenmemiş"),
		T("FTPS — açık TLS (AUTH TLS)"),
		T("FTPS — örtük TLS"),
		T("SSH — terminal (komut satırı)"),
	}
}

// runProfileDialog edits a copy of p. The returned profile is only valid when
// the action is not actCancel.
// labelCol is the width of the label column, the same in every group of the
// connection dialog so that the fields line up.
var labelCol = Size{Width: 115}

func runProfileDialog(owner walk.Form, icon *walk.Icon, title string, p config.Profile) (profileAction, config.Profile) {
	var (
		dlg                                        *walk.Dialog
		nameLE, hostLE, userLE, pwLE, keyLE, ppLE  *walk.LineEdit
		localLE, remoteLE                          *walk.LineEdit
		portNE                                     *walk.NumberEdit
		protoCB, authCB                            *walk.ComboBox
		savePwCB                                   *walk.CheckBox
		keyBtn                                     *walk.PushButton
		warnLbl, sshLbl, keyLbl, ppLbl             *walk.Label
		keyRow                                     *walk.Composite
		foldersGB                                  *walk.GroupBox
		connectPB, savePB, saveConnectPB, cancelPB *walk.PushButton
	)
	action := actCancel
	p.Protocol = remote.NormalizeProtocol(p.Protocol)
	if p.Port == 0 {
		p.Port = remote.DefaultPort(p.Protocol)
	}
	protoIdx := 0
	for i, x := range remote.Protocols {
		if x == p.Protocol {
			protoIdx = i
		}
	}
	authIdx := 0
	if p.AuthType == remote.AuthKey {
		authIdx = 1
	}
	lastProto := p.Protocol

	currentProto := func() string {
		if i := protoCB.CurrentIndex(); i >= 0 && i < len(remote.Protocols) {
			return remote.Protocols[i]
		}
		return remote.ProtoSFTP
	}
	updateAuth := func() {
		isSSH := remote.IsSSH(currentProto())
		if !isSSH && authCB.CurrentIndex() != 0 {
			authCB.SetCurrentIndex(0)
		}
		authCB.SetEnabled(isSSH)
		isKey := isSSH && authCB.CurrentIndex() == 1
		pwLE.SetEnabled(!isKey)
		for _, w := range []walk.Widget{keyRow, keyLE, keyBtn, ppLE, keyLbl, ppLbl} {
			w.SetVisible(isSSH)
			w.SetEnabled(isKey)
		}
	}
	// An SSH (terminal) connection has no file panes, so no start folders.
	updateKind := func() {
		terminal := currentProto() == remote.ProtoSSH
		sshLbl.SetVisible(terminal)
		foldersGB.SetVisible(!terminal)
	}
	updateProto := func() {
		proto := currentProto()
		// Follow the protocol's usual port unless the user picked another one.
		if int(portNE.Value()) == remote.DefaultPort(lastProto) {
			portNE.SetValue(float64(remote.DefaultPort(proto)))
		}
		lastProto = proto
		warnLbl.SetVisible(proto == remote.ProtoFTP)
		updateAuth()
		updateKind()
	}

	collect := func() bool {
		host := strings.TrimSpace(hostLE.Text())
		port := int(portNE.Value())
		// Accept "host:port" and URLs such as ftp://host:21/path.
		if i := strings.Index(host, "://"); i >= 0 {
			host = host[i+3:]
			if j := strings.IndexAny(host, "/?"); j >= 0 {
				host = host[:j]
			}
			if k := strings.LastIndex(host, "@"); k >= 0 {
				host = host[k+1:]
			}
		}
		if h, pt, err := net.SplitHostPort(host); err == nil {
			if n, err := strconv.Atoi(pt); err == nil && n > 0 && n < 65536 {
				host, port = h, n
			}
		}
		host = strings.Trim(host, "[]")
		user := strings.TrimSpace(userLE.Text())
		isKey := remote.IsSSH(currentProto()) && authCB.CurrentIndex() == 1
		switch {
		case host == "":
			msgBox(dlg, T("Eksik bilgi"), T("Sunucu adresi girin."), walk.MsgBoxIconWarning)
			hostLE.SetFocus()
			return false
		case user == "":
			msgBox(dlg, T("Eksik bilgi"), T("Kullanıcı adı girin (anonim FTP için: anonymous)."), walk.MsgBoxIconWarning)
			userLE.SetFocus()
			return false
		case isKey && strings.TrimSpace(keyLE.Text()) == "":
			msgBox(dlg, T("Eksik bilgi"), T("Özel anahtar dosyasını seçin."), walk.MsgBoxIconWarning)
			keyLE.SetFocus()
			return false
		}
		p.Name = strings.TrimSpace(nameLE.Text())
		p.Protocol = currentProto()
		p.Host = host
		p.Port = port
		p.User = user
		p.AuthType = remote.AuthPassword
		if isKey {
			p.AuthType = remote.AuthKey
		}
		p.Password = pwLE.Text()
		p.KeyPath = strings.TrimSpace(keyLE.Text())
		p.Passphrase = ppLE.Text()
		p.SavePassword = savePwCB.Checked()
		p.LocalDir = strings.TrimSpace(localLE.Text())
		p.RemoteDir = strings.TrimSpace(remoteLE.Text())
		if p.Protocol == remote.ProtoSSH {
			if n := len(p.SyncRules); n > 0 && msgBox(dlg, T("SSH — terminal"),
				Tf("Bu bağlantının %d otomatik eşitleme kuralı var; SSH bağlantısında dosya aktarılmadığı için silinecek. Devam edilsin mi?", n),
				walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
				return false
			}
			p.LocalDir, p.RemoteDir, p.SyncRules = "", "", nil
		}
		return true
	}
	finish := func(a profileAction) func() {
		return func() {
			if collect() {
				action = a
				dlg.Accept()
			}
		}
	}
	browseKey := func() {
		fd := walk.FileDialog{
			Title:    T("Özel anahtar dosyası"),
			Filter:   T("Tüm dosyalar (*.*)") + "|*.*|" + T("OpenSSH anahtarları (id_*)") + "|id_*",
			FilePath: keyLE.Text(),
		}
		if home, err := os.UserHomeDir(); err == nil && keyLE.Text() == "" {
			fd.InitialDirPath = home + `\.ssh`
		}
		if ok, _ := fd.ShowOpen(dlg); ok {
			keyLE.SetText(fd.FilePath)
		}
	}
	browseLocal := func() {
		fd := walk.FileDialog{Title: T("Yerel başlangıç klasörü"), FilePath: localLE.Text()}
		if ok, _ := fd.ShowBrowseFolder(dlg); ok {
			localLE.SetText(fd.FilePath)
		}
	}

	err := Dialog{
		AssignTo:      &dlg,
		Title:         title,
		Font:          uiFont,
		DefaultButton: &saveConnectPB,
		CancelButton:  &cancelPB,
		MinSize:       Size{Width: 600},
		Layout:        VBox{Margins: Margins{Left: 12, Top: 12, Right: 12, Bottom: 12}, Spacing: 10},
		Children: []Widget{
			GroupBox{
				Title:  T("Sunucu"),
				Layout: Grid{Columns: 4, Spacing: 6},
				Children: []Widget{
					Label{Text: T("Bağlantı adı:"), MinSize: labelCol},
					LineEdit{AssignTo: &nameLE, Text: p.Name, CueBanner: T("ör. Web sitesi"), ColumnSpan: 3},
					Label{Text: T("Protokol:"), MinSize: labelCol},
					ComboBox{
						AssignTo:              &protoCB,
						Model:                 protocolChoices(),
						CurrentIndex:          protoIdx,
						OnCurrentIndexChanged: func() { updateProto() },
						ColumnSpan:            3,
					},
					Label{
						AssignTo:   &sshLbl,
						Text:       T("Yalnızca terminal: kabuk ayrı bir konsol penceresinde açılır.\nSFTP bağlantılarında da Terminal düğmesiyle kabuk açabilirsiniz."),
						TextColor:  colSubtle,
						ColumnSpan: 4,
					},
					Label{
						AssignTo:   &warnLbl,
						Text:       T("⚠ FTP şifrelenmez: parola ve dosyalar ağda açık metin olarak gider.\n     Sunucu destekliyorsa FTPS ya da SFTP seçin."),
						TextColor:  colOrange,
						ColumnSpan: 4,
					},
					Label{Text: T("Sunucu:"), MinSize: labelCol},
					LineEdit{AssignTo: &hostLE, Text: p.Host, CueBanner: T("alanadi.com veya 10.0.0.5")},
					Label{Text: T("Port:")},
					NumberEdit{AssignTo: &portNE, Value: float64(p.Port), MinValue: 1, MaxValue: 65535, Decimals: 0, MinSize: Size{Width: 70}, MaxSize: Size{Width: 80}},
					Label{Text: T("Kullanıcı adı:"), MinSize: labelCol},
					LineEdit{AssignTo: &userLE, Text: p.User, ColumnSpan: 3},
				},
			},
			GroupBox{
				Title: T("Kimlik doğrulama"),
				// Two columns and no spanning: hiding the key rows must not move the others.
				Layout: Grid{Columns: 2, Spacing: 6},
				Children: []Widget{
					Label{Text: T("Yöntem:"), MinSize: labelCol},
					ComboBox{
						AssignTo:              &authCB,
						Model:                 []string{T("Parola"), T("Özel anahtar (OpenSSH biçimi)")},
						CurrentIndex:          authIdx,
						OnCurrentIndexChanged: func() { updateAuth() },
					},
					Label{Text: T("Parola:"), MinSize: labelCol},
					LineEdit{AssignTo: &pwLE, Text: p.Password, PasswordMode: true, CueBanner: T("boş bırakılırsa bağlanırken sorulur")},
					Label{AssignTo: &keyLbl, Text: T("Anahtar dosyası:"), MinSize: labelCol},
					Composite{
						AssignTo: &keyRow,
						Layout:   HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							LineEdit{AssignTo: &keyLE, Text: p.KeyPath},
							PushButton{AssignTo: &keyBtn, Text: T("Gözat..."), OnClicked: browseKey},
						},
					},
					Label{AssignTo: &ppLbl, Text: T("Anahtar parolası:"), MinSize: labelCol},
					LineEdit{AssignTo: &ppLE, Text: p.Passphrase, PasswordMode: true, CueBanner: T("anahtar şifreli değilse boş bırakın")},
					Label{}, // keeps the check box in line with the fields
					CheckBox{
						AssignTo: &savePwCB,
						Text:     T("Parolaları kaydet (Windows hesabınıza özel şifrelenir)"),
						Checked:  p.SavePassword,
					},
				},
			},
			GroupBox{
				AssignTo: &foldersGB,
				Title:    T("Başlangıç klasörleri"),
				Layout:   Grid{Columns: 3, Spacing: 6},
				Children: []Widget{
					Label{Text: T("Bu bilgisayar:"), MinSize: labelCol},
					LineEdit{AssignTo: &localLE, Text: p.LocalDir, CueBanner: T("boş bırakılırsa kullanıcı klasörü")},
					PushButton{Text: T("Gözat..."), OnClicked: browseLocal},
					Label{Text: T("Sunucu:"), MinSize: labelCol},
					LineEdit{AssignTo: &remoteLE, Text: p.RemoteDir, CueBanner: T("boş bırakılırsa giriş klasörü"), ColumnSpan: 2},
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					PushButton{AssignTo: &connectPB, Text: T("Yalnızca bağlan"), ToolTipText: T("Listeye kaydetmeden bağlan"), OnClicked: finish(actConnect)},
					PushButton{AssignTo: &savePB, Text: T("Kaydet"), OnClicked: finish(actSave)},
					PushButton{AssignTo: &saveConnectPB, Text: T("Kaydet ve bağlan"), OnClicked: finish(actSaveConnect)},
					PushButton{AssignTo: &cancelPB, Text: T("İptal"), OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(owner)
	if err != nil {
		msgBox(owner, T("Hata"), err.Error(), walk.MsgBoxIconError)
		return actCancel, p
	}
	if icon != nil {
		dlg.SetIcon(icon)
	}
	warnLbl.SetVisible(p.Protocol == remote.ProtoFTP)
	updateAuth()
	updateKind()
	if p.Host == "" {
		hostLE.SetFocus()
	}
	dlg.Run()
	return action, p
}

// askText shows a one-line input dialog.
func askText(owner walk.Form, title, label, initial string, password bool) (string, bool) {
	var dlg *walk.Dialog
	var le *walk.LineEdit
	var okPB, cancelPB *walk.PushButton
	accepted := false
	value := ""

	err := Dialog{
		AssignTo:      &dlg,
		Title:         title,
		Font:          uiFont,
		DefaultButton: &okPB,
		CancelButton:  &cancelPB,
		MinSize:       Size{Width: 400},
		Layout:        VBox{},
		Children: []Widget{
			Label{Text: label},
			LineEdit{AssignTo: &le, Text: initial, PasswordMode: password},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					// Read the value here: the controls are gone once Run returns.
					PushButton{AssignTo: &okPB, Text: T("Tamam"), OnClicked: func() { value, accepted = le.Text(), true; dlg.Accept() }},
					PushButton{AssignTo: &cancelPB, Text: T("İptal"), OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(owner)
	if err != nil {
		return "", false
	}
	inheritIcon(dlg, owner)
	le.SetFocus()
	if initial != "" {
		// Select the name without its extension, like Explorer does.
		end := len([]rune(initial))
		if i := strings.LastIndex(initial, "."); i > 0 && !password {
			end = len([]rune(initial[:i]))
		}
		le.SetTextSelection(0, end)
	}
	dlg.Run()
	return value, accepted
}

// askPrompts answers a keyboard-interactive challenge (e.g. OTP codes).
func askPrompts(owner walk.Form, title, instruction string, questions []string, echos []bool) ([]string, bool) {
	var dlg *walk.Dialog
	var okPB, cancelPB *walk.PushButton
	edits := make([]*walk.LineEdit, len(questions))
	var answers []string
	accept := func() {
		answers = make([]string, len(edits))
		for i, le := range edits {
			answers[i] = le.Text()
		}
		dlg.Accept()
	}

	children := []Widget{}
	if strings.TrimSpace(instruction) != "" {
		children = append(children, Label{Text: instruction, ColumnSpan: 2})
	}
	for i, q := range questions {
		children = append(children,
			Label{Text: strings.TrimSpace(q)},
			LineEdit{AssignTo: &edits[i], PasswordMode: !echos[i]},
		)
	}
	children = append(children, Composite{
		ColumnSpan: 2,
		Layout:     HBox{MarginsZero: true},
		Children: []Widget{
			HSpacer{},
			PushButton{AssignTo: &okPB, Text: T("Tamam"), OnClicked: accept},
			PushButton{AssignTo: &cancelPB, Text: T("İptal"), OnClicked: func() { dlg.Cancel() }},
		},
	})

	err := Dialog{
		AssignTo:      &dlg,
		Title:         title,
		Font:          uiFont,
		DefaultButton: &okPB,
		CancelButton:  &cancelPB,
		MinSize:       Size{Width: 420},
		Layout:        Grid{Columns: 2},
		Children:      children,
	}.Create(owner)
	if err != nil {
		return nil, false
	}
	inheritIcon(dlg, owner)
	if len(edits) > 0 && edits[0] != nil {
		edits[0].SetFocus()
	}
	dlg.Run()
	return answers, answers != nil
}

// inheritIcon gives a dialog its owner's title-bar icon, so every window of
// the program carries the same icon.
func inheritIcon(dlg *walk.Dialog, owner walk.Form) {
	if dlg == nil || owner == nil {
		return
	}
	if icon := owner.Icon(); icon != nil {
		dlg.SetIcon(icon)
	}
}

// confirmHostKey asks whether to trust a server key.
func confirmHostKey(owner walk.Form, info remote.HostKeyInfo) bool {
	if info.Changed {
		msg := Tf("UYARI: %s sunucusunun anahtarı DEĞİŞMİŞ!\n\n"+
			"Sunucu yeniden kurulmuş olabilir; ancak biri bağlantınızı ele geçirmeye de çalışıyor olabilir (ortadaki adam saldırısı).\n\n"+
			"Yeni anahtar türü: %s\nYeni parmak izi: %s\n\n"+
			"Değişikliğin nedenini bilmiyorsanız \"Hayır\" deyin ve sunucu yöneticinize danışın.\n\n"+
			"Yeni anahtara güvenilip kaydedilsin mi?", info.Host, info.KeyType, info.Fingerprint)
		return msgBox(owner, T("Sunucu anahtarı değişti"), msg,
			walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) == win.IDYES
	}
	msg := Tf("%s sunucusuna ilk kez bağlanıyorsunuz; sunucunun kimliği henüz doğrulanmadı.\n\n"+
		"Anahtar türü: %s\nParmak izi: %s\n\n"+
		"Parmak izini sunucu yöneticinizden doğrulayabilirsiniz.\n\n"+
		"Bu sunucuya güvenip anahtarı kaydetmek istiyor musunuz?", info.Host, info.KeyType, info.Fingerprint)
	return msgBox(owner, T("Bilinmeyen sunucu"), msg, walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == win.IDYES
}

// confirmCert asks whether to trust an FTPS certificate the system rejected.
func confirmCert(owner walk.Form, info remote.CertInfo) bool {
	details := Tf("Sunucu: %s\nKonu: %s\nVeren: %s\nGeçerlilik sonu: %s\nSHA-256 parmak izi:\n%s",
		info.Host, info.Subject, info.Issuer, humanize.Time(info.NotAfter), info.Fingerprint)
	if info.Changed {
		msg := Tf("UYARI: Bu sunucunun TLS sertifikası, daha önce güvendiğiniz sertifikadan FARKLI!\n\n"+
			"Sertifika yenilenmiş olabilir; ancak biri bağlantınızı ele geçirmeye de çalışıyor olabilir.\n\n"+
			"%s\n\n%s\n\nYeni sertifikaya güvenilip kaydedilsin mi?", info.Problem, details)
		return msgBox(owner, T("Sunucu sertifikası değişti"), msg,
			walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) == win.IDYES
	}
	msg := Tf("Sunucunun TLS sertifikası Windows tarafından doğrulanamadı.\n\n%s\n\n%s"+
		"\n\nSertifikayı tanıyorsanız (ör. sunucu yöneticisinden aldığınız parmak iziyle aynıysa) güvenebilirsiniz.\n\n"+
		"Bu sertifikaya güvenip kaydetmek istiyor musunuz?", info.Problem, details)
	return msgBox(owner, T("Doğrulanamayan sertifika"), msg,
		walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) == win.IDYES
}
