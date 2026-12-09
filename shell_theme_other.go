//go:build !windows

package main

import (
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// setFrameDark does nothing outside Windows: Wails v3.1.0 offers no way to
// change a macOS or Linux window's appearance after it was created, so the
// stored theme reaches the native frame at the next start there. macOS
// follows the system on its own while the stored theme is "system".
func setFrameDark(*application.WebviewWindow, bool) bool { return false }

// systemDarkMode is false outside Windows; only the Windows frame needs it.
func systemDarkMode() bool { return false }

// backdropSupported is true on macOS, which always draws the translucent
// backdrop, and false on Linux, where the window is opaque.
func backdropSupported() bool { return runtime.GOOS == "darwin" }
