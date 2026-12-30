package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/domain"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func ptr[T any](v T) *T { return &v }

func mustValidation(t *testing.T, err error, want string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a ValidationError mentioning %q", err, want)
	}
	if !strings.Contains(ve.Error(), want) {
		t.Fatalf("error = %q, want it to mention %q", ve.Error(), want)
	}
}

func sampleDashboard() DashboardInput {
	return DashboardInput{
		Name: "Work",
		Mode: domain.ModeReviewing,
		Repos: []PinnedRepo{
			{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "octocat", RepoFullPath: "Octo/Hello"},
			{ProviderKind: "gitlab", ServerHost: "git.example.com", AccountLogin: "me", RepoFullPath: "group/sub/project"},
		},
		ExcludedAuthors: []string{"dependabot[bot]", "renovate[bot]"},
	}
}

func TestDir(t *testing.T) {
	base := t.TempDir()
	got, err := Dir(func(string) string { return "" }, base)
	if err != nil || got != filepath.Join(base, "greenlight") {
		t.Fatalf("Dir() = %q, %v", got, err)
	}
	override := filepath.Join(base, "override")
	got, err = Dir(func(k string) string {
		if k == DataDirEnv {
			return override
		}
		return ""
	}, base)
	if err != nil || got != filepath.Join(override, "greenlight") {
		t.Fatalf("Dir() with %s = %q, %v", DataDirEnv, got, err)
	}
	if _, err := Dir(func(string) string { return "" }, ""); err == nil {
		t.Fatal("Dir() without any folder returned no error")
	}
}

func TestOpenMigratesAndIsIdempotent(t *testing.T) {
	s, dir := openTemp(t)
	if s.Path() != filepath.Join(dir, FileName) {
		t.Fatalf("Path() = %q", s.Path())
	}
	if _, err := os.Stat(s.Path()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.CreateDashboard(ctx, sampleDashboard()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 400, RefreshIntervalMinutes: 3, IgnoreGlobs: []string{"only.this"}}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	// Reopening applies no migration twice, keeps the data and does not seed
	// the shipped globs again.
	again, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	ds, err := again.Dashboards(ctx)
	if err != nil || len(ds) != 1 {
		t.Fatalf("dashboards after reopen = %v, %v", ds, err)
	}
	app, err := again.AppSettings(ctx)
	if err != nil || !slices.Equal(app.IgnoreGlobs, []string{"only.this"}) || app.ReadingPaceLinesPerHour != 400 {
		t.Fatalf("app settings after reopen = %+v, %v", app, err)
	}
	var fk, version int
	if err := again.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, %v", fk, err)
	}
	var mode string
	if err := again.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
	if err := again.db.QueryRowContext(ctx, "SELECT MAX(version_id) FROM goose_db_version").Scan(&version); err != nil || version != 6 {
		t.Fatalf("goose version = %d, %v", version, err)
	}
}

func TestFirstRunSeedsDefaults(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	app, err := s.AppSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if app.ReadingPaceLinesPerHour != DefaultReadingPaceLinesPerHour || app.RefreshIntervalMinutes != DefaultRefreshIntervalMinutes {
		t.Fatalf("seeded numbers = %+v", app)
	}
	if !slices.Equal(app.IgnoreGlobs, defaults.IgnoreGlobs) {
		t.Fatalf("seeded globs = %v", app.IgnoreGlobs)
	}
	providers, err := s.Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []Provider{{Kind: "github", Enabled: true}, {Kind: "gitlab", Enabled: true}}
	if !reflect.DeepEqual(providers, want) {
		t.Fatalf("providers = %+v", providers)
	}
	if ds, err := s.Dashboards(ctx); err != nil || len(ds) != 0 || ds == nil {
		t.Fatalf("dashboards = %#v, %v; want an empty list", ds, err)
	}
}

func TestEmptiedGlobsAreNotReseeded(t *testing.T) {
	s, dir := openTemp(t)
	ctx := context.Background()
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, IgnoreGlobs: nil}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	again, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	app, _ := again.AppSettings(ctx)
	if len(app.IgnoreGlobs) != 0 || app.IgnoreGlobs == nil {
		t.Fatalf("globs = %#v; want an empty list", app.IgnoreGlobs)
	}
}

