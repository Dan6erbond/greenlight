package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

var cacheRepoRef = domain.RepoRef{Provider: "github", Host: "github.com", Account: "octocat", FullPath: "Octo/Hello"}

func TestMigrationAppliesOnAnExistingSettingsDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)

	// A database as the settings-only version left it: migration 1 applied,
	// with a dashboard stored.
	first, err := fs.ReadFile(migrationFiles, "migrations/00001_settings.sql")
	if err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, old, fstest.MapFS{"00001_settings.sql": {Data: first}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO dashboards (name, mode, default_filter, default_sort, show_drafts, position)
		VALUES ('Kept', 'reviewing', 'needs_my_review', 'quick_wins', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open() on a settings-only database: %v", err)
	}
	defer s.Close()
	ds, err := s.Dashboards(ctx)
	if err != nil || len(ds) != 1 || ds[0].Name != "Kept" {
		t.Fatalf("Dashboards() after the migration = %+v, %v", ds, err)
	}
	for _, table := range []string{"http_cache", "pull_request_snapshots", "repo_syncs", "repo_gitattributes"} {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("table %s after the migration: %v", table, err)
		}
	}
}

func TestHTTPCacheEntries(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	at := time.UnixMilli(1_700_000_000_000)
	e := HTTPCacheEntry{Key: "k", ETag: `"abc"`, LastModified: "Mon", Status: 200, Response: []byte("HTTP/1.1 200 OK\r\n\r\nbody"), FetchedAt: at}
	if err := s.SaveHTTPCacheEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.HTTPCacheEntry(ctx, "k")
	if err != nil || !ok || !reflect.DeepEqual(got, e) {
		t.Fatalf("HTTPCacheEntry() = %+v, %v, %v", got, ok, err)
	}

	// Too large: not stored, and the older entry is dropped.
	big := e
	big.Response = []byte(strings.Repeat("x", MaxHTTPCacheResponseBytes+1))
	if err := s.SaveHTTPCacheEntry(ctx, big); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.HTTPCacheEntry(ctx, "k"); ok {
		t.Fatal("an entry above the size limit was kept")
	}

	if err := s.SaveHTTPCacheEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	n, err := s.PruneHTTPCache(ctx, at.Add(time.Millisecond))
	if err != nil || n != 1 {
		t.Fatalf("PruneHTTPCache() = %d, %v", n, err)
	}
}

