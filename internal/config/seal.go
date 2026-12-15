// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/alptekinsunnetci/winSftpClient/internal/i18n"
	"golang.org/x/crypto/argon2"
)

// ErrWrongPassword means the master password does not open the store.
var ErrWrongPassword = i18n.E("Ana parola yanlış.")

// kdfParams are the Argon2id cost settings, stored with the data so they
// can be raised later without breaking older files.
type kdfParams struct {
	Time    uint32
	Memory  uint32 // KiB
	Threads uint8
}

// defaultKDF takes about a quarter of a second on a current PC: cheap
// for one unlock, expensive for guessing.
var defaultKDF = kdfParams{Time: 3, Memory: 64 * 1024, Threads: 4}

const (
	kdfArgon2id = "argon2id"
	keyLen      = 32 // AES-256
)

// sealedData is the encrypted form of the store in sessions.json.
type sealedData struct {
	KDF     string `json:"kdf"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

func (d *sealedData) params() kdfParams {
	return kdfParams{Time: d.Time, Memory: d.Memory, Threads: d.Threads}
}

// aad binds the KDF settings to the ciphertext: editing them in the file
// makes decryption fail instead of weakening the key.
func (d *sealedData) aad() []byte {
	return fmt.Appendf(nil, "netio.winSftpClient/sessions/v2 %s t=%d m=%d p=%d", d.KDF, d.Time, d.Memory, d.Threads)
}

func deriveKey(password string, salt []byte, p kdfParams) []byte {
	return argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, keyLen)
}

func seal(key, salt []byte, p kdfParams, plain []byte) (*sealedData, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	d := &sealedData{KDF: kdfArgon2id, Time: p.Time, Memory: p.Memory, Threads: p.Threads, Salt: salt}
	d.Nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(d.Nonce); err != nil {
		return nil, err
	}
	d.Data = gcm.Seal(nil, d.Nonce, plain, d.aad())
	return d, nil
}

// open derives the key from password and decrypts the data.
func (d *sealedData) open(password string) (key, plain []byte, err error) {
	if d.KDF != kdfArgon2id || len(d.Salt) < 16 || d.Time == 0 || d.Memory < 8*1024 || d.Threads == 0 {
		return nil, nil, errors.New(i18n.T("Şifreli kayıt dosyası tanınmadı."))
	}
	// Refuse settings that would take minutes or gigabytes (a damaged file).
	if d.Time > 64 || d.Memory > 4*1024*1024 {
		return nil, nil, errors.New(i18n.T("Şifreli kayıt dosyası tanınmadı."))
	}
	key = deriveKey(password, d.Salt, d.params())
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	plain, err = gcm.Open(nil, d.Nonce, d.Data, d.aad())
	if err != nil {
		return nil, nil, ErrWrongPassword
	}
	return key, plain, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
