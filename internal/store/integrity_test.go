package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestOpenRefusesANewerDatabase(t *testing.T) {
	s, dir := openTemp(t)
	ctx := context.Background()
	// A newer Greenlight would have recorded a migration this one lacks.
	if _, err := s.db.ExecContext(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, 1)"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	_, err := Open(ctx, dir)
	if !errors.Is(err, ErrNewerDatabase) {
		t.Fatalf("Open() error = %v, want ErrNewerDatabase", err)
	}
	if !strings.Contains(err.Error(), "This database was created by a newer version of Greenlight.") {
		t.Fatalf("Open() error = %q", err)
	}
}

func TestReadsDoNotWaitForTheWriteLock(t *testing.T) {
	s, dir := openTemp(t)
	ctx := context.Background()
	if _, err := s.CreateDashboard(ctx, sampleDashboard()); err != nil {
		t.Fatal(err)
	}

	// Another connection takes the write lock and keeps it.
	other, err := sql.Open("sqlite", filepath.Join(dir, FileName)+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	conn, err := other.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(ctx, "ROLLBACK") //nolint:errcheck

	// Every read must finish well inside the busy timeout (5 seconds), which
	// a BEGIN IMMEDIATE would wait out.
	readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	reads := map[string]func() error{
		"AppSettings": func() error { _, err := s.AppSettings(readCtx); return err },
		"Dashboards":  func() error { _, err := s.Dashboards(readCtx); return err },
		"Dashboard":   func() error { _, err := s.Dashboard(readCtx, 1); return err },
		"RepoSettings": func() error {
			_, err := s.RepoSettings(readCtx, RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "a/b"})
			return err
		},
		"ListRepoSettings": func() error { _, err := s.ListRepoSettings(readCtx); return err },
		"Providers":        func() error { _, err := s.Providers(readCtx); return err },
		"ProviderEnabled":  func() error { _, err := s.ProviderEnabled(readCtx, "github"); return err },
		"Servers":          func() error { _, err := s.Servers(readCtx); return err },
		"Export":           func() error { _, err := s.Export(readCtx); return err },
	}
	for name, read := range reads {
		start := time.Now()
		if err := read(); err != nil {
			t.Errorf("%s while another connection writes: %v", name, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s took %v while another connection writes", name, d)
		}
	}
}

func TestDashboardIDsAreNeverReused(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateDashboard(ctx, DashboardInput{Name: "a", Mode: domain.ModeReviewing})
	b, err := s.CreateDashboard(ctx, DashboardInput{Name: "b", Mode: domain.ModeReviewing})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDashboard(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateDashboard(ctx, DashboardInput{Name: "c", Mode: domain.ModeReviewing})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == b.ID || c.ID <= b.ID || c.ID == a.ID {
		t.Fatalf("new dashboard id = %d after deleting %d; want a fresh id", c.ID, b.ID)
	}

	// Import keeps the ids it is given, and later dashboards continue after
	// the highest one.
	imported, err := s.ImportYAML(ctx, strings.NewReader(
		"version: 1\ndashboards:\n  - id: 40\n    name: x\n    mode: reviewing\n  - name: y\n    mode: reviewing\n  - id: 7\n    name: z\n    mode: reviewing\n"))
	if err != nil {
		t.Fatal(err)
	}
	gotIDs := []int64{imported.Dashboards[0].ID, imported.Dashboards[1].ID, imported.Dashboards[2].ID}
	if gotIDs[0] != 40 || gotIDs[2] != 7 || gotIDs[1] <= 40 {
		t.Fatalf("imported ids = %v; want 40, a new id after 40, 7", gotIDs)
	}
	d, err := s.CreateDashboard(ctx, DashboardInput{Name: "after", Mode: domain.ModeReviewing})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID <= gotIDs[1] {
		t.Fatalf("dashboard created after the import got id %d; want more than %d", d.ID, gotIDs[1])
	}
}

func TestServersAreRecordedAndCascade(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if _, err := s.CreateDashboard(ctx, sampleDashboard()); err != nil {
		t.Fatal(err)
	}
	// Same server in another case: no second row.
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "github", ServerHost: "GitHub.com", RepoFullPath: "o/r"}, IgnoreGlobs: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "gitea", ServerHost: "codeberg.org", RepoFullPath: "o/r"}, IgnoreGlobs: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	servers, err := s.Servers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []Server{{"gitea", "codeberg.org"}, {"github", "github.com"}, {"gitlab", "git.example.com"}}
	if !reflect.DeepEqual(servers, want) {
		t.Fatalf("servers = %+v, want %+v", servers, want)
	}

	// Deleting a server removes the pinned repos and repo settings on it.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM servers WHERE provider_kind = 'github'"); err != nil {
		t.Fatal(err)
	}
	ds, _ := s.Dashboards(ctx)
	if len(ds[0].Repos) != 1 || ds[0].Repos[0].ProviderKind != "gitlab" {
		t.Fatalf("pinned repos after deleting the server = %+v", ds[0].Repos)
	}
	if rs, _ := s.ListRepoSettings(ctx); len(rs) != 1 || rs[0].ProviderKind != "gitea" {
		t.Fatalf("repo settings after deleting the server = %+v", rs)
	}

	// A pinned repo cannot point at an unknown server.
	if _, err := s.db.ExecContext(ctx, "INSERT INTO dashboard_repos VALUES (?, 5, 'github', 'nowhere.example', 'a', 'b/c')", ds[0].ID); err == nil {
		t.Fatal("a pinned repo on an unknown server was accepted")
	}
}

