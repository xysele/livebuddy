package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

type SessionController struct {
	opMu              sync.Mutex
	mu                sync.RWMutex
	settings          Settings
	snapshot          AppSnapshot
	client            *GeminiClient
	audio             AudioEngine
	transcripts       *TranscriptStore
	currentTranscript *TranscriptSession
	cancel            context.CancelFunc
	emit              func(AppSnapshot)
}

func NewSessionController(settings Settings, audio AudioEngine, transcripts *TranscriptStore, emit func(AppSnapshot)) *SessionController {
	return &SessionController{
		settings:    settings,
		audio:       audio,
		transcripts: transcripts,
		emit:        emit,
		snapshot: AppSnapshot{
			Status:      "准备就绪",
			StatusLevel: "stopped",
			Logs:        []LogEntry{},
		},
	}
}

func (s *SessionController) Snapshot() AppSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSnapshot(s.snapshot)
}

func (s *SessionController) IsRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot.Running
}

func (s *SessionController) UpdateSettings(settings Settings) {
	s.mu.Lock()
	s.settings = settings
	s.mu.Unlock()
	s.audio.SetVolume(settings.AudioPlayerVolume, settings.AudioPlayerMuted)
}

func (s *SessionController) Start() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.RLock()
	if s.snapshot.Running {
		s.mu.RUnlock()
		return nil
	}
	settings := s.settings
	s.mu.RUnlock()
	if strings.TrimSpace(settings.APIKey) == "" {
		return errors.New("请先配置 Gemini API Key")
	}

	s.setStatus("正在连接", "connecting", true)
	ctx, cancel := context.WithCancel(context.Background())
	client := NewGeminiClient(settings, GeminiCallbacks{
		OnInputTranscript: func(text, language string) {
			if text != "" {
				s.log("info", "原文"+languageSuffix(language)+"："+text)
			}
		},
		OnOutputTranscript: s.appendCaption,
		OnAudio: func(data []byte) {
			if settings.EchoTargetLanguage && !settings.AudioPlayerMuted && settings.AudioPlayerVolume > 0 {
				s.audio.PlayPCM16(data)
			}
		},
		OnStatus: func(message string) {
			s.setStatus(message, "running", false)
		},
		OnError: func(err error) {
			go s.stopWithError(err)
		},
	})
	if err := client.Connect(ctx); err != nil {
		cancel()
		s.setStatus(err.Error(), "error", true)
		return err
	}

	s.audio.SetVolume(settings.AudioPlayerVolume, settings.AudioPlayerMuted)
	if err := s.audio.Start(settings.AudioSource, settings.EchoTargetLanguage, func(chunk []byte) {
		client.SendAudio(chunk)
	}, s.updateAudioLevel); err != nil {
		client.Close()
		cancel()
		s.setStatus(err.Error(), "error", true)
		return err
	}

	s.mu.Lock()
	s.client = client
	s.cancel = cancel
	s.snapshot.Running = true
	s.snapshot.Caption = ""
	s.snapshot.Status = "正在监听"
	s.snapshot.StatusLevel = "running"
	s.appendLogLocked("info", "翻译会话已开始")
	s.currentTranscript = &TranscriptSession{
		ID: newTranscriptID(), StartedAt: time.Now(), TargetLanguage: settings.TargetLanguageCode,
		AudioSource: settings.AudioSource, Lines: []TranscriptLine{},
	}
	transcript := cloneTranscript(*s.currentTranscript)
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()
	_ = s.transcripts.Upsert(transcript)
	s.publish(snapshot)
	return nil
}

func (s *SessionController) Stop() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.stopLocked("已停止", "stopped")
}

func (s *SessionController) stopWithError(err error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	message := "连接已断开"
	if err != nil {
		message = err.Error()
	}
	s.stopLocked(message, "error")
}

