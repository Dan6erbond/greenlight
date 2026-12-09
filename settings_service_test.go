package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/store"
)

func TestDialogOutcome(t *testing.T) {
	failure := errors.New("the dialog could not be shown")
	cases := []struct {
		name          string
		path          string
		err           error
		wantCancelled bool
		wantErr       error
	}{
		{"chosen file", `C:\settings.yaml`, nil, false, nil},
		{"closed on macOS or Linux", "", nil, true, nil},
		{"closed on Windows", "", errors.New(dialogCancelledText), true, nil},
		{"failed", "", failure, false, failure},
	}
	for _, c := range cases {
		cancelled, err := dialogOutcome(c.path, c.err)
		if cancelled != c.wantCancelled || !errors.Is(err, c.wantErr) || (c.wantErr == nil && err != nil) {
			t.Errorf("%s: dialogOutcome() = %v, %v; want %v, %v", c.name, cancelled, err, c.wantCancelled, c.wantErr)
		}
	}
}

func TestCallsAfterShutdownSaySo(t *testing.T) {
	s := NewSettingsService(nil)
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetStorageInfo(); err == nil || err.Error() != "Greenlight is shutting down." {
		t.Fatalf("GetStorageInfo() after shutdown: %v", err)
	}
}

// startSettings starts a settings service on an empty database in a
// temporary folder and records every theme it hands to onThemeChange.
func startSettings(t *testing.T) (*SettingsService, *[]store.Theme) {
	t.Helper()
	t.Setenv(store.DataDirEnv, t.TempDir())
	s := NewSettingsService(nil)
	var themes []store.Theme
	s.onThemeChange = func(theme store.Theme) { themes = append(themes, theme) }
	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ServiceShutdown() })
	return s, &themes
}

func TestSaveAppSettingsReportsTheStoredTheme(t *testing.T) {
	ctx := context.Background()
	s, themes := startSettings(t)
	app, err := s.GetAppSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}

	app.Theme = "purple"
	if _, err := s.SaveAppSettings(ctx, app); err == nil {
		t.Fatal("saving an invalid theme succeeded")
	}
	if len(*themes) != 0 {
		t.Fatalf("a failed save reported themes %v", *themes)
	}

	app.Theme = store.ThemeDark
	if _, err := s.SaveAppSettings(ctx, app); err != nil {
		t.Fatal(err)
	}
	// An empty theme is stored, and reported, as "system".
	app.Theme = ""
	if _, err := s.SaveAppSettings(ctx, app); err != nil {
		t.Fatal(err)
	}
	if want := []store.Theme{store.ThemeDark, store.ThemeSystem}; !slices.Equal(*themes, want) {
		t.Fatalf("reported themes %v; want %v", *themes, want)
	}
}

func TestImportReportsTheImportedTheme(t *testing.T) {
	ctx := context.Background()
	s, themes := startSettings(t)
	app, err := s.GetAppSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	app.Theme = store.ThemeDark
	if _, err := s.SaveAppSettings(ctx, app); err != nil {
		t.Fatal(err)
	}
	var export bytes.Buffer
	if err := s.withStore(func(st *store.Store) error { return st.ExportYAML(ctx, &export) }); err != nil {
		t.Fatal(err)
	}
	themeLine := regexp.MustCompile(`(?m)^(\s*theme:) dark$`)
	if !themeLine.Match(export.Bytes()) {
		t.Fatalf("the export has no dark theme line:\n%s", export.String())
	}
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	*themes = nil

	// An invalid file changes nothing and reports nothing.
	invalid := write("invalid.yaml", themeLine.ReplaceAll(export.Bytes(), []byte("$1 purple")))
	if _, err := s.importFile(ctx, invalid); err == nil {
		t.Fatal("importing an invalid theme succeeded")
	}
	if len(*themes) != 0 {
		t.Fatalf("a failed import reported themes %v", *themes)
	}

	light := write("light.yaml", themeLine.ReplaceAll(export.Bytes(), []byte("$1 light")))
	if _, err := s.importFile(ctx, light); err != nil {
		t.Fatal(err)
	}
	// A file without a theme imports, and reports, "system".
	empty := write("empty.yaml", themeLine.ReplaceAll(export.Bytes(), []byte(`$1 ""`)))
	res, err := s.importFile(ctx, empty)
	if err != nil {
		t.Fatal(err)
	}
	if res.Settings.Settings.Theme != store.ThemeSystem {
		t.Fatalf("imported theme %q; want system", res.Settings.Settings.Theme)
	}
	if want := []store.Theme{store.ThemeLight, store.ThemeSystem}; !slices.Equal(*themes, want) {
		t.Fatalf("reported themes %v; want %v", *themes, want)
	}
}
