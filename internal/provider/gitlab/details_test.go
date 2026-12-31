package gitlab

import (
	"context"
	"reflect"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestFilesSinceReviewCountsLinesFromTheDiffs(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head2", "2026-12-08T10:00:00Z"))
	fake.project("g/r").versions["1"] = []map[string]any{version(20, "head2", "2026-12-07T10:00:00Z"), version(10, "head1", "2026-12-05T10:00:00Z")}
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

func TestApprovalRules(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head1", "2026-12-08T10:00:00Z"))
	h := newHarness(t, fake)
	pr := domain.PullRequest{Number: 1}
	// GitLab Free has no rules and answers 404.
	got, err := h.client.ApprovalRules(context.Background(), h.repo, pr)
	if err != nil || len(got.Rules) != 0 {
		t.Errorf("without rules: %+v, %v", got, err)
	}
	user := func(n string) map[string]any { return map[string]any{"username": n} }
	fake.approvalState = map[string]any{"rules": []any{
		map[string]any{"name": "All Members", "rule_type": "any_approver", "approvals_required": 1, "approved": true,
			"approved_by": []any{user("bob")}, "eligible_approvers": []any{user("bob"), user("carol")}},
		map[string]any{"name": "Security", "rule_type": "regular", "approvals_required": 2, "approved": false,
			"approved_by": []any{}, "eligible_approvers": []any{user("dave"), user("erin")}},
	}}
	got, err = h.client.ApprovalRules(context.Background(), h.repo, pr)
	want := []domain.ApprovalRule{
		{Name: "Anyone who may approve", Required: 1, Met: true, ApprovedBy: []string{"bob"}, Eligible: []string{}},
		{Name: "Security", Required: 2, ApprovedBy: []string{}, Eligible: []string{"dave", "erin"}},
	}
	if err != nil || !reflect.DeepEqual(got.Rules, want) {
		t.Errorf("rules = %+v, %v", got.Rules, err)
	}
}

func TestChecksListThePipelinesJobsInStageOrder(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head1", "2026-12-08T10:00:00Z"))
	fake.details = map[string]map[string]any{"Checks": {"mergeRequest": map[string]any{"headPipeline": map[string]any{
		"path": "/g/r/-/pipelines/7", "status": "FAILED", "startedAt": "2026-12-08T10:00:00Z", "finishedAt": "2026-12-08T10:05:00Z",
		"jobs": map[string]any{"pageInfo": map[string]any{"hasNextPage": true}, "nodes": []any{
			map[string]any{"name": "deploy", "status": "CREATED", "stage": map[string]any{"name": "deploy"}, "webPath": nil,
				"downstreamPipeline": map[string]any{"path": "/g/other/-/pipelines/8"}},
			map[string]any{"name": "lint", "status": "FAILED", "allowFailure": true, "stage": map[string]any{"name": "test"}, "webPath": "/g/r/-/jobs/1"},
		}},
	}}}}
	h := newHarness(t, fake)
	got, err := h.client.Checks(context.Background(), h.repo, domain.PullRequest{Number: 1})
	if err != nil || len(got.Runs) != 1 || !got.Truncated {
		t.Fatalf("checks = %+v, %v", got, err)
	}
	run := got.Runs[0]
	if run.State != domain.JobFailed || run.URL != "https://gl.example.com/g/r/-/pipelines/7" || run.StartedAt == nil || run.FinishedAt == nil {
		t.Errorf("run = %+v", run)
	}
	want := []domain.Job{
		{Name: "lint", Stage: "test", URL: "https://gl.example.com/g/r/-/jobs/1", State: domain.JobFailed, MayFail: true},
		{Name: "deploy", Stage: "deploy", URL: "https://gl.example.com/g/other/-/pipelines/8", State: domain.JobPending},
	}
	if !reflect.DeepEqual(run.Jobs, want) {
		t.Errorf("jobs = %+v", run.Jobs)
	}

	fake.details["Checks"] = map[string]any{"mergeRequest": nil}
	if _, err := h.client.Checks(context.Background(), h.repo, domain.PullRequest{Number: 1}); err == nil {
		t.Error("want an error for a merge request that is gone")
	}
}

func TestDiscussionsLeaveOutNotesAndPlainComments(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head1", "2026-12-08T10:00:00Z"))
	n := func(author, url string, system bool, position any) map[string]any {
		return map[string]any{"system": system, "bodyHtml": "<p>Hi</p>", "url": url, "createdAt": "2026-12-08T10:00:00Z",
			"author": map[string]any{"username": author}, "position": position}
	}
	notes := func(ns ...any) map[string]any {
		return map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": ns}
	}
	fake.details = map[string]map[string]any{"Discussions": {"mergeRequest": map[string]any{"discussions": map[string]any{
		"pageInfo": map[string]any{"hasNextPage": false},
		"nodes": []any{
			map[string]any{"id": "D1", "resolvable": false, "notes": notes(n("bob", "https://n/1", false, nil))},
			map[string]any{"id": "D2", "resolvable": true, "resolved": false, "notes": notes(
				n("bob", "https://n/2", false, map[string]any{"filePath": "a.go", "newLine": nil, "oldLine": 7}),
				n("alice", "https://n/3", true, nil),
				n("alice", "https://n/4", false, nil))},
		},
	}}}}
	h := newHarness(t, fake)
	got, err := h.client.Discussions(context.Background(), h.repo, domain.PullRequest{Number: 1})
	if err != nil || len(got) != 1 {
		t.Fatalf("discussions = %+v, %v", got, err)
	}
	if d := got[0]; d.ID != "D2" || d.URL != "https://n/2" || d.Path != "a.go" || d.Line != 7 || len(d.Comments) != 2 || d.Comments[1].URL != "https://n/4" {
		t.Errorf("discussion = %+v", d)
	}
}

func TestCards(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head1", "2026-12-08T10:00:00Z"))
	commit := map[string]any{"sha": "abc", "title": "Fix it", "authoredDate": "2026-12-08T10:00:00Z", "authorName": "Bob B", "author": map[string]any{"username": "bob"}}
	mr := func(fields map[string]any) map[string]any { return map[string]any{"mergeRequest": fields} }
	fake.details = map[string]map[string]any{
		"Author":   mr(map[string]any{"author": map[string]any{"name": "Alice A", "avatarUrl": "/uploads/a.png"}}),
		"RepoInfo": mr(map[string]any{"targetProject": map[string]any{"description": "A repo", "repository": map[string]any{"rootRef": "main"}}}),
		"Branches": mr(map[string]any{"commitCount": 4, "commits": map[string]any{"nodes": []any{commit}},
			"targetProject": map[string]any{"repository": map[string]any{"lastCommit": nil}}}),
	}
	fake.project("g/r").diverged["1"] = 9
	h := newHarness(t, fake)
	ctx, pr := context.Background(), domain.PullRequest{Number: 1, BaseBranch: "main"}
	if p, err := h.client.Author(ctx, h.repo, pr); err != nil || p != (domain.Person{Name: "Alice A", AvatarURL: "https://gl.example.com/uploads/a.png"}) {
		t.Errorf("author = %+v, %v", p, err)
	}
	if r, err := h.client.RepoInfo(ctx, h.repo, pr); err != nil || r != (domain.RepoInfo{Description: "A repo", DefaultBranch: "main"}) {
		t.Errorf("repo = %+v, %v", r, err)
	}
	b, err := h.client.Branches(ctx, h.repo, pr)
	if err != nil || b.Ahead != 4 || b.Behind != 9 || b.Base != nil || b.Head == nil || b.Head.Author != "bob" {
		t.Errorf("branches = %+v, %v", b, err)
	}
}

func TestActivityKeepsPushesCommentsAndVerdicts(t *testing.T) {
	fake := newFake(t)
	fake.add("g/r", mrJSON(1, "head1", "2026-12-08T10:00:00Z"))
	fake.details = map[string]map[string]any{"Activity": {"mergeRequest": map[string]any{
		"labels":    map[string]any{"nodes": []any{map[string]any{"title": "bug"}}},
		"milestone": map[string]any{"title": "v1", "webPath": "/g/r/-/milestones/1", "dueDate": "2026-12-24T00:00:00Z"},
		"notes": map[string]any{"nodes": []any{
			note("alice", "2026-12-01T10:00:00Z", true, "commit"),
			note("alice", "2026-12-01T11:00:00Z", true, "title"),
			note("bob", "2026-12-02T10:00:00Z", false, ""),
			note("bob", "2026-12-03T10:00:00Z", true, "approved"),
		}},
	}}}
	h := newHarness(t, fake)
	got, err := h.client.Activity(context.Background(), h.repo, domain.PullRequest{Number: 1})
	if err != nil || len(got.Events) != 3 || got.Milestone == nil || *got.Milestone != (domain.Milestone{Title: "v1", URL: "https://gl.example.com/g/r/-/milestones/1", DueOn: "2026-12-24"}) {
		t.Fatalf("activity = %+v, %v", got, err)
	}
	if e := got.Events; e[0].Kind != domain.ActivityApproved || e[1].Kind != domain.ActivityCommented || e[2].Kind != domain.ActivityPushed {
		t.Errorf("events = %+v", e)
	}
}
