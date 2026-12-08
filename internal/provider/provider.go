// Package provider defines how Greenlight reaches forges. A provider is one
// kind of forge (GitHub, GitLab; later perhaps Gitea or Forgejo). It has
// sources that discover the servers it can reach and the accounts on them,
// declares the capabilities of its forge, and hands out an API client per
// account. The core service, not the provider, applies modes, filters, ignore
// globs, sorting and totals, so providers stay thin and behave the same.
//
// Adding a provider means implementing Provider (and usually a Source and a
// Client) and registering it; the core service and the frontend adapt to its
// Capabilities and never switch on its kind.
package provider

import (
	"context"
	"errors"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// Provider is implemented once per kind of forge.
type Provider interface {
	// Kind identifies the provider; it must be a valid domain.ProviderKind.
	Kind() domain.ProviderKind
	// Name is the display name, for example "GitHub".
	Name() string
	// Capabilities declares what the forge can report.
	Capabilities() domain.Capabilities
	// Sources are where the provider finds servers and accounts, for
	// example the gh CLI. Each source has a distinct kind.
	Sources() []Source
	// Client returns the API client for one account on one server. The
	// client only gets the server's URLs and a way to fetch the account's
	// token, so it does not care which source the account came from. It
	// returns ErrNoClient while a provider cannot fetch data yet.
	Client(server domain.Server, account domain.Account, token TokenFunc) (Client, error)
}

// Source discovers servers and their accounts and hands out the accounts'
// tokens on demand. Implementations must be safe for concurrent use and must
// never put a token into a problem, an error or a log.
type Source interface {
	// Kind identifies the source within its provider.
	Kind() domain.SourceKind
	// Discover returns every server the source knows with at least one
	// usable account, and the problems that kept other servers or accounts
	// from being listed. One broken server never hides the others. The
	// registry fills in and sorts the servers' Provider, Source and Accounts.
	Discover(ctx context.Context) ([]domain.Server, []domain.Problem)
	// Token returns the account's token, fetching it on first use.
	Token(ctx context.Context, acc domain.Account) (string, error)
	// Forget drops a cached token, for example after the API rejected it.
	Forget(acc domain.Account)
}

// TokenFunc returns the current token of the account a client was made for.
type TokenFunc func(ctx context.Context) (string, error)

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
	// GeneratedPaths returns the ignore globs for the linguist-generated
	// paths of the repo's .gitattributes on its default branch, built with
	// core.GeneratedIgnoreGlobs.
	GeneratedPaths(ctx context.Context, repo domain.RepoRef) ([]string, error)
}

// ErrNoClient is returned by Provider.Client while the provider cannot fetch
// data yet.
var ErrNoClient = errors.New("this provider cannot fetch data yet")
