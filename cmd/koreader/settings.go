package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Settings struct {
	QueueAutoRemove   bool   `json:"queue_auto_remove"`
	Nickname          string `json:"nickname"`
	DownloadDirectory string `json:"download_directory"`
	EPUBOnly          bool   `json:"epub_only"`
	VerifyTLS         bool   `json:"verify_tls"`
	SearchTimeout     int    `json:"search_timeout_seconds"`
	DownloadTimeout   int    `json:"download_timeout_seconds"`
	IRCMode           string `json:"irc_tls_mode"`
	IRCPin            string `json:"irc_tls_pin,omitempty"`
	SearchBot         string `json:"irc_search_bot"`
}

var nicknamePattern = regexp.MustCompile(
	`^[A-Za-z][A-Za-z0-9_-]{0,29}$`,
)

func settingsPath() string {
	return filepath.Join(dataDirectory(), "settings.json")
}

func defaultSettings() (Settings, error) {
	var random [4]byte

	if _, err := rand.Read(random[:]); err != nil {
		return Settings{}, err
	}

	return Settings{
		Nickname:          "bb" + hex.EncodeToString(random[:]),
		DownloadDirectory: storageLayout().DefaultDownload,
		EPUBOnly:          true,
		VerifyTLS:         true,
		SearchTimeout:     90,
		DownloadTimeout:   180,
		IRCMode:           "strict",
		SearchBot:         "search",
	}, nil
}

func validateSettings(s Settings) error {
	if !nicknamePattern.MatchString(s.Nickname) {
		return fmt.Errorf("invalid nickname")
	}

	if strings.TrimSpace(s.DownloadDirectory) == "" ||
		!filepath.IsAbs(s.DownloadDirectory) {
		return fmt.Errorf("download directory must be an absolute path")
	}

	if s.IRCMode != "strict" && s.IRCMode != "pinned" {
		return fmt.Errorf("invalid IRC TLS mode")
	}
	if s.IRCPin != "" {
		decoded, err := hex.DecodeString(s.IRCPin)
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("IRC pin must be 64 hexadecimal characters")
		}
	}
	if s.IRCMode == "pinned" && s.IRCPin == "" {
		return fmt.Errorf("pinned IRC TLS needs a public key fingerprint")
	}
	if !nicknamePattern.MatchString(s.SearchBot) {
		return fmt.Errorf("invalid search bot nickname")
	}
	if !s.VerifyTLS {
		return fmt.Errorf("TLS verification must remain enabled")
	}

	if s.SearchTimeout < 15 || s.SearchTimeout > 300 {
		return fmt.Errorf("search timeout must be 15-300 seconds")
	}

	if s.DownloadTimeout < 30 || s.DownloadTimeout > 1800 {
		return fmt.Errorf("download timeout must be 30-1800 seconds")
	}

	return nil
}

func saveSettings(s Settings) error {
	if err := validateSettings(s); err != nil {
		return err
	}

	dir := dataDirectory()

	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}

	defer os.Remove(f.Name())
	defer f.Close()

	if _, err := f.Write(data); err != nil {
		return err
	}

	if err := f.Sync(); err != nil {
		return err
	}

	if err := f.Close(); err != nil {
		return err
	}

	return os.Rename(f.Name(), settingsPath())
}

func loadSettings() (Settings, error) {
	data, err := os.ReadFile(settingsPath())

	if os.IsNotExist(err) {
		s, err := defaultSettings()
		if err != nil {
			return s, err
		}
		return s, saveSettings(s)
	}

	if err != nil {
		return Settings{}, err
	}

	var s Settings

	if err := json.Unmarshal(data, &s); err != nil {
		return s, err
	}

	// Older KOReader installations did not have an IRC trust policy.
	// Public beta never connects without certificate or approved-key verification.
	// An old private-development compatibility preference is read as strict.
	if s.IRCMode == "" || s.IRCMode == "compatibility" {
		s.IRCMode = "strict"
	}
	if s.SearchBot == "" {
		s.SearchBot = "search"
	}
	s.DownloadDirectory = deviceDownloadDirectory(storageLayout(), s.DownloadDirectory)
	return s, validateSettings(s)
}
