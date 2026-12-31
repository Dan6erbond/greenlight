package core

import (
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestMyPRsOnlyMine(t *testing.T) {
	in := input(domain.ModeMyPRs,
		single(newPR(1, mine())),
		single(newPR(2)),
		single(newPR(3, mine(), draft())),
		single(newPR(4, author("Me"))),
	)
	in.Filter = domain.FilterNotMine // ignored in "My PRs" mode
	in.Sort = domain.SortQuickWins   // not a "My PRs" sort
	v := BuildDashboard(in)
	if got := numbers(v); !slices.Equal(got, []string{"1", "4"}) {
		t.Errorf("items = %v", got)
	}
	if v.Filter != "" || v.Sort != domain.SortNeedsMyAction || v.MyPRs == nil || v.Reviewing != nil {
		t.Errorf("view settings = filter %q, sort %q", v.Filter, v.Sort)
	}

	in.ShowDrafts = true
	if got := numbers(BuildDashboard(in)); !slices.Equal(got, []string{"1", "3", "4"}) {
		t.Errorf("with drafts = %v", got)
	}
}

func TestMyPRsReadinessChecks(t *testing.T) {
	resolved := domain.Thread{Resolved: true, LastCommentAuthor: "bob"}
	open := domain.Thread{LastCommentAuthor: viewer, LastCommentByMe: true}
	tests := []struct {
		name      string
		pr        domain.PullRequest
		checks    []ReadinessCheck
		readiness float64
		ready     bool
	}{
		{
			"everything passes",
			newPR(1, mine(), approvals(2, 2), thread(resolved)),
			[]ReadinessCheck{
				{CheckApprovals, true, 2, 2, 1},
				{CheckThreads, true, 1, 1, 1},
				{CheckCI, true, 1, 1, 1},
				{CheckConflicts, true, 1, 1, 1},
			},
			1, true,
		},
		{
			"partial approvals and threads, failing CI, conflicts",
			newPR(1, mine(), approvals(1, 2), thread(resolved), thread(open), ci(domain.ChecksFailing), mergeable(domain.MergeConflicts)),
			[]ReadinessCheck{
				{CheckApprovals, false, 1, 2, 0.5},
				{CheckThreads, false, 1, 2, 0.5},
				{CheckCI, false, 0, 1, 0},
				{CheckConflicts, false, 0, 1, 0},
			},
			0.25, false,
		},
		{
			"no approvals required passes without any",
			newPR(1, mine(), approvals(0, 0)),
			[]ReadinessCheck{
				{CheckApprovals, true, 0, 0, 1},
				{CheckThreads, true, 0, 0, 1},
				{CheckCI, true, 1, 1, 1},
				{CheckConflicts, true, 1, 1, 1},
			},
			1, true,
		},
		{
			"changes requested voids the approvals",
			newPR(1, mine(), approvals(2, 2), reviewer("bob", domain.ReviewerChangesRequested)),
			[]ReadinessCheck{
				{CheckApprovals, false, 2, 2, 0},
				{CheckThreads, true, 0, 0, 1},
				{CheckCI, true, 1, 1, 1},
				{CheckConflicts, true, 1, 1, 1},
			},
			0.75, false,
		},
		{
			"no CI and unknown mergeability pass, pending CI does not",
			newPR(1, mine(), approvals(1, 1), ci(domain.ChecksPending), mergeable(domain.MergeUnknown)),
			[]ReadinessCheck{
				{CheckApprovals, true, 1, 1, 1},
				{CheckThreads, true, 0, 0, 1},
				{CheckCI, false, 0, 1, 0},
				{CheckConflicts, true, 1, 1, 1},
			},
			0.75, false,
		},
		{
			"CI waiting for a manual job does not pass",
			newPR(1, mine(), approvals(1, 1), ci(domain.ChecksManual)),
			[]ReadinessCheck{
				{CheckApprovals, true, 1, 1, 1},
				{CheckThreads, true, 0, 0, 1},
				{CheckCI, false, 0, 1, 0},
				{CheckConflicts, true, 1, 1, 1},
			},
			0.75, false,
		},
		{
			"CI none passes",
			newPR(1, mine(), approvals(1, 1), ci(domain.ChecksNone)),
			[]ReadinessCheck{
				{CheckApprovals, true, 1, 1, 1},
				{CheckThreads, true, 0, 0, 1},
				{CheckCI, true, 1, 1, 1},
				{CheckConflicts, true, 1, 1, 1},
			},
			1, true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := BuildDashboard(input(domain.ModeMyPRs, single(tt.pr))).Items[0].PRs[0].Mine
			if !slices.Equal(m.Checks, tt.checks) {
				t.Errorf("checks\n got %+v\nwant %+v", m.Checks, tt.checks)
			}
			if m.Readiness != tt.readiness || m.Ready != tt.ready {
				t.Errorf("readiness = %v, ready = %v", m.Readiness, m.Ready)
			}
		})
	}
}

