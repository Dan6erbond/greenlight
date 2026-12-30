//go:build !windows

package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
)

// badge shows the count through Wails' dock service, which hands the text to
// the system's own dock badge.
type badge struct{ dock *dock.DockService }

func newBadge(func() *application.WebviewWindow) *badge { return &badge{dock: dock.New()} }

func (b *badge) startup(ctx context.Context, opts application.ServiceOptions) error {
	return b.dock.ServiceStartup(ctx, opts)
}

func (b *badge) shutdown() error { return b.dock.ServiceShutdown() }

// set shows label, or removes the badge when it is empty.
func (b *badge) set(label string) error {
	if label == "" {
		return b.dock.RemoveBadge()
	}
	return b.dock.SetBadge(label)
}

// windowMessage is only called on Windows.
func (b *badge) windowMessage(uintptr, uint32, uintptr, uintptr) (uintptr, bool) { return 0, false }
