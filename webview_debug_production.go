//go:build production

package main

// webviewDebugArgs adds nothing in release builds: the WebView2 DevTools
// protocol would let any local process drive the app.
func webviewDebugArgs() []string { return nil }
