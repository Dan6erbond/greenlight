package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// forgeSource is a source that knows one server with the given logins.
type forgeSource struct {
	host   string
	logins []string
}

func (s forgeSource) Kind() domain.SourceKind { return "fake" }
func (s forgeSource) Discover(context.Context) ([]domain.Server, []domain.Problem) {
	srv := domain.Server{Host: s.host}
	for _, l := range s.logins {
		srv.Accounts = append(srv.Accounts, domain.Account{Login: l})
	}
	return []domain.Server{srv}, nil
}
func (forgeSource) Token(context.Context, domain.Account) (string, error) { return "token", nil }
func (forgeSource) Forget(domain.Account)                                 {}

// forgeProvider hands out the fake clients of a test by account login.
type forgeProvider struct {
	kind    domain.ProviderKind
	source  forgeSource
	clients map[string]*fakeClient
	// details, when it returns a client, is handed out in place of the
	// login's.
	details func() provider.Client
}

func (p forgeProvider) Kind() domain.ProviderKind { return p.kind }
func (p forgeProvider) Name() string              { return string(p.kind) }
func (forgeProvider) Capabilities() domain.Capabilities {
	return domain.Capabilities{ThreadResolution: true, ViewedFiles: domain.ViewedFilesNative}
}
func (p forgeProvider) Sources() []provider.Source { return []provider.Source{p.source} }
func (p forgeProvider) Client(_ domain.Server, acc domain.Account, _ provider.TokenSource, deps provider.Deps) (provider.Client, error) {
	c, ok := p.clients[acc.Login]
	if !ok {
		return nil, provider.ErrNoClient
	}
	c.cache = deps.Cache
	if p.details != nil {
		if d := p.details(); d != nil {
			return d, nil
		}
	}
	return c, nil
}

// markingProvider is a forge that lets files be marked as viewed.
type markingProvider struct{ forgeProvider }

func (p markingProvider) Capabilities() domain.Capabilities {
	c := p.forgeProvider.Capabilities()
	c.MarkViewed = true
	return c
}

// Links makes the fake providers link their pages as <root>/<path>, so the
// tests see that the service fills in the links of cached pull requests.
func (forgeProvider) Links(server domain.Server) provider.Links {
	return fakeLinks{root: provider.WebRoot(server)}
}

type fakeLinks struct{ root string }

func (l fakeLinks) User(login string) string      { return l.root + "/" + login }
func (l fakeLinks) Repo(path string) string       { return l.root + "/" + path }
func (l fakeLinks) DiffFile(url, p string) string { return url + "#" + p }
func (l fakeLinks) Branch(path, b string) string  { return l.root + "/" + path + "/tree/" + b }

// fakeClient returns canned review items, stores them in the snapshot cache
// as the real clients do, and records what it was asked.
type fakeClient struct {
	mu    sync.Mutex
	cache provider.SnapshotCache
	// items by repo path.
	items map[string][]domain.ReviewItem
	// errs by repo path; each becomes a *provider.RepoError.
	errs map[string]error
	// rejectToken makes every call reject the token, as the real clients
	// do after two 401 answers.
	rejectToken bool
	viewed      map[string][]domain.ChangedFile
	repos       []domain.Repo
	// started, when set, receives a value as each ReviewItems call begins,
	// which then waits for gate to close.
	started chan struct{}
	gate    chan struct{}

	inFlight, maxInFlight int
	calls                 int
	manual                bool
	viewedCalls           int
	searched              string
	// refuse are paths MarkViewed fails on; marked are the others it got.
	refuse []string
	marked []string
	// lose makes MarkViewed report the files it marks as failed, as when a
	// request times out after the forge handled it. viewedErr fails
	// ViewedStates.
	lose      bool
	viewedErr error
}

