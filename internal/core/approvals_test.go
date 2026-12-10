package core

import (
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func intPtr(n int) *int { return &n }

// TestApprovalRequirement covers the approvals check for each requirement a
// forge can report and for the repo's "Required approvals" setting.
func TestApprovalRequirement(t *testing.T) {
	changes := reviewer("bob", domain.ReviewerChangesRequested)
	unset := func(p *domain.PullRequest) { p.ApprovalRequirement = domain.ApprovalRequirement{} }
	tests := []struct {
		name     string
		pr       domain.PullRequest
		setting  *int
		check    ReadinessCheck
		approval ApprovalStatus
	}{
		{
			"forge requires none",
			newPR(1, mine(), approvals(0, 0)), nil,
			ReadinessCheck{CheckApprovals, true, 0, 0, 1},
			ApprovalStatus{Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}, Met: true},
		},
		{
			"forge reported nothing counts as none required",
			newPR(1, mine(), unset), nil,
			ReadinessCheck{CheckApprovals, true, 0, 0, 1},
			ApprovalStatus{Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}, Met: true},
		},
		{
			"forge requires two, one given",
			newPR(1, mine(), approvals(1, 2)), nil,
			ReadinessCheck{CheckApprovals, false, 1, 2, 0.5},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2}},
		},
		{
			"forge verdict met",
			newPR(1, mine(), verdict(1, true)), nil,
			ReadinessCheck{CheckApprovals, true, 1, 0, 1},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: true}, Met: true},
		},
		{
			"forge verdict not met",
			newPR(1, mine(), verdict(1, false)), nil,
			ReadinessCheck{CheckApprovals, false, 1, 0, 0},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict}},
		},
		{
			"setting of zero overrides a forge that requires two",
			newPR(1, mine(), approvals(0, 2)), intPtr(0),
			ReadinessCheck{CheckApprovals, true, 0, 0, 1},
			ApprovalStatus{Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}, FromSetting: true, Met: true},
		},
		{
			"setting of two overrides a forge that requires none",
			newPR(1, mine(), approvals(1, 0)), intPtr(2),
			ReadinessCheck{CheckApprovals, false, 1, 2, 0.5},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2}, FromSetting: true},
		},
		{
			"setting overrides a forge verdict",
			newPR(1, mine(), verdict(1, false)), intPtr(1),
			ReadinessCheck{CheckApprovals, true, 1, 1, 1},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 1}, FromSetting: true, Met: true},
		},
		{
			"changes requested fails a repo that requires none",
			newPR(1, mine(), approvals(0, 0), changes), nil,
			ReadinessCheck{CheckApprovals, false, 0, 0, 0},
			ApprovalStatus{Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}, Met: true, ChangesRequested: true},
		},
		{
			"changes requested fails a met verdict",
			newPR(1, mine(), verdict(2, true), changes), nil,
			ReadinessCheck{CheckApprovals, false, 2, 0, 0},
			ApprovalStatus{Given: 2, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: true}, Met: true, ChangesRequested: true},
		},
		{
			// GitLab: two of two approvals, but a code owner rule still
			// needs an approval, so approvals_left is not zero.
			"forge count reached but the forge says not met",
			newPR(1, mine(), func(p *domain.PullRequest) {
				p.Approvals = 2
				p.ApprovalRequirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2, Met: false}
			}), nil,
			ReadinessCheck{CheckApprovals, false, 2, 2, 2.0 / 3},
			ApprovalStatus{Given: 2, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2}},
		},
		{
			"forge count not reached but the forge says met",
			newPR(1, mine(), func(p *domain.PullRequest) {
				p.Approvals = 1
				p.ApprovalRequirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2, Met: true}
			}), nil,
			ReadinessCheck{CheckApprovals, true, 1, 2, 1},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2, Met: true}, Met: true},
		},
		{
			"a fixed setting decides by count, not by the forge's verdict",
			newPR(1, mine(), func(p *domain.PullRequest) {
				p.Approvals = 2
				p.ApprovalRequirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2, Met: false}
			}), intPtr(2),
			ReadinessCheck{CheckApprovals, true, 2, 2, 1},
			ApprovalStatus{Given: 2, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: 2}, FromSetting: true, Met: true},
		},
		{
			// Done exceeds Total; the frontend reads Approval to show
			// "1 approval, none required" rather than "1 of 0".
			"one approval where none is required",
			newPR(1, mine(), approvals(1, 0)), nil,
			ReadinessCheck{CheckApprovals, true, 1, 0, 1},
			ApprovalStatus{Given: 1, Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}, Met: true},
		},
		{
			"changes requested fails a setting of zero",
			newPR(1, mine(), changes), intPtr(0),
			ReadinessCheck{CheckApprovals, false, 0, 0, 0},
			ApprovalStatus{Requirement: domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}, FromSetting: true, Met: true, ChangesRequested: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := input(domain.ModeMyPRs, single(tt.pr))
			in.Repos[0].RequiredApprovals = tt.setting
			m := BuildDashboard(in).Items[0].PRs[0].Mine
			if m.Checks[0] != tt.check {
				t.Errorf("approvals check\n got %+v\nwant %+v", m.Checks[0], tt.check)
			}
			if m.Approval != tt.approval {
				t.Errorf("approval\n got %+v\nwant %+v", m.Approval, tt.approval)
			}

			// "Reviewing" mode shows the same status.
			rin := input(domain.ModeReviewing, single(tt.pr))
			rin.Repos[0].RequiredApprovals = tt.setting
			if r := BuildDashboard(rin).Items[0].PRs[0].Review; r.Approval != tt.approval {
				t.Errorf("reviewing approval\n got %+v\nwant %+v", r.Approval, tt.approval)
			}
		})
	}
}

