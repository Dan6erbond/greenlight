package gitlab

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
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

// rebasedReview is a merge request that was rebased onto main2 after my
// comment on version 10. The rebase only moved the lines of moved.go.
func rebasedReview(t *testing.T) *fakeGitLab {
	fake := newFake(t)
	m := mrJSON(1, "head2", "2026-12-08T10:00:00Z")
	stat := func(path string, add, del int) map[string]any {
		return map[string]any{"path": path, "additions": add, "deletions": del}
	}
	m["diffStats"] = []any{stat("edited.go", 3, 1), stat("moved.go", 1, 1), stat("new.go", 4, 0), stat("renamed.go", 1, 0)}
	// My comment was left after version 20 existed: the note's head commit
	// picks the version, not its time.
	m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
		discussion("D1", true, false, diffNote("me", "2026-12-07T12:00:00Z", "head1")),
	}}
	fake.add("g/r", m)
	p := fake.project("g/r")
	p.versions["1"] = []map[string]any{
		rebased(version(20, "head2", "2026-12-07T10:00:00Z"), "main2"),
		rebased(version(10, "head1", "2026-12-05T10:00:00Z"), "main1"),
	}
	p.versionDiffs = map[string][]map[string]any{
		"10": {
			fileDiffJSON("edited.go", "edited.go", "@@ -1,2 +1,3 @@\n-a\n-b\n+c\n+d\n x\n"),
			fileDiffJSON("moved.go", "moved.go", "@@ -5,2 +5,2 @@\n before\n-a\n+b\n"),
			fileDiffJSON("before.go", "before.go", "@@ -1 +1,2 @@\n+a\n"),
			fileDiffJSON("dropped.go", "dropped.go", "@@ -1 +1,2 @@\n+a\n"),
		},
		"20": {
			// Without the -b, with one more line, and +c in another place.
			fileDiffJSON("edited.go", "edited.go", "@@ -9,2 +9,3 @@\n+c\n-a\n+d\n+e\n x\n"),
			fileDiffJSON("moved.go", "moved.go", "@@ -95,2 +95,2 @@\n after\n-a\n+b\n"),
			fileDiffJSON("new.go", "new.go", "@@ -0,0 +1,4 @@\n+a\n+b\n+c\n+d\n"),
			fileDiffJSON("before.go", "renamed.go", "@@ -1 +1,2 @@\n+a\n"),
		},
	}
	return fake
}

func unviewed(pr domain.PullRequest) []string {
	var out []string
	for _, f := range pr.Files {
		if !f.Viewed {
			out = append(out, f.Path)
		}
	}
	return out
}

func TestChangesSinceReviewAfterARebaseCompareTheVersionsDiffs(t *testing.T) {
	fake := rebasedReview(t)
	h := newHarness(t, fake)
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.RangeFile{
		{Path: "edited.go", Additions: 2},
		{Path: "new.go", Additions: 4},
		{Path: "renamed.go"},
	}
	if pr.ChangesSinceReview == nil || !reflect.DeepEqual(pr.ChangesSinceReview.Files, want) {
		t.Fatalf("changes = %+v, want %+v", pr.ChangesSinceReview, want)
	}
	if n := pr.LastReview.LinesChangedSince; n == nil || *n != 6 {
		t.Errorf("last review = %+v, want 6 lines", pr.LastReview)
	}
	if got := unviewed(pr); !slices.Equal(got, []string{"edited.go", "new.go", "renamed.go"}) {
		t.Errorf("not viewed = %v; the lines of moved.go only moved", got)
	}
	if n := fake.restCount("projects/g/r/repository/compare"); n != 0 {
		t.Errorf("comparisons = %d, want 0", n)
	}

	// Two fixed versions are compared once: neither the next refresh nor the
	// sheet asks again.
	fake.reset()
	if pr, err = h.pr1(t); err != nil {
		t.Fatal(err)
	}
	since, err := h.client.FilesSinceReview(context.Background(), h.repo, pr)
	if err != nil || !reflect.DeepEqual(since.Files, want) {
		t.Errorf("sheet = %+v, %v; want %+v", since, err, want)
	}
	if len(fake.rest) != 0 {
		t.Errorf("REST %v, want none", fake.rest)
	}
}

