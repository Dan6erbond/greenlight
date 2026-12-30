package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// ViewedStates implements provider.Client. Pull requests are fetched by
// their GraphQL id (PRRef.ID), viewedBatch at a time with nodes(ids:), at
// about one point per batch; refs without an id are skipped. It then
// updates the files of the matching cached snapshots.
func (c *Client) ViewedStates(ctx context.Context, prs []domain.PRRef) (map[string][]domain.ChangedFile, error) {
	out := map[string][]domain.ChangedFile{}
	var ids []string
	for _, p := range prs {
		if p.ID != "" && !slices.Contains(ids, p.ID) {
			ids = append(ids, p.ID)
		}
	}
	var errs []error
	for batch := range slices.Chunk(ids, viewedBatch) {
		res, err := c.query(ctx, viewedQuery, map[string]any{"ids": batch})
		if err != nil {
			errs = append(errs, fmt.Errorf("fetching viewed files: %w", err))
			continue
		}
		var d struct {
			Nodes []*struct {
				ID    string     `json:"id"`
				Files *filesConn `json:"files"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(res.Data, &d); err != nil {
			errs = append(errs, fmt.Errorf("reading GitHub's GraphQL answer: %w", err))
			continue
		}
		for _, n := range d.Nodes {
			// A pull request that is gone or unreadable comes back null.
			if n == nil || n.ID == "" || n.Files == nil {
				continue
			}
			files := appendFiles([]domain.ChangedFile{}, n.Files.Nodes)
			if n.Files.PageInfo.HasNextPage {
				more, err := fetchPages[gqlFile](ctx, c, n.ID, "files", filesPage, "Files", filesFragment, n.Files.PageInfo.EndCursor)
				if err != nil {
					errs = append(errs, fmt.Errorf("fetching more viewed files: %w", err))
					continue
				}
				files = appendFiles(files, more)
			}
			out[n.ID] = files
		}
	}
	c.saveViewed(ctx, prs, out)
	return out, errors.Join(errs...)
}

// saveViewed writes fetched files into the cached snapshots of their repos,
// keeping each snapshot's update time, so change detection still sees it
// as current.
func (c *Client) saveViewed(ctx context.Context, prs []domain.PRRef, files map[string][]domain.ChangedFile) {
	repos := map[string]domain.RepoRef{}
	for _, p := range prs {
		if _, ok := files[p.ID]; ok {
			r := p.Repo
			if r.Account == "" {
				r.Account = c.account.Login
			}
			repos[r.Key()+"|"+r.Account] = r
		}
	}
	for _, repo := range repos {
		cached, err := c.deps.Cache.CachedPullRequests(ctx, repo)
		if err != nil {
			c.log.Warn("reading cached pull requests failed", "repo", repo.Key(), "error", err)
			continue
		}
		var save []domain.PullRequest
		for _, cp := range cached {
			f, ok := files[cp.PullRequest.ID]
			if !ok {
				continue
			}
			pr := cp.PullRequest
			pr.Files = f
			save = append(save, pr)
		}
		if len(save) == 0 {
			continue
		}
		if err := c.deps.Cache.SaveCachedPullRequests(ctx, repo, save, c.deps.Clock.Now()); err != nil {
			c.log.Warn("caching viewed files failed", "repo", repo.Key(), "error", err)
		}
	}
}

var _ provider.ViewedMarker = (*Client)(nil)

// MarkViewed implements provider.ViewedMarker with GitHub's markFileAsViewed
// mutation, markBatch files per request. Marking a file twice changes
// nothing, so the shared client may retry a request. When a request fails as
// a whole (GitHub is not reachable, rejects the token or Greenlight is
// holding back requests for the rate limit), the files not handled yet all
// fail with that error and nothing more is sent.
func (c *Client) MarkViewed(ctx context.Context, files []provider.PRFile, progress func(done int)) []provider.MarkFailure {
	var failed []provider.MarkFailure
	done := 0
	for batch := range slices.Chunk(files, markBatch) {
		vars := make(map[string]any, 2*len(batch))
		for i, f := range batch {
			vars["i"+strconv.Itoa(i)] = f.PR.ID
			vars["f"+strconv.Itoa(i)] = f.Path
		}
		var data map[string]json.RawMessage
		var msgs map[string]string
		res, err := c.query(ctx, markViewedMutation(len(batch)), vars)
		if err == nil {
			data, msgs, err = aliasData(res)
		}
		if err != nil {
			for _, f := range files[done:] {
				failed = append(failed, provider.MarkFailure{PRFile: f, Err: err})
			}
			return failed
		}
		for i, f := range batch {
			alias := "m" + strconv.Itoa(i)
			if raw := data[alias]; len(raw) == 0 || string(raw) == "null" {
				msg := msgs[alias]
				if msg == "" {
					msg = "GitHub did not say why"
				}
				failed = append(failed, provider.MarkFailure{PRFile: f, Err: errors.New(msg)})
			}
		}
		done += len(batch)
		progress(done)
	}
	return failed
}
