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
// Readiness weighting: the four checks count equally (a quarter each). The
// approvals and threads checks give partial credit (2 of 3 threads resolved
// is two thirds of that quarter); CI and conflicts are all or nothing.
func (b itemBuilder) mineFigures(pr domain.PullRequest, hasOpenBelow bool) *PRMine {
	m := &PRMine{
		Reviewers:         slices.Clone(pr.Reviewers),
		ThreadsAwaitingMe: []ThreadView{},
		ActionReasons:     []ActionReason{},
		Mergeable:         pr.Mergeable,
		CommitsBehind:     pr.BehindBy,
	}
	if m.Reviewers == nil {
		m.Reviewers = []domain.Reviewer{}
	}

	changesRequested := false
	for _, r := range pr.Reviewers {
		if r.State == domain.ReviewerChangesRequested {
			changesRequested = true
		}
	}

	threadAwaitsMe, threadAwaitsReviewer := false, false
	for _, th := range pr.Threads {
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

	approvals := approvalsCheck(pr.Approvals, pr.ApprovalsNeeded, changesRequested)
	threads := ReadinessCheck{
		Kind:   CheckThreads,
		Done:   m.ResolvedThreads,
		Total:  m.ResolvedThreads + m.OpenThreads,
		Passed: m.OpenThreads == 0,
	}
	threads.Ratio = ratio(threads.Done, threads.Total)
	ci := binaryCheck(CheckCI, pr.CI.State == domain.CIPassing || pr.CI.State == domain.CINone || pr.CI.State == "")
	conflicts := binaryCheck(CheckConflicts, pr.Mergeable != domain.MergeConflicts)
	m.Checks = []ReadinessCheck{approvals, threads, ci, conflicts}

	m.Ready = true
	for _, c := range m.Checks {
		m.Readiness += c.Ratio / float64(len(m.Checks))
		m.Ready = m.Ready && c.Passed
	}
	m.BlockedByBelow = hasOpenBelow && m.Ready
	m.ReadyToMerge = m.Ready && !hasOpenBelow

	if changesRequested {
		m.ActionReasons = append(m.ActionReasons, ReasonChangesRequested)
	}
	if pr.CI.State == domain.CIFailing {
		m.ActionReasons = append(m.ActionReasons, ReasonCIFailing)
	}
	if pr.Mergeable == domain.MergeConflicts {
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

// approvalsCheck compares the approvals with the required number. A repo that
// requires none still needs one approval here, because a dashboard of pull
// requests waiting on reviewers is only useful if one review is expected. A
// pending change request fails the check and zeroes its ratio until the
// reviewer approves or the request is dismissed.
func approvalsCheck(approvals, needed int, changesRequested bool) ReadinessCheck {
	required := max(needed, 1)
	c := ReadinessCheck{
		Kind:   CheckApprovals,
		Done:   approvals,
		Total:  required,
		Passed: approvals >= required && !changesRequested,
		Ratio:  ratio(approvals, required),
	}
	if changesRequested {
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
		}
	}
	return h
}
