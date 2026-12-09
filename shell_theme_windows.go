//go:build windows

package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"

	"github.com/Dan6erbond/greenlight/internal/store"
)

// setNativeTheme switches the window between the light and dark frame, which
// tints the Mica backdrop and the native menus. Wails v3.1.0 has no window
// call for it, but its public w32 package has the one Wails itself uses when
// it creates a window. "system" follows the current Windows setting.
func setNativeTheme(w *application.WebviewWindow, theme store.Theme) {
	application.InvokeSync(func() {
		hwnd := uintptr(w.NativeWindow())
		if hwnd == 0 {
			return
		}
		dark := theme == store.ThemeDark || (theme != store.ThemeLight && w32.IsCurrentlyDarkMode())
		w32.SetTheme(hwnd, dark)
	})
}