func TestMyPRsNeedsMyAction(t *testing.T) {
	tests := []struct {
		name    string
		pr      domain.PullRequest
		reasons []ActionReason
		waiting bool
	}{
		{"nothing to do, waiting for approvals", newPR(1, mine(), approvals(0, 1)), []ActionReason{}, true},
		{"nothing to do, approved", newPR(1, mine(), approvals(1, 1)), []ActionReason{}, false},
		{"changes requested", newPR(1, mine(), reviewer("bob", domain.ReviewerChangesRequested)), []ActionReason{ReasonChangesRequested}, false},
		{"CI failing", newPR(1, mine(), ci(domain.ChecksFailing)), []ActionReason{ReasonCIFailing}, false},
		{"conflicts", newPR(1, mine(), mergeable(domain.MergeConflicts)), []ActionReason{ReasonConflicts}, false},
		{
			"reviewer commented last in an unresolved thread",
			newPR(1, mine(), thread(domain.Thread{LastCommentAuthor: "bob"})),
			[]ActionReason{ReasonThreadAwaitsYou}, false,
		},
		{
			"I answered last, so the reviewer owes an answer",
			newPR(1, mine(), approvals(1, 1), thread(domain.Thread{LastCommentAuthor: viewer, LastCommentByMe: true})),
			[]ActionReason{}, true,
		},
		{
			"my login wrote last even without the flag",
			newPR(1, mine(), approvals(1, 1), thread(domain.Thread{LastCommentAuthor: "ME"})),
			[]ActionReason{}, true,
		},
		{
			"I answered last but also have to fix CI",
			newPR(1, mine(), approvals(1, 1), ci(domain.ChecksFailing), thread(domain.Thread{LastCommentAuthor: viewer, LastCommentByMe: true})),
			[]ActionReason{ReasonCIFailing}, false,
		},
		{
			"missing approvals but changes requested needs me, not the reviewers",
			newPR(1, mine(), approvals(0, 1), reviewer("bob", domain.ReviewerChangesRequested)),
			[]ActionReason{ReasonChangesRequested}, false,
		},
		{
			"resolved thread needs nothing",
			newPR(1, mine(), approvals(1, 1), thread(domain.Thread{Resolved: true, LastCommentAuthor: "bob"})),
			[]ActionReason{}, false,
		},
		{
			"several reasons at once",
			newPR(1, mine(), ci(domain.ChecksFailing), mergeable(domain.MergeConflicts), reviewer("bob", domain.ReviewerChangesRequested)),
			[]ActionReason{ReasonChangesRequested, ReasonCIFailing, ReasonConflicts}, false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := BuildDashboard(input(domain.ModeMyPRs, single(tt.pr))).Items[0].PRs[0].Mine
			if !slices.Equal(m.ActionReasons, tt.reasons) || m.NeedsMyAction != (len(tt.reasons) > 0) {
				t.Errorf("reasons = %v, needs action = %v", m.ActionReasons, m.NeedsMyAction)
			}
			if m.WaitingOnReviewers != tt.waiting {
				t.Errorf("waiting on reviewers = %v", m.WaitingOnReviewers)
			}
		})
	}
}

