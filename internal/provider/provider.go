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
// so all clients share it. Deps carries the shared HTTP client today. The
// GitHub and GitLab client batches add two more fields to Deps rather than
// new parameters: a per-host request scheduler (so every client of one host,
// whatever the account, shares one rate limit and concurrency budget) and the
// response cache. Neither exists yet.
package provider

import (
	"context"
	"errors"
	"net/http"

	"github.com/Dan6erbond/greenlight/internal/domain"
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
// and passes it to every Provider.Client call; see the package comment for
// the fields the client batches will add.
type Deps struct {
	// HTTP is the shared HTTP client. It is never nil when the registry
	// passes it on.
	HTTP *http.Client
}

// Client reads one forge through one account.
type Client interface {
	// SearchRepos finds repos the account can read, for the repo picker.
	SearchRepos(ctx context.Context, query string) ([]domain.Repo, error)
	// ReviewItems returns the open pull requests of the repos, grouped into
	// single pull requests and stacks, fetched in bulk across the repos.
	ReviewItems(ctx context.Context, repos []domain.RepoRef) ([]domain.ReviewItem, error)
	// ViewedStates fetches only the files of the given pull requests with
	// their "Viewed" state, batched into as few requests as possible, keyed by
	// PullRequest.ID. It exists because ticking "Viewed" does not change a
	// pull request's update time, so change detection never refetches it; the
	// "Reviewing" dashboards call this light fetch on manual refresh and when
	// the window regains focus.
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
