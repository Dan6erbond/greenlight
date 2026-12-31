package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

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

// askForge has the client of a pull request's account answer through T, one
// of the optional interfaces of internal/provider/details.go. A forge that
// does not implement it cannot answer, which the error says.
func askForge[T, R any](ctx context.Context, s *DashboardService, ref domain.RepoRef, call func(T) (R, error)) (R, error) {
	var none R
	c, err := s.registry.Client(ctx, ref.AccountRef())
	if err != nil {
		return none, errors.New(accountProblem(ref.AccountRef(), err))
	}
	client, ok := c.(T)
	if !ok {
		return none, fmt.Errorf("%s does not offer this", ref.Host)
	}
	r, err := call(client)
	if err != nil {
		return none, errors.New(sentence(err.Error()))
	}
	return r, nil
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
// last reviewed and the head, with the lines changed in between. On GitHub it
// costs one comparison; on GitLab the sync already made it.
func (s *DashboardService) GetFilesSinceReview(ctx context.Context, key PullRequestKey) (PullRequestFiles, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return PullRequestFiles{}, err
	}
	since, err := askForge(ctx, s, ref, func(c provider.RangeReader) (domain.FileRange, error) {
		return c.FilesSinceReview(ctx, ref, pr)
	})
	if err != nil {
		return PullRequestFiles{}, err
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

// GetApprovalRules returns the approval rules behind the pull request's
// approvals, with one request.
func (s *DashboardService) GetApprovalRules(ctx context.Context, key PullRequestKey) (domain.ApprovalRules, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return domain.ApprovalRules{}, err
	}
	return askForge(ctx, s, ref, func(c provider.ApprovalRuleReader) (domain.ApprovalRules, error) {
		return c.ApprovalRules(ctx, ref, pr)
	})
}

// GetChecks returns the runs and jobs behind the pull request's check
// status, with one request.
func (s *DashboardService) GetChecks(ctx context.Context, key PullRequestKey) (domain.CheckRuns, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return domain.CheckRuns{}, err
	}
	return askForge(ctx, s, ref, func(c provider.CheckReader) (domain.CheckRuns, error) {
		return c.Checks(ctx, ref, pr)
	})
}

// GetDiscussions returns the pull request's review threads with their
// comments, usually with one request.
func (s *DashboardService) GetDiscussions(ctx context.Context, key PullRequestKey) ([]domain.Discussion, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return nil, err
	}
	return askForge(ctx, s, ref, func(c provider.DiscussionReader) ([]domain.Discussion, error) {
		return c.Discussions(ctx, ref, pr)
	})
}

// AuthorCard is the hover card on a pull request's author.
type AuthorCard struct {
	domain.Person
	// OpenPRs are the titles of their open pull requests in the repo.
	OpenPRs []string `json:"openPrs"`
}

// GetAuthorCard returns the author's name and avatar, with one request, and
// their open pull requests in the repo from the cache.
func (s *DashboardService) GetAuthorCard(ctx context.Context, key PullRequestKey) (AuthorCard, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return AuthorCard{}, err
	}
	person, err := askForge(ctx, s, ref, func(c provider.CardReader) (domain.Person, error) {
		return c.Author(ctx, ref, pr)
	})
	if err != nil {
		return AuthorCard{}, err
	}
	cached, err := s.cache.CachedPullRequests(ctx, ref)
	if err != nil {
		return AuthorCard{}, err
	}
	card := AuthorCard{Person: person, OpenPRs: []string{}}
	for _, cp := range cached {
		if strings.EqualFold(cp.PullRequest.Author, pr.Author) {
			card.OpenPRs = append(card.OpenPRs, fmt.Sprintf("#%d %s", cp.PullRequest.Number, cp.PullRequest.Title))
		}
	}
	return card, nil
}

// RepoCard is the hover card on a repo.
type RepoCard struct {
	domain.RepoInfo
	OpenPRs int `json:"openPrs"`
}

// GetRepoCard returns the repo's description and default branch, with one
// request, and its number of open pull requests from the cache.
func (s *DashboardService) GetRepoCard(ctx context.Context, key PullRequestKey) (RepoCard, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return RepoCard{}, err
	}
	info, err := askForge(ctx, s, ref, func(c provider.CardReader) (domain.RepoInfo, error) {
		return c.RepoInfo(ctx, ref, pr)
	})
	if err != nil {
		return RepoCard{}, err
	}
	cached, err := s.cache.CachedPullRequests(ctx, ref)
	return RepoCard{RepoInfo: info, OpenPRs: len(cached)}, err
}

// GetBranches returns the latest commits of the pull request's branches and
// how far apart they are, with one or two requests.
func (s *DashboardService) GetBranches(ctx context.Context, key PullRequestKey) (domain.BranchInfo, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return domain.BranchInfo{}, err
	}
	return askForge(ctx, s, ref, func(c provider.CardReader) (domain.BranchInfo, error) {
		return c.Branches(ctx, ref, pr)
	})
}

// GetActivity returns what happened lately on the pull request, with its
// labels and milestone, with one request.
func (s *DashboardService) GetActivity(ctx context.Context, key PullRequestKey) (domain.Activity, error) {
	ref, pr, err := s.cachedPR(ctx, key)
	if err != nil {
		return domain.Activity{}, err
	}
	return askForge(ctx, s, ref, func(c provider.ActivityReader) (domain.Activity, error) {
		return c.Activity(ctx, ref, pr)
	})
}
