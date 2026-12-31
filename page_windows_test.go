package main

import (
	"context"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/domain"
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

func TestBoundsOn(t *testing.T) {
	right := &application.Screen{
		Bounds:   application.Rect{X: 1920, Width: 1600, Height: 900},
		WorkArea: application.Rect{X: 1920, Width: 1600, Height: 860},
	}
	cases := []struct {
		name        string
		saved, want store.WindowBounds
	}{
		{"already there", store.WindowBounds{X: 2000, Y: 50, Width: 900, Height: 700}, store.WindowBounds{X: 2000, Y: 50, Width: 900, Height: 700}},
		{"mostly there", store.WindowBounds{X: 1800, Y: 50, Width: 900, Height: 700}, store.WindowBounds{X: 1800, Y: 50, Width: 900, Height: 700}},
		{"on another screen", store.WindowBounds{X: 100, Y: 50, Width: 1000, Height: 660}, store.WindowBounds{X: 2220, Y: 100, Width: 1000, Height: 660}},
		{"larger than this screen", store.WindowBounds{X: 0, Y: 0, Width: 1900, Height: 1000}, store.WindowBounds{X: 1920, Y: 0, Width: 1600, Height: 860}},
		{"never saved", store.WindowBounds{}, store.WindowBounds{X: 2080, Y: 14, Width: windowWidth, Height: windowHeight}},
	}
	for _, c := range cases {
		if got := boundsOn(right, c.saved); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A click on the tray icon while the windows are being reopened runs on the
// thread that opens them, so it must not wait for them.
func TestRestorePageWindowsDuringARestore(t *testing.T) {
	if !multiWindow {
		t.Skip("this build has one window")
	}
	t.Setenv(store.DataDirEnv, t.TempDir())
	settings := NewSettingsService(nil)
	if err := settings.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = settings.ServiceShutdown() })
	err := settings.withStore(func(st *store.Store) error {
		d, err := st.CreateDashboard(context.Background(), store.DashboardInput{Name: "Team", Mode: domain.ModeReviewing})
		if err != nil {
			return err
		}
		for range 2 {
			if _, err := st.SavePageWindow(context.Background(), store.PageWindow{Page: store.Page{DashboardID: d.ID}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	s := NewShellService(nil)
	s.settings = settings
	opened := 0
	var open func(store.PageWindow)
	open = func(store.PageWindow) {
		opened++
		s.restorePageWindows(open)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.restorePageWindows(open)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the second call waits for the first")
	}
	if opened != 2 {
		t.Errorf("opened %d windows, want 2", opened)
	}
}
