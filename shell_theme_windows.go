//go:build windows

package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// setFrameDark switches the window between the light and dark frame, which
// tints the Mica backdrop and the native menus. Wails v3.1.0 has no window
// call for it, but its public w32 package has the one Wails itself uses. Like
// Wails, it leaves the frame alone in high-contrast mode and on Windows
// versions without themes; it reports whether it switched. It runs on the
// main thread.
func setFrameDark(w *application.WebviewWindow, dark bool) bool {
	hwnd := uintptr(w.NativeWindow())
	if hwnd == 0 || w32.IsCurrentlyHighContrastMode() || !w32.SupportsThemes() {
		return false
	}
	w32.SetTheme(hwnd, dark)
	return true
}

// systemDarkMode reports whether Windows currently uses dark apps.
func systemDarkMode() bool { return w32.IsCurrentlyDarkMode() }

// backdropSupported reports whether Windows draws the Mica backdrop, which
// needs Windows 11 build 22621 or later; older versions fall back to an
// opaque window.
func backdropSupported() bool { return w32.SupportsBackdropTypes() }
