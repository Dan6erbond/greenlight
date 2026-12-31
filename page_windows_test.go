package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/store"
)

func TestPageURL(t *testing.T) {
	if got := pageURL(store.Page{DashboardID: 12}); got != "/#/dashboards/12" {
		t.Errorf("dashboard: %s", got)
	}
	repo := &store.RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: "group/sub/project"}
	if got := pageURL(store.Page{Repo: repo}); got != "/#/repos/gitlab:git.example.com%2Fgroup%2Fsub%2Fproject" {
		t.Errorf("repo: %s", got)
	}
}

func TestPlaceWindow(t *testing.T) {
	primary := &application.Screen{IsPrimary: true, WorkArea: application.Rect{Width: 1920, Height: 1032}}
	left := &application.Screen{WorkArea: application.Rect{X: -2560, Width: 2560, Height: 1392}}
	cases := []struct {
		name     string
		saved    store.WindowBounds
		screens  []*application.Screen
		centred  bool
		on       *application.Screen
		position application.Rect
	}{
		{"never placed", store.WindowBounds{}, []*application.Screen{primary}, true, nil, application.Rect{Width: 1280, Height: 832}},
		{"on the second screen", store.WindowBounds{X: -2000, Y: 100, Width: 900, Height: 700}, []*application.Screen{primary, left}, false, nil,
			application.Rect{X: -2000, Y: 100, Width: 900, Height: 700}},
		{"partly off the screen", store.WindowBounds{X: 1700, Y: -10, Width: 900, Height: 700}, []*application.Screen{primary}, false, nil,
			application.Rect{X: 1700, Y: -10, Width: 900, Height: 700}},
		{"the second screen is gone", store.WindowBounds{X: -2500, Y: 0, Width: 2400, Height: 1300}, []*application.Screen{primary}, true, primary,
			application.Rect{Width: 1920, Height: 1032}},
		{"the title bar is above the screen", store.WindowBounds{X: 100, Y: -300, Width: 900, Height: 700}, []*application.Screen{primary}, true, primary,
			application.Rect{Width: 900, Height: 700}},
	}
	for _, c := range cases {
		opts := windowOptions("page-1", "/", store.ThemeLight)
		placeWindow(&opts, c.saved, c.screens)
		got := application.Rect{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height}
		if (opts.InitialPosition == application.WindowCentered) != c.centred || opts.Screen != c.on || got != c.position {
			t.Errorf("%s: centred %v on %v at %+v", c.name, opts.InitialPosition == application.WindowCentered, opts.Screen, got)
		}
	}
}
