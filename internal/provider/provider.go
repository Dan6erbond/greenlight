// Package provider defines the interface the GitHub and GitLab providers
// implement. A provider resolves accounts, repos and pull requests; the core
// service, not the provider, applies modes, filters, ignore globs, sorting and
// totals, so both providers stay thin and behave the same.
package provider

import (
	"context"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// Provider is implemented once per forge.
type Provider interface {
	// Kind says which forge the provider talks to.
	Kind() domain.ProviderKind
	// Accounts lists the accounts this provider can use.
	Accounts(ctx context.Context) ([]domain.Account, error)
	// SearchRepos finds repos the account can read, for the repo picker.
	SearchRepos(ctx context.Context, acc domain.Account, query string) ([]domain.Repo, error)
	// ReviewItems returns the open pull requests of the repos, grouped into
	// single pull requests and stacks, fetched in bulk across the repos.
	ReviewItems(ctx context.Context, acc domain.Account, repos []domain.RepoRef) ([]domain.ReviewItem, error)
	// ViewedStates fetches only the files of the given pull requests with
	// their "Viewed" state, batched into as few requests as possible, keyed by
	// PullRequest.ID. It exists because ticking "Viewed" does not change a
	// pull request's updatedAt, so change detection never refetches it; the
	// "Reviewing" dashboards call this light fetch on manual refresh and when
	// the window regains focus. On GitLab the state is inferred from the diff
	// versions, as for ReviewItems.
	ViewedStates(ctx context.Context, acc domain.Account, prs []domain.PRRef) (map[string][]domain.ChangedFile, error)
	// GeneratedPaths returns the linguist-generated globs from the repo's
	// .gitattributes on its default branch.
	GeneratedPaths(ctx context.Context, acc domain.Account, repo domain.RepoRef) ([]string, error)
}
