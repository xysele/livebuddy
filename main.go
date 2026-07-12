package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var trayIcon []byte

func init() {
	application.RegisterEvent[AppSnapshot]("app:state")
	application.RegisterEvent[Settings]("app:settings")
}

func main() {
	service, err := NewAppService()
	if err != nil {
		log.Fatal(err)
	}

	app := application.New(application.Options{
		Name:        "LiveBuddy",
		Description: "Real-time Windows audio translation and HUD captions",
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		OnShutdown: service.shutdown,
	})

	configured := service.IsConfigured()
	hud := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:           "hud",
		Title:          "LiveBuddy 实时字幕",
		Width:          760,
		Height:         190,
		MinWidth:       460,
		MinHeight:      120,
		AlwaysOnTop:    true,
		Frameless:      true,
		BackgroundType: application.BackgroundTypeTransparent,
		URL:            "/?view=hud",
		Hidden:         !configured,
		Windows: application.WindowsWindow{
			DisableIcon:                       true,
			DisableFramelessWindowDecorations: true,
			NonClientRegionSupport:            true,
		},
	})

	settingsWindow := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                "settings",
		Title:               "LiveBuddy 设置",
		Width:               900,
		Height:              680,
		MinWidth:            720,
		MinHeight:           560,
		BackgroundColour:    application.NewRGB(247, 248, 252),
		URL:                 "/?view=settings",
		Hidden:              configured,
		MaximiseButtonState: application.ButtonEnabled,
	})

	service.attach(app, hud, settingsWindow, trayIcon)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
