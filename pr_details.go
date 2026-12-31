package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Dan6erbond/greenlight/internal/core"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// The methods in this file answer the popovers and sheets on a pull request.
// They start from its cached snapshot and ask the forge only for what the
// snapshot lacks, when the popover or sheet opens.

// PullRequestKey names a pull request as a dashboard or repo page shows it.
type PullRequestKey struct {
	// DashboardID is the dashboard that shows it, whose file categories
	// apply; 0 on a repo page.
	DashboardID int64         `json:"dashboardId"`
	Repo        store.RepoKey `json:"repo"`
	Number      int           `json:"number"`
}

// PullRequestFiles are changed files of a pull request.
type PullRequestFiles struct {
	Files []core.FileView `json:"files"`
	// Truncated is true when the forge listed only the first files.
	Truncated bool `json:"truncated"`
	// WholeFiles are the paths whose lines are those of the whole pull
	// request, because the forge left their diff since the review out.
	WholeFiles []string `json:"wholeFiles"`
}

// shownRepo returns the repo, with the account that reads it, as the
// dashboard or repo page (dashboardID 0) shows it.
func (s *DashboardService) shownRepo(ctx context.Context, dashboardID int64, repo store.RepoKey) (domain.RepoRef, error) {
	target := repoTarget(repo)
	if dashboardID != 0 {
		target = dashboardTarget(dashboardID)
	}
	_, repos, err := s.targetRepos(ctx, target)
	if err != nil {
		return domain.RepoRef{}, err
	}
	key := repoRefOf(repo, "").Key()
	i := slices.IndexFunc(repos, func(r repoData) bool { return r.ref.Key() == key })
	if i < 0 {
		return domain.RepoRef{}, fmt.Errorf("the dashboard does not pin %s any more", repo.RepoFullPath)
	}
	return repos[i].ref, nil
}

// cachedPR returns the pull request's snapshot and its repo.
func (s *DashboardService) cachedPR(ctx context.Context, key PullRequestKey) (domain.RepoRef, domain.PullRequest, error) {
	ref, err := s.shownRepo(ctx, key.DashboardID, key.Repo)
	if err != nil {
		return domain.RepoRef{}, domain.PullRequest{}, err
	}
	cached, err := s.cache.CachedPullRequests(ctx, ref)
	if err != nil {
		return domain.RepoRef{}, domain.PullRequest{}, err
	}
	for _, cp := range cached {
		if cp.PullRequest.Number == key.Number {
			return ref, cp.PullRequest, nil
		}
	}
	return domain.RepoRef{}, domain.PullRequest{}, fmt.Errorf("pull request #%d is no longer open", key.Number)
}

// detailClient returns the client of the repo's account as T, one of the
// optional interfaces of internal/provider/details.go. ok is false when the
// forge cannot answer it.
func detailClient[T any](ctx context.Context, s *DashboardService, ref domain.RepoRef) (client T, ok bool, err error) {
	c, err := s.registry.Client(ctx, ref.AccountRef())
	if err != nil {
		return client, false, errors.New(accountProblem(ref.AccountRef(), err))
	}
	client, ok = c.(T)
	return client, ok, nil
}

// GetPullRequestFiles returns the pull request's changed files from the
// cache, without asking the forge.
func (s *DashboardService) GetPullRequestFiles(ctx context.Context, key PullRequestKey) (PullRequestFiles, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return PullRequestFiles{}, err
	}
	views, err := s.fileViews(ctx, key, ref, pr.URL, pr.Files)
	return PullRequestFiles{Files: views, WholeFiles: []string{}}, err
}

// GetFilesSinceReview returns the files that changed between the commit you
// last reviewed and the head, with the lines changed in between. It costs
// one comparison.
func (s *DashboardService) GetFilesSinceReview(ctx context.Context, key PullRequestKey) (PullRequestFiles, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return PullRequestFiles{}, err
	}
	client, ok, err := detailClient[provider.RangeReader](ctx, s, ref)
	if err != nil {
		return PullRequestFiles{}, err
	}
	if !ok {
		return PullRequestFiles{}, fmt.Errorf("%s does not list the changes since a review", ref.Host)
	}
	since, err := client.FilesSinceReview(ctx, ref, pr)
	if err != nil {
		return PullRequestFiles{}, errors.New(sentence(err.Error()))
	}
	out := PullRequestFiles{Truncated: since.Truncated, WholeFiles: []string{}}
	own := make(map[string]domain.ChangedFile, len(pr.Files))
	for _, f := range pr.Files {
		own[f.Path] = f
	}
	files := make([]domain.ChangedFile, 0, len(since.Files))
	for _, r := range since.Files {
		f := own[r.Path]
		f.Path, f.Additions, f.Deletions = r.Path, r.Additions, r.Deletions
		files = append(files, f)
		if r.WholeFile {
			out.WholeFiles = append(out.WholeFiles, r.Path)
		}
	}
	out.Files, err = s.fileViews(ctx, key, ref, pr.URL, files)
	return out, err
}

// fileViews describes files by the repo's rules and the shown dashboard's
// categories, with links into the pull request's diff.
func (s *DashboardService) fileViews(ctx context.Context, key PullRequestKey, ref domain.RepoRef, prURL string, files []domain.ChangedFile) ([]core.FileView, error) {
	rules, err := s.fileRules(ctx, key.DashboardID, ref)
	if err != nil {
		return nil, err
	}
	views := rules.FileViews(files)
	if l := s.links(ctx, ref); l != nil {
		for i := range views {
			views[i].URL = l.DiffFile(prURL, views[i].Path)
		}
	}
	return views, nil
}

// fileRules returns the rules that decide how the repo's files count on the
// dashboard (0 on a repo page).
func (s *DashboardService) fileRules(ctx context.Context, dashboardID int64, ref domain.RepoRef) (core.FileRules, error) {
	app, err := s.settings.GetAppSettings(ctx)
	if err != nil {
		return core.FileRules{}, err
	}
	var categories []store.Category
	if dashboardID != 0 {
		d, err := s.settings.GetDashboard(ctx, dashboardID)
		if err != nil {
			return core.FileRules{}, err
		}
		categories = d.Categories
	}
	in, err := s.repoInput(ctx, app, repoData{ref: ref, generated: s.cachedGenerated(ctx, ref)})
	if err != nil {
		return core.FileRules{}, err
	}
	return in.FileRules(store.CoreCategories(app.Categories), store.CoreCategories(categories)), nil
}
