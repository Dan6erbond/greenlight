package main

import (
	"context"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/core"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// detailClientFake adds the optional detail interfaces to a fakeClient.
type detailClientFake struct {
	*fakeClient
	since domain.FileRange
}

func (c *detailClientFake) FilesSinceReview(context.Context, domain.RepoRef, domain.PullRequest) (domain.FileRange, error) {
	return c.since, nil
}

func TestFilesFollowTheDashboardsCategories(t *testing.T) {
	f := newDashboardFixture(t)
	fake := &fakeClient{items: map[string][]domain.ReviewItem{"acme/app": {pr(1, file("main.go", 10), file("e2e/x.ts", 7), file("gen/a.go", 3))}}}
	fake.items["acme/app"][0].PRs[0].URL = "https://github.com/acme/app/pull/1"
	f.gh["me"] = fake
	d, err := f.b.settings.CreateDashboard(f.ctx, store.DashboardInput{Name: "Work", Mode: domain.ModeReviewing,
		Repos:      []store.PinnedRepo{pin("github", "github.com", "me", "acme/app")},
		Categories: []store.Category{{Name: "E2E", Color: "pink", Globs: []string{"e2e/"}, CountsAsProgress: true}}})
	if err != nil {
		t.Fatal(err)
	}
	f.sync(t, d.ID, false)
	ref := repoRefOf(appRepo, "me")
	if err := f.b.dashboards.cache.SaveGitAttributes(f.ctx, ref, store.GitAttributes{HeadSHA: "h", Content: "gen/** linguist-generated\n", FetchedAt: dashT0}); err != nil {
		t.Fatal(err)
	}
	calls := fake.calls

	res, err := f.b.dashboards.GetPullRequestFiles(f.ctx, PullRequestKey{DashboardID: d.ID, Repo: appRepo, Number: 1})
	if err != nil || len(res.Files) != 3 {
		t.Fatalf("files = %+v, %v", res, err)
	}
	if v := res.Files[0]; v.URL != "https://github.com/acme/app/pull/1#main.go" || v.Considered != "" {
		t.Errorf("main.go = %+v", v)
	}
	if v := res.Files[1]; v.Considered != core.ConsideredCategory || v.Category == nil || v.Category.Name != "E2E" {
		t.Errorf("e2e/x.ts = %+v", v)
	}
	if v := res.Files[2]; !v.Ignored {
		t.Errorf("gen/a.go = %+v, want it ignored as generated", v)
	}
	// The repo page does not know the dashboard's category.
	res, err = f.b.dashboards.GetPullRequestFiles(f.ctx, PullRequestKey{Repo: appRepo, Number: 1})
	if err != nil || res.Files[1].Category != nil {
		t.Errorf("on the repo page: %+v, %v", res.Files, err)
	}
	if fake.calls != calls || fake.viewedCalls != 0 {
		t.Error("listing the files asked the forge")
	}
	if _, err := f.b.dashboards.GetPullRequestFiles(f.ctx, PullRequestKey{Repo: appRepo, Number: 9}); err == nil || !strings.Contains(err.Error(), "no longer open") {
		t.Errorf("a closed pull request: err = %v", err)
	}
}

func TestFilesSinceReviewKeepTheirState(t *testing.T) {
	f := newDashboardFixture(t)
	viewed := file("b.go", 40)
	viewed.Viewed = true
	fake := &fakeClient{items: map[string][]domain.ReviewItem{"acme/app": {pr(1, file("a.go", 10), viewed, file("c.go", 3))}}}
	f.gh["me"] = fake
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	f.sync(t, d.ID, false)
	key := PullRequestKey{DashboardID: d.ID, Repo: appRepo, Number: 1}

	// A forge that cannot compare says so.
	if _, err := f.b.dashboards.GetFilesSinceReview(f.ctx, key); err == nil {
		t.Error("want an error from a client without the comparison")
	}
	f.details = &detailClientFake{fakeClient: fake, since: domain.FileRange{Truncated: true, Files: []domain.RangeFile{
		{Path: "b.go", Additions: 2, Deletions: 1}, {Path: "c.go", Additions: 3, WholeFile: true},
	}}}
	res, err := f.b.dashboards.GetFilesSinceReview(f.ctx, key)
	if err != nil || len(res.Files) != 2 || !res.Truncated {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if v := res.Files[0]; !v.Viewed || v.Additions != 2 || v.Deletions != 1 {
		t.Errorf("b.go = %+v, want the range's lines and its viewed state", v)
	}
	if len(res.WholeFiles) != 1 || res.WholeFiles[0] != "c.go" {
		t.Errorf("whole files = %v", res.WholeFiles)
	}
}

func (c *detailClientFake) Author(context.Context, domain.RepoRef, domain.PullRequest) (domain.Person, error) {
	return domain.Person{Name: "Alice"}, nil
}

func (c *detailClientFake) RepoInfo(context.Context, domain.RepoRef, domain.PullRequest) (domain.RepoInfo, error) {
	return domain.RepoInfo{DefaultBranch: "main"}, nil
}

func (c *detailClientFake) Branches(context.Context, domain.RepoRef, domain.PullRequest) (domain.BranchInfo, error) {
	return domain.BranchInfo{}, nil
}

func TestCardsCountFromTheCache(t *testing.T) {
	f := newDashboardFixture(t)
	mine, other := pr(1, file("a.go", 1)), pr(2, file("b.go", 1))
	other.PRs[0].Author = "someone-else"
	third := pr(3, file("c.go", 1))
	fake := &fakeClient{items: map[string][]domain.ReviewItem{"acme/app": {mine, other, third}}}
	f.gh["me"] = fake
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	f.sync(t, d.ID, false)
	f.details = &detailClientFake{fakeClient: fake}
	key := PullRequestKey{DashboardID: d.ID, Repo: appRepo, Number: 1}
	if c, err := f.b.dashboards.GetAuthorCard(f.ctx, key); err != nil || c.Name != "Alice" || len(c.OpenPRs) != 2 {
		t.Errorf("author = %+v, %v", c, err)
	}
	if c, err := f.b.dashboards.GetRepoCard(f.ctx, key); err != nil || c.DefaultBranch != "main" || c.OpenPRs != 3 {
		t.Errorf("repo = %+v, %v", c, err)
	}
}