// MarkViewed implements provider.ViewedMarker: a marked file is viewed in
// the next ViewedStates call.
func (c *fakeClient) MarkViewed(ctx context.Context, files []provider.PRFile, progress func(int)) []provider.MarkFailure {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.viewed == nil {
		c.viewed = map[string][]domain.ChangedFile{}
	}
	var failed []provider.MarkFailure
	for _, f := range files {
		if slices.Contains(c.refuse, f.Path) {
			failed = append(failed, provider.MarkFailure{PRFile: f, Err: errors.New("no such file")})
			continue
		}
		c.marked = append(c.marked, fmt.Sprintf("#%d %s", f.PR.Number, f.Path))
		if c.lose {
			failed = append(failed, provider.MarkFailure{PRFile: f, Err: errors.New("timed out")})
		}
		if c.viewed[f.PR.ID] == nil {
			cached, _ := c.cache.CachedPullRequests(ctx, f.PR.Repo)
			for _, cp := range cached {
				if cp.PullRequest.ID == f.PR.ID {
					c.viewed[f.PR.ID] = cp.PullRequest.Files
				}
			}
		}
		for i := range c.viewed[f.PR.ID] {
			if c.viewed[f.PR.ID][i].Path == f.Path {
				c.viewed[f.PR.ID][i].Viewed = true
			}
		}
	}
	progress(len(files))
	return failed
}

func (c *fakeClient) SearchRepos(_ context.Context, query string) ([]domain.Repo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.searched = query
	return c.repos, nil
}

func (c *fakeClient) ReviewItems(ctx context.Context, repos []domain.RepoRef) ([]domain.ReviewItem, error) {
	ctx = provider.WithTokenGuard(ctx)
	c.mu.Lock()
	c.inFlight++
	c.maxInFlight = max(c.maxInFlight, c.inFlight)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.inFlight--
		c.mu.Unlock()
	}()
	if c.started != nil {
		c.started <- struct{}{}
		<-c.gate
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.manual = provider.ManualRefresh(ctx)
	if c.rejectToken {
		provider.RejectToken(ctx)
		return nil, errors.New("GitHub rejected the account's token; log in again with gh auth login")
	}
	out := []domain.ReviewItem{}
	var errs []error
	for _, r := range repos {
		if err := c.errs[r.FullPath]; err != nil {
			errs = append(errs, &provider.RepoError{Repo: r, Err: err})
			continue
		}
		var prs []domain.PullRequest
		for _, it := range c.items[r.FullPath] {
			it.Repo = r
			out = append(out, it)
			prs = append(prs, it.PRs...)
		}
		if err := c.cache.SaveCachedPullRequests(ctx, r, prs, dashT0); err != nil {
			return nil, err
		}
		if err := c.cache.MarkRepoSynced(ctx, r, dashT0); err != nil {
			return nil, err
		}
	}
	return out, errors.Join(errs...)
}

func (c *fakeClient) ViewedStates(ctx context.Context, prs []domain.PRRef) (map[string][]domain.ChangedFile, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.viewedCalls++
	if c.viewedErr != nil {
		return nil, c.viewedErr
	}
	out := map[string][]domain.ChangedFile{}
	for _, ref := range prs {
		cached, err := c.cache.CachedPullRequests(ctx, ref.Repo)
		if err != nil {
			return nil, err
		}
		for _, cp := range cached {
			if cp.PullRequest.ID != ref.ID {
				continue
			}
			if f, ok := c.viewed[ref.ID]; ok {
				cp.PullRequest.Files = slices.Clone(f)
				if err := c.cache.SaveCachedPullRequests(ctx, ref.Repo, []domain.PullRequest{cp.PullRequest}, dashT0); err != nil {
					return nil, err
				}
			}
			out[ref.ID] = cp.PullRequest.Files
		}
	}
	return out, nil
}

func (c *fakeClient) GeneratedPatterns(context.Context, domain.RepoRef) ([]domain.GeneratedPattern, error) {
	return []domain.GeneratedPattern{{Pattern: "gen/**", Generated: true}}, nil
}

