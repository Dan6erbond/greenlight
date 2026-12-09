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
	shell := NewShellService()
	b := defaultBackend(shell.openMainWindow)
	b.settings.onThemeChange = shell.applyTheme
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
			application.NewService(shell),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// Starting Greenlight again focuses the open window.
		SingleInstance: shell.singleInstance(),
		Windows: application.WindowsOptions{
			// Closing the window hides it to the tray; the app ends through
			// the tray's Quit.
			DisableQuitOnLastWindowClosed: true,
			AdditionalBrowserArgs:         webviewDebugArgs(),
		},
	})
	shell.install(app)

	if err := app.Run(); err != nil {
		app.Logger.Error("Greenlight stopped with an error", "error", err)
		os.Exit(1)
	}
}

// webviewDebugArgs opens WebView2's DevTools protocol on the port in
// GREENLIGHT_WEBVIEW_DEBUG_PORT, so an agent or a test can drive the running
// app and take screenshots of the page with its real data. Without the
// variable nothing is added.
func webviewDebugArgs() []string {
	port := os.Getenv("GREENLIGHT_WEBVIEW_DEBUG_PORT")
	if port == "" {
		return nil
	}
	return []string{"--remote-debugging-port=" + port}
}
