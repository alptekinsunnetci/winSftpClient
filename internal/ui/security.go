// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"errors"
	"unicode/utf8"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/config"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

// minMasterPassword is the shortest master password accepted.
const minMasterPassword = 8

// unlockStore asks for the master password until the store opens. It
// returns false when the user quits instead.
func unlockStore(store *config.Store, icon *walk.Icon) bool {
	for store.Locked() {
		var dlg *walk.Dialog
		var pwLE *walk.LineEdit
		var errLbl *walk.Label
		var okPB, quitPB *walk.PushButton
		const cmdForgot = 100

		tryUnlock := func() {
			err := store.Unlock(pwLE.Text())
			switch {
			case err == nil:
				dlg.Accept()
			case errors.Is(err, config.ErrWrongPassword):
				errLbl.SetText(T("Parola yanlış. Tekrar deneyin."))
				pwLE.SetText("")
				pwLE.SetFocus()
			default:
				errLbl.SetText(err.Error())
			}
		}
		err := Dialog{
			AssignTo:      &dlg,
			Title:         appinfo.Name + " — " + T("Kilitli"),
			Font:          uiFont,
			DefaultButton: &okPB,
			CancelButton:  &quitPB,
			MinSize:       Size{Width: 440},
			Layout:        VBox{Margins: Margins{Left: 16, Top: 14, Right: 16, Bottom: 12}, Spacing: 8},
			Children: []Widget{
				// TextLabel wraps: translations of the heading are much longer than the Turkish.
				TextLabel{Text: T("Kayıtlı bağlantılar ana parolayla şifrelenmiş."), Font: fontSection, MinSize: Size{Width: 400}},
				TextLabel{Text: T("Devam etmek için ana parolayı girin:"), MinSize: Size{Width: 400}},
				LineEdit{AssignTo: &pwLE, PasswordMode: true},
				Label{AssignTo: &errLbl, TextColor: colRed},
				Composite{
					Layout: HBox{MarginsZero: true},
					Children: []Widget{
						LinkLabel{Text: `<a id="forgot">` + T("Parolamı unuttum...") + `</a>`, OnLinkActivated: func(*walk.LinkLabelLink) {
							dlg.Close(cmdForgot)
						}},
						HSpacer{},
						PushButton{AssignTo: &okPB, Text: T("Kilidi aç"), OnClicked: tryUnlock},
						PushButton{AssignTo: &quitPB, Text: T("Çıkış"), OnClicked: func() { dlg.Cancel() }},
					},
				},
			},
		}.Create(nil)
		if err != nil {
			msgBox(nil, appinfo.Name, err.Error(), walk.MsgBoxIconError)
			return false
		}
		if icon != nil {
			dlg.SetIcon(icon)
		}
		pwLE.SetFocus()
		switch dlg.Run() {
		case walk.DlgCmdOK:
		case cmdForgot:
			if msgBox(nil, T("Parolamı unuttum"),
				T("Ana parola olmadan kayıtlı bağlantılar açılamaz; parolayı sıfırlamanın bir yolu yoktur.\n\n"+
					"Kayıtlı bağlantılar bir yedek dosyasına taşınsın ve boş bir listeyle başlansın mı? "+
					"Parolayı hatırlarsanız yedek dosya yeniden kullanılabilir."),
				walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) == win.IDYES {
				backup, err := store.ResetLocked()
				if err != nil {
					msgBox(nil, appinfo.Name, err.Error(), walk.MsgBoxIconError)
					return false
				}
				msgBox(nil, appinfo.Name, Tf("Eski kayıtlar şu dosyada saklandı:\n%s", backup), walk.MsgBoxIconInformation)
			}
		default:
			return false
		}
	}
	return true
}