// A repo without required reviews (such as a personal project where the
// pull requests are opened under your own account) must let a pull request
// with passing CI and no open threads become ready to merge, and it then
// sorts right after the ones that need your action.
func TestRepoWithoutRequiredReviewsIsReadyToMerge(t *testing.T) {
	v := BuildDashboard(input(domain.ModeMyPRs,
		single(newPR(1, mine(), approvals(0, 0), reviewerActivity(10))),
		single(newPR(2, mine(), approvals(0, 1), reviewerActivity(5))),
		single(newPR(3, mine(), approvals(0, 0), reviewerActivity(20), ci(domain.ChecksFailing))),
	))
	byNumber := map[int]*PRMine{}
	for _, iv := range v.Items {
		byNumber[iv.PRs[0].Number] = iv.PRs[0].Mine
	}
	if m := byNumber[1]; !m.Ready || !m.ReadyToMerge || m.WaitingOnReviewers || m.NeedsMyAction || m.Readiness != 1 {
		t.Errorf("pull request without required reviews = %+v", *m)
	}
	if m := byNumber[2]; m.Ready || !m.WaitingOnReviewers {
		t.Errorf("pull request needing one approval = %+v", *m)
	}
	if got := numbers(v); !slices.Equal(got, []string{"3", "1", "2"}) {
		t.Errorf("order = %v; want needs me, ready to merge, waiting on reviewers", got)
	}
	if h := *v.MyPRs; h != (MyPRsHeader{NeedYouCount: 1, WaitingOnReviewersCount: 1, ReadyCount: 1, PRCount: 3, Readiness: 2.5 / 3}) {
		t.Errorf("header = %+v", h)
	}
}

// A forge without thread resolution gets no threads check, and the
// readiness is the mean of the three remaining checks. Its threads are
// ignored altogether: none awaits you or the reviewer, and no author reply
// is flagged.
func TestNoThreadsCheckWithoutThreadResolution(t *testing.T) {
	noResolution := domain.Capabilities{ThreadResolution: false, CommitsBehind: true}
	awaitsMe := thread(domain.Thread{ID: "t1", LastCommentAuthor: "bob"})
	awaitsReviewer := thread(domain.Thread{ID: "t2", LastCommentAuthor: viewer, LastCommentByMe: true})
	in := input(domain.ModeMyPRs, single(newPR(1, mine(), approvals(0, 0), ci(domain.ChecksFailing), awaitsMe)),
		single(newPR(2, mine(), approvals(0, 0), awaitsReviewer)))
	in.Repos[0].Capabilities = noResolution
	v := BuildDashboard(in)
	for _, iv := range v.Items {
		m := iv.PRs[0].Mine
		if m.OpenThreads != 0 || m.ResolvedThreads != 0 || len(m.ThreadsAwaitingMe) != 0 ||
			slices.Contains(m.ActionReasons, ReasonThreadAwaitsYou) || m.WaitingOnReviewers {
			t.Errorf("pull request %d = %+v; want its threads ignored", iv.PRs[0].Number, *m)
		}
	}
	if h := *v.MyPRs; h.WaitingOnReviewersCount != 0 {
		t.Errorf("header = %+v; want nobody waiting on reviewers", h)
	}

	// "Reviewing" mode: a thread you started where the author replied.
	rin := input(domain.ModeReviewing, single(newPR(3, thread(domain.Thread{ID: "t3", StartedByMe: true, LastCommentAuthor: "alice"}))))
	rin.Repos[0].Capabilities = noResolution
	r := BuildDashboard(rin)
	if rv := r.Items[0].PRs[0].Review; len(rv.MyOpenThreads) != 0 || rv.AuthorRepliedThreads != 0 || rv.Totals.AuthorReplied {
		t.Errorf("review = %+v; want no open threads and no author reply", *rv)
	}
	if r.Reviewing.AuthorRepliedCount != 0 {
		t.Errorf("header = %+v; want no author replies", *r.Reviewing)
	}
	// The same thread counts on a forge that resolves threads.
	rin.Repos[0].Capabilities = allCaps
	if rv := BuildDashboard(rin).Items[0].PRs[0].Review; rv.AuthorRepliedThreads != 1 {
		t.Errorf("with thread resolution, author replied threads = %d, want 1", rv.AuthorRepliedThreads)
	}

	in = input(domain.ModeMyPRs, single(newPR(1, mine(), approvals(0, 0), ci(domain.ChecksFailing))))
	in.Repos[0].Capabilities = noResolution
	iv := BuildDashboard(in).Items[0]
	m := iv.PRs[0].Mine
	kinds := []ReadinessCheckKind{}
	for _, c := range m.Checks {
		kinds = append(kinds, c.Kind)
	}
	if !slices.Equal(kinds, []ReadinessCheckKind{CheckApprovals, CheckCI, CheckConflicts}) {
		t.Errorf("checks = %v", kinds)
	}
	if m.Readiness != 2.0/3 || m.Ready {
		t.Errorf("readiness = %v, ready = %v", m.Readiness, m.Ready)
	}
	if iv.Repo.Capabilities != in.Repos[0].Capabilities {
		t.Errorf("repo capabilities = %+v; want them passed through", iv.Repo.Capabilities)
	}
}
