package core

import (
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestConsideredViewed(t *testing.T) {
	pr := newPR(1,
		file("main.go", 100, 0, false),
		file("a_test.go", 10, 0, false),
		file("b_test.go", 10, 0, true),
		deletedFile("old.go", 50),
		deletedFile("old_test.go", 20),
		deletedFile("go.sum", 30),
		file("gen/api.go", 40, 0, false),
		file("docs/a.md", 5, 0, false),
		file("e2e/login.ts", 7, 0, false),
		file("fixtures/x.json", 9, 0, false),
		file("renamed.go", 0, 0, false),
	)
	repo := RepoInput{
		Repo: testRepo, Viewer: viewer, Capabilities: allCaps, Items: []domain.ReviewItem{single(pr)},
		IgnoreGlobs: []string{"go.sum"},
		Generated:   []domain.GeneratedPattern{{Pattern: "gen/**", Generated: true}},
		Categories:  []Category{{Name: "Fixtures", Color: "gray", Globs: []string{"fixtures/"}, CountsAsProgress: true}},
	}
	app := []Category{
		{Name: "Tests", Color: "yellow", Globs: []string{"*_test.go"}, CountsAsProgress: true},
		{Name: "Docs", Color: "blue", Globs: []string{"*.md"}},
	}
	dashboard := []Category{{Name: "E2E", Color: "pink", Globs: []string{"e2e/"}, CountsAsProgress: true}}

	var got []string
	for _, c := range repo.FileRules(app, dashboard).ConsideredViewed(pr.Files) {
		got = append(got, c.File.Path+" "+string(c.Reason))
	}
	want := []string{
		"a_test.go category",
		"old.go deleted",
		"old_test.go deleted",
		"go.sum ignored", // ignored wins, so it stays out of the totals
		"gen/api.go ignored",
		"e2e/login.ts category",
		"fixtures/x.json category",
	}
	if !slices.Equal(got, want) {
		t.Errorf("considered viewed\n got %q\nwant %q", got, want)
	}

	// The totals follow the same list.
	in := input(domain.ModeReviewing)
	in.Repos, in.Categories, in.DashboardCategories = []RepoInput{repo}, app, dashboard
	tot := BuildDashboard(in).Reviewing.Totals
	if tot.Files != 9 || tot.ViewedFiles != 1 || tot.CountedFiles != 5 || tot.DeletedFiles != 2 || tot.RemainingFiles != 3 {
		t.Errorf("files = %+v", tot)
	}
	if tot.Lines != 211 || tot.ViewedLines != 10 || tot.CountedLines != 96 || tot.DeletedLines != 70 || tot.RemainingLines != 105 ||
		tot.LinesProgress != 106.0/211 {
		t.Errorf("lines = %+v", tot)
	}
	if tot.ExcludedFiles != 2 || tot.MarkableFiles != len(want) {
		t.Errorf("excluded %d, markable %d", tot.ExcludedFiles, tot.MarkableFiles)
	}
}

func TestRenameWithoutChangesHoldsNoLinesBack(t *testing.T) {
	in := input(domain.ModeReviewing, single(newPR(1, file("new/name.go", 0, 0, false), file("a.go", 3, 0, true))))
	h := BuildDashboard(in).Reviewing
	if h.Totals.LinesProgress != 1 || h.RemainingLines != 0 || h.EstimateMinutes != 0 {
		t.Errorf("header = %+v", *h)
	}
}