func TestImportServers(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	file := "version: 1\nservers:\n  - providerKind: GitLab\n    host: gitlab.example.com\n" +
		"dashboards:\n  - name: d\n    mode: reviewing\n    repos:\n      - providerKind: github\n        serverHost: github.com\n        accountLogin: a\n        repoFullPath: o/r\n"
	got, err := s.ImportYAML(ctx, strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	want := []Server{{"github", "github.com"}, {"gitlab", "gitlab.example.com"}}
	if !reflect.DeepEqual(got.Servers, want) {
		t.Fatalf("servers = %+v, want %+v", got.Servers, want)
	}
	_, err = s.ImportYAML(ctx, strings.NewReader("version: 1\nservers:\n  - providerKind: github\n    host: a.com\n  - providerKind: github\n    host: A.com\n"))
	mustValidation(t, err, "listed twice")
	_, err = s.ImportYAML(ctx, strings.NewReader("version: 1\nservers:\n  - providerKind: github\n"))
	mustValidation(t, err, "needs a provider kind and a host")
}

func TestImportedMyPRsDashboardWithoutShowDraftsShowsDrafts(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	got, err := s.ImportYAML(ctx, strings.NewReader(
		"version: 1\ndashboards:\n  - name: Mine\n    mode: my_prs\n  - name: Review\n    mode: reviewing\n  - name: Mine hidden\n    mode: my_prs\n    showDrafts: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Dashboards[0].ShowDrafts || got.Dashboards[1].ShowDrafts || got.Dashboards[2].ShowDrafts {
		t.Fatalf("showDrafts = %v, %v, %v; want true, false, false",
			got.Dashboards[0].ShowDrafts, got.Dashboards[1].ShowDrafts, got.Dashboards[2].ShowDrafts)
	}
}

func TestAppSettingsLimitsAndTheme(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	app, err := s.AppSettings(ctx)
	if err != nil || app.Theme != ThemeSystem {
		t.Fatalf("default theme = %q, %v", app.Theme, err)
	}
	cases := []struct {
		in   AppSettings
		want string
	}{
		{AppSettings{ReadingPaceLinesPerHour: MaxReadingPaceLinesPerHour + 1, RefreshIntervalMinutes: 5}, "at most 100000 lines per hour"},
		{AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: MaxRefreshIntervalMinutes + 1}, "at most 1440 minutes"},
		{AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, Theme: "blue"}, "the theme must be"},
	}
	for _, c := range cases {
		_, err := s.SaveAppSettings(ctx, c.in)
		mustValidation(t, err, c.want)
	}
	got, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: MaxReadingPaceLinesPerHour, RefreshIntervalMinutes: MaxRefreshIntervalMinutes, Theme: ThemeDark})
	if err != nil || got.Theme != ThemeDark {
		t.Fatalf("saved = %+v, %v", got, err)
	}
	// An empty theme is the system theme.
	got, err = s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5})
	if err != nil || got.Theme != ThemeSystem {
		t.Fatalf("saved = %+v, %v", got, err)
	}
	// The theme travels through export and import.
	if _, err := s.SaveAppSettings(ctx, AppSettings{ReadingPaceLinesPerHour: 300, RefreshIntervalMinutes: 5, Theme: ThemeLight}); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	if err := s.ExportYAML(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "theme: light") {
		t.Fatalf("export lacks the theme:\n%s", buf.String())
	}
	other, _ := openTemp(t)
	imported, err := other.ImportYAML(ctx, strings.NewReader(buf.String()))
	if err != nil || imported.Settings.Theme != ThemeLight {
		t.Fatalf("imported theme = %q, %v", imported.Settings.Theme, err)
	}
}