var dashT0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func pr(number int, files ...domain.ChangedFile) domain.ReviewItem {
	return domain.ReviewItem{PRs: []domain.PullRequest{{
		ID: fmt.Sprintf("PR_%d", number), Number: number, Title: fmt.Sprintf("Change %d", number),
		Author: "alice", CreatedAt: dashT0, UpdatedAt: dashT0, ReviewRequested: true, Files: files,
	}}}
}

func file(path string, lines int) domain.ChangedFile {
	return domain.ChangedFile{Path: path, Additions: lines}
}

type dashboardFixture struct {
	b      *backend
	ctx    context.Context
	clock  *clockwork.FakeClock
	events []SyncStatusEvent
	// marking is the progress of marking files as viewed.
	marking []MarkViewedProgress
	viewed  []ViewedRefreshedEvent
	gh      map[string]*fakeClient
	gl      map[string]*fakeClient
	// details, when set, replaces GitHub's clients with one that answers
	// the popovers and sheets.
	details provider.Client
}

// newDashboardFixture starts a backend whose GitHub knows the logins "me"
// and "work", and whose GitLab knows "me". Clients exist for the logins
// that get one in gh and gl.
func newDashboardFixture(t *testing.T) *dashboardFixture {
	t.Helper()
	t.Setenv(store.DataDirEnv, t.TempDir())
	f := &dashboardFixture{ctx: context.Background(), clock: clockwork.NewFakeClockAt(dashT0),
		gh: map[string]*fakeClient{}, gl: map[string]*fakeClient{}}
	reg, err := provider.NewRegistry(
		markingProvider{forgeProvider{kind: domain.ProviderGitHub, source: forgeSource{host: "github.com", logins: []string{"me", "work"}}, clients: f.gh,
			details: func() provider.Client { return f.details }}},
		forgeProvider{kind: domain.ProviderGitLab, source: forgeSource{host: "gitlab.example.com", logins: []string{"me"}}, clients: f.gl},
	)
	if err != nil {
		t.Fatal(err)
	}
	f.b = newBackend(reg, nil)
	if err := f.b.settings.ServiceStartup(f.ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.b.settings.ServiceShutdown() })
	f.b.dashboards.clock = f.clock
	var mu sync.Mutex
	f.b.dashboards.events = &SyncEvents{now: f.clock.Now, send: func(_ string, data any) {
		mu.Lock()
		switch d := data.(type) {
		case SyncStatusEvent:
			f.events = append(f.events, d)
		case MarkViewedProgress:
			f.marking = append(f.marking, d)
		case ViewedRefreshedEvent:
			f.viewed = append(f.viewed, d)
		}
		mu.Unlock()
	}}
	return f
}

