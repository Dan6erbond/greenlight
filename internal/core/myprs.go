package core

import (
	"slices"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// mineFigures computes the "My PRs" figures of one of your pull requests.
// hasOpenBelow is true when the pull request sits on top of another open pull
// request in a stack.
//
// Readiness weighting: the checks count equally (a quarter each when all four
// apply). The approvals and threads checks give partial credit (2 of 3
// threads resolved is two thirds of that quarter); CI and conflicts are all
// or nothing. On a forge without thread resolution, threads are ignored
// altogether: no threads check, no thread awaiting you or the reviewer.
func (b itemBuilder) mineFigures(pr domain.PullRequest, hasOpenBelow bool) *PRMine {
	m := &PRMine{
		Reviewers:         slices.Clone(pr.Reviewers),
		ThreadsAwaitingMe: []ThreadView{},
		ActionReasons:     []ActionReason{},
		MergeState:        pr.MergeState,
		CommitsBehind:     pr.CommitsBehind,
		BlockedBy:         []domain.Blocker{},
	}
	if b.caps.Blockers {
		m.BlockedBy = append(m.BlockedBy, pr.BlockedBy...)
		m.HiddenBlockers = pr.HiddenBlockers
	}
	if m.Reviewers == nil {
		m.Reviewers = []domain.Reviewer{}
	}

	m.Approval = b.approvalStatus(pr)
	changesRequested := m.Approval.ChangesRequested

	threadAwaitsMe, threadAwaitsReviewer := false, false
	for _, th := range pr.Threads {
		if !b.caps.ThreadResolution {
			break
		}
		if th.Resolved {
			m.ResolvedThreads++
			continue
		}
		m.OpenThreads++
		byMe := th.LastCommentByMe || sameLogin(th.LastCommentAuthor, b.viewer)
		switch {
		case byMe:
			threadAwaitsReviewer = true
		case th.LastCommentAuthor != "":
			threadAwaitsMe = true
			m.ThreadsAwaitingMe = append(m.ThreadsAwaitingMe, threadView(th))
		}
	}
	slices.SortStableFunc(m.ThreadsAwaitingMe, func(a, b ThreadView) int {
		return a.LastCommentAt.Compare(b.LastCommentAt)
	})

	approvals := approvalsCheck(m.Approval)
	threads := ReadinessCheck{
		Kind:   CheckThreads,
		Done:   m.ResolvedThreads,
		Total:  m.ResolvedThreads + m.OpenThreads,
		Passed: m.OpenThreads == 0,
	}
	threads.Ratio = ratio(threads.Done, threads.Total)
	ci := binaryCheck(CheckCI, pr.CheckStatus.State == domain.ChecksPassing || pr.CheckStatus.State == domain.ChecksNone || pr.CheckStatus.State == "")
	conflicts := binaryCheck(CheckConflicts, pr.MergeState != domain.MergeConflicts)
	m.Checks = []ReadinessCheck{approvals, threads, ci, conflicts}
	if !b.caps.ThreadResolution {
		m.Checks = []ReadinessCheck{approvals, ci, conflicts}
	}

	m.Ready = true
	for _, c := range m.Checks {
		m.Readiness += c.Ratio / float64(len(m.Checks))
		m.Ready = m.Ready && c.Passed
	}
	m.BlockedByBelow = hasOpenBelow && m.Ready
	m.ReadyToMerge = m.Ready && !hasOpenBelow && !pr.Draft && len(m.BlockedBy)+m.HiddenBlockers == 0

	if changesRequested {
		m.ActionReasons = append(m.ActionReasons, ReasonChangesRequested)
	}
	if pr.CheckStatus.State == domain.ChecksFailing {
		m.ActionReasons = append(m.ActionReasons, ReasonCIFailing)
	}
	if pr.MergeState == domain.MergeConflicts {
		m.ActionReasons = append(m.ActionReasons, ReasonConflicts)
	}
	if threadAwaitsMe {
		m.ActionReasons = append(m.ActionReasons, ReasonThreadAwaitsYou)
	}
	m.NeedsMyAction = len(m.ActionReasons) > 0
	m.WaitingOnReviewers = !m.NeedsMyAction && (!approvals.Passed || threadAwaitsReviewer)
	return m
}

// mineWaitingSince is the last reviewer activity, falling back to CreatedAt.
func mineWaitingSince(pr domain.PullRequest) time.Time {
	if pr.LastReviewerActivityAt != nil {
		return *pr.LastReviewerActivityAt
	}
	return pr.CreatedAt
}

// approvalStatus works out the requirement that applies to the pull
// request and whether it is met. The repo's fixed "Required approvals"
// setting wins over the forge and decides by count. Otherwise the forge's
// requirement applies: with a count, the forge's verdict (Met) decides, and
// the count is kept for display and partial credit; a forge that reported
// nothing requires nothing.
func (b itemBuilder) approvalStatus(pr domain.PullRequest) ApprovalStatus {
	st := ApprovalStatus{Given: pr.Approvals, Requirement: pr.ApprovalRequirement}
	for _, r := range pr.Reviewers {
		if r.State == domain.ReviewerChangesRequested {
			st.ChangesRequested = true
		}
	}
	if b.required != nil {
		st.FromSetting = true
		st.Requirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: *b.required}
	}
	switch req := st.Requirement; {
	case req.Kind == domain.ApprovalsCount && st.FromSetting && req.Required > 0:
		st.Requirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: req.Required}
		st.Met = st.Given >= req.Required
	case req.Kind == domain.ApprovalsCount && !st.FromSetting && (req.Required > 0 || !req.Met):
		// A forge that requires no count but says "not met" still has a rule
		// to satisfy, so it is not "none required".
		st.Requirement = domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: req.Required, Met: req.Met}
		st.Met = req.Met
	case req.Kind == domain.ApprovalsVerdict:
		st.Requirement = domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: req.Met}
		st.Met = req.Met
	default:
		// No approval required: the forge says so, the count is zero, the
		// setting is zero, or the provider reported nothing.
		st.Requirement = domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired}
		st.Met = true
	}
	return st
}