func TestOversizedImportIsRefusedQuickly(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	populate(t, s)
	before, _ := s.Export(ctx)

	var b strings.Builder
	b.WriteString("version: 1\nsettings:\n  ignoreGlobs:\n")
	for i := range 50_000 {
		fmt.Fprintf(&b, "    - g%d\n", i)
	}
	b.WriteString("dashboards:\n")
	for i := range MaxDashboards + 1 {
		fmt.Fprintf(&b, "  - name: d%d\n    mode: reviewing\n", i)
	}
	start := time.Now()
	_, err := s.ImportYAML(ctx, strings.NewReader(b.String()))
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("refusing the oversized import took %v", d)
	}
	mustValidation(t, err, "has 50000 entries, but at most 1000 are allowed")
	mustValidation(t, err, "at most 200 are allowed")

	// Each limit, one at a time.
	long := strings.Repeat("x", MaxStringLength+1)
	many := func(n int, f func(i int) string) string {
		var sb strings.Builder
		for i := range n {
			sb.WriteString(f(i))
		}
		return sb.String()
	}
	cases := []struct{ name, file, want string }{
		{"pinned repos", "version: 1\ndashboards:\n  - name: d\n    mode: reviewing\n    repos:\n" + many(MaxPinnedRepos+1, func(i int) string {
			return fmt.Sprintf("      - {providerKind: github, serverHost: github.com, accountLogin: a, repoFullPath: o/r%d}\n", i)
		}), "has 501 entries"},
		{"excluded authors", "version: 1\ndashboards:\n  - name: d\n    mode: reviewing\n    excludedAuthors:\n" + many(MaxExcludedAuthors+1, func(i int) string {
			return fmt.Sprintf("      - bot%d\n", i)
		}), "has 201 entries"},
		{"repo globs", "version: 1\nrepos:\n  - providerKind: github\n    serverHost: github.com\n    repoFullPath: o/r\n    ignoreGlobs:\n" + many(MaxGlobs+1, func(i int) string {
			return fmt.Sprintf("      - g%d\n", i)
		}), "has 1001 entries"},
		{"long name", "version: 1\ndashboards:\n  - name: " + long + "\n    mode: reviewing\n", "longer than 1000 characters"},
		{"long glob", "version: 1\nsettings:\n  ignoreGlobs: [" + long + "]\n", "longer than 1000 characters"},
	}
	for _, c := range cases {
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

func TestValidationErrorListsAtMostTwentyProblems(t *testing.T) {
	s, _ := openTemp(t)
	var b strings.Builder
	b.WriteString("version: 1\ndashboards:\n")
	for range 25 {
		b.WriteString("  - name: d\n    mode: weird\n")
	}
	_, err := s.ImportYAML(context.Background(), strings.NewReader(b.String()))
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a ValidationError", err)
	}
	if len(ve.Problems) != 20 || ve.More != 5 || !strings.HasSuffix(err.Error(), "; and 5 more") {
		t.Fatalf("problems = %d, more = %d, message ends %q", len(ve.Problems), ve.More, err.Error()[len(err.Error())-30:])
	}
}

