package main

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/provider/builtin"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// backend is every bound service and the shared pieces they use, created
// once at start.
type backend struct {
	clock      clockwork.Clock
	registry   *provider.Registry
	fetch      *fetch.Client
	settings   *SettingsService
	accounts   *AccountService
	sync       *SyncService
	events     *SyncEvents
	dashboards *DashboardService
}

// newBackend wires the app: one provider registry for discovery and the
// clients, one shared HTTP client (per-host scheduler, rate-limit tracking,
// conditional cache) and the snapshot cache, both backed by the settings
// service's database, handed to the registry as its Deps. The settings
// service applies the stored provider switches to the registry when the
// database opens and whenever a switch changes.
func newBackend(registry *provider.Registry, openMainWindow func(store.Theme)) *backend {
	b := &backend{clock: clockwork.NewRealClock(), registry: registry}
	b.settings = NewSettingsService(openMainWindow)
	b.settings.providers = registry
	cache := storeCache{s: b.settings}
	tracker := fetch.NewTracker(fetch.TrackerOptions{Clock: b.clock, OnChange: emitRateLimit})
	b.fetch = fetch.NewClient(fetch.Options{Cache: cache, Clock: b.clock, Tracker: tracker, Logger: appLogger()})
	registry.SetDeps(provider.Deps{HTTP: b.fetch.HTTP, Cache: cache, Clock: b.clock})
	b.accounts = NewAccountService(registry)
	b.sync = NewSyncService(tracker)
	b.events = NewSyncEvents(b.clock.Now)
	b.dashboards = NewDashboardService(b.settings, cache, registry, b.events, b.clock, appLogger())
	return b
}

// appLogger returns a logger that writes to the Wails app's logger
// (app.Logger). The backend is wired before the app exists, so the handler
// looks the app up when it logs and falls back to slog.Default until then.
func appLogger() *slog.Logger { return slog.New(appLogHandler{}) }

// appLogHandler forwards to the app's logger handler; with records the
// WithAttrs and WithGroup calls made on it, to replay them on that handler.
type appLogHandler struct {
	with []func(slog.Handler) slog.Handler
}

func (h appLogHandler) target() slog.Handler {
	var out slog.Handler
	if app := application.Get(); app != nil && app.Logger != nil {
		out = app.Logger.Handler()
	} else {
		out = slog.Default().Handler()
	}
	for _, f := range h.with {
		out = f(out)
	}
	return out
}

func (h appLogHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.target().Enabled(ctx, l)
}

func (h appLogHandler) Handle(ctx context.Context, r slog.Record) error {
	return h.target().Handle(ctx, r)
}

func (h appLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return appLogHandler{with: append(slices.Clip(h.with), func(t slog.Handler) slog.Handler { return t.WithAttrs(attrs) })}
}

func (h appLogHandler) WithGroup(name string) slog.Handler {
	return appLogHandler{with: append(slices.Clip(h.with), func(t slog.Handler) slog.Handler { return t.WithGroup(name) })}
}

// defaultBackend uses the built-in providers, limited to the ones named in
// GREENLIGHT_ENABLED_PROVIDERS when it is set.
func defaultBackend(openMainWindow func(store.Theme)) *backend {
	registry := builtin.New()
	if kinds := enabledProvidersFromEnv(os.Getenv(enabledProvidersEnv)); len(kinds) > 0 {
		if unknown := registry.LimitTo(kinds); len(unknown) > 0 {
			appLogger().Warn("ignoring unknown providers in "+enabledProvidersEnv, "providers", unknown)
		}
	}
	return newBackend(registry, openMainWindow)
}

// enabledProvidersEnv names the environment variable that limits a run to some
// providers, for example "gitlab" to keep test runs off GitHub's rate limits.
// It overrides the stored provider switches for that run only and is not
// saved; unset or empty means no limit.
const enabledProvidersEnv = "GREENLIGHT_ENABLED_PROVIDERS"

// enabledProvidersFromEnv parses a comma- or space-separated list of provider
// kinds. The CLI names gh and glab are accepted for github and gitlab.
func enabledProvidersFromEnv(v string) []domain.ProviderKind {
	aliases := map[string]domain.ProviderKind{"gh": domain.ProviderGitHub, "glab": domain.ProviderGitLab}
	var out []domain.ProviderKind
	for _, f := range strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		k := domain.ProviderKind(f)
		if a, ok := aliases[f]; ok {
			k = a
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// storeCache reaches the cache tables through the settings service, so it
// follows the database's life: it waits for running calls at shutdown and
// fails with the reason the database could not be opened. It implements
// fetch.CacheStore and provider.SnapshotCache.
type storeCache struct{ s *SettingsService }

var (
	_ fetch.CacheStore       = storeCache{}
	_ provider.SnapshotCache = storeCache{}
)

func (c storeCache) HTTPCacheEntry(ctx context.Context, key string) (e store.HTTPCacheEntry, ok bool, err error) {
	err = c.s.withStore(func(st *store.Store) error {
		e, ok, err = st.HTTPCacheEntry(ctx, key)
		return err
	})
	return e, ok, err
}

func (c storeCache) SaveHTTPCacheEntry(ctx context.Context, e store.HTTPCacheEntry) error {
	return c.s.withStore(func(st *store.Store) error { return st.SaveHTTPCacheEntry(ctx, e) })
}

func (c storeCache) CachedPullRequests(ctx context.Context, repo domain.RepoRef) (out []store.CachedPullRequest, err error) {
	err = c.s.withStore(func(st *store.Store) error {
		out, err = st.CachedPullRequests(ctx, repo)
		return err
	})
	return out, err
}

func (c storeCache) CachedPullRequestVersions(ctx context.Context, repo domain.RepoRef) (out map[int]store.PullRequestVersion, err error) {
	err = c.s.withStore(func(st *store.Store) error {
		out, err = st.CachedPullRequestVersions(ctx, repo)
		return err
	})
	return out, err
}

func (c storeCache) SaveCachedPullRequests(ctx context.Context, repo domain.RepoRef, prs []domain.PullRequest, fetchedAt time.Time) error {
	return c.s.withStore(func(st *store.Store) error { return st.SaveCachedPullRequests(ctx, repo, prs, fetchedAt) })
}

func (c storeCache) PruneCachedPullRequests(ctx context.Context, repo domain.RepoRef, open []int) error {
	return c.s.withStore(func(st *store.Store) error { return st.PruneCachedPullRequests(ctx, repo, open) })
}

func (c storeCache) RepoSyncedAt(ctx context.Context, repo domain.RepoRef) (at time.Time, ok bool, err error) {
	err = c.s.withStore(func(st *store.Store) error {
		at, ok, err = st.RepoSyncedAt(ctx, repo)
		return err
	})
	return at, ok, err
}

func (c storeCache) MarkRepoSynced(ctx context.Context, repo domain.RepoRef, at time.Time) error {
	return c.s.withStore(func(st *store.Store) error { return st.MarkRepoSynced(ctx, repo, at) })
}

func (c storeCache) CachedGitAttributes(ctx context.Context, repo domain.RepoRef) (ga store.GitAttributes, ok bool, err error) {
	err = c.s.withStore(func(st *store.Store) error {
		ga, ok, err = st.CachedGitAttributes(ctx, repo)
		return err
	})
	return ga, ok, err
}

func (c storeCache) SaveGitAttributes(ctx context.Context, repo domain.RepoRef, ga store.GitAttributes) error {
	return c.s.withStore(func(st *store.Store) error { return st.SaveGitAttributes(ctx, repo, ga) })
}
