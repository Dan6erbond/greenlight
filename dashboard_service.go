package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jonboulle/clockwork"
	"golang.org/x/sync/errgroup"

	"github.com/Dan6erbond/greenlight/internal/core"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// accountSyncs is how many accounts of one dashboard sync at once. Requests
// to one host are still limited by the shared HTTP client's scheduler.
const accountSyncs = 4

// clientRegistry is what the dashboard service needs from the provider
// registry (*provider.Registry implements it).
type clientRegistry interface {
	Client(ctx context.Context, acc domain.Account) (provider.Client, error)
	Server(ctx context.Context, kind domain.ProviderKind, host string) (domain.Server, error)
	Provider(kind domain.ProviderKind) (provider.Provider, error)
}

// DashboardService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/dashboardservice.ts.
// It turns a stored dashboard into its view: it reads the pinned repos'
// pull requests from the snapshot cache (DashboardFromCache) and hands them
// to core.BuildDashboard with the dashboard's mode, filter, sort, drafts
// setting and excluded authors, and each repo's ignore globs and "Required
// approvals". SyncDashboard and RefreshViewed bring the cache up to date
// through the providers' clients. It also searches repos for the repo picker.
type DashboardService struct {
	settings *SettingsService
	cache    provider.SnapshotCache
	registry clientRegistry
	events   *SyncEvents
	clock    clockwork.Clock
	log      *slog.Logger

	// mu guards problems and rounds.
	mu sync.Mutex
	// problems are the problems of each dashboard's last sync by repo key,
	// so a view read from the cache later still says which repos could not
	// be synced. They live as long as the app runs.
	problems map[int64]map[string]RepoProblem
	// rounds are the running and the queued sync round of each dashboard
	// that is syncing, so no two rounds of one dashboard overlap.
	rounds map[int64]*dashboardRounds
}

// syncRound is one round of requests that syncs a dashboard. Every caller
// that joins it gets its result.
type syncRound struct {
	manual bool
	done   chan struct{}
	res    DashboardSync
	err    error
}

// dashboardRounds is a dashboard's running round and the manual round
// queued behind it, if any.
type dashboardRounds struct {
	running, queued *syncRound
}

// NewDashboardService creates the bound dashboard service.
func NewDashboardService(settings *SettingsService, cache provider.SnapshotCache, registry clientRegistry,
	events *SyncEvents, clock clockwork.Clock, log *slog.Logger) *DashboardService {
	return &DashboardService{
		settings: settings, cache: cache, registry: registry, events: events, clock: clock, log: log,
		problems: map[int64]map[string]RepoProblem{}, rounds: map[int64]*dashboardRounds{},
	}
}

// RepoProblemKind says why a pinned repo could not be synced.
type RepoProblemKind string

const (
	// RepoNotFound: the repo does not exist, moved, or the account lost
	// access to it.
	RepoNotFound RepoProblemKind = "not_found"
	// RepoTokenRejected: the forge rejected the account's token.
	RepoTokenRejected RepoProblemKind = "token_rejected"
	// RepoRateLimited: Greenlight is holding back requests to the host.
	RepoRateLimited RepoProblemKind = "rate_limited"
	// RepoAccountUnavailable: the account, its server or its provider is not
	// available (logged out, the CLI is gone, the provider is turned off).
	RepoAccountUnavailable RepoProblemKind = "account_unavailable"
	// RepoSyncFailed: any other failure, for example the forge could not be
	// reached.
	RepoSyncFailed RepoProblemKind = "failed"
)

// RepoProblem is why a pinned repo's last sync failed.
type RepoProblem struct {
	Kind RepoProblemKind `json:"kind"`
	// Message is a plain sentence for the user, without tokens.
	Message string `json:"message"`
	// At is when the sync failed.
	At time.Time `json:"at"`
}

// RepoStatus is one pinned repo's state on the dashboard.
type RepoStatus struct {
	Repo domain.RepoRef `json:"repo"`
	// Key is the repo key the view's items carry (domain.RepoRef.Key).
	Key string `json:"key"`
	// SyncedAt is the repo's last successful sync; nil when it never synced.
	SyncedAt *time.Time `json:"syncedAt"`
	// Problem is why the last sync of the repo failed; nil when it did not
	// fail. The view then shows the repo's cached pull requests.
	Problem *RepoProblem `json:"problem"`
}

