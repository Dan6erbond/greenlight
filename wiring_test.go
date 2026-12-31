package main

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// stubProvider is a provider without sources, enough for the switches.
type stubProvider struct{ kind domain.ProviderKind }

func (p stubProvider) Kind() domain.ProviderKind         { return p.kind }
func (p stubProvider) Name() string                      { return string(p.kind) }
func (p stubProvider) Capabilities() domain.Capabilities { return domain.Capabilities{} }
func (p stubProvider) Sources() []provider.Source        { return nil }
func (p stubProvider) Client(domain.Server, domain.Account, provider.TokenSource, provider.Deps) (provider.Client, error) {
	return nil, provider.ErrNoClient
}

func startBackend(t *testing.T) (*backend, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(store.DataDirEnv, dir)
	reg, err := provider.NewRegistry(stubProvider{domain.ProviderGitHub}, stubProvider{domain.ProviderGitLab})
	if err != nil {
		t.Fatal(err)
	}
	return newBackend(reg, nil), dir
}

func TestRegistryFollowsTheStoredProviderSwitches(t *testing.T) {
	ctx := context.Background()
	b, dir := startBackend(t)

	// A switch stored before the app starts.
	st, err := store.Open(ctx, filepath.Join(dir, "greenlight"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetProviderEnabled(ctx, "gitlab", false); err != nil {
		t.Fatal(err)
	}
	st.Close()

	if err := b.settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.settings.ServiceShutdown() })
	if b.registry.Enabled(domain.ProviderGitLab) || !b.registry.Enabled(domain.ProviderGitHub) {
		t.Fatalf("after startup: gitlab enabled %v, github enabled %v; want the stored switches",
			b.registry.Enabled(domain.ProviderGitLab), b.registry.Enabled(domain.ProviderGitHub))
	}

	if _, err := b.settings.SetProviderEnabled(ctx, "gitlab", true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.SetProviderEnabled(ctx, "GitHub", false); err != nil {
		t.Fatal(err)
	}
	if !b.registry.Enabled(domain.ProviderGitLab) || b.registry.Enabled(domain.ProviderGitHub) {
		t.Fatalf("after switching: gitlab enabled %v, github enabled %v",
			b.registry.Enabled(domain.ProviderGitLab), b.registry.Enabled(domain.ProviderGitHub))
	}
	disc := b.accounts.ListProviders(ctx)
	if disc.Providers[0].Enabled || !disc.Providers[1].Enabled {
		t.Fatalf("discovery = %+v", disc.Providers)
	}
}

func TestClearCacheThroughTheSettingsService(t *testing.T) {
	ctx := context.Background()
	b, _ := startBackend(t)
	if err := b.settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.settings.ServiceShutdown() })
	if _, err := b.settings.CreateDashboard(ctx, store.DashboardInput{Name: "Work", Mode: domain.ModeReviewing}); err != nil {
		t.Fatal(err)
	}
	repo := domain.RepoRef{Provider: "github", Host: "github.com", Account: "me", FullPath: "o/r"}
	cache := storeCache{s: b.settings}
	if err := cache.SaveCachedPullRequests(ctx, repo, []domain.PullRequest{{Number: 7, Title: "Cached"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if prs, err := cache.CachedPullRequests(ctx, repo); err != nil || len(prs) != 1 {
		t.Fatalf("CachedPullRequests() = %+v, %v", prs, err)
	}
	if err := b.settings.ClearCache(ctx); err != nil {
		t.Fatal(err)
	}
	if prs, _ := cache.CachedPullRequests(ctx, repo); len(prs) != 0 {
		t.Fatalf("after ClearCache: %+v", prs)
	}
	if ds, err := b.settings.ListDashboards(ctx); err != nil || len(ds) != 1 {
		t.Fatalf("dashboards after ClearCache = %+v, %v", ds, err)
	}
}

func TestSyncEvents(t *testing.T) {
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	var got []SyncStatusEvent
	e := &SyncEvents{now: func() time.Time { return at }, send: func(name string, data any) {
		if name != EventSyncStatus {
			t.Errorf("event name %q", name)
		}
		got = append(got, data.(SyncStatusEvent))
	}}
	e.Started(dashboardTarget(3))
	e.Failed(dashboardTarget(3), "GitHub could not be reached.", []string{"github:github.com/acme/app"})
	e.Succeeded(repoTarget(store.RepoKey{ProviderKind: "gitlab", ServerHost: "Git.Example.com", RepoFullPath: "Group/App"}), []string{"gitlab:git.example.com/group/app"})
	want := []SyncStatusEvent{
		{DashboardID: 3, State: SyncStarted, At: at},
		{DashboardID: 3, State: SyncFailed, At: at, Message: "GitHub could not be reached.", RepoKeys: []string{"github:github.com/acme/app"}},
		{RepoKey: "gitlab:git.example.com/group/app", State: SyncSucceeded, At: at, RepoKeys: []string{"gitlab:git.example.com/group/app"}},
	}
	if len(got) != len(want) {
		t.Fatalf("events = %+v", got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Without a running app, appLogger writes to slog.Default, with the
// attributes and groups added through With and WithGroup.
func TestAppLoggerFallsBackToTheDefaultLogger(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	appLogger().With("component", "fetch").WithGroup("cache").Warn("storing failed", "key", "k")
	out := buf.String()
	for _, want := range []string{"storing failed", "component=fetch", "cache.key=k"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log output %q lacks %q", out, want)
		}
	}
}

func TestEnabledProvidersFromEnvAcceptsKindsAndCLINames(t *testing.T) {
	got := enabledProvidersFromEnv(" glab, GitLab;gh ")
	want := []domain.ProviderKind{domain.ProviderGitLab, domain.ProviderGitHub}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := enabledProvidersFromEnv(""); got != nil {
		t.Fatalf("empty value: got %v, want nil", got)
	}
}
