package client

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Settings are the connect screen's boxes, remembered between runs in a
// settings.json file. If there's one next to the program (the installed
// game gets an empty one from install.sh), that's the one used, so a
// copy of the game keeps everything in its own folder. Otherwise it goes
// in ~/.config/fleet-commander/ (or the system's equivalent), which is
// where `go run` keeps it.
type Settings struct {
	Server string `json:"server,omitempty"`
	Room   string `json:"room,omitempty"`
	Name   string `json:"name,omitempty"`
}

func settingsPath() (string, error) {
	if exe, err := os.Executable(); err == nil {
		if exe, err = filepath.EvalSymlinks(exe); err == nil {
			local := filepath.Join(filepath.Dir(exe), "settings.json")
			if _, err := os.Stat(local); err == nil {
				return local, nil
			}
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fleet-commander", "settings.json"), nil
}

// LoadSettings returns the saved settings, or empty ones if there are none.
func LoadSettings() Settings {
	var s Settings
	if p, err := settingsPath(); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &s) // a broken file just means no saved settings
		}
	}
	return s
}

// SaveSettings remembers s. Failing to save isn't worth bothering the
// player about, so errors are ignored.
func SaveSettings(s Settings) {
	p, err := settingsPath()
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		os.WriteFile(p, b, 0o644)
	}
}
