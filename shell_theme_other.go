//go:build !windows

package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/store"
)

// setNativeTheme does nothing outside Windows: Wails v3.1.0 offers no way to
// change a macOS or Linux window's appearance after it was created, so the
// stored theme reaches the native frame at the next start there.
func setNativeTheme(*application.WebviewWindow, store.Theme) {}
