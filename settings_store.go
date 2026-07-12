package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	keyringService       = "LiveBuddy"
	keyringAPIKey        = "gemini-api-key"
	keyringProxyPassword = "http-proxy-password"
)

type SettingsStore struct {
	path string
}

func NewSettingsStore() (*SettingsStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir = filepath.Join(dir, "LiveBuddy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &SettingsStore{path: filepath.Join(dir, "settings.json")}, nil
}

func (s *SettingsStore) Load() (Settings, error) {
	settings := DefaultSettings()
	data, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return Settings{}, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Settings{}, err
	}

	if value, err := keyring.Get(keyringService, keyringAPIKey); err == nil {
		settings.APIKey = value
	}
	if value, err := keyring.Get(keyringService, keyringProxyPassword); err == nil {
		settings.Proxy.Password = value
	}
	normaliseSettings(&settings)
	return settings, nil
}

func (s *SettingsStore) Save(settings Settings) error {
	normaliseSettings(&settings)
	if strings.TrimSpace(settings.APIKey) != "" {
		if err := keyring.Set(keyringService, keyringAPIKey, settings.APIKey); err != nil {
			return err
		}
	} else {
		_ = keyring.Delete(keyringService, keyringAPIKey)
	}
	if settings.Proxy.Password != "" {
		if err := keyring.Set(keyringService, keyringProxyPassword, settings.Proxy.Password); err != nil {
			return err
		}
	} else {
		_ = keyring.Delete(keyringService, keyringProxyPassword)
	}

	persisted := settings
	persisted.APIKey = ""
	persisted.Proxy.Password = ""
	data, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func normaliseSettings(settings *Settings) {
	if settings.ThemeVersion == 0 {
		settings.ThemeVersion = 1
		settings.BackgroundOpacity = 0.88
		settings.SubtitleColour = "#111827"
	}
	settings.APIKey = strings.TrimSpace(settings.APIKey)
	settings.TargetLanguageCode = strings.TrimSpace(settings.TargetLanguageCode)
	if settings.TargetLanguageCode == "" {
		settings.TargetLanguageCode = "zh"
	}
	if settings.AudioSource != "screen" && settings.AudioSource != "microphone" && settings.AudioSource != "both" {
		settings.AudioSource = "screen"
	}
	settings.AudioPlayerVolume = clamp(settings.AudioPlayerVolume, 0, 1)
	settings.BackgroundOpacity = clamp(settings.BackgroundOpacity, 0.15, 0.95)
	settings.SubtitleFontSize = clamp(settings.SubtitleFontSize, 10, 60)
	if settings.SubtitleFontFamily == "" {
		settings.SubtitleFontFamily = "Segoe UI"
	}
	if settings.SubtitleColour == "" {
		settings.SubtitleColour = "#ffffff"
	}
	settings.Proxy.URL = strings.TrimSpace(settings.Proxy.URL)
	settings.Proxy.Username = strings.TrimSpace(settings.Proxy.Username)
	if settings.Proxy.Mode == "" {
		if settings.Proxy.Enabled {
			settings.Proxy.Mode = "manual"
		} else {
			settings.Proxy.Mode = "system"
		}
	}
	if settings.Proxy.Mode != "system" && settings.Proxy.Mode != "direct" && settings.Proxy.Mode != "manual" {
		settings.Proxy.Mode = "system"
	}
	settings.Proxy.Enabled = settings.Proxy.Mode == "manual"
}

func clamp(value, min, max float64) float64 {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
