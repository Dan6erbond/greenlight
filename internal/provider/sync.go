package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/store"
)

type manualRefreshKey struct{}

// WithManualRefresh marks ctx as a refresh the user asked for (the refresh
// button or Ctrl+R). Clients then mark their cacheable requests with
// fetch.Revalidate, so a response the forge marked fresh is checked again
// (still with its ETag, so an unchanged list costs only a 304).
func WithManualRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, manualRefreshKey{}, true)
}

// ManualRefresh reports whether ctx was marked with WithManualRefresh.
func ManualRefresh(ctx context.Context) bool {
	on, _ := ctx.Value(manualRefreshKey{}).(bool)
	return on
}

// PrepareRequest applies the shared HTTP client's rules (see Deps.HTTP) to a
// request: the account, "Authorization: Bearer <token>" and, on a manual
// refresh, fetch.Revalidate.
func PrepareRequest(req *http.Request, acc domain.Account, token string) {
	fetch.SetAccount(req, acc)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ManualRefresh(req.Context()) {
		fetch.Revalidate(req)
	}
}

// ErrRepoNotFound means the forge did not find a repo through the account:
// it does not exist, moved, or the account lost access.
var ErrRepoNotFound = errors.New("the repo does not exist or this account cannot read it")

// RepoError is one repo's failure in a bulk fetch such as
// Client.ReviewItems. The fetch goes on for the other repos.
type RepoError struct {
	Repo domain.RepoRef
	Err  error
}

func (e *RepoError) Error() string { return fmt.Sprintf("%s: %v", e.Repo.Key(), e.Err) }
func (e *RepoError) Unwrap() error { return e.Err }

// Listed is one open pull request as a cheap list request reports it, for
// change detection against the snapshot cache.
type Listed struct {
	Number    int
	ID        string
	UpdatedAt int64 // Unix milliseconds
	HeadSHA   string
}

// Changed splits the listed open pull requests into those whose cached
// snapshot is still current (same update time and head commit) and those
// that must be fetched again. cached is keyed by number.
func Changed(listed []Listed, cached map[int]store.CachedPullRequest) (unchanged, changed []Listed) {
	for _, l := range listed {
		c, ok := cached[l.Number]
		if ok && c.PullRequest.UpdatedAt.UnixMilli() == l.UpdatedAt && c.PullRequest.HeadSHA == l.HeadSHA {
			unchanged = append(unchanged, l)
		} else {
			changed = append(changed, l)
		}
	}
	return unchanged, changed
}