// passwordDialog asks for a new master password (twice) and, when
// needCurrent, the current one first. It returns ok=false on cancel.
func passwordDialog(owner walk.Form, title string, needCurrent, needNew bool, check func(current string) bool) (current, next string, ok bool) {
	var dlg *walk.Dialog
	var curLE, newLE, againLE *walk.LineEdit
	var errLbl *walk.Label
	var okPB, cancelPB *walk.PushButton

	var rows []Widget
	if needCurrent {
		rows = append(rows, Label{Text: T("Geçerli ana parola:"), MinSize: labelCol}, LineEdit{AssignTo: &curLE, PasswordMode: true})
	}
	if needNew {
		rows = append(rows,
			Label{Text: T("Yeni ana parola:"), MinSize: labelCol}, LineEdit{AssignTo: &newLE, PasswordMode: true},
			Label{Text: T("Yeni ana parola (tekrar):"), MinSize: labelCol}, LineEdit{AssignTo: &againLE, PasswordMode: true},
		)
	}
	children := []Widget{
		Composite{Layout: Grid{Columns: 2, MarginsZero: true}, Children: rows},
	}
	if needNew {
		children = append(children, TextLabel{
			Text:      Tf("En az %d karakter. Unutulursa kayıtlı bağlantılar açılamaz; bir yere güvenle not edin.", minMasterPassword),
			TextColor: colSubtle,
			MinSize:   Size{Width: 440},
		})
	}
	children = append(children,
		Label{AssignTo: &errLbl, TextColor: colRed},
		Composite{
			Layout: HBox{MarginsZero: true},
			Children: []Widget{
				HSpacer{},
				PushButton{AssignTo: &okPB, Text: T("Tamam"), OnClicked: func() {
					if needCurrent && !check(curLE.Text()) {
						errLbl.SetText(T("Geçerli ana parola yanlış."))
						curLE.SetFocus()
						return
					}
					if needNew {
						if utf8.RuneCountInString(newLE.Text()) < minMasterPassword {
							errLbl.SetText(Tf("Ana parola en az %d karakter olmalı.", minMasterPassword))
							newLE.SetFocus()
							return
						}
						if newLE.Text() != againLE.Text() {
							errLbl.SetText(T("Yeni parolalar birbirini tutmuyor."))
							againLE.SetFocus()
							return
						}
						next = newLE.Text()
					}
					if needCurrent {
						current = curLE.Text()
					}
					ok = true
					dlg.Accept()
				}},
				PushButton{AssignTo: &cancelPB, Text: T("İptal"), OnClicked: func() { dlg.Cancel() }},
			},
		},
	)
	err := Dialog{
		AssignTo:      &dlg,
		Title:         title,
		Font:          uiFont,
		DefaultButton: &okPB,
		CancelButton:  &cancelPB,
		MinSize:       Size{Width: 480},
		Layout:        VBox{Margins: Margins{Left: 14, Top: 12, Right: 14, Bottom: 10}, Spacing: 6},
		Children:      children,
	}.Create(owner)
	if err != nil {
		return "", "", false
	}
	inheritIcon(dlg, owner)
	if curLE != nil {
		curLE.SetFocus()
	} else if newLE != nil {
		newLE.SetFocus()
	}
	dlg.Run()
	return current, next, ok
}

func (a *App) setMasterPassword() {
	_, pw, ok := passwordDialog(a.mw, T("Ana parola belirle"), false, true, nil)
	if !ok {
		return
	}
	if err := a.store.SetMasterPassword(pw); err != nil {
		msgBox(a.mw, T("Ana parola"), err.Error(), walk.MsgBoxIconError)
		return
	}
	a.updateSecurityActions()
	msgBox(a.mw, T("Ana parola"), T("Kayıtlı bağlantılar artık ana parolayla şifreleniyor. Program her açılışta parolayı soracak."), walk.MsgBoxIconInformation)
}