// DashboardData is a dashboard's view with the state of its pinned repos.
type DashboardData struct {
	DashboardID int64              `json:"dashboardId"`
	View        core.DashboardView `json:"view"`
	// Repos are the pinned repos in the dashboard's order.
	Repos []RepoStatus `json:"repos"`
	// SyncedAt is the oldest last successful sync of the pinned repos, so the
	// dashboard is at least this fresh; nil when a repo never synced or none
	// is pinned.
	SyncedAt *time.Time `json:"syncedAt"`
}

// DashboardSync is the outcome of a dashboard's sync: the state of its
// pinned repos. The view itself is read with DashboardFromCache.
type DashboardSync struct {
	DashboardID int64 `json:"dashboardId"`
	// Repos are the pinned repos in the dashboard's order.
	Repos []RepoStatus `json:"repos"`
	// SyncedAt is the oldest last successful sync of the pinned repos, as in
	// DashboardData.
	SyncedAt *time.Time `json:"syncedAt"`
}

// DashboardViewOptions override a dashboard's stored defaults for one view,
// for example from the page's filter and sort. Empty values take the
// dashboard's defaults.
type DashboardViewOptions struct {
	Filter domain.Filter `json:"filter"`
	Sort   domain.Sort   `json:"sort"`
	// ShowDrafts overrides the dashboard's drafts setting when not nil.
	ShowDrafts *bool `json:"showDrafts"`
}

// repoData is one pinned repo's pull requests and state, before the view is
// built.
type repoData struct {
	ref       domain.RepoRef
	items     []domain.ReviewItem
	generated []domain.GeneratedPattern
	caps      domain.Capabilities
	syncedAt  *time.Time
	problem   *RepoProblem
}

// DashboardFromCache returns the dashboard's view from the snapshot cache
// at once, without asking any forge, so a dashboard renders immediately on
// start. Repos whose last sync in this run failed carry that problem.
func (s *DashboardService) DashboardFromCache(ctx context.Context, id int64, opts DashboardViewOptions) (DashboardData, error) {
	d, err := s.settings.GetDashboard(ctx, id)
	if err != nil {
		return DashboardData{}, err
	}
	repos := make([]repoData, len(d.Repos))
	s.mu.Lock()
	last := s.problems[id]
	s.mu.Unlock()
	for i, p := range d.Repos {
		ref := pinnedRef(p)
		repos[i] = s.cachedRepo(ctx, ref)
		if prob, ok := last[ref.Key()]; ok {
			repos[i].problem = &prob
		}
	}
	return s.build(ctx, d, opts, repos)
}

// SyncDashboard syncs every pinned repo of the dashboard through its
// account's client into the snapshot cache and returns the repos' state;
// the view is then read with DashboardFromCache. manual marks a refresh the
// user asked for (the refresh button, Ctrl+R): the clients revalidate
// responses the forge marked fresh, and a "Reviewing" dashboard also
// refetches the files' "Viewed" states, which change detection cannot see.
//
// Rounds of one dashboard never overlap. A call while a round runs joins
// it, unless it is manual and the running round is not: then one manual
// round runs after it, which every manual call in the meantime joins. The
// sync status events bracket the rounds as a whole: one start, and one end
// after the last round.
//
// A repo that fails (not found, a rejected token, a rate-limit hold, an
// account that is gone) does not fail the dashboard: its cached pull
// requests are shown and its RepoStatus carries the problem. A sync with
// failed repos ends as failed, with a message that names how many.
func (s *DashboardService) SyncDashboard(ctx context.Context, id int64, manual bool) (DashboardSync, error) {
	r := s.joinRound(ctx, id, manual)
	// The round goes on when the caller gives up (the page was left), so its
	// results still reach the cache; each caller waits on its own context.
	select {
	case <-r.done:
		return r.res, r.err
	case <-ctx.Done():
		return DashboardSync{}, ctx.Err()
	}
}

// joinRound returns the round that serves a sync call, and starts the
// dashboard's rounds when none runs.
func (s *DashboardService) joinRound(ctx context.Context, id int64, manual bool) *syncRound {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.rounds[id]
	switch {
	case q == nil:
		r := &syncRound{manual: manual, done: make(chan struct{})}
		s.rounds[id] = &dashboardRounds{running: r}
		go s.runRounds(context.WithoutCancel(ctx), id, r)
		return r
	case !manual || q.running.manual:
		return q.running
	case q.queued == nil:
		q.queued = &syncRound{manual: true, done: make(chan struct{})}
	}
	return q.queued
}

