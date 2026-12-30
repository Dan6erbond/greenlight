package core

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestCategoryMatcherLevels(t *testing.T) {
	app := []Category{
		{Name: "Tests", Color: "yellow", Globs: []string{"**/*_test.go", "spec/**"}},
		{Name: "Docs", Color: "blue", Globs: []string{"*.md"}, CountsAsProgress: true},
	}
	dashboard := []Category{{Name: "tests", Color: "orange", Globs: []string{"e2e/**"}, CountsAsProgress: true}}
	repo := []Category{
		{Name: "Fixtures", Color: "gray", Globs: []string{"spec/fixtures/**"}},
		{Name: "Docs", Color: "teal", Globs: []string{"README.md"}},
	}
	m := NewCategoryMatcher(app, dashboard, repo)

	tests := map[string]string{
		"internal/a_test.go":     "tests",
		"spec/a.rb":              "tests",
		"e2e/login.ts":           "tests",    // added to Tests by the dashboard
		"spec/fixtures/user.yml": "fixtures", // the repo level wins over the app level
		"README.md":              "docs",
		"src/main.go":            "",
	}
	for path, want := range tests {
		if got := m.Match(path); got != want {
			t.Errorf("Match(%q) = %q, want %q", path, got, want)
		}
	}
	// The most specific level that names a category sets its colour and
	// switch; the order is first appearance, broadest level first.
	if got := m.info["tests"]; got.Color != "orange" || !got.CountsAsProgress || got.Name != "tests" {
		t.Errorf("tests = %+v", got)
	}
	if got := m.info["docs"]; got.Color != "teal" || got.CountsAsProgress {
		t.Errorf("docs = %+v", got)
	}
	got := []CategoryTotals{m.newTotals("fixtures"), m.newTotals("docs"), m.newTotals("tests")}
	slices.SortFunc(got, compareCategories)
	if got[0].Key != "tests" || got[1].Key != "docs" || got[2].Key != "fixtures" {
		t.Errorf("order = %+v", got)
	}
}

func TestCategoryMatcherFirstListedWinsWithinLevel(t *testing.T) {
	m := NewCategoryMatcher([]Category{
		{Name: "A", Globs: []string{"*.ts"}},
		{Name: "B", Globs: []string{"*.spec.ts"}},
	})
	if got := m.Match("x.spec.ts"); got != "a" {
		t.Errorf("Match = %q, want a", got)
	}
}

func TestCategoryInvalidGlobs(t *testing.T) {
	in := input(domain.ModeReviewing, single(newPR(1, file("a.go", 1, 0, false))))
	in.Categories = []Category{{Name: "Bad", Globs: []string{"[a-"}}}
	v := BuildDashboard(in)
	if got := v.InvalidCategoryGlobs[in.Repos[0].Repo.Key()]; len(got) != 1 || got[0].Glob != "[a-" {
		t.Errorf("invalid = %+v", got)
	}
}

func TestReviewingCategoryTotals(t *testing.T) {
	in := input(domain.ModeReviewing,
		single(newPR(1,
			file("src/a.go", 100, 0, false),
			file("src/a_test.go", 60, 20, false),
			file("src/b_test.go", 10, 0, true),
			file("README.md", 5, 0, false),
		)),
		single(newPR(2, file("src/c_test.go", 40, 0, false))),
	)
	in.Categories = []Category{
		{Name: "Tests", Color: "yellow", Globs: []string{"**/*_test.go"}, CountsAsProgress: true},
		{Name: "Docs", Color: "blue", Globs: []string{"*.md"}},
	}
	in.ReadingPace = 60
	v := BuildDashboard(in)

	var pr1 *ReviewTotals
	for _, it := range v.Items {
		if it.PRs[0].Number == 1 {
			pr1 = &it.PRs[0].Review.Totals
		}
	}
	want := []CategoryTotals{
		{Key: "tests", Name: "Tests", Color: "yellow", CountsAsProgress: true, Files: 2, ViewedFiles: 1, Lines: 90, ViewedLines: 10,
			CountedFiles: 1, CountedLines: 80},
		{Key: "docs", Name: "Docs", Color: "blue", Files: 1, Lines: 5, RemainingFiles: 1, RemainingLines: 5, rank: categoryRank{0, 1}},
	}
	if !reflect.DeepEqual(pr1.Categories, want) {
		t.Errorf("categories\n got %+v\nwant %+v", pr1.Categories, want)
	}
	// Tests count as progress without being viewed and leave only the code
	// and the docs to read.
	if pr1.Files != 4 || pr1.ViewedFiles != 1 || pr1.CountedFiles != 1 || pr1.RemainingFiles != 2 ||
		pr1.RemainingLines != 105 || pr1.LinesProgress != 90.0/195 || pr1.FilesProgress != 0.5 || pr1.MarkableFiles != 1 {
		t.Errorf("totals = %+v", *pr1)
	}

	h := v.Reviewing
	if h.RemainingLines != 105 || h.EstimateMinutes != 105 || h.Totals.CountedLines != 120 || h.Totals.LinesProgress != 130.0/235 {
		t.Errorf("header = %+v", *h)
	}
	if got := h.Totals.Categories; len(got) != 2 || got[0].Key != "tests" || got[0].CountedLines != 120 || got[0].Files != 3 {
		t.Errorf("header categories = %+v", got)
	}
	// Pull request 2 has only tests, so nothing is left to read and it is
	// the quickest win.
	if v.Items[0].PRs[0].Number != 2 || v.Items[0].Review.LinesProgress != 1 {
		t.Errorf("first item = %+v, want pull request 2, complete", v.Items[0])
	}
}

func TestHeaderKeepsDifferingCategoriesApartInAStableOrder(t *testing.T) {
	repo := func(path string, items []domain.ReviewItem, cats ...Category) RepoInput {
		ref := testRepo
		ref.FullPath = path
		return RepoInput{Repo: ref, Viewer: viewer, Items: items, Capabilities: allCaps, Categories: cats}
	}
	files := func(n int) []domain.ReviewItem {
		return []domain.ReviewItem{single(newPR(n, file("a_test.go", n, 0, false), file("a.md", n, 0, false), file("a.sql", n, 0, false)))}
	}
	tests := Category{Name: "Tests", Color: "yellow", Globs: []string{"*_test.go"}, CountsAsProgress: true}
	off := tests
	off.CountsAsProgress = false
	docs := Category{Name: "Docs", Color: "blue", Globs: []string{"*.md"}}
	sql := Category{Name: "SQL", Color: "teal", Globs: []string{"*.sql"}}
	repos := []RepoInput{
		repo("acme/a", files(1), sql, docs),
		repo("acme/b", files(2), docs, sql),
		repo("acme/c", files(4), off),
	}
	for range 2 {
		in := input(domain.ModeReviewing)
		in.Categories = []Category{tests}
		in.Repos = repos
		type entry struct {
			key           string
			counts        bool
			counted, left int
		}
		var got []entry
		for _, c := range BuildDashboard(in).Reviewing.Totals.Categories {
			got = append(got, entry{c.Key, c.CountsAsProgress, c.CountedLines, c.RemainingLines})
		}
		want := []entry{{"tests", true, 3, 0}, {"tests", false, 0, 4}, {"docs", false, 0, 3}, {"sql", false, 0, 3}}
		if !slices.Equal(got, want) {
			t.Errorf("categories = %v, want %v", got, want)
		}
		slices.Reverse(repos)
	}
}
