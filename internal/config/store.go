// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package config

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unsafe"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"github.com/alptekinsunnetci/winSftpClient/internal/remote"
	"github.com/alptekinsunnetci/winSftpClient/internal/syncer"
	"golang.org/x/sys/windows"
)

// Profile is a saved connection ("oturum"). Secrets are kept in memory in
// plain text and written to disk encrypted with Windows DPAPI, so only the
// same Windows user on the same machine can read them back (see Store for
// the optional master password on top of that).
type Profile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol,omitempty"` // empty means SFTP (older files)
	Host         string `json:"host"`
	Port         int    `json:"port"`
	User         string `json:"user"`
	AuthType     string `json:"authType"`
	SavePassword bool   `json:"savePassword"`
	KeyPath      string `json:"keyPath,omitempty"`
	LocalDir     string `json:"localDir,omitempty"`
	RemoteDir    string `json:"remoteDir,omitempty"`

	SyncRules []syncer.Rule `json:"syncRules,omitempty"`

	PasswordEnc   string `json:"password,omitempty"`
	PassphraseEnc string `json:"passphrase,omitempty"`

	Password   string `json:"-"`
	Passphrase string `json:"-"`
}

func (p *Profile) Config() remote.Config {
	proto := remote.NormalizeProtocol(p.Protocol)
	auth := p.AuthType
	if proto != remote.ProtoSFTP {
		auth = remote.AuthPassword // keys are an SSH feature
	}
	return remote.Config{
		Protocol:   proto,
		Host:       p.Host,
		Port:       p.Port,
		User:       p.User,
		AuthType:   auth,
		Password:   p.Password,
		KeyPath:    p.KeyPath,
		Passphrase: p.Passphrase,
	}
}

// Clone returns a deep copy (the sync rules are not shared).
func (p *Profile) Clone() Profile {
	c := *p
	c.SyncRules = append([]syncer.Rule(nil), p.SyncRules...)
	return c
}

func (p *Profile) DisplayName() string {
	if p.Name != "" {
		return p.Name
	}
	return p.User + "@" + p.Host
}

// Store holds the saved profiles. It is only used from the UI goroutine.
//
// On disk (sessions.json) saved passwords are always encrypted with Windows
// DPAPI. With a master password set, the whole file (host names, user
// names, folders and the DPAPI blobs) is additionally sealed with
// AES-256-GCM under a key derived from the master password with Argon2id;
// the store then loads locked and Unlock must be called first.
type Store struct {
	path     string
	Profiles []*Profile

	sealed *sealedData // the encrypted contents while locked
	key    []byte      // master key while unlocked; nil without a master password
	salt   []byte
	kdf    kdfParams
}

type storeFile struct {
	Version   int         `json:"version"`
	Profiles  []*Profile  `json:"sessions,omitempty"`
	Encrypted *sealedData `json:"encrypted,omitempty"`
}

// Load reads the saved profiles. A store protected by a master password is
// returned locked (Locked reports true) with no profiles.
func Load() (*Store, error) {
	dir, err := appinfo.DataDir()
	if err != nil {
		return nil, err
	}
	return loadFrom(filepath.Join(dir, "sessions.json"))
}

func loadFrom(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var f storeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return s, fmt.Errorf(i18n.T("%s okunamadı: %w"), s.path, err)
	}
	if f.Encrypted != nil {
		s.sealed = f.Encrypted
		return s, nil
	}
	s.setProfiles(f.Profiles)
	return s, nil
}

func (s *Store) setProfiles(ps []*Profile) {
	for _, p := range ps {
		if p.ID == "" {
			p.ID = NewID()
		}
		p.Password, _ = unprotect(p.PasswordEnc)
		p.Passphrase, _ = unprotect(p.PassphraseEnc)
	}
	s.Profiles = ps
	s.sort()
}

// Locked reports whether the store waits for its master password.
func (s *Store) Locked() bool { return s.sealed != nil }

// HasMasterPassword reports whether the store is protected by a master password.
func (s *Store) HasMasterPassword() bool { return s.sealed != nil || s.key != nil }

// Unlock decrypts a locked store. It returns ErrWrongPassword when the
// password does not open it.
func (s *Store) Unlock(password string) error {
	if s.sealed == nil {
		return nil
	}
	key, plain, err := s.sealed.open(password)
	if err != nil {
		return err
	}
	var f storeFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return fmt.Errorf(i18n.T("%s okunamadı: %w"), s.path, err)
	}
	s.key, s.salt, s.kdf = key, s.sealed.Salt, s.sealed.params()
	s.sealed = nil
	s.setProfiles(f.Profiles)
	return nil
}