func (f *dashboardFixture) dashboard(t *testing.T, mode domain.DashboardMode, repos ...store.PinnedRepo) store.Dashboard {
	t.Helper()
	d, err := f.b.settings.CreateDashboard(f.ctx, store.DashboardInput{Name: "Work", Mode: mode, Repos: repos})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func pin(kind, host, login, path string) store.PinnedRepo {
	return store.PinnedRepo{ProviderKind: kind, ServerHost: host, AccountLogin: login, RepoFullPath: path}
}

// sync syncs the dashboard and reads its view from the cache, as the
// frontend does.
func (f *dashboardFixture) sync(t *testing.T, id int64, manual bool) (DashboardSync, DashboardData) {
	t.Helper()
	res, err := f.b.dashboards.SyncDashboard(f.ctx, id, manual)
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.b.dashboards.DashboardFromCache(f.ctx, id, DashboardViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res, view
}

// titles lists the view's pull request titles by repo path.
func titles(d DashboardData) map[string][]string {
	out := map[string][]string{}
	for _, it := range d.View.Items {
		for _, p := range it.PRs {
			out[it.Repo.FullPath] = append(out[it.Repo.FullPath], p.Title)
		}
	}
	return out
}

func TestSyncDashboardAcrossAccountsWithAFailedRepo(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["me"] = &fakeClient{
		items: map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10))}},
		errs:  map[string]error{"acme/gone": fmt.Errorf("listing: %w", provider.ErrRepoNotFound)},
	}
	f.gl["me"] = &fakeClient{items: map[string][]domain.ReviewItem{"group/sub/tool": {pr(7, file("a.go", 3))}}}
	d := f.dashboard(t, domain.ModeReviewing,
		pin("github", "github.com", "me", "acme/app"),
		pin("github", "github.com", "me", "acme/gone"),
		pin("gitlab", "gitlab.example.com", "me", "group/sub/tool"),
	)

	res, got := f.sync(t, d.ID, false)
	if f.gh["me"].calls != 1 || f.gl["me"].calls != 1 {
		t.Fatalf("ReviewItems calls: github %d, gitlab %d; want one per account", f.gh["me"].calls, f.gl["me"].calls)
	}
	if ts := titles(got); len(ts["acme/app"]) != 1 || len(ts["group/sub/tool"]) != 1 {
		t.Fatalf("titles = %v", ts)
	}
	if len(got.Repos) != 3 || got.Repos[1].Repo.FullPath != "acme/gone" {
		t.Fatalf("repos = %+v; want the dashboard's order", got.Repos)
	}
	if p := got.Repos[1].Problem; p == nil || p.Kind != RepoNotFound {
		t.Fatalf("problem of acme/gone = %+v; want not found", p)
	}
	if got.Repos[0].Problem != nil || got.Repos[2].Problem != nil {
		t.Fatalf("the other repos have problems: %+v", got.Repos)
	}
	if len(res.Repos) != 3 || res.Repos[1].Problem == nil || res.Repos[0].Problem != nil {
		t.Fatalf("sync result repos = %+v", res.Repos)
	}
	if got.View.Reviewing == nil || got.View.Reviewing.RemainingLines != 13 {
		t.Fatalf("reviewing header = %+v; want 13 remaining lines", got.View.Reviewing)
	}

	if len(f.events) != 2 || f.events[0].State != SyncStarted || f.events[1].State != SyncFailed ||
		!strings.HasPrefix(f.events[1].Message, "1 of 3 repos could not be synced. acme/gone:") {
		t.Fatalf("events = %+v", f.events)
	}
}

func TestSyncDashboardTokenRejectedOnlyFailsThatAccount(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["me"] = &fakeClient{rejectToken: true}
	f.gh["work"] = &fakeClient{items: map[string][]domain.ReviewItem{"corp/api": {pr(3, file("x.go", 1))}}}
	d := f.dashboard(t, domain.ModeReviewing,
		pin("github", "github.com", "me", "acme/app"),
		pin("github", "github.com", "me", "acme/lib"),
		pin("github", "github.com", "work", "corp/api"),
	)
	_, got := f.sync(t, d.ID, false)
	for _, i := range []int{0, 1} {
		if p := got.Repos[i].Problem; p == nil || p.Kind != RepoTokenRejected {
			t.Fatalf("problem of %s = %+v; want token rejected", got.Repos[i].Repo.FullPath, p)
		}
	}
	if got.Repos[2].Problem != nil || len(titles(got)["corp/api"]) != 1 {
		t.Fatalf("the work account's repo = %+v, titles %v", got.Repos[2], titles(got))
	}
	if !strings.HasPrefix(f.events[1].Message, "2 of 3 repos could not be synced.") {
		t.Fatalf("failure message = %q", f.events[1].Message)
	}
}

