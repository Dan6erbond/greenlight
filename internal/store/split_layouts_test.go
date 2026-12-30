package store

import (
	"context"
	"reflect"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestSplitLayouts(t *testing.T) {
	s, dir := openTemp(t)
	ctx := context.Background()
	dashboard := func(name string, repos ...PinnedRepo) Page {
		t.Helper()
		d, err := s.CreateDashboard(ctx, DashboardInput{Name: name, Mode: domain.ModeReviewing, Repos: repos})
		if err != nil {
			t.Fatal(err)
		}
		return Page{DashboardID: d.ID}
	}
	repo := func(path string) Page {
		return Page{Repo: &RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: path}}
	}
	pin := func(path string) PinnedRepo {
		return PinnedRepo{ProviderKind: "gitlab", ServerHost: "git.example.com", AccountLogin: "me", RepoFullPath: path}
	}
	want := func(main Page, panes ...SplitPane) {
		t.Helper()
		got, err := s.SplitLayout(ctx, main)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(panes) || len(got) > 0 && !reflect.DeepEqual(got, panes) {
			t.Fatalf("SplitLayout = %+v; want %+v", got, panes)
		}
	}
	save := func(main Page, panes ...SplitPane) {
		t.Helper()
		if err := s.SaveSplitLayout(ctx, main, panes); err != nil {
			t.Fatal(err)
		}
	}

	a, b := dashboard("A"), dashboard("B", pin("group/pinned"))
	pinned, direct := repo("group/pinned"), repo("group/direct")
	if _, err := s.AddSidebarRepo(ctx, pin("group/direct")); err != nil {
		t.Fatal(err)
	}
	want(a)
	full := []SplitPane{{b, 20}, {a, 40}, {pinned, 15.5}, {direct, 24.5}}
	save(a, full...)
	save(direct, SplitPane{direct, 50}, SplitPane{a, 50})

	// The layouts survive a restart, and a repo page is found in any casing.
	s.Close()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	want(a, full...)
	want(repo("Group/Direct"), SplitPane{direct, 50}, SplitPane{a, 50})
	want(b)

	mustValidation(t, s.SaveSplitLayout(ctx, a, []SplitPane{{b, 1}}), "exactly once")
	mustValidation(t, s.SaveSplitLayout(ctx, a, []SplitPane{{a, 1}, {direct, 1}, {repo("GROUP/direct"), 1}}), "exactly once")

	// Unpinning keeps a repo that is still pinned elsewhere, and drops one
	// that nothing lists any more.
	c := dashboard("C", pin("group/pinned"))
	update := func(p Page, repos ...PinnedRepo) {
		t.Helper()
		if _, err := s.UpdateDashboard(ctx, p.DashboardID, DashboardInput{Name: "x", Mode: domain.ModeReviewing, Repos: repos}); err != nil {
			t.Fatal(err)
		}
	}
	update(b)
	want(a, full...)
	update(c)
	want(a, SplitPane{b, 20}, SplitPane{a, 40}, SplitPane{direct, 24.5})

	if err := s.RemoveSidebarRepo(ctx, *direct.Repo); err != nil {
		t.Fatal(err)
	}
	want(a, SplitPane{b, 20}, SplitPane{a, 40})
	want(direct)

	if err := s.DeleteDashboard(ctx, b.DashboardID); err != nil {
		t.Fatal(err)
	}
	want(a, SplitPane{a, 40})
}
