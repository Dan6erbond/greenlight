package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"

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
// that must be fetched again. A snapshot that does not know which of its
// files are deleted is fetched again too. cached is keyed by number.
func Changed(listed []Listed, cached map[int]store.CachedPullRequest) (unchanged, changed []Listed) {
	for _, l := range listed {
		c, ok := cached[l.Number]
		if ok && c.PullRequest.UpdatedAt.UnixMilli() == l.UpdatedAt && c.PullRequest.HeadSHA == l.HeadSHA && !unknownDeletions(c.PullRequest) {
			unchanged = append(unchanged, l)
		} else {
			changed = append(changed, l)
		}
	}
	return unchanged, changed
}

// unknownDeletions reports whether a snapshot has a file that does not say
// whether it is deleted.
func unknownDeletions(pr domain.PullRequest) bool {
	return slices.ContainsFunc(pr.Files, func(f domain.ChangedFile) bool { return f.Deleted == nil })
}

type tokenGuardKey struct{}

// WithTokenGuard marks ctx as one sync, so that once the forge rejected the
// account's token twice (see RejectToken), the sync's other requests fail
// fast instead of each trying the rejected token again. A ctx that already
// carries a guard is returned as it is, so a caller that groups several
// client calls of one account into one sync (the dashboard service) shares a
// single guard with them and can ask TokenRejected afterwards.
func WithTokenGuard(ctx context.Context) context.Context {
	if _, ok := ctx.Value(tokenGuardKey{}).(*atomic.Bool); ok {
		return ctx
	}
	return context.WithValue(ctx, tokenGuardKey{}, new(atomic.Bool))
}

// RejectToken records in a ctx marked by WithTokenGuard that the forge
// rejected the account's token twice.
func RejectToken(ctx context.Context) {
	if g, ok := ctx.Value(tokenGuardKey{}).(*atomic.Bool); ok {
		g.Store(true)
	}
}

// TokenRejected reports whether RejectToken was called on ctx's sync.
func TokenRejected(ctx context.Context) bool {
	g, ok := ctx.Value(tokenGuardKey{}).(*atomic.Bool)
	return ok && g.Load()
}

// Unlisted returns the cached pull requests a listing did not reach, for a
// listing that failed part-way: they are shown from the cache rather than
// hidden.
func Unlisted(listed []Listed, cached map[int]store.CachedPullRequest) []domain.PullRequest {
	seen := make(map[int]bool, len(listed))
	for _, l := range listed {
		seen[l.Number] = true
	}
	var out []domain.PullRequest
	for n, cp := range cached {
		if !seen[n] {
			out = append(out, cp.PullRequest)
		}
	}
	return out
}
