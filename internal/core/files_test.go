package core

import (
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestFileViewsSayHowEachFileCounts(t *testing.T) {
	pr := newPR(1,
		file("main.go", 100, 3, false),
		file("a_test.go", 10, 0, false),
		file("b_test.go", 10, 0, true),
		deletedFile("old_test.go", 20),
		file("go.sum", 30, 0, true),
		file("yarn.lock", 30, 0, false),
	)
	repo := RepoInput{Repo: testRepo, IgnoreGlobs: []string{"go.sum", "yarn.lock"}}
	rules := repo.FileRules([]Category{{Name: "Tests", Color: "yellow", Globs: []string{"*_test.go"}, CountsAsProgress: true}}, nil)
	tests := &FileCategory{Name: "Tests", Color: "yellow"}
	want := []FileView{
		{Path: "main.go", Additions: 100, Deletions: 3},
		{Path: "a_test.go", Additions: 10, Considered: ConsideredCategory, Category: tests},
		{Path: "b_test.go", Additions: 10, Viewed: true, Category: tests},
		{Path: "old_test.go", Deletions: 20, Deleted: true, Considered: ConsideredDeleted, Category: tests},
		{Path: "go.sum", Additions: 30, Viewed: true, Ignored: true},
		{Path: "yarn.lock", Additions: 30, Considered: ConsideredIgnored, Ignored: true},
	}
	got := rules.FileViews(pr.Files)
	if len(got) != len(want) {
		t.Fatalf("got %d files, want %d", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		if (g.Category == nil) != (w.Category == nil) || (g.Category != nil && *g.Category != *w.Category) {
			t.Errorf("%s: category = %+v, want %+v", w.Path, g.Category, w.Category)
		}
		g.Category, w.Category = nil, nil
		if g != w {
			t.Errorf("got %+v, want %+v", g, w)
		}
	}
	if v := rules.FileViews([]domain.ChangedFile{}); v == nil || len(v) != 0 {
		t.Errorf("no files give %v, want an empty list", v)
	}
}
