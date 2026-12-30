package store

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing/fstest"

	"github.com/pressly/goose/v3"

	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestFirstRunSeedsTestsCategory(t *testing.T) {
	s, _ := openTemp(t)
	got, err := s.AppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Category{{Name: "Tests", Color: "yellow", Globs: defaults.Categories[0].Globs, CountsAsProgress: true}}
	if !reflect.DeepEqual(got.Categories, want) {
		t.Fatalf("categories = %+v", got.Categories)
	}
}

func TestCategoriesAtEveryLevel(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	docs := Category{Name: " Docs ", Color: "blue", Globs: []string{" *.md "}, CountsAsProgress: true}
	clean := Category{Name: "Docs", Color: "blue", Globs: []string{"*.md"}, CountsAsProgress: true}

	app, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, Categories: []Category{docs}})
	if err != nil || !reflect.DeepEqual(app.Categories, []Category{clean}) {
		t.Fatalf("app = %+v, %v", app.Categories, err)
	}

	in := sampleDashboard()
	in.Categories = []Category{docs}
	d, err := s.CreateDashboard(ctx, in)
	if err != nil || !reflect.DeepEqual(d.Categories, []Category{clean}) {
		t.Fatalf("dashboard = %+v, %v", d.Categories, err)
	}
	// Saving the view keeps the categories.
	d, err = s.SaveDashboardView(ctx, d.ID, DashboardView{DefaultFilter: domain.FilterAllOpen})
	if err != nil || !reflect.DeepEqual(d.Categories, []Category{clean}) {
		t.Fatalf("after view = %+v, %v", d.Categories, err)
	}
	all, _ := s.Dashboards(ctx)
	if !reflect.DeepEqual(all[0].Categories, []Category{clean}) {
		t.Fatalf("listed = %+v", all[0].Categories)
	}

	key := RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: "a/b"}
	rs, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: key, Categories: []Category{docs}})
	if err != nil || !reflect.DeepEqual(rs.Categories, []Category{clean}) {
		t.Fatalf("repo = %+v, %v", rs.Categories, err)
	}
	// Categories alone keep the repo's row.
	if list, _ := s.ListRepoSettings(ctx); len(list) != 1 || !reflect.DeepEqual(list[0].Categories, []Category{clean}) {
		t.Fatalf("listed repos = %+v", list)
	}
	// Without them the row goes, and the defaults come back empty.
	rs, err = s.SaveRepoSettings(ctx, RepoSettings{RepoKey: key})
	if err != nil || len(rs.Categories) != 0 || rs.Categories == nil {
		t.Fatalf("cleared = %+v, %v", rs, err)
	}
}

func TestCategoryValidation(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	_, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, Categories: []Category{
		{Name: " ", Color: "yellow"},
		{Name: "Tests", Color: "yellow", Globs: []string{"[a-"}},
		{Name: "tests", Color: "yellow"},
		{Name: "Docs", Color: "#ff0000"},
	}})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"has no name", `"[a-", which is not valid`, `category "tests" twice`, `unknown colour "#ff0000"`} {
		if !strings.Contains(msg, want) {
			t.Errorf("error lacks %q: %s", want, msg)
		}
	}
}

func TestRestoreAddsMissingCategoryGlobs(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mine := Category{Name: "tests", Color: "blue", Globs: []string{"qa/**"}, CountsAsProgress: true}
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, IgnoreGlobs: defaults.IgnoreGlobs, Categories: []Category{mine}}); err != nil {
		t.Fatal(err)
	}
	got, added, err := s.RestoreDefaultIgnoreGlobs(ctx)
	if err != nil || added != len(defaults.Categories[0].Globs) {
		t.Fatalf("added = %d, %v", added, err)
	}
	c := got.Categories[0]
	if len(got.Categories) != 1 || c.Color != "blue" || !c.CountsAsProgress || c.Globs[0] != "qa/**" || !slices.Contains(c.Globs, "**/*_test.go") {
		t.Fatalf("categories = %+v", got.Categories)
	}
}