func TestPullRequestSnapshots(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	updated := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	prs := []domain.PullRequest{
		{ID: "a", Number: 1, Title: "One", UpdatedAt: updated, HeadSHA: "sha1"},
		{ID: "b", Number: 2, Title: "Two", UpdatedAt: updated, HeadSHA: "sha2"},
	}
	if err := s.SaveCachedPullRequests(ctx, cacheRepoRef, prs, updated); err != nil {
		t.Fatal(err)
	}

	// Another account's view of the same repo is separate.
	other := cacheRepoRef
	other.Account = "someone"
	if got, err := s.CachedPullRequests(ctx, other); err != nil || len(got) != 0 {
		t.Fatalf("CachedPullRequests() for another account = %+v, %v", got, err)
	}

	// Host, path and login compare case-insensitively.
	upper := cacheRepoRef
	upper.Host, upper.FullPath, upper.Account = "GitHub.com", "octo/hello", "OctoCat"
	got, err := s.CachedPullRequests(ctx, upper)
	if err != nil || len(got) != 2 || got[0].PullRequest.Title != "One" || !got[1].PullRequest.UpdatedAt.Equal(updated) {
		t.Fatalf("CachedPullRequests() = %+v, %v", got, err)
	}
	versions, err := s.CachedPullRequestVersions(ctx, cacheRepoRef)
	if err != nil || versions[2].HeadSHA != "sha2" || !versions[1].UpdatedAt.Equal(updated) {
		t.Fatalf("CachedPullRequestVersions() = %+v, %v", versions, err)
	}

	if err := s.PruneCachedPullRequests(ctx, cacheRepoRef, []int{2}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.CachedPullRequests(ctx, cacheRepoRef)
	if len(got) != 1 || got[0].PullRequest.Number != 2 {
		t.Fatalf("after pruning = %+v", got)
	}

	if _, err := s.CachedPullRequests(ctx, domain.RepoRef{Provider: "github", Host: "github.com", FullPath: "o/r"}); err == nil {
		t.Fatal("a repo without an account was accepted")
	}
}

func TestRepoSyncAndGitAttributes(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if _, ok, err := s.RepoSyncedAt(ctx, cacheRepoRef); ok || err != nil {
		t.Fatalf("RepoSyncedAt() before any sync = %v, %v", ok, err)
	}
	at := time.UnixMilli(1_700_000_000_000)
	if err := s.MarkRepoSynced(ctx, cacheRepoRef, at); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.RepoSyncedAt(ctx, cacheRepoRef); !ok || err != nil || !got.Equal(at) {
		t.Fatalf("RepoSyncedAt() = %v, %v, %v", got, ok, err)
	}

	ga := GitAttributes{HeadSHA: "abc", Content: "*.pb.go linguist-generated\n", FetchedAt: at}
	if err := s.SaveGitAttributes(ctx, cacheRepoRef, ga); err != nil {
		t.Fatal(err)
	}
	noAccount := cacheRepoRef
	noAccount.Account = ""
	if got, ok, err := s.CachedGitAttributes(ctx, noAccount); !ok || err != nil || !reflect.DeepEqual(got, ga) {
		t.Fatalf("CachedGitAttributes() = %+v, %v, %v", got, ok, err)
	}
}

func TestClearCacheLeavesSettingsUntouched(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if _, err := s.CreateDashboard(ctx, sampleDashboard()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProviderEnabled(ctx, "gitlab", false); err != nil {
		t.Fatal(err)
	}
	before, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}

	at := time.Now()
	if err := s.SaveHTTPCacheEntry(ctx, HTTPCacheEntry{Key: "k", Status: 200, Response: []byte("x"), FetchedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCachedPullRequests(ctx, cacheRepoRef, []domain.PullRequest{{Number: 1}}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRepoSynced(ctx, cacheRepoRef, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveGitAttributes(ctx, cacheRepoRef, GitAttributes{HeadSHA: "abc", FetchedAt: at}); err != nil {
		t.Fatal(err)
	}

	if err := s.ClearCache(ctx); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"http_cache", "pull_request_snapshots", "repo_syncs", "repo_gitattributes"} {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s after ClearCache: %d rows, %v", table, n, err)
		}
	}
	after, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("ClearCache changed the settings:\nbefore %+v\nafter  %+v", before, after)
	}
}

func TestClearAccountCacheDropsOnlyThatAccount(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	at := time.UnixMilli(1_700_000_000_000)
	alice := domain.Account{Provider: "github", Host: "github.com", Login: "Alice"}
	aliceRepo := domain.RepoRef{Provider: "github", Host: "github.com", Account: "alice", FullPath: "o/r"}
	bobRepo := domain.RepoRef{Provider: "github", Host: "github.com", Account: "bob", FullPath: "o/r"}
	// The keys as the fetch package builds them (fetch.CacheKeySuffix). A
	// login with an underscore checks that the suffix is not a LIKE pattern.
	keys := map[string]string{
		"alice": "https://api.github.com/x|X-Greenlight-Account:github:github.com/alice",
		"bob":   "https://api.github.com/x|X-Greenlight-Account:github:github.com/bob",
		"al_ce": "https://api.github.com/x|X-Greenlight-Account:github:github.com/alxce",
	}
	for _, k := range keys {
		e := HTTPCacheEntry{Key: k, Status: 200, Response: []byte("HTTP/1.1 200 OK\r\n\r\nbody"), FetchedAt: at}
		if err := s.SaveHTTPCacheEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, repo := range []domain.RepoRef{aliceRepo, bobRepo} {
		if err := s.SaveCachedPullRequests(ctx, repo, []domain.PullRequest{{Number: 1}}, at); err != nil {
			t.Fatal(err)
		}
		if err := s.MarkRepoSynced(ctx, repo, at); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.ClearAccountCache(ctx, alice, "|X-Greenlight-Account:github:github.com/al_ce"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.HTTPCacheEntry(ctx, keys["al_ce"]); !ok {
		t.Fatal("an underscore in the suffix matched another account's key")
	}
	if err := s.ClearAccountCache(ctx, alice, "|X-Greenlight-Account:github:github.com/alice"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.HTTPCacheEntry(ctx, keys["alice"]); ok {
		t.Fatal("alice's HTTP cache entry survived")
	}
	if _, ok, _ := s.HTTPCacheEntry(ctx, keys["bob"]); !ok {
		t.Fatal("bob's HTTP cache entry was dropped")
	}
	if prs, _ := s.CachedPullRequests(ctx, aliceRepo); len(prs) != 0 {
		t.Fatalf("alice's snapshots survived: %d", len(prs))
	}
	if _, ok, _ := s.RepoSyncedAt(ctx, aliceRepo); ok {
		t.Fatal("alice's sync time survived")
	}
	if prs, _ := s.CachedPullRequests(ctx, bobRepo); len(prs) != 1 {
		t.Fatalf("bob's snapshots = %d, want 1", len(prs))
	}
	if _, ok, _ := s.RepoSyncedAt(ctx, bobRepo); !ok {
		t.Fatal("bob's sync time was dropped")
	}
}
