package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

func addPRs(fake *fakeGitHub, n int) {
	for i := 1; i <= n; i++ {
		fake.add("o/r", prJSON(fmt.Sprintf("PR_%d", i), i, fmt.Sprintf("h%d", i), "2026-12-08T10:00:00Z"))
	}
}

func TestTransient(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"bad gateway", &queryError{Status: http.StatusBadGateway}, true},
		{"gateway timeout", &queryError{Status: http.StatusGatewayTimeout}, true},
		{"timeout message", &queryError{Messages: []string{"Something went wrong while executing your query. This may be the result of a timeout."}}, true},
		{"server error", &queryError{Status: http.StatusInternalServerError}, false},
		{"validation", &queryError{Messages: []string{"Field 'x' doesn't exist"}, Validation: true}, false},
		{"held back", &queryError{cause: &fetch.RateLimitError{Host: "api.github.com"}}, false},
		{"rejected token", errUnauthorized, false},
		{"no token", fmt.Errorf("getting the token: %w", errors.New("gh failed")), false},
	} {
		if got := transient(tc.err); got != tc.want {
			t.Errorf("%s: transient = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestReviewItemsFailsFastOnARejectedToken(t *testing.T) {
	fake := newFake(t)
	fake.rejectGraphQL = true
	addPRs(fake, detailBatch+5) // two detail batches
	h := newHarness(t, fake, capabilities("github.com"))
	_, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if !errors.Is(err, errUnauthorized) {
		t.Errorf("err = %v, want errUnauthorized", err)
	}
	// The first batch tries the token and a fresh one; nothing is split,
	// and the second batch does not try again.
	if n := fake.count("unauthorized"); n != 2 {
		t.Errorf("rejected GraphQL requests = %d, want 2", n)
	}
	if h.tokens.forgot != 2 {
		t.Errorf("Forget called %d times, want 2", h.tokens.forgot)
	}
}

func TestReviewItemsDoesNotSplitOnAValidationError(t *testing.T) {
	fake := newFake(t)
	fake.invalidDetails = true
	addPRs(fake, 3)
	h := newHarness(t, fake, capabilities("github.com"))
	_, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err == nil {
		t.Error("err = nil, want the validation error")
	}
	if n := fake.count("invalid"); n != 1 {
		t.Errorf("detail queries = %d (%v), want 1 without splitting", n, fake.queries)
	}
}

func TestVolatileQuerySplitsOnceOnATimeout(t *testing.T) {
	fake := newFake(t)
	addPRs(fake, 3)
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := provider.WithManualRefresh(context.Background())
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}

	fake.reset()
	fake.failVolatileOver = 2
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Errorf("err = %v; both halves fit", err)
	}
	if fake.count("failed") != 1 || fake.count("volatile") != 2 {
		t.Errorf("queries = %v, want the batch, then both halves", fake.queries)
	}

	fake.reset()
	fake.failVolatileOver = 1
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err == nil {
		t.Error("err = nil, want the half that still times out")
	}
	if fake.count("failed") != 2 || fake.count("volatile") != 1 {
		t.Errorf("queries = %v, want the batch and its halves only", fake.queries)
	}
}

func TestReviewItemsGatesFieldsOnEnterpriseServer(t *testing.T) {
	fake := newFake(t)
	fake.missing = []string{"statusCheckRollup", "checksUrl", "rules(", "viewerLatestReviewRequest", "... on Bot", "stackEntry"}
	p := prJSON("PR_1", 1, "head1", "2026-12-08T10:00:00Z")
	p["viewerReviews"] = map[string]any{"nodes": []any{map[string]any{"submittedAt": "2026-12-03T08:00:00Z", "commit": map[string]any{"oid": "old1"}}}}
	fake.compares["old1...head1"] = []map[string]any{{"filename": "main.go", "additions": 3, "deletions": 1}}
	fake.add("o/r", p)
	h := newHarnessOn(t, fake, "ghe.example.com", capabilities("ghe.example.com"))
	ctx := provider.WithManualRefresh(context.Background())
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	pr := findPR(t, items, 1)
	if lr := pr.LastReview; lr == nil || !strings.HasSuffix(lr.ChangesSinceURL, "/pull/1/files/old1..head1") ||
		lr.LinesChangedSince == nil || *lr.LinesChangedSince != 4 {
		t.Errorf("last review = %+v, want the /files/ link and a count", lr)
	}
	if pr.CheckStatus.State != domain.ChecksNone {
		t.Errorf("checks = %+v", pr.CheckStatus)
	}
	// The volatile query, and a second client of the same server, reuse
	// the probed schema.
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	other := NewClient(h.client.server, h.client.account, h.tokens, h.client.deps)
	if _, err := other.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	if fake.count("schema") != 1 || fake.count("invalid") != 0 || fake.count("volatile") != 2 {
		t.Errorf("queries = %v, want one schema probe and no invalid query", fake.queries)
	}
}

