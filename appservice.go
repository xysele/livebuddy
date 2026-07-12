package main

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type AppService struct {
	mu                        sync.RWMutex
	app                       *application.App
	hud                       application.Window
	settingsWindow            application.Window
	tray                      *application.SystemTray
	trayStatus                *application.MenuItem
	trayToggle                *application.MenuItem
	store                     *SettingsStore
	transcripts               *TranscriptStore
	settings                  Settings
	session                   *SessionController
	audio                     AudioEngine
	quitting                  bool
	restoreHUDOnSettingsClose bool
}

func NewAppService() (*AppService, error) {
	store, err := NewSettingsStore()
	if err != nil {
		return nil, err
	}
	settings, err := store.Load()
	if err != nil {
		return nil, err
	}
	audio, err := newAudioEngine()
	if err != nil {
		return nil, err
	}
	transcripts, err := NewTranscriptStore()
	if err != nil {
		audio.Close()
		return nil, err
	}
	service := &AppService{store: store, transcripts: transcripts, settings: settings, audio: audio}
	service.session = NewSessionController(settings, audio, transcripts, service.broadcast)
	return service, nil
}

func (s *AppService) attach(app *application.App, hud, settingsWindow application.Window, icon []byte) {
	s.mu.Lock()
	s.app = app
	s.hud = hud
	s.settingsWindow = settingsWindow
	s.mu.Unlock()

	hideOnClose := func(window application.Window) {
		window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
			s.mu.RLock()
			quitting := s.quitting
			s.mu.RUnlock()
			if quitting {
				return
			}
			window.Hide()
			event.Cancel()
		})
	}
	hideOnClose(hud)
	settingsWindow.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		s.mu.Lock()
		quitting := s.quitting
		restoreHUD := s.restoreHUDOnSettingsClose
		s.restoreHUDOnSettingsClose = false
		s.mu.Unlock()
		if quitting {
			return
		}
		settingsWindow.Hide()
		event.Cancel()
		if restoreHUD {
			s.ShowHUD()
		}
	})

	menu := app.NewMenu()
	menu.Add("显示字幕 HUD").OnClick(func(_ *application.Context) { s.ShowHUD() })
	menu.Add("打开设置").OnClick(func(_ *application.Context) { s.ShowSettings() })
	menu.AddSeparator()
	s.trayToggle = menu.Add("开始翻译").OnClick(func(_ *application.Context) {
		_ = s.Toggle()
	})
	s.trayStatus = menu.Add("状态：准备就绪").SetEnabled(false)
	menu.AddSeparator()
	menu.Add("退出 LiveBuddy").OnClick(func(_ *application.Context) { s.Quit() })

	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("LiveBuddy")
	tray.SetMenu(menu)
	tray.OnClick(func() { s.ShowHUD() })
	s.mu.Lock()
	s.tray = tray
	s.mu.Unlock()
	s.broadcast(s.session.Snapshot())
}

func (s *AppService) IsConfigured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return strings.TrimSpace(s.settings.APIKey) != ""
}

func (s *AppService) GetSettings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *AppService) GetSnapshot() AppSnapshot {
	return s.session.Snapshot()
}

func (s *AppService) SaveSettings(settings Settings) error {
	normaliseSettings(&settings)
	if settings.Proxy.Mode == "manual" {
		if _, err := parseProxyURL(settings.Proxy); err != nil {
			return err
		}
	}
	wasRunning := s.session.IsRunning()
	if wasRunning {
		s.session.Stop()
	}
	if err := s.store.Save(settings); err != nil {
		if wasRunning {
			_ = s.session.Start()
		}
		return err
	}
	s.mu.Lock()
	s.settings = settings
	app := s.app
	s.mu.Unlock()
	s.session.UpdateSettings(settings)
	if app != nil {
		app.Event.Emit("app:settings", settings)
	}
	if wasRunning {
		return s.session.Start()
	}
	return nil
}

func (s *AppService) TestConnection(settings Settings) (ConnectionTestResult, error) {
	normaliseSettings(&settings)
	return testGeminiConnection(context.Background(), settings)
}

func (s *AppService) Start() error {
	if !s.IsConfigured() {
		s.ShowSettings()
		return errors.New("请先配置 Gemini API Key")
	}
	s.ShowHUD()
	return s.session.Start()
}

func (s *AppService) Stop() {
	s.session.Stop()
}

func (s *AppService) Toggle() error {
	if !s.IsConfigured() && !s.session.IsRunning() {
		s.ShowSettings()
		return errors.New("请先配置 Gemini API Key")
	}
	return s.session.Toggle()
}

func (s *AppService) ClearLogs() {
	s.session.ClearLogs()
}

func (s *AppService) GetTranscripts() []TranscriptSession {
	return s.transcripts.List()
}

func (s *AppService) DeleteTranscript(id string) error {
	return s.transcripts.Delete(id)
}

func (s *AppService) ClearTranscripts() error {
	return s.transcripts.Clear()
}

func (s *AppService) ShowHUD() {
	s.mu.RLock()
	window := s.hud
	s.mu.RUnlock()
	showWindow(window)
}

func (s *AppService) MinimiseHUD() {
	s.mu.RLock()
	window := s.hud
	s.mu.RUnlock()
	if window != nil {
		window.Minimise()
	}
}

func (s *AppService) HideHUD() {
	s.mu.RLock()
	window := s.hud
	s.mu.RUnlock()
	if window != nil {
		window.Hide()
	}
}

func (s *AppService) ShowSettings() {
	s.mu.Lock()
	window := s.settingsWindow
	hud := s.hud
	if hud != nil && hud.IsVisible() {
		s.restoreHUDOnSettingsClose = true
	}
	s.mu.Unlock()
	if hud != nil && hud.IsVisible() && !hud.IsMinimised() {
		hud.Minimise()
	}
	showWindow(window)
}

func showWindow(window application.Window) {
	if window == nil {
		return
	}
	if window.IsMinimised() {
		window.Restore()
	}
	window.Show()
	window.Focus()
}

func (s *AppService) Quit() {
	s.mu.Lock()
	s.quitting = true
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Quit()
	}
}

func (s *AppService) shutdown() {
	s.session.Stop()
	s.audio.Close()
}

func (s *AppService) broadcast(snapshot AppSnapshot) {
	s.mu.RLock()
	app := s.app
	statusItem := s.trayStatus
	toggleItem := s.trayToggle
	s.mu.RUnlock()
	if statusItem != nil {
		statusItem.SetLabel("状态：" + snapshot.Status)
	}
	if toggleItem != nil {
		if snapshot.Running {
			toggleItem.SetLabel("停止翻译")
		} else {
			toggleItem.SetLabel("开始翻译")
		}
	}
	if app != nil {
		app.Event.Emit("app:state", snapshot)
	}
}
