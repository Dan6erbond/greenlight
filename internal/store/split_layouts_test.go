package store

import (
	"context"
	"reflect"
	"slices"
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

	// Unpinning keeps a repo that is still pinned elsewhere, and hides one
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

	// Another change while they are hidden keeps their places, and listing
	// them again (as "Undo" does) brings back their panes and their own split.
	save(a, SplitPane{a, 60}, SplitPane{b, 40})
	want(a, SplitPane{a, 60}, SplitPane{b, 40})
	if _, err := s.AddSidebarRepo(ctx, pin("group/direct")); err != nil {
		t.Fatal(err)
	}
	want(a, SplitPane{a, 60}, SplitPane{b, 40}, SplitPane{direct, 24.5})
	want(direct, SplitPane{direct, 50}, SplitPane{a, 50})
	update(c, pin("group/pinned"))
	want(a, SplitPane{a, 60}, SplitPane{b, 40}, SplitPane{pinned, 15.5}, SplitPane{direct, 24.5})

	// A closed pane stays closed.
	save(a, SplitPane{a, 60}, SplitPane{b, 40})
	want(a, SplitPane{a, 60}, SplitPane{b, 40})

	if err := s.DeleteDashboard(ctx, b.DashboardID); err != nil {
		t.Fatal(err)
	}
	want(a, SplitPane{a, 60})
}

func TestImportKeepsSplitLayouts(t *testing.T) {
	s, _ := openTemp(t)
	defer s.Close()
	ctx := context.Background()
	var pages []Page
	for _, name := range []string{"A", "B", "C"} {
		d, err := s.CreateDashboard(ctx, DashboardInput{Name: name, Mode: domain.ModeReviewing})
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, Page{DashboardID: d.ID})
	}
	for _, path := range []string{"group/kept", "group/gone"} {
		r := PinnedRepo{ProviderKind: "gitlab", ServerHost: "git.example.com", AccountLogin: "me", RepoFullPath: path}
		if _, err := s.AddSidebarRepo(ctx, r); err != nil {
			t.Fatal(err)
		}
		pages = append(pages, Page{Repo: &RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: path}})
	}
	a, b, c, kept, gone := pages[0], pages[1], pages[2], pages[3], pages[4]
	for _, panes := range [][]SplitPane{
		{{a, 40}, {gone, 10}, {c, 10}, {kept, 20}, {b, 20}},
		{{kept, 70}, {b, 30}},
		{{gone, 50}, {a, 50}},
	} {
		if err := s.SaveSplitLayout(ctx, panes[0].Page, panes); err != nil {
			t.Fatal(err)
		}
	}

	snap, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap.Dashboards = snap.Dashboards[:2]
	snap.SidebarRepos = slices.DeleteFunc(snap.SidebarRepos, func(r PinnedRepo) bool { return r.RepoFullPath == "group/gone" })
	if _, err := s.Import(ctx, snap); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		main Page
		want []SplitPane
	}{
		{a, []SplitPane{{a, 40}, {kept, 20}, {b, 20}}},
		{kept, []SplitPane{{kept, 70}, {b, 30}}},
		{gone, []SplitPane{}},
	} {
		got, err := s.SplitLayout(ctx, tc.main)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("after the import, SplitLayout(%s) = %+v; want %+v", tc.main.key(), got, tc.want)
		}
	}
}