func TestReviewItemsDoesNotProbeTheSchemaOnGitHubCom(t *testing.T) {
	fake := newFake(t)
	addPRs(fake, 1)
	h := newHarness(t, fake, capabilities("github.com"))
	if _, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	if fake.count("schema") != 0 {
		t.Errorf("queries = %v", fake.queries)
	}
}

func TestLinesSinceStaysUnknownUntilCounted(t *testing.T) {
	fake := newFake(t)
	p := prJSON("PR_1", 1, "head1", "2026-12-08T10:00:00Z")
	p["viewerReviews"] = map[string]any{"nodes": []any{map[string]any{"submittedAt": "2026-12-03T08:00:00Z", "commit": map[string]any{"oid": "old1"}}}}
	fake.add("o/r", p)
	fake.compares["old1...head1"] = []map[string]any{{"filename": "main.go", "additions": 30, "deletions": 7}}
	fake.compareStatus = http.StatusInternalServerError
	h := newHarness(t, fake, capabilities("github.com"))
	// Manual refreshes, so the list of open pull requests is not served
	// from the HTTP cache with an outdated update time.
	ctx := provider.WithManualRefresh(context.Background())
	lastReview := func() *domain.LastReview {
		t.Helper()
		items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
		if err != nil {
			t.Fatal(err)
		}
		return findPR(t, items, 1).LastReview
	}

	if lr := lastReview(); lr.LinesChangedSince != nil || lr.ChangesSinceURL == "" {
		t.Fatalf("after a failed comparison: %+v, want an unknown count with the link", lr)
	}
	// The next refresh, with the pull request unchanged, counts again and
	// saves the count.
	fake.compareStatus = 0
	if lr := lastReview(); lr.LinesChangedSince == nil || *lr.LinesChangedSince != 37 {
		t.Fatalf("after the retry: %+v, want 37", lr)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	if c := cached[0].PullRequest.LastReview.LinesChangedSince; c == nil || *c != 37 {
		t.Errorf("cached count = %v, want 37", c)
	}
	if fake.count("details") != 1 {
		t.Errorf("queries = %v; the retry needs no details", fake.queries)
	}

	// A comparison GitHub cannot make any more drops the dead link and is
	// not tried again.
	fake.mu.Lock()
	fake.prs["PR_1"]["updatedAt"] = "2026-12-09T10:00:00Z"
	fake.mu.Unlock()
	fake.compareStatus = http.StatusNotFound
	if lr := lastReview(); lr.LinesChangedSince != nil || lr.ChangesSinceURL != "" {
		t.Fatalf("after a 404: %+v, want no count and no link", lr)
	}
	fake.reset()
	lastReview()
	if n := fake.restCount("/repos/o/r/compare/old1...head1"); n != 0 {
		t.Errorf("comparisons after the 404 = %d, want 0", n)
	}
}

func TestVolatilePatchKeepsFilesSavedMeanwhile(t *testing.T) {
	fake := newFake(t)
	addPRs(fake, 1)
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := context.Background()
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	fake.prs["PR_1"]["mergeable"] = "CONFLICTING"
	// A viewed-state refresh saves a ticked file while the sync runs.
	fake.onVolatile = func() {
		cached, _ := h.store.CachedPullRequests(ctx, h.repo)
		pr := cached[0].PullRequest
		pr.Files[0].Viewed = true
		if err := h.store.SaveCachedPullRequests(ctx, h.repo, []domain.PullRequest{pr}, cached[0].FetchedAt); err != nil {
			t.Error(err)
		}
	}
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if pr := findPR(t, items, 1); pr.MergeState != domain.MergeConflicts || !pr.Files[0].Viewed {
		t.Errorf("shown = %s, viewed %v; want the patch on top of the ticked file", pr.MergeState, pr.Files[0].Viewed)
	}
	cached, _ := h.store.CachedPullRequests(ctx, h.repo)
	if pr := cached[0].PullRequest; pr.MergeState != domain.MergeConflicts || !pr.Files[0].Viewed {
		t.Errorf("saved = %s, viewed %v; want the patch on top of the ticked file", pr.MergeState, pr.Files[0].Viewed)
	}
}

func TestPartialListingShowsTheCachedRest(t *testing.T) {
	fake := newFake(t)
	addPRs(fake, 3)
	fake.perPage = 1
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := provider.WithManualRefresh(context.Background())
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	fake.failPage = 2
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err == nil {
		t.Error("err = nil, want the failed page")
	}
	if len(items) != 3 {
		t.Errorf("items = %d, want the listed one and the two cached ones", len(items))
	}
	if cached, _ := h.store.CachedPullRequests(ctx, h.repo); len(cached) != 3 {
		t.Errorf("cached = %d, want nothing pruned", len(cached))
	}
}

func TestListingPastThePageCapPrunesNothing(t *testing.T) {
	fake := newFake(t)
	addPRs(fake, listPages+2)
	h := newHarness(t, fake, capabilities("github.com"))
	ctx := provider.WithManualRefresh(context.Background())
	if _, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo}); err != nil {
		t.Fatal(err)
	}
	fake.perPage = 1 // listPages pages reach only listPages pull requests
	items, err := h.client.ReviewItems(ctx, []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != listPages {
		t.Errorf("items = %d, want %d", len(items), listPages)
	}
	if cached, _ := h.store.CachedPullRequests(ctx, h.repo); len(cached) != listPages+2 {
		t.Errorf("cached = %d, want those past the cap kept", len(cached))
	}
}

