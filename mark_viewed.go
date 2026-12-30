package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// MarkViewedRequest names the pull requests whose files that count as viewed
// without being so are marked as viewed on the forge.
type MarkViewedRequest struct {
	// ID is chosen by the caller and comes back in the progress events.
	ID string `json:"id"`
	// DashboardID is the dashboard that shows the pull requests, whose file
	// categories apply; 0 on a repo page.
	DashboardID int64         `json:"dashboardId"`
	Repo        store.RepoKey `json:"repo"`
	// Numbers are the pull requests: one, or those of a stack.
	Numbers []int `json:"numbers"`
}

// MarkViewedProgress says how many files of a request are handled so far.
type MarkViewedProgress struct {
	ID    string `json:"id"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// MarkViewedFailure is a file the forge did not mark as viewed.
type MarkViewedFailure struct {
	Number  int    `json:"number"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// MarkViewedResult is the outcome of a MarkViewedRequest.
type MarkViewedResult struct {
	Marked   int                 `json:"marked"`
	Failures []MarkViewedFailure `json:"failures"`
	// RefreshProblem says why the pull requests could not be read again
	// afterwards; empty when they were. An automatic sync does not catch up,
	// because a "Viewed" tick does not change a pull request's update time;
	// a manual refresh or the next RefreshViewed does.
	RefreshProblem string `json:"refreshProblem"`
}

// MarkFilesViewed marks the files of the given pull requests that
// core.FileRules.ConsideredViewed lists as viewed on the forge. It reads the
// files from the forge first, because the author may have changed them since
// the last sync (a restored file no longer counts as viewed), and again
// afterwards, so the view can be rebuilt from the cache.
// Files the forge refuses are in the result, not an error. Only servers with
// domain.Capabilities.MarkViewed can do this. It holds the repo's lock, so no
// sync overwrites the new states with older ones.
func (s *DashboardService) MarkFilesViewed(ctx context.Context, req MarkViewedRequest) (MarkViewedResult, error) {
	target := repoTarget(req.Repo)
	var categories []store.Category
	if req.DashboardID != 0 {
		target = dashboardTarget(req.DashboardID)
		d, err := s.settings.GetDashboard(ctx, req.DashboardID)
		if err != nil {
			return MarkViewedResult{}, err
		}
		categories = d.Categories
	}
	_, repos, err := s.targetRepos(ctx, target)
	if err != nil {
		return MarkViewedResult{}, err
	}
	key := repoRefOf(req.Repo, "").Key()
	i := slices.IndexFunc(repos, func(r repoData) bool { return r.ref.Key() == key })
	if i < 0 {
		return MarkViewedResult{}, fmt.Errorf("the dashboard does not pin %s any more", req.Repo.RepoFullPath)
	}
	ref := repos[i].ref
	client, err := s.registry.Client(ctx, ref.AccountRef())
	if err != nil {
		return MarkViewedResult{}, errors.New(accountProblem(ref.AccountRef(), err))
	}
	marker, ok := client.(provider.ViewedMarker)
	if !ok || !s.capabilities(ctx, ref).MarkViewed {
		return MarkViewedResult{}, fmt.Errorf("files on %s cannot be marked as viewed from Greenlight", ref.Host)
	}
	app, err := s.settings.GetAppSettings(ctx)
	if err != nil {
		return MarkViewedResult{}, err
	}

	ctx = provider.WithTokenGuard(ctx)
	unlock := s.lockRepos([]domain.RepoRef{ref})
	defer unlock()
	in, err := s.repoInput(ctx, app, s.cachedRepo(ctx, ref))
	if err != nil {
		return MarkViewedResult{}, err
	}
	rules := in.FileRules(store.CoreCategories(app.Categories), store.CoreCategories(categories))
	var prs []domain.PRRef
	for _, item := range in.Items {
		for _, pr := range item.PRs {
			if slices.Contains(req.Numbers, pr.Number) {
				prs = append(prs, domain.PRRef{Repo: ref, Number: pr.Number, ID: pr.ID})
			}
		}
	}
	current, err := client.ViewedStates(ctx, prs)
	if err != nil {
		return MarkViewedResult{}, fmt.Errorf("nothing was marked, because the files could not be read first: %w", err)
	}
	var files []provider.PRFile
	for _, p := range prs {
		fresh, ok := current[p.ID]
		if !ok {
			return MarkViewedResult{}, fmt.Errorf("nothing was marked, because %s no longer returns pull request #%d", ref.Host, p.Number)
		}
		for _, c := range rules.ConsideredViewed(fresh) {
			files = append(files, provider.PRFile{PR: p, Path: c.File.Path})
		}
	}
	res := MarkViewedResult{Failures: []MarkViewedFailure{}}
	if len(files) == 0 {
		return res, nil
	}
	failed := marker.MarkViewed(ctx, files, func(done int) {
		s.events.Marking(MarkViewedProgress{ID: req.ID, Done: done, Total: len(files)})
	})
	// Read the files again even when every request failed: one that timed
	// out may have marked its files all the same.
	after, err := client.ViewedStates(ctx, prs)
	if err != nil {
		s.log.Warn("reading the files again after marking them as viewed failed", "repo", key, "error", err)
		res.RefreshProblem = sentence(err.Error())
	}
	failed = slices.DeleteFunc(failed, func(f provider.MarkFailure) bool {
		return slices.ContainsFunc(after[f.PR.ID], func(c domain.ChangedFile) bool { return c.Path == f.Path && c.Viewed })
	})
	for _, f := range failed {
		res.Failures = append(res.Failures, MarkViewedFailure{Number: f.PR.Number, Path: f.Path, Message: sentence(f.Err.Error())})
	}
	res.Marked = len(files) - len(failed)
	return res, nil
}
