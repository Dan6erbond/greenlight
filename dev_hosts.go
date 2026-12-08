//go:build dev

package main

import (
	"os"
	"strings"
)

// In `wails dev` on Windows, the WebView2 window loads the app from
// http://wails.localhost:34115/ over the network, but the dev server's host
// guard (added in Wails 2.17) only trusts "localhost" and IP addresses, so it
// rejects the window's page load. Trust wails.localhost for dev builds only.
// Browsers resolve *.localhost to loopback, so this does not open the server
// to DNS rebinding. Production builds embed the assets and have no dev server.
//
// This is a workaround for Wails 2.17.1's dev host guard rejecting
// wails.localhost. Remove this file once Wails trusts that host itself.
func init() {
	const key = "WAILS_DEV_ALLOWED_HOSTS"
	hosts := os.Getenv(key)
	for _, h := range strings.Split(hosts, ",") {
		if strings.EqualFold(strings.TrimSpace(h), "wails.localhost") {
			return
		}
	}
	if hosts != "" {
		hosts += ","
	}
	os.Setenv(key, hosts+"wails.localhost")
}