func TestReviewItemsDoesNotStackOnTheDefaultBranch(t *testing.T) {
	fake := newFake(t)
	at := "2026-12-08T10:00:00Z"
	release := prJSON("PR_1", 1, "h1", at)
	release["baseRefName"], release["headRefName"] = "production", "main"
	fake.add("o/r", release)
	for i := 2; i <= 4; i++ {
		fake.add("o/r", prJSON(fmt.Sprintf("PR_%d", i), i, fmt.Sprintf("h%d", i), at)) // into main
	}
	h := newHarness(t, fake, capabilities("github.com"))
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Stack != nil {
			t.Errorf("stack %+v; the release into production is not a stack bottom", it.Stack)
		}
	}
	if len(items) != 4 {
		t.Errorf("items = %d, want 4 single pull requests", len(items))
	}
}

func TestOwnPullRequestSkipsTheLastReview(t *testing.T) {
	fake := newFake(t)
	p := prJSON("PR_1", 1, "head1", "2026-12-08T10:00:00Z")
	p["author"], p["viewerDidAuthor"] = map[string]any{"login": "me"}, true
	// A reply in a thread on your own pull request is a review of yours.
	p["viewerReviews"] = map[string]any{"nodes": []any{map[string]any{"submittedAt": "2026-12-03T08:00:00Z", "commit": map[string]any{"oid": "old1"}}}}
	fake.compares["old1...head1"] = []map[string]any{{"filename": "main.go", "additions": 3, "deletions": 1}}
	fake.add("o/r", p)
	h := newHarness(t, fake, capabilities("github.com"))
	items, err := h.client.ReviewItems(context.Background(), []domain.RepoRef{h.repo})
	if err != nil {
		t.Fatal(err)
	}
	if pr := findPR(t, items, 1); !pr.AuthoredByMe || pr.LastReview != nil {
		t.Errorf("own pull request: authored %v, last review %+v; want none", pr.AuthoredByMe, pr.LastReview)
	}
	for _, r := range fake.rest {
		if strings.Contains(r, "/compare/") {
			t.Errorf("REST %v; your own pull request needs no comparison", fake.rest)
		}
	}
}
