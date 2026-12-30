// Package provider defines how Greenlight reaches forges. A provider is one
// kind of forge (GitHub, GitLab; later perhaps Gitea or Forgejo). It has
// sources that discover the servers it can reach and the accounts on them,
// declares the default capabilities of its forge, and hands out an API client
// per account. The core service, not the provider, applies modes, filters,
// ignore globs, sorting and totals, so providers stay thin and behave the
// same.
//
// Adding a provider means implementing Provider (and usually a Source and a
// Client) and registering it; the core service and the frontend adapt to each
// server's Capabilities and never switch on the provider kind.
//
// # Identity and source precedence
//
// An account is identified by provider kind, host and login, and a server by
// provider kind and host; neither includes the source. When several sources
// know the same server or account, the Registry merges them into one server
// and one account entry that list every source that knows them. Sources
// rank by precedence: a domain.SourceManual source (a login added in
// Greenlight) first, then the provider's other sources in the order Sources
// returns them. The highest-ranked source that knows an account hands out its
// token, and the highest-ranked source that knows a server decides its URLs
// and capabilities.
//
// # Shared dependencies of the API clients
//
// Every Client gets a Deps value from the Registry, which owns exactly one,
// so all clients share it. Deps carries the shared HTTP client built by
// internal/fetch (the per-host request scheduler, so every client of one
// host, whatever the account, shares one concurrency and rate budget; the
// rate-limit tracking and backoff; and the conditional HTTP cache), the
// snapshot cache of normalised pull requests, and the clock. A client marks
// every request with its account (fetch.SetAccount), because the HTTP cache
// and the rate-limit tracking are per account.
package provider

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// Provider is implemented once per kind of forge.
type Provider interface {
	// Kind identifies the provider; it must be a valid domain.ProviderKind.
	Kind() domain.ProviderKind
	// Name is the display name, for example "GitHub".
	Name() string
	// Capabilities declares the forge's default capabilities. A server
	// whose source leaves its capabilities zero gets this set.
	Capabilities() domain.Capabilities
	// Sources are where the provider finds servers and accounts, for
	// example the gh CLI. Each source has a distinct kind. The registry
	// calls it once per discovery and when it is created.
	Sources() []Source
	// Client returns the API client for one account on one server. The
	// client only gets the server's URLs and capabilities, a token source
	// for the account and the shared dependencies, so it does not care which
	// source the account came from. It returns ErrNoClient while a provider
	// cannot fetch data yet.
	Client(server domain.Server, account domain.Account, tokens TokenSource, deps Deps) (Client, error)
}

// Source discovers servers and their accounts and hands out the accounts'
// tokens on demand. Implementations must be safe for concurrent use and must
// never put a token into a problem, an error or a log.
type Source interface {
	// Kind identifies the source within its provider.
	Kind() domain.SourceKind
	// Discover returns every server the source knows with at least one
	// usable account, and the problems that kept other servers or accounts
	// from being listed. One broken server never hides the others. A server
	// may leave its Capabilities zero to get the provider's default set. The
	// registry fills in the servers' and accounts' Provider and Sources,
	// merges them with other sources' and sorts them.
	Discover(ctx context.Context) ([]domain.Server, []domain.Problem)
	// Token returns the account's token, fetching it on first use.
	Token(ctx context.Context, acc domain.Account) (string, error)
	// Forget drops a cached token, for example after the API rejected it.
	Forget(acc domain.Account)
}

// TokenSource hands a client the token of the account it was made for.
type TokenSource interface {
	// Token returns the current token, fetching it on first use.
	Token(ctx context.Context) (string, error)
	// Forget drops the cached token, so the next Token call fetches it
	// again. A client calls it when the forge rejects the token (HTTP 401).
	Forget()
}

// Deps are the dependencies every API client shares. The registry owns one
// and passes it to every Provider.Client call, with every field set.
type Deps struct {
	// HTTP is the shared HTTP client from internal/fetch: per-host
	// scheduling, rate-limit tracking and backoff, retries and the
	// conditional HTTP cache. The rules for every client that uses it:
	//
	//   - Every request carries its account (fetch.SetAccount), or it is not
	//     cached and its rate limits are not kept apart from other accounts'.
	//   - Clients authenticate with "Authorization: Bearer <token>", GitLab's
	//     clients included (GitLab accepts it as well as PRIVATE-TOKEN). The
	//     client drops every credential header on a redirect to another host,
	//     but Authorization is also the header Go itself protects.
	//   - A refresh the user asked for marks its requests with
	//     fetch.Revalidate. Without it, a response the forge marked fresh
	//     (GitHub's max-age=60) answers from the cache for up to a minute
	//     without asking the forge, so the refresh would show nothing new.
	//   - A GraphQL query sent as POST is retried only when its context is
	//     marked with fetch.WithIdempotent.
	HTTP *http.Client
	// Cache is the snapshot cache: the normalised pull requests per repo
	// and account, the last successful sync per repo and the repos'
	// .gitattributes, so dashboards render from it at once and change
	// detection only refetches what changed.
	Cache SnapshotCache
	// Clock is the clock for sync times; tests pass a fake one.
	Clock clockwork.Clock
}

