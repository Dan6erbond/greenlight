package store

import (
	"bytes"
	"context"
	"errors"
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
	want := []Category{{Name: "Tests", Color: "yellow", Globs: defaults.Categories[0].Globs}}
	if !reflect.DeepEqual(got.Categories, want) {
		t.Fatalf("categories = %+v", got.Categories)
	}
}

func TestCategoriesAtEveryLevel(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	docs := Category{Name: " Docs ", Color: "blue", Globs: []string{" *.md "}, CountInEstimate: true}
	clean := Category{Name: "Docs", Color: "blue", Globs: []string{"*.md"}, CountInEstimate: true}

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
	mine := Category{Name: "tests", Color: "blue", Globs: []string{"qa/**"}, CountInEstimate: true}
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, IgnoreGlobs: defaults.IgnoreGlobs, Categories: []Category{mine}}); err != nil {
		t.Fatal(err)
	}
	got, added, err := s.RestoreDefaultIgnoreGlobs(ctx)
	if err != nil || added != len(defaults.Categories[0].Globs) {
		t.Fatalf("added = %d, %v", added, err)
	}
	c := got.Categories[0]
	if len(got.Categories) != 1 || c.Color != "blue" || !c.CountInEstimate || c.Globs[0] != "qa/**" || !slices.Contains(c.Globs, "**/*_test.go") {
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
	for _, want := range []string{"name: Tests", "color: yellow", "name: E2E", "name: Docs", "countInEstimate: false"} {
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

	// A file from before categories gets the shipped ones.
	old, err := ParseSnapshot(strings.NewReader("version: 1\nsettings:\n  readingPaceLinesPerHour: 300\n  refreshIntervalMinutes: 5\n"))
	if err != nil || len(old.Settings.Categories) != 1 || old.Settings.Categories[0].Name != "Tests" {
		t.Fatalf("old file = %+v, %v", old.Settings.Categories, err)
	}
}
