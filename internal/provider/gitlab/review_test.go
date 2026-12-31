package gitlab

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// pr1 runs one refresh and returns merge request !1.
func (h *harness) pr1(t *testing.T) (domain.PullRequest, error) {
	t.Helper()
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	for _, it := range items {
		for _, pr := range it.PRs {
			if pr.Number == 1 {
				return pr, err
			}
		}
	}
	return domain.PullRequest{}, err
}

func TestLinesSinceReviewAfterARebaseWithCollapsedDiffs(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "head2", "2026-12-08T10:00:00Z")
	m["diffStats"] = []any{
		map[string]any{"path": "main.go", "additions": 10, "deletions": 2},
		map[string]any{"path": "big.go", "additions": 7, "deletions": 3},
		map[string]any{"path": "same.go", "additions": 1, "deletions": 0},
	}
	// My comment on a line of version 10, left after version 20 existed:
	// the note's head commit picks the version, not its time.
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", true, false, diffNote("me", "2026-12-07T12:00:00Z", "head1")),
	}}
	fake.add("g/r", m)
	p := fake.project("g/r")
	p.versions["1"] = []map[string]any{version(20, "head2", "2026-12-07T10:00:00Z"), version(10, "head1", "2026-12-05T10:00:00Z")}
	p.compares["head1..head2"] = []map[string]any{
		{"old_path": "main.go", "new_path": "main.go", "diff": "@@ -1 +1 @@\n-a\n+b\n"},
		// Past the first 100 files GitLab leaves the diff text out: the
		// file counts with its lines in the merge request.
		{"old_path": "big.go", "new_path": "big.go", "diff": "", "collapsed": true},
		// The rebase brought in the target branch's own changes.
		{"old_path": "upstream.go", "new_path": "upstream.go", "diff": "@@ -1,2 +1,2 @@\n-a\n-b\n+c\n+d\n"},
		{"old_path": "vendor.go", "new_path": "vendor.go", "diff": "", "collapsed": true},
	}
	fake.compareTimeout = true
	h := newHarness(t, fake)

	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if lr := pr.LastReview; lr == nil || lr.CommitSHA != "head1" || lr.LinesChangedSince != nil || lr.ChangesSinceURL == "" {
		t.Fatalf("after a timed-out comparison: %+v, want version 10 with an unknown count and the link", lr)
	}

	// The next refresh compares again and counts.
	fake.compareTimeout = false
	fake.reset()
	pr, err = h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if lr := pr.LastReview; lr.LinesChangedSince == nil || *lr.LinesChangedSince != 12 {
		t.Fatalf("last review = %+v, want 2 lines of main.go plus 10 of the collapsed big.go", lr)
	}
	viewed := map[string]bool{}
	for _, f := range pr.Files {
		viewed[f.Path] = f.Viewed
	}
	if viewed["main.go"] || viewed["big.go"] || !viewed["same.go"] || len(viewed) != 3 {
		t.Errorf("viewed = %v, want only same.go", viewed)
	}
	if n := fake.restCount("projects/g/r/repository/compare"); n != 1 {
		t.Errorf("comparisons = %d, want 1", n)
	}
}

func TestReviewOlderThanTheOldestVersionStaysIncomplete(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "head2", "2026-12-08T10:00:00Z")
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", false, false, note("me", "2026-12-01T09:00:00Z", true, "approved")),
	}}
	fake.add("g/r", m)
	p := fake.project("g/r")
	// The versions GitLab listed all came after the approval.
	p.versions["1"] = []map[string]any{version(20, "head2", "2026-12-07T10:00:00Z"), version(10, "head1", "2026-12-05T10:00:00Z")}
	h := newHarness(t, fake)
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if lr := pr.LastReview; lr == nil || lr.CommitSHA != "" || lr.LinesChangedSince != nil || pr.Files[0].Viewed {
		t.Fatalf("last review = %+v, files %+v; want no version and an unknown count", lr, pr.Files)
	}
	if fake.restCount("projects/g/r/repository/compare") != 0 {
		t.Errorf("REST %v; nothing to compare", fake.rest)
	}
	fake.reset()
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	if n := fake.restCount("projects/g/r/merge_requests/1/versions"); n != 1 {
		t.Errorf("versions read again %d times, want 1: the review is incomplete", n)
	}
}

func TestManualPipelineAfterAFailedJobIsFailing(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["headPipeline"] = map[string]any{"status": "MANUAL", "path": "/g/r/-/pipelines/3", "jobs": map[string]any{"nodes": []any{
		map[string]any{"webPath": "/g/r/-/jobs/1", "allowFailure": true},
		map[string]any{"webPath": "/g/r/-/jobs/2", "allowFailure": false},
	}}}
	fake.add("g/r", m)
	h := newHarness(t, fake)
	want := domain.CheckStatus{State: domain.ChecksFailing, URL: "https://gl.example.com/g/r/-/pipelines/3", FailingURL: "https://gl.example.com/g/r/-/jobs/2"}
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if pr.CheckStatus != want {
		t.Fatalf("checks = %+v, want failing on job 2", pr.CheckStatus)
	}
	// The listing reads no jobs, so it reports the same pipeline as
	// pending; the failing state stays without fetching the details.
	fake.reset()
	pr, err = h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if pr.CheckStatus != want || fake.count("details") != 0 {
		t.Errorf("checks = %+v, queries %v; want the failing state kept from the cache", pr.CheckStatus, fake.queries)
	}

	// Blocked on a manual job with only failures that are allowed: pending.
	allowed := &pipeline{Status: "MANUAL"}
	allowed.Jobs = &struct {
		Nodes []job `json:"nodes"`
	}{Nodes: []job{{WebPath: "/j/1", AllowFailure: true}}}
	if got := checkState(allowed); got != domain.ChecksPending {
		t.Errorf("checkState = %s, want pending", got)
	}
}