func TestSyncDashboardRateLimitAndMissingAccountShowTheCache(t *testing.T) {
	f := newDashboardFixture(t)
	held := &fetch.RateLimitError{Host: "api.github.com", Until: dashT0.Add(time.Hour), Reason: "the budget is used up"}
	f.gh["me"] = &fakeClient{errs: map[string]error{"acme/app": held}}
	d := f.dashboard(t, domain.ModeReviewing,
		pin("github", "github.com", "me", "acme/app"),
		pin("github", "github.com", "nobody", "acme/other"),
	)
	cache := storeCache{s: f.b.settings}
	for _, r := range []domain.RepoRef{
		{Provider: "github", Host: "github.com", Account: "me", FullPath: "acme/app"},
		{Provider: "github", Host: "github.com", Account: "nobody", FullPath: "acme/other"},
	} {
		if err := cache.SaveCachedPullRequests(f.ctx, r, pr(9, file("c.go", 2)).PRs, dashT0); err != nil {
			t.Fatal(err)
		}
	}

	_, got := f.sync(t, d.ID, false)
	if p := got.Repos[0].Problem; p == nil || p.Kind != RepoRateLimited {
		t.Fatalf("problem of acme/app = %+v; want rate limited", p)
	}
	if p := got.Repos[1].Problem; p == nil || p.Kind != RepoAccountUnavailable {
		t.Fatalf("problem of acme/other = %+v; want account unavailable", p)
	}
	if ts := titles(got); len(ts["acme/app"]) != 1 || len(ts["acme/other"]) != 1 {
		t.Fatalf("titles = %v; want the cached pull requests of both repos", ts)
	}
}

func TestDashboardFromCacheAppliesTheSettings(t *testing.T) {
	f := newDashboardFixture(t)
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	ref := domain.RepoRef{Provider: "github", Host: "github.com", Account: "me", FullPath: "acme/app"}
	cache := storeCache{s: f.b.settings}
	item := pr(1, file("main.go", 10), file("docs/readme.md", 5), file("gen/api.go", 100))
	if err := cache.SaveCachedPullRequests(f.ctx, ref, item.PRs, dashT0); err != nil {
		t.Fatal(err)
	}
	if err := cache.SaveGitAttributes(f.ctx, ref, store.GitAttributes{HeadSHA: "abc", Content: "gen/** linguist-generated\n"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.settings.SaveRepoSettings(f.ctx, store.RepoSettings{
		RepoKey:     store.RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "acme/app"},
		IgnoreGlobs: []string{"docs/"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := f.b.dashboards.DashboardFromCache(f.ctx, d.ID, DashboardViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.events) != 0 {
		t.Fatalf("reading the cache sent events: %+v", f.events)
	}
	if got.View.Reviewing.RemainingLines != 10 {
		t.Fatalf("remaining lines = %d; want 10 (docs/ ignored by the repo, gen/ generated)", got.View.Reviewing.RemainingLines)
	}
	if got.SyncedAt != nil || got.Repos[0].SyncedAt != nil {
		t.Fatalf("synced at = %v; want nil before the first sync", got.SyncedAt)
	}
	// Cached snapshots carry no links; the view gets them from the provider.
	it := got.View.Items[0]
	if it.Repo.URL != "https://github.com/acme/app" || it.PRs[0].AuthorURL != "https://github.com/"+it.PRs[0].Author ||
		it.PRs[0].BaseBranchURL != "https://github.com/acme/app/tree/"+it.PRs[0].BaseBranch {
		t.Fatalf("links: repo %q, author %q, base %q", it.Repo.URL, it.PRs[0].AuthorURL, it.PRs[0].BaseBranchURL)
	}
	// The page's filter overrides the stored one.
	f.clock.Advance(time.Minute)
	got, err = f.b.dashboards.DashboardFromCache(f.ctx, d.ID, DashboardViewOptions{Filter: domain.FilterNotMine, Sort: domain.SortWaitingLongest})
	if err != nil {
		t.Fatal(err)
	}
	if got.View.Filter != domain.FilterNotMine || got.View.Sort != domain.SortWaitingLongest {
		t.Fatalf("view filter %q sort %q", got.View.Filter, got.View.Sort)
	}
	if got.View.ShowDrafts {
		t.Fatal("a Reviewing dashboard hides drafts unless the page asks for them")
	}
	// The page's drafts toggle overrides the stored setting.
	show := true
	got, err = f.b.dashboards.DashboardFromCache(f.ctx, d.ID, DashboardViewOptions{ShowDrafts: &show})
	if err != nil {
		t.Fatal(err)
	}
	if !got.View.ShowDrafts {
		t.Fatal("the drafts override was not applied")
	}
}

func TestManualSyncRevalidatesAndRefreshesViewedFiles(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["me"] = &fakeClient{
		items:  map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10))}},
		viewed: map[string][]domain.ChangedFile{"PR_1": {{Path: "main.go", Additions: 10, Viewed: true}}},
	}
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))

	if _, got := f.sync(t, d.ID, false); got.View.Reviewing.RemainingLines != 10 {
		t.Fatalf("remaining lines = %d; want 10 before the viewed refresh", got.View.Reviewing.RemainingLines)
	}
	if c := f.gh["me"]; c.manual || c.viewedCalls != 0 {
		t.Fatalf("automatic sync: manual %v, viewed calls %d", c.manual, c.viewedCalls)
	}
	_, got := f.sync(t, d.ID, true)
	if c := f.gh["me"]; !c.manual || c.viewedCalls != 1 {
		t.Fatalf("manual sync: manual %v, viewed calls %d", c.manual, c.viewedCalls)
	}
	if got.View.Reviewing.RemainingLines != 0 {
		t.Fatalf("remaining lines = %d; want 0 after the viewed refresh", got.View.Reviewing.RemainingLines)
	}
	if len(f.events) != 4 || f.events[3].State != SyncSucceeded {
		t.Fatalf("events = %+v", f.events)
	}
}

