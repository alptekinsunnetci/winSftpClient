// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package appinfo holds the application's name, version and settings folder.
package appinfo

import (
	"io"
	"os"
	"path/filepath"
	"sync"
)

const (
	// Name is shown in titles and names the settings folder.
	Name = "netio.winSftpClient"
	// Version is the release version (also embedded in the .exe).
	Version = "1.1.0"
	// Copyright is shown in the about box.
	Copyright = "© 2026 Alptekin Sünnetci"
	// Website is the project page.
	Website = "https://github.com/alptekinsunnetci/winSftpClient"
)

// ShortVersion is Version without a trailing ".0", e.g. "1.1".
func ShortVersion() string {
	if len(Version) > 2 && Version[len(Version)-2:] == ".0" {
		return Version[:len(Version)-2]
	}
	return Version
}

// legacyDirName is the settings folder used before version 1.1.
const legacyDirName = "winSftpClient"

var migrateOnce sync.Once

// secured remembers the folders whose permissions were already tightened.
var secured sync.Map

// DataDir returns (and creates) %APPDATA%\netio.winSftpClient, readable
// only by the current user. The first time, it copies the settings of an
// earlier version from %APPDATA%\winSftpClient, which is left in place.
func DataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, Name)
	migrateOnce.Do(func() {
		if _, err := os.Stat(dir); err == nil {
			return
		}
		legacy := filepath.Join(base, legacyDirName)
		entries, err := os.ReadDir(legacy)
		if err != nil {
			return
		}
		if os.MkdirAll(dir, 0o700) != nil {
			return
		}
		for _, e := range entries {
			if e.Type().IsRegular() {
				copyFile(filepath.Join(legacy, e.Name()), filepath.Join(dir, e.Name()))
			}
		}
	})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if _, done := secured.LoadOrStore(dir, true); !done {
		// Best effort: a folder on a share may not allow it.
		_ = restrictToUser(dir)
	}
	return dir, nil
}

func copyFile(from, to string) {
	in, err := os.Open(from)
	if err != nil {
		return
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(to)
		return
	}
	out.Close()
}
