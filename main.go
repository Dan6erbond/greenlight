package main

import (
	"embed"
	"log"

	"github.com/Dan6erbond/greenlight/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The production frontend build. Wails v3 serves it through the asset server;
// in dev mode (`wails3 dev`) the asset server proxies to the Vite dev server
// instead, but the embed must still compile, so frontend/dist must exist.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// The settings service creates the main window once it has read the
	// stored theme; wiring.go creates the shared registry, HTTP client and
	// caches.
	b := defaultBackend(openMainWindow)
	app := application.New(application.Options{
		Name:        "Greenlight",
		Description: "Pull request review progress across GitHub and GitLab",
		Services: []application.Service{
			// The settings service comes first, so its startup (which opens
			// the database and applies the provider switches) runs before the
			// others'.
			application.NewService(b.settings),
			application.NewService(b.accounts),
			application.NewService(b.sync),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// openMainWindow creates the main window with a theme. Wails v3.1.0 reads a
// window's theme (Windows.Theme, Mac.Appearance) only when it creates the
// window and offers no call to change it later, so this runs during the
// settings service's startup, after the database is open. A window created
// then starts together with the app's other pending windows.
func openMainWindow(theme store.Theme) {
	background := application.NewRGB(255, 255, 255)
	winTheme := application.SystemDefault
	macAppearance := application.DefaultAppearance
	switch theme {
	case store.ThemeLight:
		winTheme = application.Light
		macAppearance = application.NSAppearanceNameAqua
	case store.ThemeDark:
		winTheme = application.Dark
		macAppearance = application.NSAppearanceNameDarkAqua
		background = application.NewRGB(24, 24, 27)
	}
	application.Get().Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Greenlight",
		Width:            1280,
		Height:           832,
		MinWidth:         720,
		MinHeight:        480,
		BackgroundColour: background,
		URL:              "/",
		Windows: application.WindowsWindow{
			Theme: winTheme,
		},
		Mac: application.MacWindow{
			Appearance: macAppearance,
		},
	})
}