// SnapshotCache is the cache of normalised forge data, kept in the store's
// cache tables (*store.Store implements it). Repos are given with the
// account that reads them (RepoRef.Account), except for the .gitattributes,
// which do not depend on the account.
type SnapshotCache interface {
	// CachedPullRequests returns the stored pull requests of a repo.
	CachedPullRequests(ctx context.Context, repo domain.RepoRef) ([]store.CachedPullRequest, error)
	// CachedPullRequestVersions returns each stored pull request's update
	// time and head commit by number, for change detection.
	CachedPullRequestVersions(ctx context.Context, repo domain.RepoRef) (map[int]store.PullRequestVersion, error)
	// SaveCachedPullRequests stores pull requests, replacing older
	// snapshots of the same numbers.
	SaveCachedPullRequests(ctx context.Context, repo domain.RepoRef, prs []domain.PullRequest, fetchedAt time.Time) error
	// PruneCachedPullRequests drops the stored pull requests whose number
	// is not in open.
	PruneCachedPullRequests(ctx context.Context, repo domain.RepoRef, open []int) error
	// RepoSyncedAt returns the last successful sync of a repo.
	RepoSyncedAt(ctx context.Context, repo domain.RepoRef) (time.Time, bool, error)
	// MarkRepoSynced records a successful sync of a repo.
	MarkRepoSynced(ctx context.Context, repo domain.RepoRef, at time.Time) error
	// CachedGitAttributes returns a repo's stored .gitattributes with the
	// default branch's head commit it was read at.
	CachedGitAttributes(ctx context.Context, repo domain.RepoRef) (store.GitAttributes, bool, error)
	// SaveGitAttributes stores a repo's .gitattributes.
	SaveGitAttributes(ctx context.Context, repo domain.RepoRef, ga store.GitAttributes) error
}

// NoCache is a SnapshotCache that stores nothing, for a registry without a
// database (tests, or a database that could not be opened).
type NoCache struct{}

func (NoCache) CachedPullRequests(context.Context, domain.RepoRef) ([]store.CachedPullRequest, error) {
	return []store.CachedPullRequest{}, nil
}
func (NoCache) CachedPullRequestVersions(context.Context, domain.RepoRef) (map[int]store.PullRequestVersion, error) {
	return map[int]store.PullRequestVersion{}, nil
}
func (NoCache) SaveCachedPullRequests(context.Context, domain.RepoRef, []domain.PullRequest, time.Time) error {
	return nil
}
func (NoCache) PruneCachedPullRequests(context.Context, domain.RepoRef, []int) error { return nil }
func (NoCache) RepoSyncedAt(context.Context, domain.RepoRef) (time.Time, bool, error) {
	return time.Time{}, false, nil
}
func (NoCache) MarkRepoSynced(context.Context, domain.RepoRef, time.Time) error { return nil }
func (NoCache) CachedGitAttributes(context.Context, domain.RepoRef) (store.GitAttributes, bool, error) {
	return store.GitAttributes{}, false, nil
}
func (NoCache) SaveGitAttributes(context.Context, domain.RepoRef, store.GitAttributes) error {
	return nil
}

// WithDefaults fills the fields left zero: http.DefaultClient, NoCache and
// the real clock.
func (d Deps) WithDefaults() Deps {
	if d.HTTP == nil {
		d.HTTP = http.DefaultClient
	}
	if d.Cache == nil {
		d.Cache = NoCache{}
	}
	if d.Clock == nil {
		d.Clock = clockwork.NewRealClock()
	}
	return d
}

// PRFile is one changed file of a pull request.
type PRFile struct {
	PR   domain.PRRef
	Path string
}

// MarkFailure is a file the forge did not mark as viewed.
type MarkFailure struct {
	PRFile
	Err error
}

// ViewedMarker is implemented by the clients of a server that declares
// domain.Capabilities.MarkViewed.
type ViewedMarker interface {
	// MarkViewed marks the files as viewed on the forge for the client's
	// account, several per request, and returns those it could not mark.
	// After each request it calls progress with how many files it has
	// handled so far, failed ones included. It does not change the snapshot
	// cache; call ViewedStates afterwards.
	MarkViewed(ctx context.Context, files []PRFile, progress func(done int)) []MarkFailure
}

// Client reads one forge through one account.
type Client interface {
	// SearchRepos finds repos the account can read, for the repo picker.
	SearchRepos(ctx context.Context, query string) ([]domain.Repo, error)
	// ReviewItems returns the open pull requests of the repos, grouped into
	// single pull requests and stacks (GroupStacks), fetched in bulk across
	// the repos. It detects changes cheaply against the snapshot cache, only
	// fetches the details of what changed, and stores the result in the
	// cache. When some repos fail, it still returns the items of the others,
	// plus the failed repos' cached items, and an error joining one
	// *RepoError per failed repo. Mark ctx with WithManualRefresh for a
	// refresh the user asked for.
	ReviewItems(ctx context.Context, repos []domain.RepoRef) ([]domain.ReviewItem, error)
	// ViewedStates fetches only the files of the given pull requests with
	// their "Viewed" state, batched into as few requests as possible, keyed by
	// PullRequest.ID. It exists because ticking "Viewed" does not change a
	// pull request's update time, so change detection never refetches it; the
	// "Reviewing" dashboards call this light fetch on manual refresh and when
	// the window regains focus. It also updates the files in the cached
	// snapshots, so the next ReviewItems call returns the new states.
	ViewedStates(ctx context.Context, prs []domain.PRRef) (map[string][]domain.ChangedFile, error)
	// GeneratedPatterns returns the linguist-generated lines of the repo's
	// root .gitattributes on its default branch, in file order, parsed with
	// core.LinguistGenerated. The core service matches them with
	// core.GeneratedMatcher, separately from the ignore globs.
	GeneratedPatterns(ctx context.Context, repo domain.RepoRef) ([]domain.GeneratedPattern, error)
}

// ErrNoClient is returned by Provider.Client while the provider cannot fetch
// data yet.
var ErrNoClient = errors.New("this provider cannot fetch data yet")