func TestMyPRsStackReadinessAndBlockedByBelow(t *testing.T) {
	bottom := newPR(1, mine(), approvals(0, 1))                        // waiting for an approval
	middle := newPR(2, mine(), approvals(1, 1))                        // ready, but the bottom is open
	top := newPR(3, mine(), approvals(1, 1), ci(domain.ChecksFailing)) // not ready
	other := newPR(4, author("bob"), approvals(1, 1))                  // not mine: dimmed

	v := BuildDashboard(input(domain.ModeMyPRs, stack("s", bottom, middle, top, other)))
	iv := v.Items[0]
	blocked := []bool{}
	dimmed := []bool{}
	for _, pv := range iv.PRs[:3] {
		blocked = append(blocked, pv.Mine.BlockedByBelow)
		dimmed = append(dimmed, pv.Dimmed)
	}
	if !slices.Equal(blocked, []bool{false, true, false}) {
		t.Errorf("blocked by below = %v", blocked)
	}
	if !slices.Equal(dimmed, []bool{false, false, false}) {
		t.Errorf("dimmed = %v", dimmed)
	}
	// Someone else's pull request is dimmed and gets no "My PRs" figures, so
	// it is never "blocked by below", "needs my action" or ready.
	if o := iv.PRs[3]; !o.Dimmed || o.Mine != nil || o.Number != 4 || o.CheckStatus.State != domain.ChecksPassing || !o.WaitingSince.Equal(at(0)) {
		t.Errorf("dimmed pull request = %+v", o)
	}
	if iv.PRs[1].Mine.ReadyToMerge || iv.Readiness.ReadyToMerge {
		t.Error("a pull request blocked by the one below is not ready to merge")
	}
	r := iv.Readiness
	// Bottom 0.75, middle 1, top 0.75; the dimmed pull request is not counted.
	want := ItemReadiness{Readiness: 2.5 / 3, Ready: false, ReadyCount: 1, PRCount: 3, NeedsMyAction: true}
	if *r != want {
		t.Errorf("stack readiness\n got %+v\nwant %+v", *r, want)
	}
	if h := *v.MyPRs; h != (MyPRsHeader{NeedYouCount: 1, WaitingOnReviewersCount: 1, ReadyCount: 1, PRCount: 3, Readiness: 2.5 / 3}) {
		t.Errorf("header = %+v", h)
	}

	// A single pull request is never blocked by one below.
	s := BuildDashboard(input(domain.ModeMyPRs, single(middle))).Items[0].PRs[0].Mine
	if s.BlockedByBelow || !s.Ready || !s.ReadyToMerge {
		t.Errorf("single: blocked = %v, ready = %v, ready to merge = %v", s.BlockedByBelow, s.Ready, s.ReadyToMerge)
	}
}

func TestMyPRsWaitingSinceAndPassThrough(t *testing.T) {
	pr := newPR(1, mine(), created(2), reviewerActivity(40),
		reviewer("bob", domain.ReviewerApproved), reviewer("carol", domain.ReviewerPending))
	pr.CommitsBehind = 7
	pv := BuildDashboard(input(domain.ModeMyPRs, single(pr), single(newPR(2, mine(), created(5))))).Items
	byNumber := map[int]PRView{}
	for _, iv := range pv {
		byNumber[iv.PRs[0].Number] = iv.PRs[0]
	}
	p1 := byNumber[1]
	if !p1.WaitingSince.Equal(at(40)) || !byNumber[2].WaitingSince.Equal(at(5)) {
		t.Errorf("waiting since = %v, %v", p1.WaitingSince, byNumber[2].WaitingSince)
	}
	if p1.Mine.CommitsBehind != 7 || len(p1.Mine.Reviewers) != 2 || p1.Mine.Reviewers[1].State != domain.ReviewerPending {
		t.Errorf("pass-through = %+v", *p1.Mine)
	}
}