func TestSaveAppSettingsValidation(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	before, _ := s.AppSettings(ctx)
	cases := []struct {
		in   AppSettings
		want string
	}{
		{AppSettings{ReadingPaceLinesPerHour: 0, RefreshIntervalMinutes: 5}, "reading pace"},
		{AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 1}, "at least 2 minutes"},
		{AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, IgnoreGlobs: []string{"a", " "}}, "empty glob"},
		{AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, IgnoreGlobs: []string{"a", "a "}}, "twice"},
	}
	for _, c := range cases {
		_, err := s.SaveAppSettings(ctx, c.in)
		mustValidation(t, err, c.want)
	}
	after, _ := s.AppSettings(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("a refused save changed the settings")
	}
	got, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 450, RefreshIntervalMinutes: 2, IgnoreGlobs: []string{" b ", "a"}})
	if err != nil || !slices.Equal(got.IgnoreGlobs, []string{"b", "a"}) || got.RefreshIntervalMinutes != 2 || got.ReadingPaceLinesPerHour != 450 {
		t.Fatalf("saved = %+v, %v", got, err)
	}
}

func TestRestoreDefaultIgnoreGlobs(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, IgnoreGlobs: []string{"mine.txt", "go.sum"}}); err != nil {
		t.Fatal(err)
	}
	got, added, err := s.RestoreDefaultIgnoreGlobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The save above cleared the app-wide categories, so the shipped "Tests"
	// category comes back too.
	if added != len(defaults.IgnoreGlobs)-1+1 {
		t.Fatalf("added = %d, want %d", added, len(defaults.IgnoreGlobs))
	}
	if len(got.Categories) != 1 || got.Categories[0].Name != "Tests" {
		t.Fatalf("categories = %+v", got.Categories)
	}
	if got.IgnoreGlobs[0] != "mine.txt" || got.IgnoreGlobs[1] != "go.sum" || len(got.IgnoreGlobs) != len(defaults.IgnoreGlobs)+1 {
		t.Fatalf("globs = %v", got.IgnoreGlobs)
	}
	if _, again, err := s.RestoreDefaultIgnoreGlobs(ctx); err != nil || again != 0 {
		t.Fatalf("second restore added %d, %v", again, err)
	}
}

