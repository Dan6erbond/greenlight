package store

import (
	"context"
	"errors"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestSidebarReposMergesPinnedAndDirectRepos(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	d, err := s.CreateDashboard(ctx, sampleDashboard())
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateDashboard(ctx, DashboardInput{Name: "Other", Mode: domain.ModeMyPRs, Repos: []PinnedRepo{
		{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "work", RepoFullPath: "octo/hello"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Added directly: one repo no dashboard pins, and one that a dashboard
	// pins too (in other casing), read through another account.
	if _, err := s.AddSidebarRepo(ctx, PinnedRepo{ProviderKind: "GitHub", ServerHost: "github.com", AccountLogin: "me", RepoFullPath: " /acme/zeta/ "}); err != nil {
		t.Fatal(err)
	}
	added, err := s.AddSidebarRepo(ctx, PinnedRepo{ProviderKind: "gitlab", ServerHost: "GIT.example.com", AccountLogin: "other", RepoFullPath: "Group/Sub/Project"})
	if err != nil {
		t.Fatal(err)
	}
	if !added.Direct || len(added.Dashboards) != 1 || added.Repo.AccountLogin != "other" {
		t.Fatalf("added = %+v; want direct, pinned by one dashboard, read through the account it was added with", added)
	}

	got, err := s.SidebarRepos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		path, account string
		direct        bool
		dashboards    int
	}
	want := []row{
		{"acme/zeta", "me", true, 0},
		{"Group/Sub/Project", "other", true, 1},
		{"Octo/Hello", "octocat", false, 2},
	}
	if len(got) != len(want) {
		t.Fatalf("SidebarRepos = %+v", got)
	}
	for i, w := range want {
		g := got[i]
		if g.Repo.RepoFullPath != w.path || g.Repo.AccountLogin != w.account || g.Direct != w.direct || len(g.Dashboards) != w.dashboards {
			t.Errorf("entry %d = %+v; want %+v", i, g, w)
		}
	}
	if ds := got[2].Dashboards; len(ds) != 2 || ds[0].ID != d.ID || ds[1].ID != other.ID || ds[1].Name != "Other" {
		t.Errorf("the dashboards pinning Octo/Hello = %+v; want both in sidebar order", ds)
	}

	one, err := s.SidebarRepo(ctx, RepoKey{ProviderKind: "github", ServerHost: "GitHub.com", RepoFullPath: "octo/HELLO"})
	if err != nil || one.Repo.RepoFullPath != "Octo/Hello" {
		t.Fatalf("SidebarRepo = %+v, %v", one, err)
	}
	if _, err := s.SidebarRepo(ctx, RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "nobody/here"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SidebarRepo of an unknown repo: error = %v, want ErrNotFound", err)
	}
}

func TestRemoveSidebarRepoKeepsPinnedRepos(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if _, err := s.CreateDashboard(ctx, sampleDashboard()); err != nil {
		t.Fatal(err)
	}
	pinned := RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "Octo/Hello"}
	direct := PinnedRepo{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "me", RepoFullPath: "acme/app"}
	for _, r := range []PinnedRepo{direct, {ProviderKind: "github", ServerHost: "github.com", AccountLogin: "me", RepoFullPath: "Octo/Hello"}} {
		if _, err := s.AddSidebarRepo(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	// Adding again only changes the account.
	if r, err := s.AddSidebarRepo(ctx, PinnedRepo{ProviderKind: "github", ServerHost: "github.com", AccountLogin: "work", RepoFullPath: "ACME/app"}); err != nil || r.Repo.AccountLogin != "work" {
		t.Fatalf("AddSidebarRepo again = %+v, %v", r, err)
	}

	if err := s.RemoveSidebarRepo(ctx, RepoKey{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "acme/APP"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveSidebarRepo(ctx, pinned); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveSidebarRepo(ctx, pinned); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removing a repo that was not added directly: error = %v, want ErrNotFound", err)
	}
	got, err := s.SidebarRepos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Repo.RepoFullPath != "group/sub/project" || got[1].Repo.RepoFullPath != "Octo/Hello" || got[1].Direct {
		t.Fatalf("SidebarRepos = %+v; want only the pinned repos, none of them direct", got)
	}

	_, err = s.AddSidebarRepo(ctx, PinnedRepo{ProviderKind: "github", ServerHost: "github.com", RepoFullPath: "a/b"})
	mustValidation(t, err, "without provider, server, account or path")
}

func TestRepoViewDefaultsAndModeSwitch(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	key := RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: "group/app"}

	v, err := s.RepoView(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if v.Mode != domain.ModeReviewing || v.Filter != domain.FilterNeedsMyReview || v.Sort != domain.SortQuickWins || v.ShowDrafts {
		t.Fatalf("default view = %+v", v)
	}

	// A filter alone keeps the rest.
	if v, err = s.SaveRepoView(ctx, key, RepoViewInput{Filter: domain.FilterAllOpen}); err != nil || v.Filter != domain.FilterAllOpen || v.Mode != domain.ModeReviewing {
		t.Fatalf("SaveRepoView(filter) = %+v, %v", v, err)
	}
	show := true
	if v, err = s.SaveRepoView(ctx, key, RepoViewInput{ShowDrafts: &show}); err != nil || !v.ShowDrafts {
		t.Fatalf("SaveRepoView(drafts) = %+v, %v", v, err)
	}
	// A mode not used yet opens with its own defaults.
	if v, err = s.SaveRepoView(ctx, key, RepoViewInput{Mode: domain.ModeMyPRs}); err != nil {
		t.Fatal(err)
	}
	if v.Sort != domain.SortNeedsMyAction || !v.ShowDrafts || v.Filter != domain.FilterNeedsMyReview {
		t.Fatalf("after switching to My PRs: %+v", v)
	}
	hide := false
	if v, err = s.SaveRepoView(ctx, key, RepoViewInput{Sort: domain.SortNewest, ShowDrafts: &hide}); err != nil || v.Sort != domain.SortNewest || v.ShowDrafts {
		t.Fatalf("SaveRepoView(sort, drafts) = %+v, %v", v, err)
	}
	// Stored, and read back in any casing.
	if again, err := s.RepoView(ctx, RepoKey{ProviderKind: "GitLab", ServerHost: "GIT.example.com", RepoFullPath: "Group/App"}); err != nil || again.Sort != domain.SortNewest || again.Mode != domain.ModeMyPRs {
		t.Fatalf("RepoView = %+v, %v", again, err)
	}

	// Each mode comes back with the filter, sort and drafts it was left with.
	if v, err = s.SaveRepoView(ctx, key, RepoViewInput{Mode: domain.ModeReviewing}); err != nil || v.Filter != domain.FilterAllOpen || v.Sort != domain.SortQuickWins || !v.ShowDrafts {
		t.Fatalf("back in Reviewing: %+v, %v", v, err)
	}
	if v, err = s.SaveRepoView(ctx, key, RepoViewInput{Mode: domain.ModeMyPRs}); err != nil || v.Filter != domain.FilterNeedsMyReview || v.Sort != domain.SortNewest || v.ShowDrafts {
		t.Fatalf("back in My PRs: %+v, %v", v, err)
	}

	_, err = s.SaveRepoView(ctx, key, RepoViewInput{Sort: domain.SortQuickWins})
	mustValidation(t, err, "cannot sort")
	_, err = s.SaveRepoView(ctx, key, RepoViewInput{Mode: "weird"})
	mustValidation(t, err, "unknown mode")
}
