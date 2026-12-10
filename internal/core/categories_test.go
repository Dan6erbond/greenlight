package core

import (
	"reflect"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestCategoryMatcherLevels(t *testing.T) {
	app := []Category{
		{Name: "Tests", Color: "yellow", Globs: []string{"**/*_test.go", "spec/**"}},
		{Name: "Docs", Color: "blue", Globs: []string{"*.md"}, CountInEstimate: true},
	}
	dashboard := []Category{{Name: "tests", Color: "orange", Globs: []string{"e2e/**"}, CountInEstimate: true}}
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
	if got := m.info["tests"]; got.Color != "orange" || !got.CountInEstimate || got.Name != "tests" {
		t.Errorf("tests = %+v", got)
	}
	if got := m.info["docs"]; got.Color != "teal" || got.CountInEstimate {
		t.Errorf("docs = %+v", got)
	}
	if want := []string{"tests", "docs", "fixtures"}; !reflect.DeepEqual(m.order, want) {
		t.Errorf("order = %v, want %v", m.order, want)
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
		{Name: "Tests", Color: "yellow", Globs: []string{"**/*_test.go"}},
		{Name: "Docs", Color: "blue", Globs: []string{"*.md"}, CountInEstimate: true},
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
		{Key: "tests", Name: "Tests", Color: "yellow", Files: 2, ViewedFiles: 1, RemainingFiles: 1, Lines: 90, ViewedLines: 10, RemainingLines: 80},
		{Key: "docs", Name: "Docs", Color: "blue", CountInEstimate: true, Files: 1, RemainingFiles: 1, Lines: 5, RemainingLines: 5},
	}
	if !reflect.DeepEqual(pr1.Categories, want) {
		t.Errorf("categories\n got %+v\nwant %+v", pr1.Categories, want)
	}
	// Categorized files stay counted; only the estimate leaves Tests out.
	if pr1.Files != 4 || pr1.RemainingLines != 185 || pr1.CountedRemainingLines != 105 {
		t.Errorf("totals = %+v", *pr1)
	}

	h := v.Reviewing
	if h.RemainingLines != 105 || h.EstimateMinutes != 105 || h.Totals.RemainingLines != 225 {
		t.Errorf("header = %+v", *h)
	}
	if got := h.Totals.Categories; len(got) != 2 || got[0].Key != "tests" || got[0].RemainingLines != 120 || got[0].Files != 3 {
		t.Errorf("header categories = %+v", got)
	}
	// "Quick wins" sorts by the counted lines: pull request 2 has only
	// tests left, so it comes first.
	if v.Items[0].PRs[0].Number != 2 {
		t.Errorf("first item = %d, want 2", v.Items[0].PRs[0].Number)
	}
}