func TestRenameServer(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	d, err := s.CreateDashboard(ctx, sampleDashboard())
	if err != nil {
		t.Fatal(err)
	}
	key := RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: "group/sub/project"}
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: key, IgnoreGlobs: []string{"docs/**"}}); err != nil {
		t.Fatal(err)
	}

	got, err := s.RenameServer(ctx, "GitLab", "GIT.example.com", "gitlab.example.org")
	if err != nil || got != (Server{"gitlab", "gitlab.example.org"}) {
		t.Fatalf("RenameServer() = %+v, %v", got, err)
	}
	after, _ := s.Dashboard(ctx, d.ID)
	if after.Repos[1].ServerHost != "gitlab.example.org" {
		t.Fatalf("pinned repo after the rename = %+v", after.Repos[1])
	}
	moved, err := s.RepoSettings(ctx, RepoKey{ProviderKind: "gitlab", ServerHost: "gitlab.example.org", RepoFullPath: "group/sub/project"})
	if err != nil || len(moved.IgnoreGlobs) != 1 {
		t.Fatalf("repo settings after the rename = %+v, %v", moved, err)
	}
	if old, _ := s.RepoSettings(ctx, key); len(old.IgnoreGlobs) != 0 {
		t.Fatalf("the old host still has settings: %+v", old)
	}
	servers, _ := s.Servers(ctx)
	want := []Server{{"github", "github.com"}, {"gitlab", "gitlab.example.org"}}
	if !reflect.DeepEqual(servers, want) {
		t.Fatalf("servers = %+v", servers)
	}

	// A change of case only is allowed.
	if _, err := s.RenameServer(ctx, "github", "github.com", "GitHub.com"); err != nil {
		t.Fatal(err)
	}
	// Renaming onto an existing host is refused and changes nothing.
	if _, err := s.SaveRepoSettings(ctx, RepoSettings{RepoKey: RepoKey{ProviderKind: "gitlab", ServerHost: "other.example", RepoFullPath: "a/b"}, IgnoreGlobs: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Export(ctx)
	_, err = s.RenameServer(ctx, "gitlab", "other.example", "GITLAB.example.org")
	mustValidation(t, err, "already has a server")
	if now, _ := s.Export(ctx); !reflect.DeepEqual(before, now) {
		t.Fatal("a refused rename changed the settings")
	}
	if _, err := s.RenameServer(ctx, "gitlab", "nowhere.example", "x.example"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("renaming an unknown server: %v", err)
	}
	_, err = s.RenameServer(ctx, "gitlab", "other.example", " ")
	mustValidation(t, err, "needs a provider kind and a host")
}

func TestUpdatePinnedRepo(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	d, err := s.CreateDashboard(ctx, sampleDashboard())
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdatePinnedRepo(ctx, d.ID, 0, "github.example.com", "other", "/Octo/Moved/")
	if err != nil {
		t.Fatal(err)
	}
	want := PinnedRepo{ProviderKind: "github", ServerHost: "github.example.com", AccountLogin: "other", RepoFullPath: "Octo/Moved"}
	if got.Repos[0] != want || got.Repos[1] != d.Repos[1] || len(got.Repos) != 2 {
		t.Fatalf("repos = %+v", got.Repos)
	}
	servers, _ := s.Servers(ctx)
	if !slices.Contains(servers, Server{"github", "github.example.com"}) {
		t.Fatalf("the new server was not recorded: %+v", servers)
	}
	two, err := s.CreateDashboard(ctx, DashboardInput{Name: "two", Mode: domain.ModeReviewing, Repos: []PinnedRepo{
		{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "a", RepoFullPath: "o/one"},
		{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "a", RepoFullPath: "o/two"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdatePinnedRepo(ctx, two.ID, 1, "GitHub.com", "b", "O/One")
	mustValidation(t, err, "already pins")
	// Keeping its own repo while changing the account is fine.
	if _, err := s.UpdatePinnedRepo(ctx, two.ID, 1, "github.com", "b", "o/two"); err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdatePinnedRepo(ctx, d.ID, 0, "", "me", "a/b")
	mustValidation(t, err, "without provider, server, account or path")
	if _, err := s.UpdatePinnedRepo(ctx, d.ID, 5, "h", "me", "a/b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("updating a missing pinned repo: %v", err)
	}
}