// runRounds runs r and then every round queued behind it, one at a time.
func (s *DashboardService) runRounds(ctx context.Context, id int64, r *syncRound) {
	s.events.Started(id)
	for r != nil {
		repos, err := s.sync(ctx, id, r.manual)
		if err == nil {
			r.res = DashboardSync{DashboardID: id}
			r.res.Repos, r.res.SyncedAt = repoStatuses(repos)
		} else {
			r.err = err
		}
		s.mu.Lock()
		q := s.rounds[id]
		next := q.queued
		if next == nil {
			delete(s.rounds, id)
		} else {
			q.running, q.queued = next, nil
		}
		s.mu.Unlock()
		if next == nil {
			s.endEvent(id, repos, err)
		}
		close(r.done)
		r = next
	}
}

// endEvent reports the end of a dashboard's sync.
func (s *DashboardService) endEvent(id int64, repos []repoData, err error) {
	if err != nil {
		s.events.Failed(id, "The dashboard could not be read: "+err.Error())
		return
	}
	failed := 0
	var first string
	for _, r := range repos {
		if r.problem != nil {
			if failed == 0 {
				first = r.ref.FullPath + ": " + r.problem.Message
			}
			failed++
		}
	}
	switch {
	case failed == 0:
		s.events.Succeeded(id)
	case failed == 1:
		s.events.Failed(id, "1 of "+strconv.Itoa(len(repos))+" repos could not be synced. "+first)
	default:
		s.events.Failed(id, fmt.Sprintf("%d of %d repos could not be synced. %s", failed, len(repos), first))
	}
}

// sync fetches every pinned repo of the dashboard, one client per account,
// and records each repo's problem.
func (s *DashboardService) sync(ctx context.Context, id int64, manual bool) ([]repoData, error) {
	d, err := s.settings.GetDashboard(ctx, id)
	if err != nil {
		return nil, err
	}
	if manual {
		ctx = provider.WithManualRefresh(ctx)
	}

	repos := pinnedRepos(d)
	g := new(errgroup.Group)
	g.SetLimit(accountSyncs)
	for _, idx := range byAccount(repos) {
		g.Go(func() error {
			s.syncAccount(ctx, d.Mode, repos, idx, manual)
			return nil
		})
	}
	_ = g.Wait()

	problems := map[string]RepoProblem{}
	for _, r := range repos {
		if r.problem != nil {
			problems[r.ref.Key()] = *r.problem
		}
	}
	s.mu.Lock()
	s.problems[id] = problems
	s.mu.Unlock()
	return repos, nil
}

// pinnedRepos returns the dashboard's pinned repos, in its order, with only
// their references filled in.
func pinnedRepos(d store.Dashboard) []repoData {
	repos := make([]repoData, len(d.Repos))
	for i, p := range d.Repos {
		repos[i].ref = pinnedRef(p)
	}
	return repos
}

// byAccount groups the indexes of repos by account, keeping their order.
func byAccount(repos []repoData) [][]int {
	var groups [][]int
	at := map[string]int{}
	for i, r := range repos {
		k := r.ref.AccountRef().Key()
		j, ok := at[k]
		if !ok {
			j = len(groups)
			at[k] = j
			groups = append(groups, nil)
		}
		groups[j] = append(groups[j], i)
	}
	return groups
}

// RefreshViewed fetches the files' "Viewed" states of a "Reviewing"
// dashboard's cached pull requests, which change detection cannot see, so
// ticks made in the browser show up when the user comes back to Greenlight.
// The clients store them in the snapshot cache; the view is then read with
// DashboardFromCache. It does nothing for other modes. A failure only
// leaves the older states in place.
func (s *DashboardService) RefreshViewed(ctx context.Context, id int64) error {
	d, err := s.settings.GetDashboard(ctx, id)
	if err != nil {
		return err
	}
	if d.Mode != domain.ModeReviewing {
		return nil
	}
	repos := pinnedRepos(d)
	g := new(errgroup.Group)
	g.SetLimit(accountSyncs)
	for _, idx := range byAccount(repos) {
		g.Go(func() error {
			ctx := provider.WithTokenGuard(ctx)
			acc := repos[idx[0]].ref.AccountRef()
			client, err := s.registry.Client(ctx, acc)
			if err != nil {
				s.log.Warn("refreshing the viewed files skipped an account", "account", acc.Key(), "error", err)
				return nil
			}
			items := make([]domain.ReviewItem, 0, len(idx))
			for _, i := range idx {
				ref := repos[i].ref
				cached, err := s.cache.CachedPullRequests(ctx, ref)
				if err != nil {
					s.log.Warn("reading cached pull requests failed", "repo", ref.Key(), "error", err)
					continue
				}
				it := domain.ReviewItem{Repo: ref}
				for _, cp := range cached {
					it.PRs = append(it.PRs, cp.PullRequest)
				}
				items = append(items, it)
			}
			s.refreshViewed(ctx, client, items)
			return nil
		})
	}
	return g.Wait()
}

