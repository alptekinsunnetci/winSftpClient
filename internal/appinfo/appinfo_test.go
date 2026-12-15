// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package appinfo

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestDataDirIsPrivate(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dir) != Name {
		t.Fatalf("folder %s", dir)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	system, _ := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	for _, p := range []string{dir, filepath.Join(dir, "sessions.json")} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if dacl.AceCount == 0 {
			t.Fatalf("%s: empty DACL", p)
		}
		for i := uint32(0); i < uint32(dacl.AceCount); i++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, i, &ace); err != nil {
				t.Fatal(err)
			}
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if !sid.Equals(user.User.Sid) && !sid.Equals(system) {
				t.Errorf("%s: unexpected access for %s", p, sid)
			}
		}
	}
}

func TestShortVersion(t *testing.T) {
	if got := ShortVersion(); got != "1.1" {
		t.Fatalf("ShortVersion() = %q", got)
	}
}