func TestCategoriesExportImport(t *testing.T) {
	src, _ := openTemp(t)
	ctx := context.Background()
	in := sampleDashboard()
	in.Categories = []Category{{Name: "E2E", Color: "purple", Globs: []string{"e2e/**"}}}
	if _, err := src.CreateDashboard(ctx, in); err != nil {
		t.Fatal(err)
	}
	key := RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "o/r"}
	if _, err := src.SaveRepoSettings(ctx, RepoSettings{RepoKey: key, Categories: []Category{{Name: "Docs", Color: "teal", Globs: []string{"docs/"}}}}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.ExportYAML(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: Tests", "color: yellow", "name: E2E", "name: Docs", "countsAsProgress: true", "countsAsProgress: false"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("export lacks %q", want)
		}
	}
	dst, _ := openTemp(t)
	got, err := dst.ImportYAML(ctx, &buf)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := src.Export(ctx)
	if !reflect.DeepEqual(got.Settings.Categories, want.Settings.Categories) ||
		!reflect.DeepEqual(got.Dashboards[0].Categories, want.Dashboards[0].Categories) ||
		!reflect.DeepEqual(got.Repos[0].Categories, want.Repos[0].Categories) {
		t.Fatalf("imported\n got %+v\nwant %+v", got, want)
	}

	// A file from before the switch was renamed still imports, with the new
	// switch on, as in the migration; an unknown key still fails.
	const renamed = "version: 1\nsettings:\n  readingPaceLinesPerHour: 300\n  refreshIntervalMinutes: 5\n  categories:\n" +
		"    - {name: Tests, color: yellow, globs: [\"*_test.go\"], %s: false}\n    - {name: Docs, color: blue, globs: [\"*.md\"], countInEstimate: true}\n"
	before, err := dst.ImportYAML(ctx, strings.NewReader(fmt.Sprintf(renamed, "countInEstimate")))
	if err != nil {
		t.Fatal(err)
	}
	if cs := before.Settings.Categories; len(cs) != 2 || !cs[0].CountsAsProgress || !cs[1].CountsAsProgress || cs[0].Globs[0] != "*_test.go" {
		t.Fatalf("categories of an older file = %+v", cs)
	}
	if _, err := ParseSnapshot(strings.NewReader(fmt.Sprintf(renamed, "countsInEstimate"))); err == nil {
		t.Error("an unknown category key was accepted")
	}

	// A file from before categories gets the shipped ones.
	old, err := ParseSnapshot(strings.NewReader("version: 1\nsettings:\n  readingPaceLinesPerHour: 300\n  refreshIntervalMinutes: 5\n"))
	if err != nil || len(old.Settings.Categories) != 1 || old.Settings.Categories[0].Name != "Tests" {
		t.Fatalf("old file = %+v, %v", old.Settings.Categories, err)
	}
}

func TestMigrationTurnsCountsAsProgressOn(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// A database from before the switch was renamed.
	migrations := fstest.MapFS{}
	for _, name := range []string{"00001_settings.sql", "00002_cache.sql", "00003_repo_pages.sql", "00004_categories.sql"} {
		data, err := fs.ReadFile(migrationFiles, "migrations/"+name)
		if err != nil {
			t.Fatal(err)
		}
		migrations[name] = &fstest.MapFile{Data: data}
	}
	old, err := sql.Open("sqlite", filepath.Join(dir, FileName)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, old, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `
		UPDATE app_settings SET category_defaults_seeded = 1;
		INSERT INTO app_categories VALUES (0, 'Tests', 'yellow', 0, '["*_test.go"]'), (1, 'Docs', 'blue', 1, '["*.md"]');
		INSERT INTO dashboards (id, name, mode, default_filter, default_sort, show_drafts, position)
			VALUES (1, 'Kept', 'reviewing', 'needs_my_review', 'quick_wins', 0, 0);
		INSERT INTO dashboard_categories VALUES (1, 0, 'E2E', 'pink', 0, '["e2e/"]');
		INSERT INTO servers (provider_kind, host) VALUES ('github', 'github.com');
		INSERT INTO repo_settings (id, provider_kind, server_host, repo_full_path) VALUES (1, 'github', 'github.com', 'acme/app');
		INSERT INTO repo_categories VALUES (1, 0, 'Fixtures', 'gray', 0, '["fixtures/"]');`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	app, err := s.AppSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := s.Dashboards(ctx)
	if err != nil || len(app.Categories) != 2 || len(ds) != 1 || len(ds[0].Categories) != 1 {
		t.Fatalf("app %+v, dashboards %+v, %v", app.Categories, ds, err)
	}
	rs, err := s.RepoSettings(ctx, RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "acme/app"})
	if err != nil || len(rs.Categories) != 1 {
		t.Fatalf("repo settings %+v, %v", rs, err)
	}
	for _, c := range slices.Concat(app.Categories, ds[0].Categories, rs.Categories) {
		if !c.CountsAsProgress {
			t.Errorf("%s does not count as progress after the migration", c.Name)
		}
	}
}