func TestChangesSinceReviewAskTheComparisonAboutFilesGitLabLeavesOut(t *testing.T) {
	fake := rebasedReview(t)
	p := fake.project("g/r")
	var stats []any
	for _, path := range []string{"same.sql", "edited.sql", "huge.sql", "logo.png"} {
		stats = append(stats, map[string]any{"path": path, "additions": 9000, "deletions": 0})
		d := fileDiffJSON(path, path, "")
		if path == "logo.png" {
			d["diff"] = "Binary files a/logo.png and b/logo.png differ\n"
		} else {
			d["too_large"] = true
		}
		p.versionDiffs["10"], p.versionDiffs["20"] = append(p.versionDiffs["10"], d), append(p.versionDiffs["20"], d)
	}
	p.mrs["1"]["diffStats"] = stats
	huge := fileDiffJSON("huge.sql", "huge.sql", "")
	huge["too_large"] = true
	p.compares["head1..head2"] = []map[string]any{
		fileDiffJSON("edited.sql", "edited.sql", "@@ -1 +1 @@\n-a\n+b\n"), huge,
		fileDiffJSON("upstream.go", "upstream.go", "@@ -1 +1 @@\n-a\n+b\n"),
	}
	h := newHarness(t, fake)
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.RangeFile{{Path: "edited.sql", Additions: 1, Deletions: 1}, {Path: "huge.sql", Additions: 9000, WholeFile: true}}
	if pr.ChangesSinceReview == nil || !reflect.DeepEqual(pr.ChangesSinceReview.Files, want) {
		t.Errorf("changes = %+v, want %+v", pr.ChangesSinceReview, want)
	}
	if n := fake.restCount("projects/g/r/repository/compare"); n != 1 {
		t.Errorf("comparisons = %d, want 1 for all the files", n)
	}
}

// Without a rebase one comparison says it all, unless GitLab leaves some of
// it out.
func TestChangesSinceReviewOnTheSameBase(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		fake := rebasedReview(t)
		p := fake.project("g/r")
		p.versions["1"][0]["base_commit_sha"] = "main1"
		p.compares["head1..head2"] = []map[string]any{fileDiffJSON("moved.go", "moved.go", "@@ -1 +1 @@\n-a\n+b\n")}
		fake.compareTimeout = timeout
		h := newHarness(t, fake)
		pr, err := h.pr1(t)
		if err != nil {
			t.Fatal(err)
		}
		want, stored := []string{"moved.go"}, 0
		if timeout {
			want, stored = []string{"edited.go", "new.go", "renamed.go"}, 2
		}
		if got := unviewed(pr); !slices.Equal(got, want) {
			t.Errorf("timeout %v: not viewed = %v, want %v", timeout, got, want)
		}
		if n := fake.restCount("projects/g/r/merge_requests/1/versions/"); n != stored {
			t.Errorf("timeout %v: %d versions read, want %d", timeout, n, stored)
		}
	}
}

func TestComparisonCountsAMovedFileOnce(t *testing.T) {
	c := comparison{files: byPath([]fileDiff{{OldPath: "from.go", NewPath: "to.go", Diff: "@@ -1 +1 @@\n-a\n+b\n"}})}
	to, _ := c.file(domain.ChangedFile{Path: "to.go", Additions: 50})
	from, changed := c.file(domain.ChangedFile{Path: "from.go", Deletions: 50})
	if to.Additions+to.Deletions != 2 || !changed || from != (domain.RangeFile{Path: "from.go"}) {
		t.Errorf("to.go = %+v, from.go = %+v (changed %v)", to, from, changed)
	}
}

