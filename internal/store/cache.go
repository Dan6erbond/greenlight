package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// Size limits of the cache. An entry above its limit is not stored (and an
// older entry under the same key is dropped), so one huge response or pull
// request cannot bloat the database; it is simply fetched again next time.
const (
	// MaxHTTPCacheResponseBytes caps one stored HTTP response, headers and
	// body together.
	MaxHTTPCacheResponseBytes = 4 << 20
	// MaxSnapshotBytes caps one pull request's JSON snapshot.
	MaxSnapshotBytes = 8 << 20
	// MaxGitAttributesBytes caps one stored .gitattributes file.
	MaxGitAttributesBytes = 1 << 20
)

// HTTPCacheEntry is one stored HTTP response of the conditional transport.
type HTTPCacheEntry struct {
	// Key is built by the transport from the account, the method and the
	// URL.
	Key          string
	ETag         string
	LastModified string
	Status       int
	// Response is the whole response (status line, headers and body) as the
	// caching library serialises it.
	Response  []byte
	FetchedAt time.Time
}

// HTTPCacheEntry returns the stored response under key; ok is false when
// there is none.
func (s *Store) HTTPCacheEntry(ctx context.Context, key string) (_ HTTPCacheEntry, ok bool, _ error) {
	var row db.HttpCache
	err := s.readTx(ctx, func(q *db.Queries) (err error) {
		row, err = q.GetHTTPCache(ctx, key)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return HTTPCacheEntry{}, false, nil
	}
	if err != nil {
		return HTTPCacheEntry{}, false, fmt.Errorf("reading the HTTP cache: %w", err)
	}
	return HTTPCacheEntry{
		Key:          row.CacheKey,
		ETag:         row.Etag,
		LastModified: row.LastModified,
		Status:       int(row.Status),
		Response:     row.Response,
		FetchedAt:    time.UnixMilli(row.FetchedAt),
	}, true, nil
}

// SaveHTTPCacheEntry stores a response under its key, replacing any older
// one. A response above MaxHTTPCacheResponseBytes is not stored and drops
// the older one instead.
func (s *Store) SaveHTTPCacheEntry(ctx context.Context, e HTTPCacheEntry) error {
	if e.Key == "" {
		return errors.New("saving to the HTTP cache: the key is empty")
	}
	if len(e.Response) > MaxHTTPCacheResponseBytes {
		return s.DeleteHTTPCacheEntry(ctx, e.Key)
	}
	err := s.q.UpsertHTTPCache(ctx, db.UpsertHTTPCacheParams{
		CacheKey:     e.Key,
		Etag:         e.ETag,
		LastModified: e.LastModified,
		Status:       int64(e.Status),
		Response:     e.Response,
		FetchedAt:    e.FetchedAt.UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("saving to the HTTP cache: %w", err)
	}
	return nil
}

// DeleteHTTPCacheEntry drops the response stored under key, if any.
func (s *Store) DeleteHTTPCacheEntry(ctx context.Context, key string) error {
	if err := s.q.DeleteHTTPCache(ctx, key); err != nil {
		return fmt.Errorf("deleting from the HTTP cache: %w", err)
	}
	return nil
}

// PruneHTTPCache drops the responses neither stored nor revalidated since
// before, for example URLs of repos no dashboard pins any more, and returns
// how many it dropped.
func (s *Store) PruneHTTPCache(ctx context.Context, before time.Time) (int64, error) {
	n, err := s.q.DeleteHTTPCacheBefore(ctx, before.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("pruning the HTTP cache: %w", err)
	}
	return n, nil
}

// CachedPullRequest is one pull request from the snapshot cache.
type CachedPullRequest struct {
	PullRequest domain.PullRequest
	FetchedAt   time.Time
}

// PullRequestVersion is what change detection compares: a cached pull
// request's update time and head commit.
type PullRequestVersion struct {
	UpdatedAt time.Time
	HeadSHA   string
}

// cacheRepo is a repo's normalised cache key.
type cacheRepo struct {
	kind, host, account, path string
}

func newCacheRepo(repo domain.RepoRef, needAccount bool) (cacheRepo, error) {
	r := cacheRepo{
		kind:    normalizeKind(string(repo.Provider)),
		host:    strings.TrimSpace(repo.Host),
		account: strings.TrimSpace(repo.Account),
		path:    strings.Trim(strings.TrimSpace(repo.FullPath), "/"),
	}
	if r.kind == "" || r.host == "" || r.path == "" || (needAccount && r.account == "") {
		return cacheRepo{}, fmt.Errorf("the cache needs a repo with provider, host, path and account, got %q", repo.Key())
	}
	return r, nil
}

// CachedPullRequests returns the snapshots of a repo as read through its
// account (repo.Account), by number.
func (s *Store) CachedPullRequests(ctx context.Context, repo domain.RepoRef) ([]CachedPullRequest, error) {
	r, err := newCacheRepo(repo, true)
	if err != nil {
		return nil, err
	}
	var rows []db.ListPullRequestSnapshotsRow
	err = s.readTx(ctx, func(q *db.Queries) (err error) {
		rows, err = q.ListPullRequestSnapshots(ctx, db.ListPullRequestSnapshotsParams{
			ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path,
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading the cached pull requests of %s: %w", repo.Key(), err)
	}
	out := make([]CachedPullRequest, 0, len(rows))
	for _, row := range rows {
		var pr domain.PullRequest
		// A snapshot that no longer decodes (written by another version) is
		// skipped; the next sync fetches the pull request again.
		if json.Unmarshal(row.Data, &pr) != nil {
			continue
		}
		out = append(out, CachedPullRequest{PullRequest: pr, FetchedAt: time.UnixMilli(row.FetchedAt)})
	}
	return out, nil
}

// CachedPullRequestVersions returns the update time and head commit of each
// cached pull request of a repo, by number, without decoding the snapshots.
func (s *Store) CachedPullRequestVersions(ctx context.Context, repo domain.RepoRef) (map[int]PullRequestVersion, error) {
	r, err := newCacheRepo(repo, true)
	if err != nil {
		return nil, err
	}
	var rows []db.ListPullRequestVersionsRow
	err = s.readTx(ctx, func(q *db.Queries) (err error) {
		rows, err = q.ListPullRequestVersions(ctx, db.ListPullRequestVersionsParams{
			ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path,
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading the cached pull requests of %s: %w", repo.Key(), err)
	}
	out := make(map[int]PullRequestVersion, len(rows))
	for _, row := range rows {
		out[int(row.Number)] = PullRequestVersion{UpdatedAt: time.UnixMilli(row.UpdatedAt), HeadSHA: row.HeadSha}
	}
	return out, nil
}

// SaveCachedPullRequests stores snapshots of a repo's pull requests as read
// through its account, replacing older snapshots of the same numbers, in one
// transaction. A pull request whose JSON is above MaxSnapshotBytes is not
// stored, and its older snapshot is dropped.
func (s *Store) SaveCachedPullRequests(ctx context.Context, repo domain.RepoRef, prs []domain.PullRequest, fetchedAt time.Time) error {
	r, err := newCacheRepo(repo, true)
	if err != nil {
		return err
	}
	err = s.tx(ctx, func(q *db.Queries) error {
		for _, pr := range prs {
			if pr.Number <= 0 {
				return fmt.Errorf("pull request %q has no number", pr.ID)
			}
			data, err := json.Marshal(pr)
			if err != nil {
				return fmt.Errorf("encoding pull request %d: %w", pr.Number, err)
			}
			if len(data) > MaxSnapshotBytes {
				if err := q.DeletePullRequestSnapshot(ctx, db.DeletePullRequestSnapshotParams{
					ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path, Number: int64(pr.Number),
				}); err != nil {
					return err
				}
				continue
			}
			if err := q.UpsertPullRequestSnapshot(ctx, db.UpsertPullRequestSnapshotParams{
				ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path,
				Number:    int64(pr.Number),
				UpdatedAt: pr.UpdatedAt.UnixMilli(),
				HeadSha:   pr.HeadSHA,
				Data:      data,
				FetchedAt: fetchedAt.UnixMilli(),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("caching the pull requests of %s: %w", repo.Key(), err)
	}
	return nil
}

// PruneCachedPullRequests drops the snapshots of a repo (through its
// account) whose number is not in open, for example pull requests that were
// merged or closed since the last sync.
func (s *Store) PruneCachedPullRequests(ctx context.Context, repo domain.RepoRef, open []int) error {
	r, err := newCacheRepo(repo, true)
	if err != nil {
		return err
	}
	keep := make(map[int64]bool, len(open))
	for _, n := range open {
		keep[int64(n)] = true
	}
	err = s.tx(ctx, func(q *db.Queries) error {
		rows, err := q.ListPullRequestVersions(ctx, db.ListPullRequestVersionsParams{
			ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path,
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if keep[row.Number] {
				continue
			}
			if err := q.DeletePullRequestSnapshot(ctx, db.DeletePullRequestSnapshotParams{
				ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path, Number: row.Number,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("pruning the cached pull requests of %s: %w", repo.Key(), err)
	}
	return nil
}

// RepoSyncedAt returns when a repo was last synced successfully through its
// account; ok is false when it never was (or the cache was cleared).
func (s *Store) RepoSyncedAt(ctx context.Context, repo domain.RepoRef) (_ time.Time, ok bool, _ error) {
	r, err := newCacheRepo(repo, true)
	if err != nil {
		return time.Time{}, false, err
	}
	var at int64
	err = s.readTx(ctx, func(q *db.Queries) (err error) {
		at, err = q.GetRepoSync(ctx, db.GetRepoSyncParams{
			ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path,
		})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("reading the last sync of %s: %w", repo.Key(), err)
	}
	return time.UnixMilli(at), true, nil
}

// MarkRepoSynced records a successful sync of a repo through its account.
func (s *Store) MarkRepoSynced(ctx context.Context, repo domain.RepoRef, at time.Time) error {
	r, err := newCacheRepo(repo, true)
	if err != nil {
		return err
	}
	if err := s.q.UpsertRepoSync(ctx, db.UpsertRepoSyncParams{
		ProviderKind: r.kind, ServerHost: r.host, AccountLogin: r.account, RepoFullPath: r.path,
		SyncedAt: at.UnixMilli(),
	}); err != nil {
		return fmt.Errorf("recording the sync of %s: %w", repo.Key(), err)
	}
	return nil
}

// GitAttributes is a repo's cached root .gitattributes on its default
// branch, with the branch's head commit it was read at.
type GitAttributes struct {
	HeadSHA   string
	Content   string
	FetchedAt time.Time
}

// CachedGitAttributes returns a repo's cached .gitattributes; the account in
// repo is ignored. ok is false when none is cached.
func (s *Store) CachedGitAttributes(ctx context.Context, repo domain.RepoRef) (_ GitAttributes, ok bool, _ error) {
	r, err := newCacheRepo(repo, false)
	if err != nil {
		return GitAttributes{}, false, err
	}
	var row db.GetRepoGitAttributesRow
	err = s.readTx(ctx, func(q *db.Queries) (err error) {
		row, err = q.GetRepoGitAttributes(ctx, db.GetRepoGitAttributesParams{
			ProviderKind: r.kind, ServerHost: r.host, RepoFullPath: r.path,
		})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return GitAttributes{}, false, nil
	}
	if err != nil {
		return GitAttributes{}, false, fmt.Errorf("reading the cached .gitattributes of %s: %w", repo.Key(), err)
	}
	return GitAttributes{HeadSHA: row.HeadSha, Content: row.Content, FetchedAt: time.UnixMilli(row.FetchedAt)}, true, nil
}

// SaveGitAttributes caches a repo's .gitattributes (an empty content for a
// repo without one) with the head commit it was read at. Content above
// MaxGitAttributesBytes is refused.
func (s *Store) SaveGitAttributes(ctx context.Context, repo domain.RepoRef, ga GitAttributes) error {
	r, err := newCacheRepo(repo, false)
	if err != nil {
		return err
	}
	if ga.HeadSHA == "" {
		return fmt.Errorf("caching the .gitattributes of %s: the head commit is empty", repo.Key())
	}
	if len(ga.Content) > MaxGitAttributesBytes {
		return fmt.Errorf("caching the .gitattributes of %s: it is larger than %d KB", repo.Key(), MaxGitAttributesBytes>>10)
	}
	if err := s.q.UpsertRepoGitAttributes(ctx, db.UpsertRepoGitAttributesParams{
		ProviderKind: r.kind, ServerHost: r.host, RepoFullPath: r.path,
		HeadSha: ga.HeadSHA, Content: ga.Content, FetchedAt: ga.FetchedAt.UnixMilli(),
	}); err != nil {
		return fmt.Errorf("caching the .gitattributes of %s: %w", repo.Key(), err)
	}
	return nil
}

// ClearAccountCache drops everything cached for one account, in one
// transaction, for when the account is removed: its stored HTTP responses
// and its pull request snapshots and sync times. httpCacheKeySuffix is how
// the HTTP transport ends the cache keys of the account's requests
// (fetch.CacheKeySuffix); the store does not build HTTP cache keys itself.
// The repos' .gitattributes do not depend on the account and are kept.
func (s *Store) ClearAccountCache(ctx context.Context, acc domain.Account, httpCacheKeySuffix string) error {
	kind := normalizeKind(string(acc.Provider))
	host, login := strings.TrimSpace(acc.Host), strings.TrimSpace(acc.Login)
	if kind == "" || host == "" || login == "" || httpCacheKeySuffix == "" {
		return fmt.Errorf("clearing the cache of an account needs its provider, host, login and HTTP cache key suffix, got %q", acc.Key())
	}
	err := s.tx(ctx, func(q *db.Queries) error {
		if _, err := q.DeleteHTTPCacheWithKeySuffix(ctx, httpCacheKeySuffix); err != nil {
			return err
		}
		return errors.Join(
			q.DeleteAccountPullRequestSnapshots(ctx, db.DeleteAccountPullRequestSnapshotsParams{ProviderKind: kind, ServerHost: host, AccountLogin: login}),
			q.DeleteAccountRepoSyncs(ctx, db.DeleteAccountRepoSyncsParams{ProviderKind: kind, ServerHost: host, AccountLogin: login}),
		)
	})
	if err != nil {
		return fmt.Errorf("clearing the cache of %s: %w", acc.Key(), err)
	}
	return nil
}

// ClearCache empties every cache table in one transaction and leaves the
// settings untouched.
func (s *Store) ClearCache(ctx context.Context) error {
	err := s.tx(ctx, func(q *db.Queries) error {
		return errors.Join(
			q.DeleteAllHTTPCache(ctx),
			q.DeleteAllPullRequestSnapshots(ctx),
			q.DeleteAllRepoSyncs(ctx),
			q.DeleteAllRepoGitAttributes(ctx),
		)
	})
	if err != nil {
		return fmt.Errorf("clearing the cache: %w", err)
	}
	return nil
}
