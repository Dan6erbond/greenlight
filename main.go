package main

import (
	"embed"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The production frontend build. Wails v3 serves it through the asset server;
// in dev mode (`wails3 dev`) the asset server proxies to the Vite dev server
// instead, but the embed must still compile, so frontend/dist must exist.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// The settings service creates the main window through the shell once
	// it has read the stored theme; wiring.go creates the shared registry,
	// HTTP client and caches.
	shell := NewShellService(os.Args[1:])
	b := defaultBackend(shell.openMainWindow)
	b.settings.onThemeChange = shell.applyTheme
	shell.settings = b.settings
	app := application.New(application.Options{
		Name:        "Greenlight",
		Description: "Pull request review progress across GitHub and GitLab",
		Services: []application.Service{
			// The settings service comes first, so its startup (which opens
			// the database, applies the provider switches and opens the main
			// window) runs before the others'.
			application.NewService(b.settings),
			application.NewService(b.accounts),
			application.NewService(b.sync),
			application.NewService(b.dashboards),
			application.NewService(shell),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// Starting Greenlight again focuses the open window.
		SingleInstance: shell.singleInstance(),
		ShouldQuit:     shell.shouldQuit,
		Windows: application.WindowsOptions{
			// Closing the window hides it to the tray; the app ends through
			// Quit.
			DisableQuitOnLastWindowClosed: true,
			WndProcInterceptor:            shell.badge.windowMessage,
		},
	})
	shell.install(app)

	if err := app.Run(); err != nil {
		app.Logger.Error("Greenlight stopped with an error", "error", err)
		os.Exit(1)
	}
}
