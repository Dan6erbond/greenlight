package store

import (
	"context"
	"reflect"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestPageWindows(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	var pages []Page
	for _, name := range []string{"A", "B"} {
		d, err := s.CreateDashboard(ctx, DashboardInput{Name: name, Mode: domain.ModeReviewing})
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, Page{DashboardID: d.ID})
	}
	want := func(ws ...PageWindow) {
		t.Helper()
		if got, err := s.PageWindows(ctx); err != nil || !reflect.DeepEqual(got, ws) {
			t.Fatalf("PageWindows = %+v, %v; want %+v", got, err, ws)
		}
	}
	first, err := s.AddPageWindow(ctx, pages[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.AddPageWindow(ctx, pages[1])
	if err != nil {
		t.Fatal(err)
	}
	want(PageWindow{first, pages[0]}, PageWindow{second, pages[1]})

	// Both windows end up on the same page.
	if err := s.SetPageWindow(ctx, PageWindow{first, pages[1]}); err != nil {
		t.Fatal(err)
	}
	want(PageWindow{first, pages[1]}, PageWindow{second, pages[1]})
	if err := s.RemovePageWindow(ctx, second); err != nil {
		t.Fatal(err)
	}
	want(PageWindow{first, pages[1]})

	// A window whose dashboard is deleted is recorded again on its next page.
	if err := s.DeleteDashboard(ctx, pages[1].DashboardID); err != nil {
		t.Fatal(err)
	}
	want()
	if err := s.SetPageWindow(ctx, PageWindow{first, pages[0]}); err != nil {
		t.Fatal(err)
	}
	want(PageWindow{first, pages[0]})
}