func TestRefreshViewedOnlyFetchesViewedStatesOfReviewingDashboards(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["me"] = &fakeClient{
		items:  map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10))}},
		viewed: map[string][]domain.ChangedFile{"PR_1": {{Path: "main.go", Additions: 10, Viewed: true}}},
	}
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	mine := f.dashboard(t, domain.ModeMyPRs, pin("github", "github.com", "me", "acme/app"))
	f.sync(t, d.ID, false)
	events := len(f.events)

	if err := f.b.dashboards.RefreshViewed(f.ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	if c := f.gh["me"]; c.viewedCalls != 0 {
		t.Fatalf("a My PRs dashboard fetched viewed states %d times", c.viewedCalls)
	}
	if err := f.b.dashboards.RefreshViewed(f.ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if c := f.gh["me"]; c.viewedCalls != 1 || c.calls != 1 {
		t.Fatalf("viewed calls %d, ReviewItems calls %d; want one viewed fetch and no sync", c.viewedCalls, c.calls)
	}
	got, err := f.b.dashboards.DashboardFromCache(f.ctx, d.ID, DashboardViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.View.Reviewing.RemainingLines != 0 {
		t.Fatalf("remaining lines = %d; want 0 after the viewed refresh", got.View.Reviewing.RemainingLines)
	}
	if len(f.events) != events {
		t.Fatalf("the viewed refresh sent sync events: %+v", f.events[events:])
	}
	if want := []ViewedRefreshedEvent{{DashboardID: d.ID, RepoKeys: []string{"github:github.com/acme/app"}}}; !reflect.DeepEqual(f.viewed, want) {
		t.Fatalf("viewed events = %+v; want %+v", f.viewed, want)
	}

	// Another window with the same page asks within the minute, then later.
	for i, step := range []time.Duration{30 * time.Second, 30 * time.Second} {
		f.clock.Advance(step)
		if err := f.b.dashboards.RefreshViewed(f.ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if c := f.gh["me"]; c.viewedCalls != 1+i {
			t.Fatalf("viewed calls %d after %v; want %d", c.viewedCalls, step*time.Duration(i+1), 1+i)
		}
	}

	// A window that left the page before the states arrived does not count.
	f.clock.Advance(time.Minute)
	left, cancel := context.WithCancel(f.ctx)
	cancel()
	if err := f.b.dashboards.RefreshViewed(left, d.ID); err == nil {
		t.Fatal("a cancelled viewed refresh succeeded")
	}
	calls := f.gh["me"].viewedCalls
	if err := f.b.dashboards.RefreshViewed(f.ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.gh["me"].viewedCalls; got != calls+1 {
		t.Fatalf("viewed calls %d; want %d", got, calls+1)
	}
}

func TestManualSyncDuringAnAutomaticOneRunsAfterIt(t *testing.T) {
	f := newDashboardFixture(t)
	c := &fakeClient{
		items:   map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10))}},
		started: make(chan struct{}, 2),
		gate:    make(chan struct{}),
	}
	f.gh["me"] = c
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	svc := f.b.dashboards

	auto := make(chan error, 1)
	go func() {
		_, err := svc.SyncDashboard(f.ctx, d.ID, false)
		auto <- err
	}()
	<-c.started

	// While the automatic round runs, two manual calls queue one manual
	// round, and another automatic call joins the running one.
	manual1 := svc.joinRound(f.ctx, dashboardTarget(d.ID), true)
	manual2 := svc.joinRound(f.ctx, dashboardTarget(d.ID), true)
	auto2 := svc.joinRound(f.ctx, dashboardTarget(d.ID), false)
	if manual1 != manual2 || !manual1.manual {
		t.Fatal("the manual calls did not share one queued manual round")
	}
	if auto2 == manual1 || auto2.manual {
		t.Fatal("the automatic call did not join the running round")
	}
	close(c.gate)
	if err := <-auto; err != nil {
		t.Fatal(err)
	}
	<-manual1.done
	if manual1.err != nil {
		t.Fatal(manual1.err)
	}

	c.mu.Lock()
	calls, most, manual := c.calls, c.maxInFlight, c.manual
	c.mu.Unlock()
	if calls != 2 || most != 1 || !manual {
		t.Fatalf("ReviewItems calls %d, at most %d at once, last manual %v; want 2 rounds one after the other, the last manual",
			calls, most, manual)
	}
	if len(f.events) != 2 || f.events[0].State != SyncStarted || f.events[1].State != SyncSucceeded {
		t.Fatalf("events = %+v; want one start and one end around both rounds", f.events)
	}
	// A manual call after the rounds ended starts a new one.
	if res, err := svc.SyncDashboard(f.ctx, d.ID, true); err != nil || len(res.Repos) != 1 {
		t.Fatalf("SyncDashboard = %+v, %v", res, err)
	}
	if c.calls != 3 || len(f.events) != 4 {
		t.Fatalf("calls %d, events %d after a later manual sync", c.calls, len(f.events))
	}
}

func TestSentenceCapitalizesTheFirstCharacter(t *testing.T) {
	for in, want := range map[string]string{
		"über alles": "Über alles.",
		" done.":     "Done.",
		"":           "",
	} {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestSearchReposThroughTheAccountsClient(t *testing.T) {
	f := newDashboardFixture(t)
	want := []domain.Repo{{Ref: domain.RepoRef{Provider: "gitlab", Host: "gitlab.example.com", Account: "me", FullPath: "group/tool"}, Name: "tool"}}
	f.gl["me"] = &fakeClient{repos: want}
	got, err := f.b.dashboards.SearchRepos(f.ctx, domain.Account{Provider: "gitlab", Host: "gitlab.example.com", Login: "me"}, "too")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Ref.FullPath != "group/tool" || f.gl["me"].searched != "too" {
		t.Fatalf("SearchRepos = %+v, searched %q", got, f.gl["me"].searched)
	}
	if _, err := f.b.dashboards.SearchRepos(f.ctx, domain.Account{Provider: "github", Host: "github.com", Login: "stranger"}, ""); err == nil {
		t.Fatal("searching through an unknown account did not fail")
	}
}
