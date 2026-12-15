// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package appinfo

import (
	"golang.org/x/sys/windows"
)

// restrictToUser replaces the folder's permissions with "only the current
// user and SYSTEM", inherited by every file in it. %APPDATA% is normally
// private already, but other administrators of a shared machine can read
// it, and a folder copied or redirected elsewhere would keep loose rights.
func restrictToUser(dir string) error {
	tok := windows.GetCurrentProcessToken()
	user, err := tok.GetTokenUser()
	if err != nil {
		return err
	}
	sid := user.User.Sid.String()
	// P: protected (no inheritance from %APPDATA%); OICI: applies to files
	// and subfolders; FA: full access.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + sid + ")(A;OICI;FA;;;SY)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
}