func TestProviders(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if on, err := s.ProviderEnabled(ctx, "gitea"); err != nil || !on {
		t.Fatalf("unknown provider enabled = %v, %v; want enabled by default", on, err)
	}
	if _, err := s.SetProviderEnabled(ctx, " GitLab ", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.ProviderEnabled(ctx, "gitlab"); on {
		t.Fatal("gitlab still enabled")
	}
	if _, err := s.SetProviderEnabled(ctx, "gitea", false); err != nil {
		t.Fatal(err)
	}
	ps, _ := s.Providers(ctx)
	want := []Provider{{Kind: "gitea", Enabled: false}, {Kind: "github", Enabled: true}, {Kind: "gitlab", Enabled: false}}
	if !reflect.DeepEqual(ps, want) {
		t.Fatalf("providers = %+v", ps)
	}
	_, err := s.SetProviderEnabled(ctx, "  ", true)
	mustValidation(t, err, "provider kind")
}

func TestDashboardCRUD(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := sampleDashboard()
	in.Repos[0].ProviderKind = "GitHub"
	created, err := s.CreateDashboard(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Position != 0 || created.DefaultFilter != domain.FilterNeedsMyReview ||
		created.DefaultSort != domain.SortQuickWins || created.ShowDrafts {
		t.Fatalf("created = %+v", created)
	}
	if created.Repos[0].ProviderKind != "github" || len(created.Repos) != 2 || created.Repos[1].RepoFullPath != "group/sub/project" {
		t.Fatalf("repos = %+v", created.Repos)
	}
	if !slices.Equal(created.ExcludedAuthors, []string{"dependabot[bot]", "renovate[bot]"}) {
		t.Fatalf("authors = %v", created.ExcludedAuthors)
	}

	mine, err := s.CreateDashboard(ctx, DashboardInput{Name: "Mine", Mode: domain.ModeMyPRs})
	if err != nil {
		t.Fatal(err)
	}
	if !mine.ShowDrafts || mine.DefaultSort != domain.SortNeedsMyAction || mine.Position != 1 {
		t.Fatalf("my PRs defaults = %+v", mine)
	}

	got, err := s.Dashboard(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(got, created) {
		t.Fatalf("Dashboard() = %+v, %v; want %+v", got, err, created)
	}

	upd := DashboardInput{
		Name: "Work 2", Mode: domain.ModeReviewing, DefaultFilter: domain.FilterAllOpen,
		DefaultSort: domain.SortWaitingLongest, ShowDrafts: ptr(true),
		Repos:           []PinnedRepo{{ProviderKind: "gitlab", ServerHost: "gitlab.com", AccountLogin: "me", RepoFullPath: "a/b"}},
		ExcludedAuthors: []string{"bot"},
		OtherMode:       ModeView{Filter: domain.FilterNotMine, Sort: domain.SortNewest},
	}
	updated, err := s.UpdateDashboard(ctx, created.ID, upd)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Work 2" || updated.DefaultFilter != domain.FilterAllOpen || !updated.ShowDrafts ||
		len(updated.Repos) != 1 || !slices.Equal(updated.ExcludedAuthors, []string{"bot"}) || updated.Position != 0 || updated.OtherMode != upd.OtherMode {
		t.Fatalf("updated = %+v", updated)
	}

	if _, err := s.UpdateDashboard(ctx, 9999, upd); !errors.Is(err, ErrNotFound) {
		t.Fatalf("updating a missing dashboard: %v", err)
	}
	if _, err := s.Dashboard(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reading a missing dashboard: %v", err)
	}
	if err := s.DeleteDashboard(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting a missing dashboard: %v", err)
	}
}

func TestDashboardValidation(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	repo := PinnedRepo{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "a", RepoFullPath: "o/r"}
	cases := []struct {
		in   DashboardInput
		want string
	}{
		{DashboardInput{Name: "  ", Mode: domain.ModeReviewing}, "needs a name"},
		{DashboardInput{Name: "x", Mode: "nonsense"}, "unknown mode"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, DefaultFilter: "nope"}, "unknown default filter"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, DefaultSort: "nope"}, "unknown default sort"},
		{DashboardInput{Name: "x", Mode: domain.ModeMyPRs, DefaultSort: domain.SortQuickWins}, "cannot sort by"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, DefaultSort: domain.SortRecentlyUpdated}, "cannot sort by"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, OtherMode: ModeView{Filter: domain.FilterAllOpen, Sort: domain.SortQuickWins}}, "cannot sort by"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, OtherMode: ModeView{Filter: "nope", Sort: domain.SortNewest}}, "unknown filter"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, Repos: []PinnedRepo{{ProviderKind: "github", ServerHost: "github.com"}}}, "without provider"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, Repos: []PinnedRepo{repo, {ProviderKind: "GitHub", ServerHost: "GitHub.com", AccountLogin: "b", RepoFullPath: "O/R"}}}, "twice"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, ExcludedAuthors: []string{"Bot", "bot"}}, "twice"},
		{DashboardInput{Name: "x", Mode: domain.ModeReviewing, ExcludedAuthors: []string{""}}, "empty author"},
	}
	for _, c := range cases {
		_, err := s.CreateDashboard(ctx, c.in)
		mustValidation(t, err, c.want)
	}
	if ds, _ := s.Dashboards(ctx); len(ds) != 0 {
		t.Fatalf("refused dashboards were stored: %+v", ds)
	}
	d, err := s.CreateDashboard(ctx, DashboardInput{Name: "ok", Mode: domain.ModeReviewing})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateDashboard(ctx, d.ID, DashboardInput{Name: "", Mode: domain.ModeReviewing})
	mustValidation(t, err, "needs a name")
	for _, sort := range []domain.Sort{domain.SortRecentlyUpdated, domain.SortNewest, domain.SortClosestToMerge} {
		mine, err := s.UpdateDashboard(ctx, d.ID, DashboardInput{Name: "ok", Mode: domain.ModeMyPRs, DefaultSort: sort})
		if err != nil || mine.DefaultSort != sort {
			t.Fatalf("My PRs sort %q: %v, stored %q", sort, err, mine.DefaultSort)
		}
	}
}