// Older builds compared the head commits after a rebase too, and did not
// keep what changed.
func TestSnapshotOfAnOlderBuildIsComparedAgainOnce(t *testing.T) {
	fake := rebasedReview(t)
	h := newHarness(t, fake)
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	wrong := 570
	pr.ChangesSinceReview, pr.LastReview.LinesChangedSince = nil, &wrong
	for i := range pr.Files {
		pr.Files[i].Viewed = false
	}
	if err := h.store.SaveCachedPullRequests(context.Background(), h.repo, []domain.PullRequest{pr}, time.Now()); err != nil {
		t.Fatal(err)
	}
	fake.reset()
	if pr, err = h.pr1(t); err != nil {
		t.Fatal(err)
	}
	if n := pr.LastReview.LinesChangedSince; n == nil || *n != 6 || !slices.Equal(unviewed(pr), []string{"edited.go", "new.go", "renamed.go"}) {
		t.Errorf("last review = %+v, not viewed %v", pr.LastReview, unviewed(pr))
	}
	if fake.count("details") != 0 {
		t.Errorf("queries = %v; correcting it needs no details", fake.queries)
	}
	fake.reset()
	if _, err = h.pr1(t); err != nil || len(fake.rest) != 0 {
		t.Errorf("REST %v, error %v; want no more requests once corrected", fake.rest, err)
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
	// The listing reads no jobs, so it does not see the failure; the failing
	// state stays without fetching the details.
	fake.reset()
	pr, err = h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if pr.CheckStatus != want || fake.count("details") != 0 {
		t.Errorf("checks = %+v, queries %v; want the failing state kept from the cache", pr.CheckStatus, fake.queries)
	}

	// Only failures that are allowed: it just waits for the manual job.
	allowed := &pipeline{Status: "MANUAL"}
	allowed.Jobs = &struct {
		Nodes []job `json:"nodes"`
	}{Nodes: []job{{WebPath: "/j/1", AllowFailure: true}}}
	if got := checkState(allowed); got != domain.ChecksManual {
		t.Errorf("checkState = %s, want manual", got)
	}
}

// A pipeline that stops at a manual job need not move updatedAt. A snapshot
// of an older build, which called that state pending, is corrected the same
// way.
func TestPipelineThatStopsAtAManualJobIsReadOnce(t *testing.T) {
	for _, failed := range []bool{false, true} {
		fake := newFake(t)
		m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
		m["headPipeline"] = map[string]any{"status": "RUNNING", "path": "/g/r/-/pipelines/3", "jobs": map[string]any{"nodes": []any{}}}
		fake.add("g/r", m)
		h := newHarness(t, fake)
		if pr, err := h.pr1(t); err != nil || pr.CheckStatus.State != domain.ChecksPending {
			t.Fatalf("checks = %+v, %v; want pending", pr.CheckStatus, err)
		}
		want, jobs := domain.ChecksManual, []any{}
		if failed {
			want, jobs = domain.ChecksFailing, []any{map[string]any{"webPath": "/g/r/-/jobs/2", "allowFailure": false}}
		}
		m["headPipeline"] = map[string]any{"status": "MANUAL", "path": "/g/r/-/pipelines/3", "jobs": map[string]any{"nodes": jobs}}
		for refresh, details := range []int{1, 0} {
			fake.reset()
			pr, err := h.pr1(t)
			if err != nil || pr.CheckStatus.State != want || fake.count("details") != details {
				t.Errorf("failed %v, refresh %d: checks %+v, queries %v, error %v; want %s", failed, refresh, pr.CheckStatus, fake.queries, err, want)
			}
		}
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

// Merging the blocking merge request does not move the updatedAt of the one
// it blocks, so the listing alone keeps it current.
func TestBlockingMergeRequestsComeFromTheListing(t *testing.T) {
	fake := newFake(t)
	m := mrJSON(1, "h1", "2026-12-08T10:00:00Z")
	blocking := func(state string) map[string]any {
		return map[string]any{"title": "Add the table", "webUrl": "https://gl.example.com/g/db/-/merge_requests/7", "state": state}
	}
	m["blockingMergeRequests"] = map[string]any{"hiddenCount": 1, "visibleMergeRequests": []any{blocking("opened"), blocking("merged")}}
	fake.add("g/r", m)
	h := newHarness(t, fake)
	pr, err := h.pr1(t)
	want := []domain.Blocker{{Title: "Add the table", URL: "https://gl.example.com/g/db/-/merge_requests/7"}}
	if err != nil || !slices.Equal(pr.BlockedBy, want) || pr.HiddenBlockers != 1 {
		t.Fatalf("blocked by %+v and %d hidden, %v; want the open one and one hidden", pr.BlockedBy, pr.HiddenBlockers, err)
	}
	m["blockingMergeRequests"] = map[string]any{"hiddenCount": 0, "visibleMergeRequests": []any{blocking("merged"), blocking("merged")}}
	fake.reset()
	if pr, err = h.pr1(t); err != nil || len(pr.BlockedBy)+pr.HiddenBlockers != 0 {
		t.Errorf("blocked by %+v and %d hidden, %v; want none once they are merged", pr.BlockedBy, pr.HiddenBlockers, err)
	}
	if fake.count("details") != 0 || len(fake.rest) != 0 {
		t.Errorf("queries %v, REST %v; want only the listing", fake.queries, fake.rest)
	}
	cached, _ := h.store.CachedPullRequests(context.Background(), h.repo)
	if len(cached) != 1 || cached[0].PullRequest.BlockedBy != nil {
		t.Errorf("cached = %+v, want the blockers gone", cached)
	}
}

// A new target branch gives the merge request files without moving its head,
// and a new version with the same head commit.
func TestNewTargetBranchAfterTheReviewShowsItsFiles(t *testing.T) {
	for _, synced := range []bool{false, true} {
		fake := newFake(t)
		m := mrJSON(1, "head1", "2026-12-06T10:00:00Z")
		stat := func(path string) map[string]any { return map[string]any{"path": path, "additions": 2, "deletions": 0} }
		m["diffStats"] = []any{stat("own.go")}
		m["discussions"] = map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{
			discussion("D1", true, false, diffNote("me", "2026-12-06T09:00:00Z", "head1")),
		}}
		fake.add("g/r", m)
		p := fake.project("g/r")
		p.versions["1"] = []map[string]any{rebased(version(10, "head1", "2026-12-05T10:00:00Z"), "below")}
		h := newHarness(t, fake)
		if synced {
			if pr, err := h.pr1(t); err != nil || len(unviewed(pr)) != 0 {
				t.Fatalf("not viewed = %v, %v; want none right after the review", unviewed(pr), err)
			}
		}

		own, below := fileDiffJSON("own.go", "own.go", "@@ -0,0 +1,2 @@\n+a\n+b\n"), fileDiffJSON("below.go", "below.go", "@@ -0,0 +1,2 @@\n+c\n+d\n")
		m["targetBranch"], m["updatedAt"] = "other", "2026-12-07T10:00:00Z"
		m["diffStats"] = []any{stat("own.go"), stat("below.go")}
		p.versions["1"] = append([]map[string]any{rebased(version(20, "head1", "2026-12-07T10:00:00Z"), "main1")}, p.versions["1"]...)
		p.versionDiffs = map[string][]map[string]any{"10": {own}, "20": {own, below}}
		pr, err := h.pr1(t)
		if err != nil {
			t.Fatal(err)
		}
		if got := unviewed(pr); !slices.Equal(got, []string{"below.go"}) {
			t.Errorf("synced before %v: not viewed = %v, want below.go", synced, got)
		}
		if n := pr.LastReview.LinesChangedSince; n == nil || *n != 2 {
			t.Errorf("synced before %v: last review = %+v, want 2 lines", synced, pr.LastReview)
		}
		pr.ChangesSinceReview = nil
		since, err := h.client.FilesSinceReview(context.Background(), h.repo, pr)
		if err != nil || len(since.Files) != 1 || since.Files[0].Path != "below.go" {
			t.Errorf("synced before %v: sheet = %+v, %v; want below.go", synced, since, err)
		}
	}
}

func TestChangedBetweenSeesChangesWithoutLines(t *testing.T) {
	then := fileDiff{OldPath: "a.sh", NewPath: "b.sh", Mode: "100644", Diff: "@@ -1 +1 @@\n-a\n+b\n"}
	for name, change := range map[string]func(*fileDiff){
		"mode":    func(d *fileDiff) { d.Mode = "100755" },
		"source":  func(d *fileDiff) { d.OldPath = "c.sh" },
		"name":    func(d *fileDiff) { d.NewPath = "c.sh" },
		"deleted": func(d *fileDiff) { d.DeletedFile = true },
	} {
		now := then
		change(&now)
		if _, changed := changedBetween(then, now); !changed {
			t.Errorf("a new %s does not count as a change", name)
		}
	}
	if _, changed := changedBetween(then, then); changed {
		t.Error("the same diff counts as a change")
	}
	// Past the number of lines a character can stand for.
	var b strings.Builder
	for i := range 70000 {
		fmt.Fprintf(&b, "+%d\n", i)
	}
	long := then
	long.Diff = b.String()
	longer := long
	longer.Diff += "+x\n"
	if rf, changed := changedBetween(long, longer); !changed || rf.Additions != 1 || rf.Deletions != 0 {
		t.Errorf("one more line in a long file = %+v (changed %v), want 1 addition", rf, changed)
	}
}

// My comment on version 10 is newer than version 20, which I had not seen. A
// failed request must not make a later refresh map it by its time.
func TestReviewKeepsItsCommitWhenTheVersionsCannotBeRead(t *testing.T) {
	fake := rebasedReview(t)
	p := fake.project("g/r")
	versions := p.versions["1"]
	delete(p.versions, "1")
	h := newHarness(t, fake)
	for range 2 {
		pr, err := h.pr1(t)
		if err != nil {
			t.Fatal(err)
		}
		if lr := pr.LastReview; lr == nil || lr.CommitSHA != "head1" || lr.LinesChangedSince != nil || len(unviewed(pr)) != len(pr.Files) {
			t.Fatalf("last review = %+v, not viewed %v; want head1, an unknown count and nothing viewed", lr, unviewed(pr))
		}
	}
	p.versions["1"] = versions
	pr, err := h.pr1(t)
	if err != nil {
		t.Fatal(err)
	}
	if got := unviewed(pr); !slices.Equal(got, []string{"edited.go", "new.go", "renamed.go"}) {
		t.Errorf("not viewed = %v, want the files changed since version 10", got)
	}
}
