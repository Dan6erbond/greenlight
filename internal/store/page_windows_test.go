package store

import (
	"context"
	"reflect"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestPageWindows(t *testing.T) {
	s, _ := openTemp(t)
	defer s.Close()
	ctx := context.Background()
	dashboard := func(name string) Page {
		t.Helper()
		d, err := s.CreateDashboard(ctx, DashboardInput{Name: name, Mode: domain.ModeReviewing})
		if err != nil {
			t.Fatal(err)
		}
		return Page{DashboardID: d.ID}
	}
	save := func(w PageWindow) int64 {
		t.Helper()
		id, err := s.SavePageWindow(ctx, w)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	want := func(ws ...PageWindow) {
		t.Helper()
		if got, err := s.RestorePageWindows(ctx); err != nil || !reflect.DeepEqual(got, ws) {
			t.Fatalf("RestorePageWindows = %+v, %v; want %+v", got, err, ws)
		}
	}
	a, b := dashboard("A"), dashboard("B")
	first := PageWindow{Page: a, Bounds: WindowBounds{X: -1500, Y: 40, Width: 900, Height: 700}, Maximised: true}
	first.ID = save(first)
	second := PageWindow{Page: b}
	second.ID = save(second)
	want(first, second)

	// Both windows end up on the same page.
	second.Page = a
	save(second)
	want(first, second)

	// The windows of a deleted dashboard are forgotten, and their ids are not
	// given to another window. One that goes to another page is back.
	if err := s.DeleteDashboard(ctx, a.DashboardID); err != nil {
		t.Fatal(err)
	}
	want()
	if _, err := s.SavePageWindow(ctx, first); err == nil {
		t.Fatal("saved a window on a deleted dashboard")
	}
	if id := save(PageWindow{Page: b}); id <= second.ID {
		t.Fatalf("the new window got id %d after window %d", id, second.ID)
	} else if err := s.RemovePageWindow(ctx, id); err != nil {
		t.Fatal(err)
	}
	first.Page = b
	save(first)
	want(first)

	// A window of a repo that left the sidebar is forgotten for good.
	repo := PinnedRepo{ProviderKind: "gitlab", ServerHost: "git.example.com", AccountLogin: "me", RepoFullPath: "group/app"}
	key := RepoKey{ProviderKind: repo.ProviderKind, ServerHost: repo.ServerHost, RepoFullPath: repo.RepoFullPath}
	add := func() {
		t.Helper()
		if _, err := s.AddSidebarRepo(ctx, repo); err != nil {
			t.Fatal(err)
		}
	}
	add()
	third := PageWindow{Page: Page{Repo: &key}}
	third.ID = save(third)
	want(first, third)
	if err := s.RemoveSidebarRepo(ctx, key); err != nil {
		t.Fatal(err)
	}
	want(first)
	add()
	want(first)
}

func TestImportKeepsPageWindows(t *testing.T) {
	s, _ := openTemp(t)
	defer s.Close()
	ctx := context.Background()
	var windows []PageWindow
	for _, name := range []string{"Kept", "Gone"} {
		d, err := s.CreateDashboard(ctx, DashboardInput{Name: name, Mode: domain.ModeReviewing})
		if err != nil {
			t.Fatal(err)
		}
		w := PageWindow{Page: Page{DashboardID: d.ID}, Bounds: WindowBounds{X: 10, Y: 20, Width: 900, Height: 700}}
		if w.ID, err = s.SavePageWindow(ctx, w); err != nil {
			t.Fatal(err)
		}
		windows = append(windows, w)
	}
	snap, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap.Dashboards = snap.Dashboards[:1]
	if _, err := s.Import(ctx, snap); err != nil {
		t.Fatal(err)
	}
	if got, err := s.RestorePageWindows(ctx); err != nil || !reflect.DeepEqual(got, windows[:1]) {
		t.Fatalf("after the import, RestorePageWindows = %+v, %v; want %+v", got, err, windows[:1])
	}
}
