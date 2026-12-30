package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// A version 4 database holds one filter, sort and drafts choice per
// dashboard and repo page. Migrated, the filter of those in "My PRs" is kept
// for "Reviewing", where it was chosen.
func TestMigrateModeViews(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	old, err := sql.Open("sqlite", filepath.Join(dir, FileName)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, old, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `
		INSERT INTO servers (provider_kind, host) VALUES ('gitlab', 'git.example.com');
		INSERT INTO dashboards (id, name, mode, default_filter, default_sort, show_drafts, position) VALUES
			(1, 'Mine', 'my_prs', 'all_open', 'newest', 0, 0),
			(2, 'Reviews', 'reviewing', 'not_mine', 'waiting_longest', 1, 1);
		INSERT INTO repo_views (provider_kind, server_host, repo_full_path, mode, filter, sort, show_drafts) VALUES
			('gitlab', 'git.example.com', 'group/mine', 'my_prs', 'not_mine', 'closest_to_merge', 1),
			('gitlab', 'git.example.com', 'group/reviews', 'reviewing', 'all_open', 'quick_wins', 1);`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	myPRs := defaultModeView(domain.ModeMyPRs)
	reviewing := func(f domain.Filter) ModeView { return ModeView{Filter: f, Sort: domain.SortQuickWins} }

	ds, err := s.Dashboards(ctx)
	if err != nil || len(ds) != 2 {
		t.Fatalf("Dashboards = %+v, %v", ds, err)
	}
	if d := ds[0]; d.OtherMode != reviewing(domain.FilterAllOpen) || d.DefaultSort != domain.SortNewest || d.ShowDrafts {
		t.Errorf("My PRs dashboard = %+v", d)
	}
	if d := ds[1]; d.OtherMode != myPRs || d.DefaultFilter != domain.FilterNotMine || d.DefaultSort != domain.SortWaitingLongest || !d.ShowDrafts {
		t.Errorf("Reviewing dashboard = %+v", d)
	}
	for path, want := range map[string]ModeView{"group/mine": reviewing(domain.FilterNotMine), "group/reviews": myPRs} {
		v, err := s.RepoView(ctx, RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: path})
		if err != nil || v.OtherMode != want {
			t.Errorf("%s = %+v, %v; want other mode %+v", path, v, err, want)
		}
	}
}

// An export file from before the choices per mode keeps the filter too.
func TestImportWithoutOtherMode(t *testing.T) {
	s, _ := openTemp(t)
	snap, err := s.ImportYAML(context.Background(), strings.NewReader(`version: 1
dashboards:
  - name: Mine
    mode: my_prs
    defaultFilter: all_open
repoViews:
  - providerKind: gitlab
    serverHost: git.example.com
    repoFullPath: group/app
    mode: my_prs
    filter: not_mine
    sort: newest
    showDrafts: true
`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := snap.Dashboards[0].OtherMode, (ModeView{Filter: domain.FilterAllOpen, Sort: domain.SortQuickWins}); got != want {
		t.Errorf("dashboard's other mode = %+v, want %+v", got, want)
	}
	if got, want := snap.RepoViews[0].OtherMode, (ModeView{Filter: domain.FilterNotMine, Sort: domain.SortQuickWins}); got != want {
		t.Errorf("repo page's other mode = %+v, want %+v", got, want)
	}
}