// CheckMasterPassword reports whether password is the current master password.
func (s *Store) CheckMasterPassword(password string) bool {
	if s.key == nil {
		return false
	}
	return subtle.ConstantTimeCompare(deriveKey(password, s.salt, s.kdf), s.key) == 1
}

// SetMasterPassword protects the store with password (replacing an earlier
// one) and saves it.
func (s *Store) SetMasterPassword(password string) error {
	if s.Locked() {
		return ErrLocked
	}
	if password == "" {
		return errors.New(i18n.T("Ana parola boş olamaz."))
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	oldKey, oldSalt, oldKDF := s.key, s.salt, s.kdf
	s.kdf = defaultKDF
	s.salt = salt
	s.key = deriveKey(password, salt, s.kdf)
	if err := s.Save(); err != nil {
		s.key, s.salt, s.kdf = oldKey, oldSalt, oldKDF
		return err
	}
	return nil
}

// RemoveMasterPassword stores the profiles without a master password again.
func (s *Store) RemoveMasterPassword() error {
	if s.Locked() {
		return ErrLocked
	}
	oldKey := s.key
	s.key = nil
	if err := s.Save(); err != nil {
		s.key = oldKey
		return err
	}
	return nil
}

// ResetLocked gives up on a store whose master password is lost: the file
// is renamed to sessions.json.locked-<time> (so it can still be opened if
// the password turns up) and the store starts empty.
func (s *Store) ResetLocked() (string, error) {
	if !s.Locked() {
		return "", nil
	}
	backup := s.path + ".locked-" + time.Now().Format("20060102-150405")
	if err := os.Rename(s.path, backup); err != nil {
		return "", err
	}
	s.sealed, s.key = nil, nil
	s.Profiles = nil
	return backup, nil
}

func (s *Store) sort() {
	sort.SliceStable(s.Profiles, func(i, j int) bool {
		return strings.ToLower(s.Profiles[i].DisplayName()) < strings.ToLower(s.Profiles[j].DisplayName())
	})
}

// ErrLocked is returned when a locked store is changed.
var ErrLocked = i18n.E("Kayıtlı bağlantılar kilitli; önce ana parolayı girin.")

func (s *Store) Save() error {
	if s.Locked() {
		// Writing now would replace the encrypted profiles with an empty list.
		return ErrLocked
	}
	for _, p := range s.Profiles {
		var err error
		p.PasswordEnc, p.PassphraseEnc = "", ""
		if p.SavePassword {
			if p.PasswordEnc, err = protect(p.Password); err != nil {
				return err
			}
			if p.PassphraseEnc, err = protect(p.Passphrase); err != nil {
				return err
			}
		}
	}
	data, err := json.MarshalIndent(storeFile{Version: 1, Profiles: s.Profiles}, "", "  ")
	if err != nil {
		return err
	}
	if s.key != nil {
		sealed, err := seal(s.key, s.salt, s.kdf, data)
		if err != nil {
			return err
		}
		if data, err = json.MarshalIndent(storeFile{Version: 2, Encrypted: sealed}, "", "  "); err != nil {
			return err
		}
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Put inserts or replaces a profile (matched by ID) and saves.
func (s *Store) Put(p *Profile) error {
	if p.ID == "" {
		p.ID = NewID()
	}
	replaced := false
	for i, old := range s.Profiles {
		if old.ID == p.ID {
			s.Profiles[i] = p
			replaced = true
			break
		}
	}
	if !replaced {
		s.Profiles = append(s.Profiles, p)
	}
	s.sort()
	return s.Save()
}

func (s *Store) Delete(id string) error {
	for i, p := range s.Profiles {
		if p.ID == id {
			s.Profiles = append(s.Profiles[:i], s.Profiles[i+1:]...)
			break
		}
	}
	return s.Save()
}

func NewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// dpapiEntropy is mixed into every DPAPI blob, so generic tools that dump a
// user's DPAPI secrets cannot open ours without it. It is not a secret (it
// is in the program) and must not change: existing files use it.
var dpapiEntropy = []byte("winSftpClient/v1")

func protect(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	in := []byte(plain)
	inBlob := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&inBlob, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", fmt.Errorf(i18n.T("parola şifrelenemedi: %w"), err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size)), nil
}

func unprotect(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	in, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(in) == 0 {
		return "", errors.New(i18n.T("geçersiz şifreli veri"))
	}
	inBlob := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}
