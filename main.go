package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The production frontend build. Wails v3 serves it through the asset server;
// in dev mode (`wails3 dev`) the asset server proxies to the Vite dev server
// instead, but the embed must still compile, so frontend/dist must exist.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := application.New(application.Options{
		Name:        "Greenlight",
		Description: "Pull request review progress across GitHub and GitLab",
		Services: []application.Service{
			application.NewService(NewAccountService()),
			application.NewService(NewSettingsService()),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Greenlight",
		Width:            1280,
		Height:           832,
		MinWidth:         720,
		MinHeight:        480,
		BackgroundColour: application.NewRGB(255, 255, 255),
		URL:              "/",
		Windows: application.WindowsWindow{
			Theme: application.SystemDefault,
		},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