// syncAccount syncs the repos at idx, which all share one account, through
// that account's client, and fills them in. One token guard covers the
// account's calls, so a rejected token is asked for only once and is
// reported on each of its repos.
func (s *DashboardService) syncAccount(ctx context.Context, mode domain.DashboardMode, repos []repoData, idx []int, manual bool) {
	ctx = provider.WithTokenGuard(ctx)
	acc := repos[idx[0]].ref.AccountRef()
	now := s.clock.Now()
	client, err := s.registry.Client(ctx, acc)
	if err != nil {
		prob := RepoProblem{Kind: RepoAccountUnavailable, Message: accountProblem(acc, err), At: now}
		for _, i := range idx {
			repos[i] = s.cachedRepo(ctx, repos[i].ref)
			repos[i].problem = &prob
		}
		return
	}

	refs := make([]domain.RepoRef, len(idx))
	for j, i := range idx {
		refs[j] = repos[i].ref
	}
	items, err := client.ReviewItems(ctx, refs)
	repoErrs, general := splitRepoErrors(err)
	byRepo := map[string][]domain.ReviewItem{}
	for _, it := range items {
		k := it.Repo.Key()
		byRepo[k] = append(byRepo[k], it)
	}

	if manual && mode == domain.ModeReviewing {
		s.refreshViewed(ctx, client, items)
	}

	for _, i := range idx {
		ref := repos[i].ref
		k := ref.Key()
		var repoErr error
		switch {
		case repoErrs[k] != nil:
			repoErr = repoErrs[k]
		case general != nil:
			repoErr = general
		}
		if repoErr != nil && len(byRepo[k]) == 0 {
			// The client returned nothing for the failed repo (for example
			// the call failed as a whole), so its cached pull requests are
			// shown.
			repos[i] = s.cachedRepo(ctx, ref)
		} else {
			repos[i].items = byRepo[k]
			repos[i].generated = s.generated(ctx, client, ref, repoErr == nil)
			repos[i].caps = s.capabilities(ctx, ref)
			repos[i].syncedAt = s.syncedAt(ctx, ref)
		}
		if repoErr != nil {
			prob := classify(ctx, repoErr, now)
			repos[i].problem = &prob
			s.log.Warn("syncing a pinned repo failed", "repo", k, "error", repoErr)
		}
	}
}

// splitRepoErrors splits ReviewItems' error into the failures of single
// repos, by repo key, and an error that concerns the whole call.
func splitRepoErrors(err error) (map[string]error, error) {
	out := map[string]error{}
	if err == nil {
		return out, nil
	}
	var errs []error
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		errs = j.Unwrap()
	} else {
		errs = []error{err}
	}
	var general []error
	for _, e := range errs {
		var re *provider.RepoError
		if errors.As(e, &re) {
			out[re.Repo.Key()] = re.Err
		} else {
			general = append(general, e)
		}
	}
	return out, errors.Join(general...)
}

// classify turns a repo's sync failure into a problem for the user.
func classify(ctx context.Context, err error, at time.Time) RepoProblem {
	var rl *fetch.RateLimitError
	switch {
	case provider.TokenRejected(ctx):
		return RepoProblem{Kind: RepoTokenRejected, Message: err.Error(), At: at}
	case errors.Is(err, provider.ErrRepoNotFound):
		return RepoProblem{Kind: RepoNotFound, Message: "The repo does not exist, moved, or this account cannot read it.", At: at}
	case errors.As(err, &rl):
		return RepoProblem{Kind: RepoRateLimited, Message: rl.Error(), At: at}
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return RepoProblem{Kind: RepoSyncFailed, Message: "The sync was stopped before it finished.", At: at}
	default:
		return RepoProblem{Kind: RepoSyncFailed, Message: sentence(err.Error()), At: at}
	}
}

