package gitlab

import (
	"context"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestFilesSinceReviewCountsLinesFromTheDiffs(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head2", "2026-12-08T10:00:00Z"))
	fake.project("g/r").compares["head1..head2"] = []map[string]any{
		{"old_path": "main.go", "new_path": "main.go", "diff": "@@ -1 +1,2 @@\n-a\n+b\n+c\n"},
		{"old_path": "big.go", "new_path": "big.go", "diff": "", "collapsed": true},
		{"old_path": "upstream.go", "new_path": "upstream.go", "diff": "@@ -1 +1 @@\n-a\n+c\n"},
	}
	h := newHarness(t, fake)
	pr := domain.PullRequest{Number: 1, HeadSHA: "head2",
		LastReview: &domain.LastReview{CommitSHA: "head1", ChangesSinceURL: "https://gl.example.com/x"},
		Files:      []domain.ChangedFile{{Path: "main.go", Additions: 9}, {Path: "big.go", Additions: 7, Deletions: 3}}}
	got, err := h.client.FilesSinceReview(context.Background(), h.repo, pr)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2 || got.Files[0] != (domain.RangeFile{Path: "main.go", Additions: 2, Deletions: 1}) ||
		got.Files[1] != (domain.RangeFile{Path: "big.go", Additions: 7, Deletions: 3, WholeFile: true}) {
		t.Errorf("range = %+v", got)
	}
}
