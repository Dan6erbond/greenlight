package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store"
)

func TestMarkFilesViewedMarksWhatCountsAsViewed(t *testing.T) {
	f := newDashboardFixture(t)
	deleted := true
	f.gh["me"] = &fakeClient{
		items: map[string][]domain.ReviewItem{"acme/app": {
			pr(1, file("main.go", 10), file("a_test.go", 20), file("docs/a.md", 5), file("gone.txt", 4)),
			pr(2, file("b_test.go", 8), domain.ChangedFile{Path: "old.go", Deletions: 30, Deleted: &deleted}, file("e2e/x.ts", 7)),
			pr(3, file("c_test.go", 1)),
		}},
		refuse: []string{"docs/a.md"},
	}
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	in := store.DashboardInput{Name: d.Name, Mode: d.Mode, Repos: d.Repos,
		Categories: []store.Category{{Name: "E2E", Color: "pink", Globs: []string{"e2e/"}, CountsAsProgress: true}}}
	if _, err := f.b.settings.UpdateDashboard(f.ctx, d.ID, in); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.settings.SaveRepoSettings(f.ctx, store.RepoSettings{RepoKey: appRepo, IgnoreGlobs: []string{"docs/"}}); err != nil {
		t.Fatal(err)
	}
	_, view := f.sync(t, d.ID, false)
	// The buttons' counts are the files that get marked.
	counts := map[int]int{}
	for _, it := range view.View.Items {
		if !it.Repo.Capabilities.MarkViewed {
			t.Error("the view lacks the capability")
		}
		counts[it.PRs[0].Number] = it.Review.MarkableFiles
	}
	if counts[1] != 2 || counts[2] != 3 || counts[3] != 1 {
		t.Errorf("markable files = %v", counts)
	}

	res, err := f.b.dashboards.MarkFilesViewed(f.ctx, MarkViewedRequest{ID: "r1", DashboardID: d.ID, Repo: appRepo, Numbers: []int{1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	marked := slices.Sorted(slices.Values(f.gh["me"].marked))
	if want := []string{"#1 a_test.go", "#2 b_test.go", "#2 e2e/x.ts", "#2 old.go"}; !slices.Equal(marked, want) {
		t.Errorf("marked %q, want %q", marked, want)
	}
	if res.Marked != 4 || res.RefreshProblem != "" || len(res.Failures) != 1 ||
		res.Failures[0] != (MarkViewedFailure{Number: 1, Path: "docs/a.md", Message: "No such file."}) {
		t.Errorf("result = %+v", res)
	}
	if want := (MarkViewedProgress{ID: "r1", Done: 5, Total: 5}); len(f.marking) != 1 || f.marking[0] != want {
		t.Errorf("progress = %+v", f.marking)
	}
	// The view is up to date without a sync: only the refused file is left.
	after, err := f.b.dashboards.DashboardFromCache(f.ctx, d.ID, DashboardViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range after.View.Items {
		if want := map[int]int{1: 1, 2: 0, 3: 1}[it.PRs[0].Number]; it.Review.MarkableFiles != want {
			t.Errorf("#%d has %d markable files afterwards, want %d", it.PRs[0].Number, it.Review.MarkableFiles, want)
		}
	}
}

func TestMarkFilesViewedOnARepoPageLeavesDashboardCategoriesOut(t *testing.T) {
	f := newDashboardFixture(t)
	f.gh["me"] = &fakeClient{items: map[string][]domain.ReviewItem{"acme/app": {pr(1, file("a_test.go", 20), file("e2e/x.ts", 7))}}}
	d, err := f.b.settings.CreateDashboard(f.ctx, store.DashboardInput{Name: "Work", Mode: domain.ModeReviewing,
		Repos:      []store.PinnedRepo{pin("github", "github.com", "me", "acme/app")},
		Categories: []store.Category{{Name: "E2E", Color: "pink", Globs: []string{"e2e/"}, CountsAsProgress: true}}})
	if err != nil {
		t.Fatal(err)
	}
	f.sync(t, d.ID, false)
	res, err := f.b.dashboards.MarkFilesViewed(f.ctx, MarkViewedRequest{Repo: appRepo, Numbers: []int{1}})
	if err != nil || res.Marked != 1 || !slices.Equal(f.gh["me"].marked, []string{"#1 a_test.go"}) {
		t.Errorf("result = %+v, %v, marked %q", res, err, f.gh["me"].marked)
	}
}

func TestMarkFilesViewedNeedsTheCapability(t *testing.T) {
	f := newDashboardFixture(t)
	f.gl["me"] = &fakeClient{items: map[string][]domain.ReviewItem{"group/tool": {pr(7, file("a_test.go", 3))}}}
	d := f.dashboard(t, domain.ModeReviewing, pin("gitlab", "gitlab.example.com", "me", "group/tool"))
	f.sync(t, d.ID, false)
	_, err := f.b.dashboards.MarkFilesViewed(f.ctx, MarkViewedRequest{DashboardID: d.ID, Numbers: []int{7},
		Repo: store.RepoKey{ProviderKind: "gitlab", ServerHost: "gitlab.example.com", RepoFullPath: "group/tool"}})
	if err == nil || !strings.Contains(err.Error(), "cannot be marked as viewed") || len(f.gl["me"].marked) != 0 {
		t.Errorf("err = %v, marked %q", err, f.gl["me"].marked)
	}
}

func TestMarkFilesViewedReadsTheFilesFirst(t *testing.T) {
	f := newDashboardFixture(t)
	deleted := true
	fake := &fakeClient{items: map[string][]domain.ReviewItem{"acme/app": {
		pr(1, file("a_test.go", 20), domain.ChangedFile{Path: "old.go", Deletions: 30, Deleted: &deleted}),
	}}}
	f.gh["me"] = fake
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	f.sync(t, d.ID, false)
	req := MarkViewedRequest{DashboardID: d.ID, Repo: appRepo, Numbers: []int{1}}

	// Without the current files nothing is marked.
	fake.viewedErr = errors.New("GitHub is not reachable")
	if _, err := f.b.dashboards.MarkFilesViewed(f.ctx, req); err == nil || len(fake.marked) != 0 {
		t.Errorf("err = %v, marked %q", err, fake.marked)
	}
	fake.viewedErr = nil

	// The author restored the deleted file after the sync, with changes.
	fake.viewed = map[string][]domain.ChangedFile{"PR_1": {file("a_test.go", 20), file("old.go", 5)}}
	res, err := f.b.dashboards.MarkFilesViewed(f.ctx, req)
	if err != nil || res.Marked != 1 || !slices.Equal(fake.marked, []string{"#1 a_test.go"}) {
		t.Errorf("result = %+v, %v, marked %q; the restored file must stay unviewed", res, err, fake.marked)
	}
}

func TestMarkFilesViewedReadsAgainAfterAFailedRequest(t *testing.T) {
	f := newDashboardFixture(t)
	fake := &fakeClient{items: map[string][]domain.ReviewItem{"acme/app": {pr(1, file("a_test.go", 20))}}, lose: true}
	f.gh["me"] = fake
	d := f.dashboard(t, domain.ModeReviewing, pin("github", "github.com", "me", "acme/app"))
	f.sync(t, d.ID, false)
	res, err := f.b.dashboards.MarkFilesViewed(f.ctx, MarkViewedRequest{DashboardID: d.ID, Repo: appRepo, Numbers: []int{1}})
	if err != nil || res.Marked != 1 || len(res.Failures) != 0 {
		t.Errorf("result = %+v, %v; the forge did mark the file", res, err)
	}
	after, err := f.b.dashboards.DashboardFromCache(f.ctx, d.ID, DashboardViewOptions{})
	if err != nil || after.View.Items[0].Review.ViewedFiles != 1 {
		t.Errorf("view = %+v, %v", after.View.Items, err)
	}
}