// accountProblem explains why an account's client could not be created.
func accountProblem(acc domain.Account, err error) string {
	if errors.Is(err, provider.ErrNoClient) {
		return "This provider cannot fetch data yet."
	}
	return sentence(fmt.Sprintf("The account %s on %s is not available: %v", acc.Login, acc.Host, err))
}

// sentence makes an error text read as a sentence: a capital first letter
// and a full stop.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[n:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// refreshViewed fetches the files' "Viewed" states of the pull requests
// you did not author and puts them into items. The client also stores them
// in the snapshot cache. A failure only leaves the older states in place.
func (s *DashboardService) refreshViewed(ctx context.Context, client provider.Client, items []domain.ReviewItem) {
	var refs []domain.PRRef
	for _, it := range items {
		for _, pr := range it.PRs {
			if !pr.AuthoredByMe && pr.ID != "" {
				refs = append(refs, domain.PRRef{Repo: it.Repo, Number: pr.Number, ID: pr.ID})
			}
		}
	}
	if len(refs) == 0 {
		return
	}
	files, err := client.ViewedStates(ctx, refs)
	if err != nil {
		s.log.Warn("refreshing the viewed files failed", "error", err)
	}
	for _, it := range items {
		for j := range it.PRs {
			if f, ok := files[it.PRs[j].ID]; ok {
				it.PRs[j].Files = f
			}
		}
	}
}

// generated returns the repo's linguist-generated patterns: fetched through
// the client when the repo synced, otherwise (or when fetching fails) the
// cached ones.
func (s *DashboardService) generated(ctx context.Context, client provider.Client, ref domain.RepoRef, fetch bool) []domain.GeneratedPattern {
	if fetch {
		p, err := client.GeneratedPatterns(ctx, ref)
		if err == nil {
			return p
		}
		s.log.Warn("reading the .gitattributes failed; using the cached copy", "repo", ref.Key(), "error", err)
	}
	return s.cachedGenerated(ctx, ref)
}

func (s *DashboardService) cachedGenerated(ctx context.Context, ref domain.RepoRef) []domain.GeneratedPattern {
	ga, ok, err := s.cache.CachedGitAttributes(ctx, ref)
	if err != nil {
		s.log.Warn("reading the cached .gitattributes failed", "repo", ref.Key(), "error", err)
	}
	if !ok {
		return nil
	}
	return core.LinguistGenerated(ga.Content)
}

// cachedRepo reads a repo's pull requests from the snapshot cache. The
// cache does not keep the repo's default branch, so stacks are inferred
// without it until the next sync (see provider.GroupStacks).
func (s *DashboardService) cachedRepo(ctx context.Context, ref domain.RepoRef) repoData {
	r := repoData{ref: ref, caps: s.capabilities(ctx, ref), syncedAt: s.syncedAt(ctx, ref)}
	cached, err := s.cache.CachedPullRequests(ctx, ref)
	if err != nil {
		s.log.Warn("reading cached pull requests failed", "repo", ref.Key(), "error", err)
	}
	prs := make([]domain.PullRequest, len(cached))
	for i, cp := range cached {
		prs[i] = cp.PullRequest
	}
	r.items = provider.GroupStacks(ref, prs, "")
	r.generated = s.cachedGenerated(ctx, ref)
	return r
}

func (s *DashboardService) syncedAt(ctx context.Context, ref domain.RepoRef) *time.Time {
	at, ok, err := s.cache.RepoSyncedAt(ctx, ref)
	if err != nil {
		s.log.Warn("reading the last sync failed", "repo", ref.Key(), "error", err)
	}
	if !ok {
		return nil
	}
	return &at
}

// capabilities are the repo's server's capabilities, or the provider's
// defaults when the server is not known (for example while logged out).
func (s *DashboardService) capabilities(ctx context.Context, ref domain.RepoRef) domain.Capabilities {
	if srv, err := s.registry.Server(ctx, ref.Provider, ref.Host); err == nil {
		return srv.Capabilities
	}
	if p, err := s.registry.Provider(ref.Provider); err == nil {
		return p.Capabilities()
	}
	return domain.Capabilities{}
}

