// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package config

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
)

func TestStoreEncryptsSecrets(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Profile{Name: "prod", Host: "h", Port: 22, User: "u", AuthType: remote.AuthPassword, Password: "çok-gizli-parola", SavePassword: true}
	if err := s.Put(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(&Profile{Name: "nosave", Host: "h2", User: "u", Password: "baska-parola"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(s.path)
	if bytes.Contains(raw, []byte("gizli")) || bytes.Contains(raw, []byte("baska-parola")) {
		t.Fatalf("plaintext secret on disk:\n%s", raw)
	}
	s2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Profiles) != 2 {
		t.Fatalf("profiles: %d", len(s2.Profiles))
	}
	for _, q := range s2.Profiles {
		switch q.Name {
		case "prod":
			if q.Password != "çok-gizli-parola" {
				t.Fatalf("decrypted %q", q.Password)
			}
		case "nosave":
			if q.Password != "" {
				t.Fatal("password saved although SavePassword=false")
			}
		}
	}
}

// fastKDF keeps the tests quick; the format does not depend on the cost.
func fastKDF(t *testing.T) {
	old := defaultKDF
	defaultKDF = kdfParams{Time: 1, Memory: 8 * 1024, Threads: 1}
	t.Cleanup(func() { defaultKDF = old })
}

func TestMasterPassword(t *testing.T) {
	fastKDF(t)
	t.Setenv("APPDATA", t.TempDir())
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(&Profile{Name: "üretim-sunucusu", Host: "gizli.example.com", User: "deploy", Password: "şifre-ĞÜŞİÖÇ", SavePassword: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMasterPassword("Ana-Parola-İı"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(s.path)
	for _, leak := range []string{"gizli.example.com", "deploy", "üretim", `"password"`} {
		if bytes.Contains(raw, []byte(leak)) {
			t.Fatalf("%q readable in the encrypted file:\n%s", leak, raw)
		}
	}

	// Saving again keeps the file encrypted.
	if err := s.Put(&Profile{Name: "ikinci", Host: "h2", User: "u"}); err != nil {
		t.Fatal(err)
	}

	locked, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !locked.Locked() || !locked.HasMasterPassword() || len(locked.Profiles) != 0 {
		t.Fatalf("store not locked: locked=%v profiles=%d", locked.Locked(), len(locked.Profiles))
	}
	if err := locked.Save(); err == nil {
		t.Fatal("a locked store was saved (would wipe the profiles)")
	}
	if err := locked.Unlock("ana-parola-iı"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: err=%v", err)
	}
	if err := locked.Unlock("Ana-Parola-İı"); err != nil {
		t.Fatal(err)
	}
	if len(locked.Profiles) != 2 {
		t.Fatalf("profiles after unlock: %d", len(locked.Profiles))
	}
	var prod *Profile
	for _, p := range locked.Profiles {
		if p.Name == "üretim-sunucusu" {
			prod = p
		}
	}
	if prod == nil || prod.Password != "şifre-ĞÜŞİÖÇ" || prod.Host != "gizli.example.com" {
		t.Fatalf("profile after unlock: %+v", prod)
	}
	if !locked.CheckMasterPassword("Ana-Parola-İı") || locked.CheckMasterPassword("x") {
		t.Fatal("CheckMasterPassword")
	}

	// Changing the KDF settings in the file must not pass.
	raw, _ = os.ReadFile(s.path)
	tampered := bytes.Replace(raw, []byte(`"time": 1`), []byte(`"time": 2`), 1)
	os.WriteFile(s.path, tampered, 0o600)
	t2, _ := Load()
	if err := t2.Unlock("Ana-Parola-İı"); err == nil {
		t.Fatal("tampered KDF settings accepted")
	}
	os.WriteFile(s.path, raw, 0o600)

	// Removing the master password writes the plain format again; the
	// saved password stays DPAPI-encrypted.
	if err := locked.RemoveMasterPassword(); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(s.path)
	if !bytes.Contains(raw, []byte("gizli.example.com")) || bytes.Contains(raw, []byte("şifre")) {
		t.Fatalf("unexpected plain file:\n%s", raw)
	}
	plain, _ := Load()
	if plain.Locked() || len(plain.Profiles) != 2 {
		t.Fatalf("plain store: locked=%v profiles=%d", plain.Locked(), len(plain.Profiles))
	}
}

func TestResetLocked(t *testing.T) {
	fastKDF(t)
	t.Setenv("APPDATA", t.TempDir())
	s, _ := Load()
	s.Put(&Profile{Name: "a", Host: "h", User: "u"})
	if err := s.SetMasterPassword("unutulan"); err != nil {
		t.Fatal(err)
	}
	locked, _ := Load()
	backup, err := locked.ResetLocked()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if locked.Locked() || len(locked.Profiles) != 0 {
		t.Fatal("store still locked after reset")
	}
	if err := locked.Put(&Profile{Name: "yeni", Host: "h", User: "u"}); err != nil {
		t.Fatal(err)
	}
	// The old file can still be opened with the password.
	old, err := loadFrom(backup)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Unlock("unutulan"); err != nil || len(old.Profiles) != 1 {
		t.Fatalf("backup unlock: %v, %d profiles", err, len(old.Profiles))
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	if got := LoadSettings(); got.Language != "" {
		t.Fatalf("default language %q", got.Language)
	}
	if err := SaveSettings(Settings{Language: "az"}); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings(); got.Language != "az" {
		t.Fatalf("language %q", got.Language)
	}
}