func (a *App) changeMasterPassword() {
	_, pw, ok := passwordDialog(a.mw, T("Ana parolayı değiştir"), true, true, a.store.CheckMasterPassword)
	if !ok {
		return
	}
	if err := a.store.SetMasterPassword(pw); err != nil {
		msgBox(a.mw, T("Ana parola"), err.Error(), walk.MsgBoxIconError)
		return
	}
	msgBox(a.mw, T("Ana parola"), T("Ana parola değiştirildi."), walk.MsgBoxIconInformation)
}

func (a *App) removeMasterPassword() {
	if _, _, ok := passwordDialog(a.mw, T("Ana parolayı kaldır"), true, false, a.store.CheckMasterPassword); !ok {
		return
	}
	if err := a.store.RemoveMasterPassword(); err != nil {
		msgBox(a.mw, T("Ana parola"), err.Error(), walk.MsgBoxIconError)
		return
	}
	a.updateSecurityActions()
	msgBox(a.mw, T("Ana parola"), T("Ana parola kaldırıldı. Kayıtlı parolalar yine Windows hesabınıza bağlı olarak (DPAPI) şifreli tutuluyor."), walk.MsgBoxIconInformation)
}

// forgetSavedPasswords removes every saved password and key passphrase.
func (a *App) forgetSavedPasswords() {
	n := 0
	for _, p := range a.store.Profiles {
		if p.SavePassword && (p.Password != "" || p.Passphrase != "") {
			n++
		}
	}
	if n == 0 {
		msgBox(a.mw, T("Kayıtlı parolaları sil"), T("Kayıtlı parola yok."), walk.MsgBoxIconInformation)
		return
	}
	if msgBox(a.mw, T("Kayıtlı parolaları sil"),
		Tf("%d bağlantının kayıtlı parolası silinsin mi? Bağlantılar kalır; bağlanırken parola sorulur.", n),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != win.IDYES {
		return
	}
	for _, p := range a.store.Profiles {
		p.SavePassword = false
		p.Password, p.Passphrase = "", ""
	}
	if err := a.store.Save(); err != nil {
		msgBox(a.mw, T("Kayıtlı parolaları sil"), err.Error(), walk.MsgBoxIconError)
	}
}

func (a *App) updateSecurityActions() {
	has := a.store.HasMasterPassword()
	a.actSetMaster.SetVisible(!has)
	a.actChangeMaster.SetVisible(has)
	a.actRemoveMaster.SetVisible(has)
}

// securityInfo explains what is stored where and how it is protected.
func (a *App) securityInfo() {
	dir, _ := appinfo.DataDir()
	master := T("Ana parola: kapalı. Ayarlar menüsünden açabilirsiniz.")
	if a.store.HasMasterPassword() {
		master = T("Ana parola: açık. sessions.json dosyasının tamamı AES-256-GCM ile şifreli; anahtar parolanızdan Argon2id ile türetiliyor.")
	}
	msgBox(a.mw, T("Güvenlik ve gizlilik"),
		Tf("Ayarlar şu klasörde tutulur:\n%s\n\n", dir)+
			T("• Klasörün erişim izinleri yalnızca sizin Windows hesabınıza (ve SYSTEM'e) açıktır.\n"+
				"• Kaydedilen parolalar Windows DPAPI ile şifrelenir: yalnızca bu bilgisayardaki aynı Windows kullanıcısı çözebilir. Dosya başka bir bilgisayara kopyalansa da okunamaz.\n"+
				"• known_hosts ve known_certs dosyalarındaki sunucu adları özetlenerek (hash) saklanır.\n"+
				"• Parolayı kaydetmezseniz her bağlanışta sorulur ve hiçbir yere yazılmaz.\n\n")+
			master+"\n\n"+
			T("Kalan riskler: Hesabınızda çalışan kötü amaçlı bir program, sizin adınıza parolaları çözebilir ya da klavyenizi dinleyebilir. "+
				"Düz FTP parolayı ağda şifresiz gönderir; mümkünse SFTP veya FTPS kullanın."),
		walk.MsgBoxIconInformation)
}