// links is the link builder of the repo's server, from its provider's web
// page patterns; nil when the provider has none. A server that is not known
// (for example while logged out) is linked through https://<host>. The links
// are built here rather than kept in the snapshots, so cached pull requests
// get them too.
func (s *DashboardService) links(ctx context.Context, ref domain.RepoRef) provider.Links {
	p, err := s.registry.Provider(ref.Provider)
	if err != nil {
		return nil
	}
	linker, ok := p.(provider.Linker)
	if !ok {
		return nil
	}
	srv, err := s.registry.Server(ctx, ref.Provider, ref.Host)
	if err != nil {
		srv = domain.Server{Provider: ref.Provider, Host: ref.Host}
	}
	return linker.Links(srv)
}

// build computes the view of the dashboard from its repos' data.
func (s *DashboardService) build(ctx context.Context, d store.Dashboard, opts DashboardViewOptions, repos []repoData) (DashboardData, error) {
	app, err := s.settings.GetAppSettings(ctx)
	if err != nil {
		return DashboardData{}, err
	}
	in := core.DashboardInput{
		Mode:            d.Mode,
		Filter:          d.DefaultFilter,
		ShowDrafts:      d.ShowDrafts,
		Sort:            d.DefaultSort,
		ExcludedAuthors: d.ExcludedAuthors,
		ReadingPace:     app.ReadingPaceLinesPerHour,
		Now:             s.clock.Now(),
		Repos:           make([]core.RepoInput, 0, len(repos)),
	}
	if opts.Filter != "" {
		in.Filter = opts.Filter
	}
	if opts.Sort != "" {
		in.Sort = opts.Sort
	}
	if opts.ShowDrafts != nil {
		in.ShowDrafts = *opts.ShowDrafts
	}
	out := DashboardData{DashboardID: d.ID}
	for _, r := range repos {
		rs, err := s.settings.GetRepoSettings(ctx, store.RepoKey{
			ProviderKind: string(r.ref.Provider), ServerHost: r.ref.Host, RepoFullPath: r.ref.FullPath,
		})
		if err != nil {
			return DashboardData{}, err
		}
		items, repoURL := r.items, ""
		if l := s.links(ctx, r.ref); l != nil {
			items, repoURL = provider.ApplyLinks(l, r.ref, r.items), l.Repo(r.ref.FullPath)
		}
		in.Repos = append(in.Repos, core.RepoInput{
			Repo:              r.ref,
			URL:               repoURL,
			Viewer:            r.ref.Account,
			Items:             items,
			IgnoreGlobs:       core.MergeIgnoreGlobs(app.IgnoreGlobs, rs.IgnoreGlobs),
			Generated:         r.generated,
			Capabilities:      r.caps,
			RequiredApprovals: rs.RequiredApprovals,
		})
	}
	out.Repos, out.SyncedAt = repoStatuses(repos)
	out.View = core.BuildDashboard(in)
	return out, nil
}

// repoStatuses returns the repos' states and the oldest last successful
// sync among them, which is nil when a repo never synced or none is given.
func repoStatuses(repos []repoData) ([]RepoStatus, *time.Time) {
	out := make([]RepoStatus, 0, len(repos))
	var oldest *time.Time
	allSynced := len(repos) > 0
	for _, r := range repos {
		out = append(out, RepoStatus{Repo: r.ref, Key: r.ref.Key(), SyncedAt: r.syncedAt, Problem: r.problem})
		switch {
		case r.syncedAt == nil:
			allSynced = false
		case oldest == nil || r.syncedAt.Before(*oldest):
			oldest = r.syncedAt
		}
	}
	if !allSynced {
		return out, nil
	}
	return out, oldest
}

// SearchRepos searches the repos the account can read, for the repo
// picker. The account is given by provider, host and login. An empty query
// lists the account's own repos, most recently active first.
func (s *DashboardService) SearchRepos(ctx context.Context, account domain.Account, query string) ([]domain.Repo, error) {
	client, err := s.registry.Client(ctx, account)
	if err != nil {
		return nil, errors.New(accountProblem(account, err))
	}
	repos, err := client.SearchRepos(ctx, query)
	if err != nil {
		return nil, errors.New(sentence(err.Error()))
	}
	return slices.DeleteFunc(repos, func(r domain.Repo) bool { return r.Ref.FullPath == "" }), nil
}

// pinnedRef turns a stored pinned repo into the reference the clients take.
func pinnedRef(p store.PinnedRepo) domain.RepoRef {
	return domain.RepoRef{
		Provider: domain.ProviderKind(p.ProviderKind),
		Host:     p.ServerHost,
		Account:  p.AccountLogin,
		FullPath: p.RepoFullPath,
	}
}