func TestDashboardOrdering(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	var ids []int64
	for _, name := range []string{"a", "b", "c"} {
		d, err := s.CreateDashboard(ctx, DashboardInput{Name: name, Mode: domain.ModeReviewing})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	names := func(ds []Dashboard) string {
		var out []string
		for _, d := range ds {
			out = append(out, d.Name)
		}
		return strings.Join(out, ",")
	}
	got, err := s.ReorderDashboards(ctx, []int64{ids[2], ids[0], ids[1]})
	if err != nil || names(got) != "c,a,b" {
		t.Fatalf("reordered = %s, %v", names(got), err)
	}
	for i, d := range got {
		if d.Position != i {
			t.Fatalf("position of %s = %d, want %d", d.Name, d.Position, i)
		}
	}
	_, err = s.ReorderDashboards(ctx, []int64{ids[0], ids[1]})
	mustValidation(t, err, "every dashboard exactly once")
	_, err = s.ReorderDashboards(ctx, []int64{ids[0], ids[1], ids[1]})
	mustValidation(t, err, "every dashboard exactly once")

	if err := s.DeleteDashboard(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	ds, _ := s.Dashboards(ctx)
	if names(ds) != "c,b" || ds[0].Position != 0 || ds[1].Position != 1 {
		t.Fatalf("after delete = %+v", ds)
	}
	d, err := s.CreateDashboard(ctx, DashboardInput{Name: "d", Mode: domain.ModeReviewing})
	if err != nil || d.Position != 2 {
		t.Fatalf("new dashboard position = %d, %v", d.Position, err)
	}
}

func TestDeleteDashboardRemovesChildren(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	d, err := s.CreateDashboard(ctx, sampleDashboard())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDashboard(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"dashboard_repos", "dashboard_excluded_authors"} {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s has %d rows left, %v", table, n, err)
		}
	}
}

func TestRepoSettings(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	key := RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "Octo/Hello"}

	empty, err := s.RepoSettings(ctx, key)
	if err != nil || len(empty.IgnoreGlobs) != 0 || empty.IgnoreGlobs == nil || empty.RequiredApprovals != nil {
		t.Fatalf("defaults = %#v, %v", empty, err)
	}

	saved, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: key, IgnoreGlobs: []string{"docs/**", "*.txt"}, RequiredApprovals: ptr(0)})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.IgnoreGlobs, []string{"docs/**", "*.txt"}) || saved.RequiredApprovals == nil || *saved.RequiredApprovals != 0 {
		t.Fatalf("saved = %+v", saved)
	}

	// Host and path are case-insensitive, the provider kind is lower-cased.
	other := RepoKey{ProviderKind: "GitHub", ServerHost: "GITHUB.COM", RepoFullPath: "octo/hello"}
	got, err := s.RepoSettings(ctx, other)
	if err != nil || !slices.Equal(got.IgnoreGlobs, saved.IgnoreGlobs) {
		t.Fatalf("case-insensitive lookup = %+v, %v", got, err)
	}
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: other, IgnoreGlobs: []string{"x"}, RequiredApprovals: ptr(2)}); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListRepoSettings(ctx)
	if err != nil || len(all) != 1 || *all[0].RequiredApprovals != 2 || !slices.Equal(all[0].IgnoreGlobs, []string{"x"}) {
		t.Fatalf("all = %+v, %v; want one row updated in place", all, err)
	}

	// Saving the defaults removes the row.
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: key}); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.ListRepoSettings(ctx); len(all) != 0 {
		t.Fatalf("default settings kept a row: %+v", all)
	}

	_, err = s.SaveRepoSettings(ctx, RepoSettings{RepoKey: key, RequiredApprovals: ptr(-1)})
	mustValidation(t, err, "cannot be negative")
	_, err = s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "github"}})
	mustValidation(t, err, "need a provider")
	_, err = s.RepoSettings(ctx, RepoKey{})
	mustValidation(t, err, "need a provider")

	// A new provider kind gets its provider row.
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "gitea", ServerHost: "codeberg.org", RepoFullPath: "a/b"}, IgnoreGlobs: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if ps, _ := s.Providers(ctx); len(ps) != 3 {
		t.Fatalf("providers = %+v; want gitea added", ps)
	}
}

