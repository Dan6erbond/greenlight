package github

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// withFiles gives a fake pull request n changed files and returns the
// references to mark them.
func withFiles(h *harness, id string, number, n int) []provider.PRFile {
	var nodes []any
	var refs []provider.PRFile
	for i := range n {
		path := fmt.Sprintf("f%d.go", i)
		nodes = append(nodes, map[string]any{"path": path, "additions": 0, "deletions": 1, "changeType": "DELETED", "viewerViewedState": "UNVIEWED"})
		refs = append(refs, provider.PRFile{PR: domain.PRRef{Repo: h.repo, Number: number, ID: id}, Path: path})
	}
	h.fake.prs[id]["files"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": nodes}
	return refs
}

func TestMarkViewedBatchesAndReportsRefusedFiles(t *testing.T) {
	fake := newFake(t)
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	fake.add("o/r", prJSON("PR_2", 2, "h2", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	files := slices.Concat(withFiles(h, "PR_1", 1, 30), withFiles(h, "PR_2", 2, 15))
	fake.refuse = []string{"f29.go"}
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}

	var progress []int
	failed := h.client.MarkViewed(ctx, files, func(done int) { progress = append(progress, done) })
	if fake.count("mark") != 3 || !slices.Equal(progress, []int{20, 40, 45}) {
		t.Errorf("queries %v, progress %v; want three requests of up to 20 files", fake.queries, progress)
	}
	if len(failed) != 1 || failed[0].Path != "f29.go" || failed[0].PR.Number != 1 || failed[0].Err.Error() != "Could not resolve to a file" {
		t.Errorf("failed = %+v", failed)
	}
	got, err := h.client.ViewedStates(ctx, []domain.PRRef{files[0].PR, files[30].PR})
	if err != nil {
		t.Fatal(err)
	}
	if f := got["PR_1"]; !f[0].Viewed || !f[0].IsDeleted() || f[29].Viewed || !got["PR_2"][14].Viewed {
		t.Errorf("states after marking: %+v", got)
	}
}

func TestMarkViewedStopsAtTheRateLimit(t *testing.T) {
	fake := newFake(t)
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	files := withFiles(h, "PR_1", 1, 70)
	fake.failMarksAfter = 1

	// GitHub asks to wait an hour, longer than the shared client waits.
	failed := h.client.MarkViewed(context.Background(), files, func(int) {})
	if len(failed) != 50 || failed[0].Path != "f20.go" {
		t.Fatalf("failed = %d files, want the 50 after the first request", len(failed))
	}
	var held *fetch.RateLimitError
	if !errors.As(failed[0].Err, &held) {
		t.Errorf("error = %v, want the rate-limit hold", failed[0].Err)
	}
	if fake.count("mark") != 1 || fake.count("held") != 1 {
		t.Errorf("queries = %v; want nothing sent after the refusal", fake.queries)
	}
}

func TestViewedStatesReportARestoredFile(t *testing.T) {
	fake := newFake(t)
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	ref := withFiles(h, "PR_1", 1, 1)[0].PR
	for _, change := range []string{"DELETED", "MODIFIED"} {
		fake.prs["PR_1"]["files"].(map[string]any)["nodes"].([]any)[0].(map[string]any)["changeType"] = change
		got, err := h.client.ViewedStates(context.Background(), []domain.PRRef{ref})
		if err != nil || got["PR_1"][0].IsDeleted() != (change == "DELETED") {
			t.Errorf("%s: %+v, %v", change, got, err)
		}
	}
	if !strings.Contains(viewedQuery, "changeType") {
		t.Error("the viewed-states query does not ask for the kind of change")
	}
}

func TestSnapshotsWithoutDeletionsAreFetchedAgain(t *testing.T) {
	fake := newFake(t)
	fake.add("o/r", prJSON("PR_1", 1, "h1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	// A snapshot as an older Greenlight saved it.
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	old := cached[0].PullRequest
	old.Files[0].Deleted = nil
	if err := h.store.SaveCachedPullRequests(ctx, h.repo, []domain.PullRequest{old}, old.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		fake.reset()
		if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
			t.Fatal(err)
		}
		if got := fake.count("details"); got != want {
			t.Errorf("detail queries = %d, want %d", got, want)
		}
	}
}