// approvalsCheck turns the approval status into the readiness check. A
// required count gives partial credit (one of two approvals is half); a
// verdict or no requirement is all or nothing. When the forge says a count
// is not met although it is reached (a code owner still has to approve), the
// ratio stops short of one as if one more approval were needed. Done can
// exceed Total, for example one approval where none is required. A pending
// change request fails the check and zeroes its ratio until the reviewer
// approves or the request is dismissed, whatever the requirement.
func approvalsCheck(st ApprovalStatus) ReadinessCheck {
	c := ReadinessCheck{
		Kind:   CheckApprovals,
		Done:   st.Given,
		Passed: st.Met && !st.ChangesRequested,
	}
	switch {
	case st.Requirement.Kind == domain.ApprovalsCount:
		c.Total = st.Requirement.Required
		switch {
		case st.Met:
			c.Ratio = 1
		case st.Given >= c.Total:
			c.Ratio = ratio(st.Given, st.Given+1)
		default:
			c.Ratio = ratio(st.Given, c.Total)
		}
	case st.Met:
		c.Ratio = 1
	}
	if st.ChangesRequested {
		c.Ratio = 0
	}
	return c
}

func binaryCheck(kind ReadinessCheckKind, passed bool) ReadinessCheck {
	c := ReadinessCheck{Kind: kind, Total: 1, Passed: passed}
	if passed {
		c.Done, c.Ratio = 1, 1
	}
	return c
}

// combineReadiness combines the non-dimmed pull requests of an item.
func combineReadiness(prs []PRView) *ItemReadiness {
	r := &ItemReadiness{Ready: true}
	for _, pv := range prs {
		if pv.Dimmed || pv.Mine == nil {
			continue
		}
		r.PRCount++
		r.Readiness += pv.Mine.Readiness
		if pv.Mine.Ready {
			r.ReadyCount++
		} else {
			r.Ready = false
		}
		r.NeedsMyAction = r.NeedsMyAction || pv.Mine.NeedsMyAction
		r.ReadyToMerge = r.ReadyToMerge || pv.Mine.ReadyToMerge
	}
	if r.PRCount > 0 {
		r.Readiness /= float64(r.PRCount)
	} else {
		r.Ready = false
	}
	return r
}

func myPRsHeader(items []ItemView) *MyPRsHeader {
	h := &MyPRsHeader{}
	for _, iv := range items {
		for _, pv := range iv.PRs {
			if pv.Dimmed || pv.Mine == nil {
				continue
			}
			h.PRCount++
			if pv.Mine.NeedsMyAction {
				h.NeedYouCount++
			}
			if pv.Mine.WaitingOnReviewers {
				h.WaitingOnReviewersCount++
			}
			if pv.Mine.Ready {
				h.ReadyCount++
			}
			h.Readiness += pv.Mine.Readiness
		}
	}
	if h.PRCount > 0 {
		h.Readiness /= float64(h.PRCount)
	}
	return h
}