func (s *SessionController) stopLocked(message, level string) {
	s.mu.Lock()
	client := s.client
	cancel := s.cancel
	s.client = nil
	s.cancel = nil
	wasRunning := s.snapshot.Running
	var transcript *TranscriptSession
	if s.currentTranscript != nil {
		now := time.Now()
		s.currentTranscript.EndedAt = &now
		copy := cloneTranscript(*s.currentTranscript)
		transcript = &copy
		s.currentTranscript = nil
	}
	s.snapshot.Running = false
	s.snapshot.AudioLevel = 0
	s.snapshot.Status = message
	s.snapshot.StatusLevel = level
	if wasRunning || level == "error" {
		s.appendLogLocked(map[bool]string{true: "error", false: "info"}[level == "error"], message)
	}
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()

	s.audio.Stop()
	if transcript != nil {
		_ = s.transcripts.Upsert(*transcript)
	}
	if client != nil {
		client.Close()
	}
	if cancel != nil {
		cancel()
	}
	s.publish(snapshot)
}

func (s *SessionController) Toggle() error {
	if s.IsRunning() {
		s.Stop()
		return nil
	}
	return s.Start()
}

func (s *SessionController) ClearLogs() {
	s.mu.Lock()
	s.snapshot.Logs = nil
	s.appendLogLocked("info", "日志已清除")
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()
	s.publish(snapshot)
}

func (s *SessionController) appendCaption(text, language string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.mu.Lock()
	if s.snapshot.Caption != "" && !strings.HasSuffix(s.snapshot.Caption, "\n") {
		s.snapshot.Caption += " "
	}
	s.snapshot.Caption += text
	if len(s.snapshot.Caption) > 6000 {
		s.snapshot.Caption = s.snapshot.Caption[len(s.snapshot.Caption)-5000:]
	}
	s.appendLogLocked("info", "译文"+languageSuffix(language)+"："+text)
	var transcript *TranscriptSession
	if s.currentTranscript != nil {
		s.currentTranscript.Lines = append(s.currentTranscript.Lines, TranscriptLine{Text: text, LanguageCode: language, Timestamp: time.Now()})
		copy := cloneTranscript(*s.currentTranscript)
		transcript = &copy
	}
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()
	if transcript != nil {
		_ = s.transcripts.Upsert(*transcript)
	}
	s.publish(snapshot)
}

func (s *SessionController) updateAudioLevel(level float64) {
	s.mu.Lock()
	s.snapshot.AudioLevel = s.snapshot.AudioLevel*0.68 + level*0.32
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()
	s.publish(snapshot)
}

func (s *SessionController) setStatus(message, level string, writeLog bool) {
	s.mu.Lock()
	s.snapshot.Status = message
	s.snapshot.StatusLevel = level
	if writeLog {
		s.appendLogLocked(map[bool]string{true: "error", false: "info"}[level == "error"], message)
	}
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()
	s.publish(snapshot)
}

func (s *SessionController) log(level, message string) {
	s.mu.Lock()
	s.appendLogLocked(level, message)
	snapshot := cloneSnapshot(s.snapshot)
	s.mu.Unlock()
	s.publish(snapshot)
}

func (s *SessionController) appendLogLocked(level, message string) {
	s.snapshot.Logs = append(s.snapshot.Logs, LogEntry{Time: time.Now(), Level: level, Message: message})
	if len(s.snapshot.Logs) > 300 {
		s.snapshot.Logs = append([]LogEntry(nil), s.snapshot.Logs[len(s.snapshot.Logs)-300:]...)
	}
}

func (s *SessionController) publish(snapshot AppSnapshot) {
	if s.emit != nil {
		s.emit(snapshot)
	}
}

func cloneSnapshot(snapshot AppSnapshot) AppSnapshot {
	result := snapshot
	result.Logs = append([]LogEntry(nil), snapshot.Logs...)
	return result
}

func languageSuffix(language string) string {
	if language == "" {
		return ""
	}
	return " [" + language + "]"
}

func newTranscriptID() string {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err == nil {
		return hex.EncodeToString(buffer)
	}
	return time.Now().Format("20060102150405.000000000")
}
