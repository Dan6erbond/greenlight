package github

import (
	"context"
	"errors"
	"slices"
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

func TestApprovalConditionsComeFromRulesetsAndProtection(t *testing.T) {
	fake := newFake(t)
	fake.repos["o/r"] = nil
	fake.details = map[string]map[string]any{"ApprovalRules": {"baseRef": map[string]any{
		"rules": map[string]any{"nodes": []any{
			map[string]any{"parameters": nil},
			map[string]any{"parameters": map[string]any{}}, // another kind of rule
			map[string]any{"parameters": map[string]any{"requireCodeOwnerReview": true}},
		}},
		"branchProtectionRule": map[string]any{"dismissesStaleReviews": true},
	}}}
	h := newHarness(t, fake, capabilities("github.com"))
	got, err := h.client.ApprovalRules(context.Background(), h.repo, reviewedPR())
	if err != nil || !slices.Equal(got.Conditions, []domain.ApprovalCondition{domain.ApprovalCodeOwners, domain.ApprovalStaleDismissed}) {
		t.Errorf("conditions = %v, %v", got.Conditions, err)
	}
	fake.details["ApprovalRules"] = map[string]any{"baseRef": nil}
	if got, err := h.client.ApprovalRules(context.Background(), h.repo, reviewedPR()); err != nil || len(got.Conditions) != 0 {
		t.Errorf("without a base branch: %v, %v", got.Conditions, err)
	}
}

func TestChecksGroupJobsByWorkflowRun(t *testing.T) {
	fake := newFake(t)
	fake.repos["o/r"] = nil
	actions := map[string]any{"id": "S1", "status": "COMPLETED", "conclusion": "FAILURE", "app": map[string]any{"name": "GitHub Actions"},
		"workflowRun": map[string]any{"url": "https://github.com/o/r/actions/runs/1", "workflow": map[string]any{"name": "CI"}}}
	run := func(name, status, conclusion, start, end string, suite map[string]any) map[string]any {
		m := map[string]any{"__typename": "CheckRun", "name": name, "status": status, "conclusion": nil, "startedAt": start,
			"completedAt": nil, "detailsUrl": "https://ci/" + name, "url": "https://github.com/" + name, "checkSuite": suite}
		if conclusion != "" {
			m["conclusion"], m["completedAt"] = conclusion, end
		}
		return m
	}
	fake.details = map[string]map[string]any{"Checks": {"statusCheckRollup": map[string]any{"contexts": map[string]any{
		"pageInfo": map[string]any{"hasNextPage": false},
		"nodes": []any{
			run("build", "COMPLETED", "SUCCESS", "2026-12-08T10:00:00Z", "2026-12-08T10:02:00Z", actions),
			map[string]any{"__typename": "StatusContext", "context": "coverage", "description": "81%", "state": "SUCCESS", "targetUrl": "https://cov"},
			run("test", "COMPLETED", "FAILURE", "2026-12-08T10:01:00Z", "2026-12-08T10:06:00Z", actions),
			run("scan", "IN_PROGRESS", "", "2026-12-08T10:01:00Z", "", map[string]any{"id": "S2", "status": "IN_PROGRESS", "url": "https://github.com/s2", "app": map[string]any{"name": "Scanner"}}),
			nil, // a check the token may not read
		},
	}}}}
	h := newHarness(t, fake, capabilities("github.com"))
	got, err := h.client.Checks(context.Background(), h.repo, reviewedPR())
	if err != nil || len(got.Runs) != 3 || got.Truncated || !got.Unreadable {
		t.Fatalf("checks = %+v, %v", got, err)
	}
	ci := got.Runs[0]
	if ci.Name != "CI" || ci.State != domain.JobFailed || ci.URL != "https://github.com/o/r/actions/runs/1" || len(ci.Jobs) != 2 ||
		ci.StartedAt == nil || ci.FinishedAt == nil || ci.FinishedAt.Sub(*ci.StartedAt).Minutes() != 6 {
		t.Errorf("workflow run = %+v", ci)
	}
	if s := got.Runs[1]; s.Name != "Scanner" || s.State != domain.JobRunning || s.FinishedAt != nil {
		t.Errorf("app's run = %+v", s)
	}
	if s := got.Runs[2]; s.State != "" || len(s.Jobs) != 1 || s.Jobs[0].Description != "81%" || s.Jobs[0].State != domain.JobSucceeded {
		t.Errorf("statuses = %+v", s)
	}
	if fake.count("Checks") != 1 {
		t.Errorf("queries = %v, want one", fake.queries)
	}
}

func TestDiscussionsKeepTheirPlaceAndComments(t *testing.T) {
	fake := newFake(t)
	fake.repos["o/r"] = nil
	comment := func(author any, url string) map[string]any {
		return map[string]any{"author": author, "url": url, "createdAt": "2026-12-08T10:00:00Z", "bodyHTML": "<p>Hi</p>"}
	}
	fake.details = map[string]map[string]any{"Discussions": {"reviewThreads": map[string]any{
		"pageInfo": map[string]any{"hasNextPage": false},
		"nodes": []any{
			map[string]any{"id": "T1", "path": "a.go", "line": nil, "originalLine": 12, "isOutdated": true, "isResolved": false, "comments": map[string]any{
				"pageInfo": map[string]any{"hasNextPage": true},
				"nodes":    []any{comment(map[string]any{"login": "bob"}, "https://c/1"), comment(nil, "https://c/2")}}},
			map[string]any{"id": "T2", "path": "b.go", "line": 3, "isResolved": true, "comments": map[string]any{"nodes": []any{comment(nil, "https://c/3")}}},
		},
	}}}
	h := newHarness(t, fake, capabilities("github.com"))
	got, err := h.client.Discussions(context.Background(), h.repo, reviewedPR())
	if err != nil || len(got) != 2 {
		t.Fatalf("discussions = %+v, %v", got, err)
	}
	if d := got[0]; d.URL != "https://c/1" || d.Line != 12 || !d.Outdated || d.Resolved || !d.Truncated || len(d.Comments) != 2 ||
		d.Comments[0].Author != "bob" || d.Comments[0].HTML != "<p>Hi</p>" {
		t.Errorf("first = %+v", d)
	}
	if d := got[1]; d.Line != 3 || !d.Resolved || d.Truncated {
		t.Errorf("second = %+v", d)
	}
}

func TestCards(t *testing.T) {
	fake := newFake(t)
	fake.repos["o/r"] = nil
	commit := map[string]any{"oid": "abc", "messageHeadline": "Fix it", "committedDate": "2026-12-08T10:00:00Z", "author": map[string]any{"name": "Bob B", "user": nil}}
	fake.details = map[string]map[string]any{
		"Author":   {"author": map[string]any{"name": "Alice A", "avatarUrl": "https://avatars/1"}},
		"RepoInfo": {"baseRepository": map[string]any{"description": nil, "defaultBranchRef": map[string]any{"name": "main"}}},
		"Branches": {"commits": map[string]any{"totalCount": 4, "nodes": []any{map[string]any{"commit": commit}}}, "baseRef": nil},
	}
	h := newHarness(t, fake, capabilities("github.com"))
	ctx, pr := context.Background(), reviewedPR()
	if p, err := h.client.Author(ctx, h.repo, pr); err != nil || p != (domain.Person{Name: "Alice A", AvatarURL: "https://avatars/1"}) {
		t.Errorf("author = %+v, %v", p, err)
	}
	if r, err := h.client.RepoInfo(ctx, h.repo, pr); err != nil || r != (domain.RepoInfo{DefaultBranch: "main"}) {
		t.Errorf("repo = %+v, %v", r, err)
	}
	pr.CommitsBehind = 5
	b, err := h.client.Branches(ctx, h.repo, pr)
	if err != nil || b.Ahead != 4 || b.Behind != 5 || b.Base != nil || b.Head == nil || b.Head.Author != "Bob B" || b.Head.Title != "Fix it" {
		t.Errorf("branches = %+v, %v", b, err)
	}
}

func TestActivityIsLatestFirst(t *testing.T) {
	fake := newFake(t)
	fake.repos["o/r"] = nil
	bob := map[string]any{"login": "bob"}
	commit := func(at string) map[string]any {
		return map[string]any{"__typename": "PullRequestCommit", "url": "https://c", "commit": map[string]any{"committedDate": at, "author": map[string]any{"user": map[string]any{"login": "alice"}}}}
	}
	fake.details = map[string]map[string]any{"Activity": {
		"labels":    map[string]any{"nodes": []any{map[string]any{"name": "bug"}}},
		"milestone": map[string]any{"title": "v1", "url": "https://m", "dueOn": "2026-12-24T00:00:00Z"},
		"timelineItems": map[string]any{"nodes": []any{
			commit("2026-12-01T10:00:00Z"), commit("2026-12-01T11:00:00Z"),
			map[string]any{"__typename": "IssueComment", "url": "https://i", "createdAt": "2026-12-02T10:00:00Z", "author": bob},
			map[string]any{"__typename": "PullRequestReview", "submittedAt": nil, "state": "PENDING", "author": bob},
			map[string]any{"__typename": "PullRequestReview", "submittedAt": "2026-12-03T10:00:00Z", "state": "APPROVED", "author": bob},
		}},
	}}
	h := newHarness(t, fake, capabilities("github.com"))
	got, err := h.client.Activity(context.Background(), h.repo, reviewedPR())
	if err != nil || len(got.Events) != 3 || !slices.Equal(got.Labels, []string{"bug"}) || got.Milestone == nil || got.Milestone.DueOn != "2026-12-24" {
		t.Fatalf("activity = %+v, %v", got, err)
	}
	if e := got.Events; e[0].Kind != domain.ActivityApproved || e[1].Kind != domain.ActivityCommented || e[1].Author != "bob" ||
		e[2].Kind != domain.ActivityPushed || e[2].Author != "alice" || e[2].At.Hour() != 11 {
		t.Errorf("events = %+v", e)
	}
}