func populate(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 420, RefreshIntervalMinutes: 7, IgnoreGlobs: []string{"z", "a"}}); err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateDashboard(ctx, sampleDashboard())
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateDashboard(ctx, DashboardInput{Name: "Mine", Mode: domain.ModeMyPRs, ShowDrafts: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReorderDashboards(ctx, []int64{second.ID, first.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "Octo/Hello"}, IgnoreGlobs: []string{"docs/**"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: "group/sub/project"}, RequiredApprovals: ptr(0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProviderEnabled(ctx, "gitlab", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSidebarRepo(ctx, PinnedRepo{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "octocat", RepoFullPath: "octo/direct"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRepoView(ctx, RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "octo/direct"}, RepoViewInput{Mode: domain.ModeMyPRs}); err != nil {
		t.Fatal(err)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	src, _ := openTemp(t)
	ctx := context.Background()
	populate(t, src)
	want, err := src.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.ExportYAML(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	for _, key := range []string{"readingPaceLinesPerHour: 420", "defaultSort: needs_my_action", "requiredApprovals: 0", "repoFullPath: Octo/Hello", "sidebarRepos:", "repoFullPath: octo/direct", "mode: my_prs"} {
		if !strings.Contains(text, key) {
			t.Errorf("export lacks %q:\n%s", key, text)
		}
	}

	// Import into a database that already holds other settings: everything
	// is replaced.
	dst, _ := openTemp(t)
	if _, err := dst.CreateDashboard(ctx, DashboardInput{Name: "Old", Mode: domain.ModeReviewing}); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "old/repo"}, IgnoreGlobs: []string{"old"}}); err != nil {
		t.Fatal(err)
	}
	got, err := dst.ImportYAML(ctx, strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, want)
	}
	again, _ := dst.Export(ctx)
	if !reflect.DeepEqual(again, want) {
		t.Fatalf("stored settings differ after import:\n got %+v\nwant %+v", again, want)
	}
}

func TestInvalidImportChangesNothing(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	populate(t, s)
	before, _ := s.Export(ctx)

	bad := []struct{ name, file, want string }{
		{"not yaml", "{{{", "not a Greenlight settings file"},
		{"empty", "", "empty"},
		{"unknown key", "version: 1\nsettngs: {}\n", "not a Greenlight settings file"},
		{"wrong version", "version: 2\n", "format version 2"},
		{"bad refresh", "version: 1\nsettings:\n  refreshIntervalMinutes: 1\n", "at least 2 minutes"},
		{"bad dashboard", "version: 1\ndashboards:\n  - name: ok\n    mode: reviewing\n  - name: bad\n    mode: weird\n", "unknown mode"},
		{"duplicate id", "version: 1\ndashboards:\n  - id: 3\n    name: a\n    mode: reviewing\n  - id: 3\n    name: b\n    mode: reviewing\n", "used twice"},
		{"bad repo view", "version: 1\nrepoViews:\n  - providerKind: github\n    serverHost: github.com\n    repoFullPath: a/b\n    mode: reviewing\n    filter: all_open\n    sort: recently_updated\n", "cannot sort"},
		{"duplicate repo", "version: 1\nrepos:\n  - providerKind: github\n    serverHost: github.com\n    repoFullPath: a/b\n    ignoreGlobs: [x]\n  - providerKind: github\n    serverHost: GitHub.com\n    repoFullPath: A/B\n    ignoreGlobs: [y]\n", "settings twice"},
	}
	for _, c := range bad {
		_, err := s.ImportYAML(ctx, strings.NewReader(c.file))
		var ve *ValidationError
		if !errors.As(err, &ve) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want a ValidationError mentioning %q", c.name, err, c.want)
		}
	}
	after, _ := s.Export(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("a refused import changed the settings")
	}
}

func TestImportMinimalFileUsesDefaults(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	populate(t, s)
	got, err := s.ImportYAML(ctx, strings.NewReader("version: 1\ndashboards:\n  - name: New\n    mode: my_prs\n    showDrafts: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings.RefreshIntervalMinutes != DefaultRefreshIntervalMinutes || !slices.Equal(got.Settings.IgnoreGlobs, defaults.IgnoreGlobs) {
		t.Fatalf("settings = %+v", got.Settings)
	}
	if len(got.Dashboards) != 1 || got.Dashboards[0].DefaultSort != domain.SortNeedsMyAction || len(got.Repos) != 0 || len(got.Providers) != 0 ||
		len(got.SidebarRepos) != 0 || len(got.RepoViews) != 0 {
		t.Fatalf("imported = %+v", got)
	}
}

func TestSaveDashboardView(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	d, err := s.CreateDashboard(ctx, DashboardInput{Name: "Mine", Mode: domain.ModeMyPRs, ExcludedAuthors: []string{"bot"}})
	if err != nil {
		t.Fatal(err)
	}
	hide := false
	got, err := s.SaveDashboardView(ctx, d.ID, DashboardView{DefaultSort: domain.SortNewest, ShowDrafts: &hide})
	if err != nil {
		t.Fatal(err)
	}
	if got.DefaultSort != domain.SortNewest || got.ShowDrafts || got.Name != "Mine" || len(got.ExcludedAuthors) != 1 {
		t.Fatalf("saved %+v", got)
	}
	// Empty values keep what is stored.
	got, err = s.SaveDashboardView(ctx, d.ID, DashboardView{})
	if err != nil || got.DefaultSort != domain.SortNewest || got.ShowDrafts {
		t.Fatalf("empty view changed the dashboard: %+v, %v", got, err)
	}
	// The other mode's choices, not made yet, are its defaults and stay so.
	if want := (ModeView{Filter: domain.FilterNeedsMyReview, Sort: domain.SortQuickWins}); got.OtherMode != want {
		t.Fatalf("other mode = %+v, want %+v", got.OtherMode, want)
	}
	_, err = s.SaveDashboardView(ctx, d.ID, DashboardView{DefaultSort: domain.SortQuickWins})
	mustValidation(t, err, "cannot sort by")
	if _, err := s.SaveDashboardView(ctx, 999, DashboardView{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown dashboard: %v", err)
	}
}
