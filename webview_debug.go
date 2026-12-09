//go:build !production

package main

import (
	"log/slog"
	"os"
	"strconv"
)

// webviewDebugPortEnv names the variable that opens WebView2's DevTools
// protocol in development builds.
const webviewDebugPortEnv = "GREENLIGHT_WEBVIEW_DEBUG_PORT"

// webviewDebugArgs opens WebView2's DevTools protocol on the port in
// GREENLIGHT_WEBVIEW_DEBUG_PORT, so an agent or a test can drive the running
// app and take screenshots of the page with its real data. Without the
// variable, or with a value that is not a port from 1 to 65535, nothing is
// added. Release builds (-tags production) use webview_debug_production.go,
// which never opens the port.
func webviewDebugArgs() []string {
	value := os.Getenv(webviewDebugPortEnv)
	if value == "" {
		return nil
	}
	port, ok := debugPort(value)
	if !ok {
		slog.Warn("ignoring an invalid WebView2 debug port", "variable", webviewDebugPortEnv, "value", value)
		return nil
	}
	slog.Warn("opening the WebView2 DevTools protocol; anything on this machine can drive the app through it",
		"port", port)
	return []string{"--remote-debugging-port=" + strconv.Itoa(port)}
}

// debugPort parses a TCP port from 1 to 65535.
func debugPort(value string) (int, bool) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, false
	}
	return port, true
}
