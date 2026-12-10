package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/store"
)

func TestBadgeLabel(t *testing.T) {
	cases := []struct {
		count  int
		label  string
		showIt bool
	}{
		{-3, "", false},
		{0, "", false},
		{1, "1", true},
		{99, "99", true},
		{100, "99+", true},
		{12345, "99+", true},
	}
	for _, c := range cases {
		label, ok := badgeLabel(c.count)
		if label != c.label || ok != c.showIt {
			t.Errorf("badgeLabel(%d) = %q, %v; want %q, %v", c.count, label, ok, c.label, c.showIt)
		}
	}
}

func TestWindowThemes(t *testing.T) {
	cases := []struct {
		theme      store.Theme
		systemDark bool
		win        application.Theme
		mac        application.MacAppearanceType
		frameDark  bool
	}{
		{store.ThemeSystem, false, application.Light, application.DefaultAppearance, false},
		{store.ThemeSystem, true, application.Dark, application.DefaultAppearance, true},
		{store.ThemeLight, true, application.Light, application.NSAppearanceNameAqua, false},
		{store.ThemeDark, false, application.Dark, application.NSAppearanceNameDarkAqua, true},
		// An unknown value behaves like "system".
		{"", true, application.Dark, application.DefaultAppearance, true},
	}
	for _, c := range cases {
		win, mac := windowThemes(c.theme, c.systemDark)
		if win != c.win || mac != c.mac {
			t.Errorf("windowThemes(%q, %v) = %v, %q; want %v, %q", c.theme, c.systemDark, win, mac, c.win, c.mac)
		}
		if win == application.SystemDefault {
			t.Errorf("windowThemes(%q, %v) gave SystemDefault, which installs Wails' own theme listener", c.theme, c.systemDark)
		}
		if got := frameDark(c.theme, c.systemDark); got != c.frameDark {
			t.Errorf("frameDark(%q, %v) = %v; want %v", c.theme, c.systemDark, got, c.frameDark)
		}
	}
}

func TestDashboardMenuID(t *testing.T) {
	valid := map[string]int64{
		"7":      7,
		" 42 ":   42,
		`"13"`:   13,
		"'9'":    9,
		"123456": 123456,
	}
	for data, want := range valid {
		got, err := dashboardMenuID(data)
		if err != nil || got != want {
			t.Errorf("dashboardMenuID(%q) = %d, %v; want %d", data, got, err, want)
		}
	}
	for _, data := range []string{"", "abc", "0", "-1", "1.5", "99999999999999999999"} {
		if got, err := dashboardMenuID(data); err == nil {
			t.Errorf("dashboardMenuID(%q) = %d; want an error", data, got)
		}
	}
}

func TestRepoMenuKey(t *testing.T) {
	for data, want := range map[string]string{
		"gitlab:git.example.com/group/app": "gitlab:git.example.com/group/app",
		` "github:github.com/acme/app" `:   "github:github.com/acme/app",
		"'github:github.com/acme/app'":     "github:github.com/acme/app",
		"":                                 "",
	} {
		if got := repoMenuKey(data); got != want {
			t.Errorf("repoMenuKey(%q) = %q; want %q", data, got, want)
		}
	}
}
