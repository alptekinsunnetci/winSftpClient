// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/alptekinsunnetci/winSftpClient/internal/appinfo"
)

// Settings are the application preferences in settings.json. They are
// kept apart from sessions.json because they are needed before the
// sessions can be unlocked (the unlock prompt is shown in this language).
type Settings struct {
	// Language is the UI language code; empty means detect from Windows.
	Language string `json:"language,omitempty"`
}

func settingsPath() (string, error) {
	dir, err := appinfo.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// LoadSettings reads settings.json; a missing or damaged file gives the defaults.
func LoadSettings() Settings {
	var s Settings
	p, err := settingsPath()
	if err != nil {
		return s
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return s
	}
	if json.Unmarshal(data, &s) != nil {
		return Settings{}
	}
	return s
}

// SaveSettings writes settings.json.
func SaveSettings(s Settings) error {
	p, err := settingsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	return nil
}
