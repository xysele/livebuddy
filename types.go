package main

import "time"

type ProxySettings struct {
	Mode     string `json:"mode"`
	Enabled  bool   `json:"enabled"`
	URL      string `json:"url"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

type Settings struct {
	ThemeVersion       int           `json:"themeVersion"`
	APIKey             string        `json:"apiKey"`
	TargetLanguageCode string        `json:"targetLanguageCode"`
	UserPrompt         string        `json:"userPrompt"`
	AudioSource        string        `json:"audioSource"`
	EchoTargetLanguage bool          `json:"echoTargetLanguage"`
	AudioPlayerVolume  float64       `json:"audioPlayerVolume"`
	AudioPlayerMuted   bool          `json:"audioPlayerMuted"`
	BackgroundOpacity  float64       `json:"backgroundOpacity"`
	SubtitleFontSize   float64       `json:"subtitleFontSize"`
	SubtitleFontFamily string        `json:"subtitleFontFamily"`
	SubtitleBold       bool          `json:"subtitleBold"`
	SubtitleItalic     bool          `json:"subtitleItalic"`
	SubtitleUnderline  bool          `json:"subtitleUnderline"`
	SubtitleColour     string        `json:"subtitleColour"`
	Proxy              ProxySettings `json:"proxy"`
}

func DefaultSettings() Settings {
	return Settings{
		ThemeVersion:       1,
		TargetLanguageCode: "zh",
		UserPrompt:         "Translate the incoming speech naturally. Keep names, code terms, and product names intact.",
		AudioSource:        "screen",
		EchoTargetLanguage: true,
		AudioPlayerVolume:  1,
		BackgroundOpacity:  0.88,
		SubtitleFontSize:   30,
		SubtitleFontFamily: "Segoe UI",
		SubtitleBold:       true,
		SubtitleColour:     "#111827",
		Proxy: ProxySettings{
			Mode: "system",
			URL:  "http://127.0.0.1:7890",
		},
	}
}

type LogEntry struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

type AppSnapshot struct {
	Running     bool       `json:"running"`
	Status      string     `json:"status"`
	StatusLevel string     `json:"statusLevel"`
	Caption     string     `json:"caption"`
	AudioLevel  float64    `json:"audioLevel"`
	Logs        []LogEntry `json:"logs"`
}

type ConnectionTestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

type TranscriptLine struct {
	Text         string    `json:"text"`
	LanguageCode string    `json:"languageCode,omitempty"`
	Timestamp    time.Time `json:"timestamp"`
}

type TranscriptSession struct {
	ID             string           `json:"id"`
	StartedAt      time.Time        `json:"startedAt"`
	EndedAt        *time.Time       `json:"endedAt,omitempty"`
	TargetLanguage string           `json:"targetLanguage"`
	AudioSource    string           `json:"audioSource"`
	Lines          []TranscriptLine `json:"lines"`
}
