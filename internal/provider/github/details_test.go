package github

import (
	"context"
	"errors"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// reviewedPR is a pull request the account reviewed at commit old1.
func reviewedPR(paths ...string) domain.PullRequest {
	pr := domain.PullRequest{ID: "PR_1", Number: 1, HeadSHA: "head1", BaseBranch: "main",
		LastReview: &domain.LastReview{CommitSHA: "old1", ChangesSinceURL: "https://github.com/o/r/pull/1/changes/old1..head1"}}
	for _, p := range paths {
		pr.Files = append(pr.Files, domain.ChangedFile{Path: p, Additions: 100})
	}
	return pr
}

func TestFilesSinceReviewListsOnlyThePullRequestsOwnFiles(t *testing.T) {
	fake := newFake(t)
	fake.repos["o/r"] = nil
	fake.compares["old1...head1"] = []map[string]any{
		{"filename": "main.go", "additions": 3, "deletions": 1},
		{"filename": "moved.go", "previous_filename": "old.go", "additions": 2, "deletions": 0},
		{"filename": "upstream.go", "additions": 50, "deletions": 50},
	}
	h := newHarness(t, fake, capabilities("github.com"))
	got, err := h.client.FilesSinceReview(context.Background(), h.repo, reviewedPR("main.go", "old.go", "same.go"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2 || got.Files[0] != (domain.RangeFile{Path: "main.go", Additions: 3, Deletions: 1}) ||
		got.Files[1] != (domain.RangeFile{Path: "old.go", Additions: 2}) || got.Truncated || got.Lines() != 6 {
		t.Errorf("range = %+v", got)
	}

	pr := reviewedPR("main.go")
	pr.LastReview.ChangesSinceURL = ""
	if _, err := h.client.FilesSinceReview(context.Background(), h.repo, pr); !errors.Is(err, provider.ErrNotComparable) {
		t.Errorf("err = %v, want ErrNotComparable", err)
	}
	if len(fake.rest) != 1 {
		t.Errorf("requests = %v, want one comparison", fake.rest)
	}
}
