package main

import (
	"cmp"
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
//
// A repo page is a view of one repo through the same core, built and synced
// by RepoFromCache, SyncRepo and RefreshRepoViewed with the page's stored
// choices (store.RepoView) in place of a dashboard's. Dashboards and repo
// pages share the snapshot cache, and a repo is never synced by two rounds
// at once, whichever dashboards or repo pages they belong to.
type DashboardService struct {
	settings *SettingsService
	cache    provider.SnapshotCache
	registry clientRegistry
	events   *SyncEvents
	clock    clockwork.Clock
	log      *slog.Logger

	// mu guards problems, rounds, repoLocks, fetches, fetched and viewedAt.
	mu sync.Mutex
	// problems are the problems of each repo's last sync by problemKey, so a
	// view read from the cache later still says which repos could not be
	// synced, on every dashboard and repo page that shows the repo through
	// the same account. They live as long as the app runs.
	problems map[string]RepoProblem
	// rounds are the running and the queued sync round of each dashboard or
	// repo page that is syncing (by syncTarget.key), so no two rounds of
	// one of them overlap.
	rounds map[string]*targetRounds
	// repoLocks hold one lock per repo key, taken while a round fetches the
	// repo or its "Viewed" states, so rounds of different dashboards and
	// repo pages never fetch the same repo at the same time. A round takes
	// the locks of all the repos it fetches through one account at once, so
	// a repo page's round can wait for a whole dashboard's batch of that
	// account. A round that had to wait does not fetch again the repos
	// another round fetched successfully while it waited, unless it is
	// manual: it reads them from the cache. Fetching them again would not
	// be free, since on GitHub only the REST list of pull requests is a
	// conditional request; the GraphQL query for their volatile state costs
	// points every time.
	repoLocks map[string]*sync.Mutex
	// fetches counts the successful repo fetches, and fetched holds the
	// count at each repo's last successful fetch by repo key, so a round
	// can tell which repos were fetched since it started waiting. A counter
	// rather than a time, so two fetches never look simultaneous.
	fetches uint64
	fetched map[string]uint64
	// viewedAt is when the "Viewed" states of a dashboard or repo page were
	// last asked for outside a sync (by syncTarget.key). Every window asks
	// when it gets the focus, so moving between windows on one page would
	// otherwise fetch them each time.
	viewedAt map[string]time.Time
}

// viewedMaxAge is how old the "Viewed" states get before a window that gets
// the focus fetches them again, the same as in the frontend's queries.
const viewedMaxAge = time.Minute

// syncTarget is what a sync round brings up to date: the pinned repos of a
// dashboard, or the one repo of a repo page. Exactly one field is set.
type syncTarget struct {
	dashboardID int64
	repo        store.RepoKey
}

func dashboardTarget(id int64) syncTarget     { return syncTarget{dashboardID: id} }
func repoTarget(key store.RepoKey) syncTarget { return syncTarget{repo: key} }
func (t syncTarget) isRepo() bool             { return t.dashboardID == 0 }
func (t syncTarget) repoRef() domain.RepoRef  { return repoRefOf(t.repo, "") }
func repoRefOf(k store.RepoKey, account string) domain.RepoRef {
	return domain.RepoRef{Provider: domain.ProviderKind(k.ProviderKind), Host: k.ServerHost, Account: account, FullPath: k.RepoFullPath}
}

// repoKey is the repo page's repo key (domain.RepoRef.Key); empty for a
// dashboard.
func (t syncTarget) repoKey() string {
	if !t.isRepo() {
		return ""
	}
	return t.repoRef().Key()
}

// key identifies the target among the running rounds.
func (t syncTarget) key() string {
	if t.isRepo() {
		return "repo " + t.repoKey()
	}
	return "dashboard " + strconv.FormatInt(t.dashboardID, 10)
}

// syncRound is one round of requests that syncs a dashboard or a repo page.
// Every caller that joins it gets its result.
type syncRound struct {
	manual   bool
	done     chan struct{}
	repos    []RepoStatus
	syncedAt *time.Time
	err      error
}

// targetRounds is a dashboard's or repo page's running round and the
// manual round queued behind it, if any.
type targetRounds struct {
	running, queued *syncRound
}

// NewDashboardService creates the bound dashboard service.
func NewDashboardService(settings *SettingsService, cache provider.SnapshotCache, registry clientRegistry,
	events *SyncEvents, clock clockwork.Clock, log *slog.Logger) *DashboardService {
	return &DashboardService{
		settings: settings, cache: cache, registry: registry, events: events, clock: clock, log: log,
		problems: map[string]RepoProblem{}, rounds: map[string]*targetRounds{}, repoLocks: map[string]*sync.Mutex{},
		fetched: map[string]uint64{}, viewedAt: map[string]time.Time{},
	}
}

// problemKey identifies a repo's last sync problem: the repo read through
// one account, since an account that is gone fails only its own reads.
func problemKey(ref domain.RepoRef) string {
	return ref.AccountRef().Key() + " " + ref.Key()
}

// lockRepos takes the locks of the given repos, in the order of their keys
// so two rounds never wait on each other, and returns the function that
// releases them.
func (s *DashboardService) lockRepos(refs []domain.RepoRef) func() {
	keys := make([]string, 0, len(refs))
	for _, r := range refs {
		keys = append(keys, r.Key())
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	locks := make([]*sync.Mutex, len(keys))
	s.mu.Lock()
	for i, k := range keys {
		l, ok := s.repoLocks[k]
		if !ok {
			l = &sync.Mutex{}
			s.repoLocks[k] = l
		}
		locks[i] = l
	}
	s.mu.Unlock()
	for _, l := range locks {
		l.Lock()
	}
	return func() {
		for i := len(locks) - 1; i >= 0; i-- {
			locks[i].Unlock()
		}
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

// RepoPageData is a repo page's view: the one repo's pull requests and
// stacks, built through the same core as a dashboard's.
type RepoPageData struct {
	// Repo is the repo with the account the page reads it through.
	Repo domain.RepoRef     `json:"repo"`
	View core.DashboardView `json:"view"`
	// Repos holds the repo's state, as the one entry of a dashboard's list,
	// so the dashboard components show it as they are.
	Repos []RepoStatus `json:"repos"`
	// SyncedAt is the repo's last successful sync; nil when it never synced.
	SyncedAt *time.Time `json:"syncedAt"`
}

// RepoPageSync is the outcome of a repo page's sync: the repo's state. The
// view itself is read with RepoFromCache.
type RepoPageSync struct {
	Repos    []RepoStatus `json:"repos"`
	SyncedAt *time.Time   `json:"syncedAt"`
}

// RepoViewOptions override a repo page's stored choices for one view, for
// example from the page's mode switch, filter and sort. Empty values take
// the stored choices; a mode other than the stored one takes the filter, sort
// and drafts setting kept for that mode unless they are given too.
type RepoViewOptions struct {
	Mode   domain.DashboardMode `json:"mode"`
	Filter domain.Filter        `json:"filter"`
	Sort   domain.Sort          `json:"sort"`
	// ShowDrafts overrides the stored drafts setting when not nil.
	ShowDrafts *bool `json:"showDrafts"`
}

// viewSettings are what a view is built with: a dashboard's stored
// defaults or a repo page's stored choices, with the page's overrides.
type viewSettings struct {
	mode            domain.DashboardMode
	filter          domain.Filter
	sort            domain.Sort
	showDrafts      bool
	excludedAuthors []string
	// categories are the dashboard's own file categories; a repo page has
	// none.
	categories []store.Category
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
	for i, p := range d.Repos {
		repos[i] = s.cachedRepoWithProblem(ctx, pinnedRef(p))
	}
	vs := viewSettings{
		mode: d.Mode, filter: cmp.Or(opts.Filter, d.DefaultFilter), sort: cmp.Or(opts.Sort, d.DefaultSort),
		showDrafts: d.ShowDrafts, excludedAuthors: d.ExcludedAuthors, categories: d.Categories,
	}
	if opts.ShowDrafts != nil {
		vs.showDrafts = *opts.ShowDrafts
	}
	view, err := s.build(ctx, vs, repos)
	if err != nil {
		return DashboardData{}, err
	}
	out := DashboardData{DashboardID: d.ID, View: view}
	out.Repos, out.SyncedAt = repoStatuses(repos)
	return out, nil
}

// RepoFromCache returns a repo page's view from the snapshot cache at once,
// without asking any forge. The repo must be in the sidebar (pinned by a
// dashboard or added directly), which says the account that reads it. The
// view takes the page's stored choices, overridden by opts.
func (s *DashboardService) RepoFromCache(ctx context.Context, key store.RepoKey, opts RepoViewOptions) (RepoPageData, error) {
	ref, stored, err := s.repoPage(ctx, key)
	if err != nil {
		return RepoPageData{}, err
	}
	stored = stored.InMode(opts.Mode)
	vs := viewSettings{mode: stored.Mode, filter: stored.Filter, sort: stored.Sort, showDrafts: stored.ShowDrafts}
	vs.filter = cmp.Or(opts.Filter, vs.filter)
	vs.sort = cmp.Or(opts.Sort, vs.sort)
	if opts.ShowDrafts != nil {
		vs.showDrafts = *opts.ShowDrafts
	}
	repos := []repoData{s.cachedRepoWithProblem(ctx, ref)}
	view, err := s.build(ctx, vs, repos)
	if err != nil {
		return RepoPageData{}, err
	}
	out := RepoPageData{Repo: ref, View: view}
	out.Repos, out.SyncedAt = repoStatuses(repos)
	return out, nil
}

// repoPage returns the repo of a repo page, with the account its sidebar
// entry reads it through, and the page's stored choices.
func (s *DashboardService) repoPage(ctx context.Context, key store.RepoKey) (domain.RepoRef, store.RepoView, error) {
	entry, err := s.settings.sidebarRepo(ctx, key)
	if err != nil {
		return domain.RepoRef{}, store.RepoView{}, err
	}
	view, err := s.settings.GetRepoView(ctx, key)
	if err != nil {
		return domain.RepoRef{}, store.RepoView{}, err
	}
	return pinnedRef(entry.Repo), view, nil
}

// cachedRepoWithProblem reads a repo from the snapshot cache with the
// problem of its last sync in this run, if it failed.
func (s *DashboardService) cachedRepoWithProblem(ctx context.Context, ref domain.RepoRef) repoData {
	r := s.cachedRepo(ctx, ref)
	s.mu.Lock()
	if prob, ok := s.problems[problemKey(ref)]; ok {
		r.problem = &prob
	}
	s.mu.Unlock()
	return r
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
// after the last round. A repo that another dashboard or a repo page is
// syncing at the moment is waited for, and then read from the cache when
// that sync fetched it, or fetched again when this round is manual.
//
// A repo that fails (not found, a rejected token, a rate-limit hold, an
// account that is gone) does not fail the dashboard: its cached pull
// requests are shown and its RepoStatus carries the problem. A sync with
// failed repos ends as failed, with a message that names how many.
func (s *DashboardService) SyncDashboard(ctx context.Context, id int64, manual bool) (DashboardSync, error) {
	r, err := s.syncTarget(ctx, dashboardTarget(id), manual)
	if err != nil {
		return DashboardSync{}, err
	}
	return DashboardSync{DashboardID: id, Repos: r.repos, SyncedAt: r.syncedAt}, nil
}

// SyncRepo syncs a repo page's repo, as SyncDashboard syncs a dashboard: in
// rounds that never overlap, and never at the same time as a dashboard's
// or another page's sync of the same repo. A manual sync in "Reviewing"
// mode (the page's stored mode) also refetches the "Viewed" states. The
// view is then read with RepoFromCache.
func (s *DashboardService) SyncRepo(ctx context.Context, key store.RepoKey, manual bool) (RepoPageSync, error) {
	r, err := s.syncTarget(ctx, repoTarget(key), manual)
	if err != nil {
		return RepoPageSync{}, err
	}
	return RepoPageSync{Repos: r.repos, SyncedAt: r.syncedAt}, nil
}

// syncTarget joins or starts the target's round and waits for it.
func (s *DashboardService) syncTarget(ctx context.Context, t syncTarget, manual bool) (*syncRound, error) {
	r := s.joinRound(ctx, t, manual)
	// The round goes on when the caller gives up (the page was left), so its
	// results still reach the cache; each caller waits on its own context.
	select {
	case <-r.done:
		return r, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// joinRound returns the round that serves a sync call, and starts the
// target's rounds when none runs.
func (s *DashboardService) joinRound(ctx context.Context, t syncTarget, manual bool) *syncRound {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := t.key()
	q := s.rounds[k]
	switch {
	case q == nil:
		r := &syncRound{manual: manual, done: make(chan struct{})}
		s.rounds[k] = &targetRounds{running: r}
		go s.runRounds(context.WithoutCancel(ctx), t, r)
		return r
	case !manual || q.running.manual:
		return q.running
	case q.queued == nil:
		q.queued = &syncRound{manual: true, done: make(chan struct{})}
	}
	return q.queued
}

// runRounds runs r and then every round queued behind it, one at a time.
func (s *DashboardService) runRounds(ctx context.Context, t syncTarget, r *syncRound) {
	s.events.Started(t)
	k := t.key()
	for r != nil {
		repos, err := s.sync(ctx, t, r.manual)
		if err == nil {
			r.repos, r.syncedAt = repoStatuses(repos)
		} else {
			r.err = err
		}
		s.mu.Lock()
		q := s.rounds[k]
		next := q.queued
		if next == nil {
			delete(s.rounds, k)
		} else {
			q.running, q.queued = next, nil
		}
		s.mu.Unlock()
		if next == nil {
			s.endEvent(t, repos, err)
		}
		close(r.done)
		r = next
	}
}

// endEvent reports the end of a dashboard's or repo page's sync.
func (s *DashboardService) endEvent(t syncTarget, repos []repoData, err error) {
	if err != nil {
		what := "dashboard"
		if t.isRepo() {
			what = "repo"
		}
		s.events.Failed(t, "The "+what+" could not be read: "+err.Error(), nil)
		return
	}
	keys := repoKeysOf(repos)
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
		s.events.Succeeded(t, keys)
	case t.isRepo():
		s.events.Failed(t, "The repo could not be synced. "+first, keys)
	case failed == 1:
		s.events.Failed(t, "1 of "+strconv.Itoa(len(repos))+" repos could not be synced. "+first, keys)
	default:
		s.events.Failed(t, fmt.Sprintf("%d of %d repos could not be synced. %s", failed, len(repos), first), keys)
	}
}

func repoKeysOf(repos []repoData) []string {
	keys := make([]string, len(repos))
	for i, r := range repos {
		keys[i] = r.ref.Key()
	}
	return keys
}

// targetRepos returns the mode and the repos of a dashboard or repo page,
// with only their references filled in.
func (s *DashboardService) targetRepos(ctx context.Context, t syncTarget) (domain.DashboardMode, []repoData, error) {
	if t.isRepo() {
		ref, view, err := s.repoPage(ctx, t.repo)
		if err != nil {
			return "", nil, err
		}
		return view.Mode, []repoData{{ref: ref}}, nil
	}
	d, err := s.settings.GetDashboard(ctx, t.dashboardID)
	if err != nil {
		return "", nil, err
	}
	return d.Mode, pinnedRepos(d), nil
}

// sync fetches every repo of the target, one client per account, and
// records each repo's problem.
func (s *DashboardService) sync(ctx context.Context, t syncTarget, manual bool) ([]repoData, error) {
	mode, repos, err := s.targetRepos(ctx, t)
	if err != nil {
		return nil, err
	}
	if manual {
		ctx = provider.WithManualRefresh(ctx)
	}

	g := new(errgroup.Group)
	g.SetLimit(accountSyncs)
	for _, idx := range byAccount(repos) {
		g.Go(func() error {
			s.syncAccount(ctx, mode, repos, idx, manual)
			return nil
		})
	}
	_ = g.Wait()

	s.mu.Lock()
	for _, r := range repos {
		if r.problem != nil {
			s.problems[problemKey(r.ref)] = *r.problem
		} else {
			delete(s.problems, problemKey(r.ref))
		}
	}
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
// DashboardFromCache. It does nothing for other modes, or when it ran within
// the last minute, for whichever window. A failure only leaves the older
// states in place.
func (s *DashboardService) RefreshViewed(ctx context.Context, id int64) error {
	return s.refreshTargetViewed(ctx, dashboardTarget(id))
}

// RefreshRepoViewed is RefreshViewed for a repo page whose stored mode is
// "Reviewing"; the view is then read with RepoFromCache.
func (s *DashboardService) RefreshRepoViewed(ctx context.Context, key store.RepoKey) error {
	return s.refreshTargetViewed(ctx, repoTarget(key))
}

// refreshTargetViewed fetches the "Viewed" states of a dashboard's or repo
// page's cached pull requests, per account, while holding the repos' locks.
func (s *DashboardService) refreshTargetViewed(ctx context.Context, t syncTarget) error {
	mode, repos, err := s.targetRepos(ctx, t)
	if err != nil {
		return err
	}
	if mode != domain.ModeReviewing {
		return nil
	}
	k, now := t.key(), s.clock.Now()
	s.mu.Lock()
	last, asked := s.viewedAt[k]
	if asked && now.Sub(last) < viewedMaxAge {
		s.mu.Unlock()
		return nil
	}
	s.viewedAt[k] = now
	s.mu.Unlock()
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
			refs := make([]domain.RepoRef, len(idx))
			for j, i := range idx {
				refs[j] = repos[i].ref
			}
			unlock := s.lockRepos(refs)
			defer unlock()
			items := make([]domain.ReviewItem, 0, len(idx))
			for _, ref := range refs {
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
	_ = g.Wait()
	if err := ctx.Err(); err != nil {
		// The page was left before the states arrived; the next one asks again.
		s.mu.Lock()
		delete(s.viewedAt, k)
		s.mu.Unlock()
		return err
	}
	s.events.ViewedRefreshed(t, repoKeysOf(repos))
	return nil
}

// syncAccount syncs the repos at idx, which all share one account, through
// that account's client, and fills them in. One token guard covers the
// account's calls, so a rejected token is asked for only once and is
// reported on each of its repos. It holds the repos' locks while it
// fetches, so no other round fetches them at the same time; unless manual,
// it reads the repos another round fetched while it waited from the cache.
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
	s.mu.Lock()
	waitedFrom := s.fetches
	s.mu.Unlock()
	unlock := s.lockRepos(refs)
	defer unlock()

	// An automatic round skips the repos another round fetched while it
	// waited for their locks; a manual one fetches everything again.
	fresh := map[string]bool{}
	if !manual {
		s.mu.Lock()
		for _, r := range refs {
			if s.fetched[r.Key()] > waitedFrom {
				fresh[r.Key()] = true
			}
		}
		s.mu.Unlock()
	}
	fetch := slices.DeleteFunc(slices.Clone(refs), func(r domain.RepoRef) bool { return fresh[r.Key()] })
	var items []domain.ReviewItem
	if len(fetch) > 0 {
		items, err = client.ReviewItems(ctx, fetch)
	}
	repoErrs, general := splitRepoErrors(err)
	byRepo := map[string][]domain.ReviewItem{}
	for _, it := range items {
		k := it.Repo.Key()
		byRepo[k] = append(byRepo[k], it)
	}

	if manual && mode == domain.ModeReviewing {
		s.refreshViewed(ctx, client, items)
	}

	var ok []string
	for _, i := range idx {
		ref := repos[i].ref
		k := ref.Key()
		if fresh[k] {
			repos[i] = s.cachedRepo(ctx, ref)
			continue
		}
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
		} else {
			ok = append(ok, k)
		}
	}
	s.mu.Lock()
	for _, k := range ok {
		s.fetches++
		s.fetched[k] = s.fetches
	}
	s.mu.Unlock()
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

// build computes the view of a dashboard or repo page from its repos' data
// through core.BuildDashboard, with each repo's settings, the app-wide
// ignore globs and reading pace, and the file categories of the app, the
// dashboard and each repo.
func (s *DashboardService) build(ctx context.Context, vs viewSettings, repos []repoData) (core.DashboardView, error) {
	app, err := s.settings.GetAppSettings(ctx)
	if err != nil {
		return core.DashboardView{}, err
	}
	in := core.DashboardInput{
		Mode:            vs.mode,
		Filter:          vs.filter,
		ShowDrafts:      vs.showDrafts,
		Sort:            vs.sort,
		ExcludedAuthors: vs.excludedAuthors,
		ReadingPace:     app.ReadingPaceLinesPerHour,
		Now:             s.clock.Now(),

		Categories:          store.CoreCategories(app.Categories),
		DashboardCategories: store.CoreCategories(vs.categories),
		Repos:               make([]core.RepoInput, 0, len(repos)),
	}
	for _, r := range repos {
		repo, err := s.repoInput(ctx, app, r)
		if err != nil {
			return core.DashboardView{}, err
		}
		in.Repos = append(in.Repos, repo)
	}
	return core.BuildDashboard(in), nil
}

// repoInput is a repo's data with its settings, as the core service takes it.
func (s *DashboardService) repoInput(ctx context.Context, app store.AppSettings, r repoData) (core.RepoInput, error) {
	rs, err := s.settings.GetRepoSettings(ctx, store.RepoKey{
		ProviderKind: string(r.ref.Provider), ServerHost: r.ref.Host, RepoFullPath: r.ref.FullPath,
	})
	if err != nil {
		return core.RepoInput{}, err
	}
	items, repoURL := r.items, ""
	if l := s.links(ctx, r.ref); l != nil {
		items, repoURL = provider.ApplyLinks(l, r.ref, r.items), l.Repo(r.ref.FullPath)
	}
	return core.RepoInput{
		Repo:              r.ref,
		URL:               repoURL,
		Viewer:            r.ref.Account,
		Items:             items,
		IgnoreGlobs:       core.MergeIgnoreGlobs(app.IgnoreGlobs, rs.IgnoreGlobs),
		Generated:         r.generated,
		Capabilities:      r.caps,
		RequiredApprovals: rs.RequiredApprovals,
		Categories:        store.CoreCategories(rs.Categories),
	}, nil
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