func TestFailingJobLinkSkipsRetriedJobs(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["headPipeline"] = map[string]any{"status": "FAILED", "path": "/g/r/-/pipelines/4", "jobs": map[string]any{"nodes": []any{
		// The first attempt failed and was retried; the retry failed too.
		map[string]any{"webPath": "/g/r/-/jobs/1", "allowFailure": false, "retried": true},
		map[string]any{"webPath": "/g/r/-/jobs/2", "allowFailure": false},
	}}}
	fake.add("g/r", m)
	h := newHarness(t, fake)
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if pr.CheckStatus.FailingURL != "https://gl.example.com/g/r/-/jobs/2" {
		t.Errorf("failing job = %q, want the retry, job 2", pr.CheckStatus.FailingURL)
	}
}

func TestResolvingAThreadFetchesTheDetails(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", true, false, note("bob", "2026-12-07T10:00:00Z", false, "")),
	}}
	m["resolvedDiscussionsCount"] = 0
	fake.add("g/r", m)
	h := newHarness(t, fake)
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	fake.reset()
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	if fake.count("details") != 0 {
		t.Fatalf("queries = %v; nothing changed", fake.queries)
	}
	// Resolved without a new updatedAt.
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", true, true, note("bob", "2026-12-07T10:00:00Z", false, "")),
	}}
	m["resolvedDiscussionsCount"] = 1
	fake.reset()
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if fake.count("details") != 1 || len(pr.Threads) != 1 || !pr.Threads[0].Resolved {
		t.Errorf("threads = %+v, queries %v; want the details fetched again", pr.Threads, fake.queries)
	}
}

func TestFieldErrorFailsTheMergeRequest(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["diffStats"] = nil
	fake.add("g/r", m)
	fake.add("g/r", mrJSON(2, "h2", "2026-12-08T10:00:00Z"))
	fake.detailErrors = []any{map[string]any{"message": "Gitaly timed out", "path": []any{"project", "mergeRequests", "nodes", 0, "diffStats"}}}
	h := newHarness(t, fake)
	if _, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo}); err == nil {
		t.Error("err = nil, want merge request !1 failed")
	}
	cached, _ := h.store.CachedPullRequests(context.Background(), h.repo)
	if len(cached) != 1 || cached[0].PullRequest.Number != 2 {
		t.Errorf("cached = %+v, want only !2; !1 came back without its files", cached)
	}
}

func TestDetailBatchesCountUnknownTargetBranches(t *testing.T) {
	fake := newFake(t)
	for i := 1; i <= 10; i++ {
		m := mrJSON(i, "h"+strconv.Itoa(i), "2026-12-08T10:00:00Z")
		m["targetBranch"] = "release-" + strconv.Itoa(i)
		fake.add("g/r", m)
	}
	h := newHarness(t, fake)
	if _, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	// 10 merge requests and 10 branch heads would score about 300.
	if n := fake.count("details"); n != 2 {
		t.Errorf("detail queries = %d (%v), want 2 within the budget", n, fake.queries)
	}
}

func TestCommitsBehindAnUntrackedTargetBranch(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	m["author"] = map[string]any{"username": "me"}
	m["targetBranch"] = "gone" // GitLab has no head for it
	fake.add("g/r", m)
	h := newHarness(t, fake)
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	// The target branch moves on: the listing says diverged, without a
	// new updatedAt.
	m["divergedFromTargetBranch"] = true
	fake.project("g/r").diverged["1"] = 3
	fake.reset()
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if pr.CommitsBehind != 3 || fake.count("details") != 0 {
		t.Fatalf("behind = %d, queries %v; want 3 without details", pr.CommitsBehind, fake.queries)
	}
	fake.reset()
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	if n := fake.restCount("projects/g/r/merge_requests/1"); n != 0 {
		t.Errorf("counted again %d times, want 0 once counted", n)
	}
}

// GitLab leaves updatedAt alone for a comment within a minute of the last
// change, so a snapshot fetched in that minute is fetched once more.
func TestSnapshotFetchedRightAfterAChangeIsFetchedAgain(t *testing.T) {
	fake := newFake(t)
	changed := time.Now().UTC().Truncate(time.Second)
	m := mrJSON(1, "h1", changed.Format(time.RFC3339))
	fake.add("g/r", m)
	h := newHarness(t, fake)
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", true, false, note("bob", changed.Add(40*time.Second).Format(time.RFC3339), false, "")),
	}}
	fake.reset()
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if fake.count("details") != 1 || len(pr.Threads) != 1 {
		t.Errorf("threads = %+v, queries %v; want the late comment", pr.Threads, fake.queries)
	}
	// Fetched well after the change, the snapshot is trusted.
	if err := h.store.SaveCachedPullRequests(context.Background(), h.repo, []domain.PullRequest{pr}, changed.Add(settleTime)); err != nil {
		t.Fatal(err)
	}
	fake.reset()
	if _, err := h.pr1(t); err != nil {
		t.Fatal(err)
	}
	if fake.count("details") != 0 {
		t.Errorf("queries = %v; nothing changed", fake.queries)
	}
}