func TestMyPRsSortNeedsMyAction(t *testing.T) {
	v := BuildDashboard(input(domain.ModeMyPRs,
		single(newPR(1, mine(), reviewerActivity(30), approvals(0, 1))),
		single(newPR(2, mine(), reviewerActivity(10), approvals(0, 1))),
		single(newPR(3, mine(), reviewerActivity(50), ci(domain.ChecksFailing))),
		single(newPR(4, mine(), reviewerActivity(20), mergeable(domain.MergeConflicts))),
		stack("s", newPR(5, mine(), created(40)), newPR(6, mine(), created(1), thread(domain.Thread{LastCommentAuthor: "bob"}))),
		single(newPR(7, mine(), created(5))),
	))
	want := []string{"5+6", "4", "3", "7", "2", "1"}
	if got := numbers(v); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func updated(h int) prOpt { return func(p *domain.PullRequest) { p.UpdatedAt = at(h) } }

func sorted(s domain.Sort, items ...domain.ReviewItem) DashboardView {
	in := input(domain.ModeMyPRs, items...)
	in.Sort = s
	return BuildDashboard(in)
}

func TestMyPRsSortRecentlyUpdated(t *testing.T) {
	v := sorted(domain.SortRecentlyUpdated,
		single(newPR(1, mine(), updated(10))),
		single(newPR(2, mine(), updated(30))),
		stack("s", newPR(3, mine(), updated(5)), newPR(4, mine(), updated(40))),
		// The other author's pull request is dimmed, so its update does not count.
		stack("t", newPR(5, mine(), updated(1)), newPR(6, author("bob"), updated(100))),
	)
	if v.Sort != domain.SortRecentlyUpdated {
		t.Errorf("sort = %q", v.Sort)
	}
	want := []string{"3+4", "2", "1", "5+6"}
	if got := numbers(v); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMyPRsSortNewest(t *testing.T) {
	v := sorted(domain.SortNewest,
		single(newPR(1, mine(), created(10))),
		single(newPR(2, mine(), created(30))),
		stack("s", newPR(3, mine(), created(5)), newPR(4, mine(), created(20))),
	)
	want := []string{"2", "3+4", "1"}
	if got := numbers(v); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMyPRsSortClosestToMerge(t *testing.T) {
	v := sorted(domain.SortClosestToMerge,
		single(newPR(1, mine(), approvals(0, 1), ci(domain.ChecksFailing))), // half ready
		// Three quarters ready with two open checks: half the approvals, one of two threads resolved.
		single(newPR(2, mine(), approvals(1, 2), thread(domain.Thread{Resolved: true}), thread(domain.Thread{}))),
		single(newPR(3, mine(), approvals(1, 1))), // ready
		// Three quarters ready with one open check: no approval yet.
		single(newPR(4, mine(), approvals(0, 1))),
	)
	want := []string{"3", "4", "2", "1"}
	if got := numbers(v); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMyPRsSortFallsBack(t *testing.T) {
	for _, s := range []domain.Sort{"", domain.SortQuickWins, "nonsense"} {
		if v := sorted(s, single(newPR(1, mine()))); v.Sort != domain.SortNeedsMyAction {
			t.Errorf("sort %q became %q, want needs my action", s, v.Sort)
		}
	}
	for _, s := range []domain.Sort{domain.SortRecentlyUpdated, domain.SortClosestToMerge} {
		in := input(domain.ModeReviewing, single(newPR(1)))
		in.Sort = s
		if v := BuildDashboard(in); v.Sort != domain.SortQuickWins {
			t.Errorf("reviewing sort %q became %q, want quick wins", s, v.Sort)
		}
	}
}

func TestDraftIsNeverReadyToMerge(t *testing.T) {
	in := input(domain.ModeMyPRs, single(newPR(1, mine(), draft(), approvals(1, 1))))
	in.ShowDrafts = true
	view := BuildDashboard(in)
	m := view.Items[0].PRs[0].Mine
	if !m.Ready || m.ReadyToMerge || view.Items[0].Readiness.ReadyToMerge {
		t.Errorf("draft: ready = %v, ready to merge = %v; want its checks to pass without being mergeable", m.Ready, m.ReadyToMerge)
	}
}

func TestBlockedPullRequestIsNotReadyToMerge(t *testing.T) {
	blocker := domain.Blocker{Title: "Add the table", URL: "https://github.com/acme/db/pull/7"}
	blocked := func(by []domain.Blocker, hidden int) prOpt {
		return func(p *domain.PullRequest) { p.BlockedBy, p.HiddenBlockers = by, hidden }
	}
	for _, tt := range []struct {
		name         string
		by           []domain.Blocker
		hidden       int
		caps         domain.Capabilities
		readyToMerge bool
	}{
		{"not blocked", nil, 0, allCaps, true},
		{"by one it can name", []domain.Blocker{blocker}, 0, allCaps, false},
		{"by one the account may not see", nil, 1, allCaps, false},
		{"on a forge that does not report it", []domain.Blocker{blocker}, 1, domain.Capabilities{ThreadResolution: true}, true},
	} {
		in := input(domain.ModeMyPRs, single(newPR(1, mine(), approvals(1, 1), blocked(tt.by, tt.hidden))))
		in.Repos[0].Capabilities = tt.caps
		m := BuildDashboard(in).Items[0].PRs[0].Mine
		if !m.Ready || m.ReadyToMerge != tt.readyToMerge || m.BlockedBy == nil {
			t.Errorf("%s: %+v; want its checks to pass and ready to merge = %v", tt.name, m, tt.readyToMerge)
		}
	}
}
