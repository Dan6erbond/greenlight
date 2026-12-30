//go:build windows

package main

import (
	"bytes"
	"context"
	"image/png"
	"runtime"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// taskbarButtonCreated is the message Windows sends a window each time its
// taskbar button appears. An overlay icon set before that is lost.
var taskbarButtonCreated = w32.RegisterWindowMessage(w32.MustStringToUTF16Ptr("TaskbarButtonCreated"))

// badge is the count on the taskbar button, an overlay icon. Wails' dock
// service (v3.1.0) can't draw it right at every display scaling: it draws on
// a fixed 32 pixels, multiplies the font size by the scaling on top, and
// places the text by the unscaled size, which its options don't change. So
// Greenlight draws the icon itself, at the size Windows shows it.
type badge struct {
	window  func() *application.WebviewWindow
	taskbar *w32.ITaskbarList3
	// label is the text on the badge, empty for none. It is only used on
	// the main thread.
	label string
}

func newBadge(window func() *application.WebviewWindow) *badge { return &badge{window: window} }

func (b *badge) startup(context.Context, application.ServiceOptions) (err error) {
	b.taskbar, err = w32.NewTaskbarList3()
	return err
}

func (b *badge) shutdown() error {
	b.taskbar.Release()
	b.taskbar = nil
	return nil
}

// set shows label, or removes the badge when it is empty.
func (b *badge) set(label string) error {
	return application.InvokeSyncWithError(func() error {
		b.label = label
		return b.apply()
	})
}

// windowMessage puts the badge on the taskbar button whenever it appears:
// after a hidden start, on the way back from the tray and after Explorer
// restarted. It also redraws the badge when the scaling changes. It runs on
// the main thread for every window message and never consumes one.
func (b *badge) windowMessage(hwnd uintptr, msg uint32, _, _ uintptr) (uintptr, bool) {
	if (msg == taskbarButtonCreated || msg == w32.WM_DPICHANGED) && hwnd == b.hwnd() {
		if err := b.apply(); err != nil {
			application.Get().Logger.Warn("the taskbar badge could not be drawn", "error", err)
		}
	}
	return 0, false
}

func (b *badge) hwnd() uintptr {
	if w := b.window(); w != nil {
		return uintptr(w.NativeWindow())
	}
	return 0
}

func (b *badge) apply() error {
	hwnd := b.hwnd()
	if hwnd == 0 || b.taskbar == nil {
		return nil
	}
	if b.label == "" {
		return b.taskbar.SetOverlayIcon(hwnd, 0, nil)
	}
	size := w32.GetSystemMetricsForDpi(w32.SM_CXSMICON, w32.GetDpiForWindow(hwnd))
	icon, err := badgeIcon(b.label, size)
	if err != nil {
		return err
	}
	// The taskbar keeps its own copy.
	defer w32.DestroyIcon(icon)
	return b.taskbar.SetOverlayIcon(hwnd, icon, w32.MustStringToUTF16Ptr(b.label))
}

// badgeIcon makes the badge a Windows icon of size by size pixels.
func badgeIcon(label string, size int) (w32.HICON, error) {
	img, err := drawBadge(label, size)
	if err != nil {
		return 0, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return 0, err
	}
	data := buf.Bytes()
	icon, err := w32.CreateIconFromResourceEx(uintptr(unsafe.Pointer(&data[0])), uint32(len(data)), true, 0x00030000, size, size, 0)
	runtime.KeepAlive(data)
	return icon, err
}
