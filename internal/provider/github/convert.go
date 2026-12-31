package github

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func loginOf(l *login) string {
	if l == nil {
		return ""
	}
	return l.Login
}

// changesPage is the path of a pull request's diff page: /changes on
// github.com and GitHub Enterprise Cloud with data residency, and the older
// /files on GitHub Enterprise Server, which lacks the /changes page.
func changesPage(host string) string {
	if isCloud(host) {
		return "/changes"
	}
	return "/files"
}

// changesSinceURL is the pull request's view of the changes between two
// commits: its diff page followed by /<from>..<to>.
func (c *Client) changesSinceURL(prURL, from, to string) string {
	return strings.TrimRight(prURL, "/") + changesPage(c.server.Host) + "/" + from + ".." + to
}

// toPullRequest turns a pull request as prFragment selects it into the
// domain type, relative to the client's account. Files and threads are the
// first pages; the caller appends the rest. LinesChangedSince is filled in
// later, from a comparison (see countSince).
func (c *Client) toPullRequest(g *gqlPR) domain.PullRequest {
	author := loginOf(g.Author)
	pr := domain.PullRequest{
		ID:              g.ID,
		Number:          g.Number,
		Title:           g.Title,
		URL:             g.URL,
		Author:          author,
		Draft:           g.IsDraft,
		CreatedAt:       parseTime(g.CreatedAt),
		UpdatedAt:       parseTime(g.UpdatedAt),
		BaseBranch:      g.BaseRefName,
		HeadBranch:      g.HeadRefName,
		HeadSHA:         g.HeadRefOid,
		CrossRepository: g.IsCrossRepository,
		AuthoredByMe:    g.ViewerDidAuthor || c.isViewer(author),
		Files:           []domain.ChangedFile{},
		Reviewers:       []domain.Reviewer{},
		Threads:         []domain.Thread{},
		MergeState:      mergeState(g.Mergeable),
		CheckStatus:     checkStatus(g.StatusCheckRollup, cmp.Or(g.ChecksURL, strings.TrimRight(g.URL, "/")+"/checks")),
		NativeStack:     nativeStack(g.StackEntry),
	}
	if g.BaseRef != nil && g.BaseRef.Compare != nil {
		pr.CommitsBehind = g.BaseRef.Compare.BehindBy
	}
	for _, a := range g.Assignees.Nodes {
		if c.isViewer(a.Login) {
			pr.Assigned = true
		}
	}
	if g.Files != nil {
		pr.Files = appendFiles(pr.Files, g.Files.Nodes)
	}
	if g.ReviewThreads != nil {
		pr.Threads = c.appendThreads(pr.Threads, g.ReviewThreads.Nodes)
	}
	c.fillReviews(&pr, g)
	return pr
}

func appendFiles(out []domain.ChangedFile, files []gqlFile) []domain.ChangedFile {
	for _, f := range files {
		deleted := f.ChangeType == "DELETED"
		out = append(out, domain.ChangedFile{
			Path:      f.Path,
			Additions: f.Additions,
			Deletions: f.Deletions,
			// DISMISSED means viewed, then changed since: GitHub shows it
			// as not viewed.
			Viewed:  f.ViewerViewedState == "VIEWED",
			Deleted: &deleted,
		})
	}
	return out
}

func (c *Client) appendThreads(out []domain.Thread, threads []gqlThread) []domain.Thread {
	for _, t := range threads {
		th := domain.Thread{ID: t.ID, Resolved: t.IsResolved}
		if len(t.First.Nodes) > 0 {
			first := t.First.Nodes[0]
			th.URL = first.URL
			th.StartedByMe = c.isViewer(loginOf(first.Author))
		}
		if len(t.Last.Nodes) > 0 {
			last := t.Last.Nodes[0]
			th.LastCommentAuthor = loginOf(last.Author)
			th.LastCommentAt = parseTime(last.CreatedAt)
			th.LastCommentByMe = c.isViewer(th.LastCommentAuthor)
		}
		out = append(out, th)
	}
	return out
}

// fillReviews sets the review request, the reviewers and their states, the
// approvals and their requirement, the account's last review and the last
// reviewer activity.
func (c *Client) fillReviews(pr *domain.PullRequest, g *gqlPR) {
	// Requested reviewers, in GitHub's order.
	requested := map[string]bool{}
	var order []string
	byKey := map[string]*domain.Reviewer{}
	add := func(key, name string) *domain.Reviewer {
		k := strings.ToLower(key)
		if r, ok := byKey[k]; ok {
			if r.Name == "" {
				r.Name = name
			}
			return r
		}
		r := &domain.Reviewer{Login: key, Name: name}
		byKey[k] = r
		order = append(order, k)
		return r
	}
	for _, n := range g.ReviewRequests.Nodes {
		rr := n.RequestedReviewer
		if rr == nil || rr.key() == "" {
			continue
		}
		add(rr.key(), rr.Name)
		requested[strings.ToLower(rr.key())] = true
		if rr.Typename != "Team" && c.isViewer(rr.Login) {
			pr.ReviewRequested = true
		}
	}
	if g.ViewerLatestReviewRequest != nil {
		// Also set when the review was requested from a team of the account.
		pr.ReviewRequested = true
	}

	// The latest review per reviewer: an opinionated one (approval or change
	// request) outranks a later comment, as on GitHub.
	isAuthor := func(l string) bool { return l != "" && strings.EqualFold(l, pr.Author) }
	note := func(rv gqlReview, opinionated bool) {
		if rv.Author == nil || rv.Author.Login == "" || isAuthor(rv.Author.Login) {
			return
		}
		r := add(rv.Author.Login, rv.Author.Name)
		if at := parseTime(rv.SubmittedAt); !at.IsZero() && (r.LastActivityAt == nil || at.After(*r.LastActivityAt)) {
			r.LastActivityAt = &at
		}
		if opinionated || r.State == "" {
			r.State = reviewerState(rv.State)
		}
	}
	for _, rv := range g.LatestOpinionatedReviews.Nodes {
		note(rv, true)
	}
	for _, rv := range g.LatestReviews.Nodes {
		note(rv, false)
	}
	for _, k := range order {
		r := byKey[k]
		// A re-requested reviewer is pending again, except that a standing
		// change request keeps blocking until they review again.
		if requested[k] && r.State != domain.ReviewerChangesRequested {
			r.State = domain.ReviewerPending
		}
		if r.State == "" {
			r.State = domain.ReviewerPending
		}
		pr.Reviewers = append(pr.Reviewers, *r)
		if r.LastActivityAt != nil && (pr.LastReviewerActivityAt == nil || r.LastActivityAt.After(*pr.LastReviewerActivityAt)) {
			at := *r.LastActivityAt
			pr.LastReviewerActivityAt = &at
		}
	}
	// When the account's review was last requested: the latest request
	// event for the account, or else for a team that is still requested.
	if pr.ReviewRequested {
		var mine, team time.Time
		for _, ev := range g.TimelineItems.Nodes {
			rr := ev.RequestedReviewer
			if rr == nil {
				continue
			}
			at := parseTime(ev.CreatedAt)
			switch {
			case rr.Typename == "Team" && requested[strings.ToLower(rr.key())]:
				if at.After(team) {
					team = at
				}
			case rr.Typename != "Team" && c.isViewer(rr.Login):
				if at.After(mine) {
					mine = at
				}
			}
		}
		if mine.IsZero() {
			mine = team
		}
		if !mine.IsZero() {
			pr.ReviewRequestedAt = &mine
		}
	}

	for _, rv := range g.Approvals.Nodes {
		if rv.State == "APPROVED" {
			pr.Approvals++
		}
	}
	pr.ApprovalRequirement = approvalRequirement(g, pr.Approvals)

	// Only the "Reviewing" view reads the last review. On your own pull
	// request a reply in a thread is a review of yours too, and counting
	// the lines since it would cost a comparison per push.
	if n := g.ViewerReviews.Nodes; len(n) > 0 && !pr.AuthoredByMe {
		lr := &domain.LastReview{At: parseTime(n[0].SubmittedAt)}
		if n[0].Commit != nil {
			lr.CommitSHA = n[0].Commit.Oid
		}
		switch {
		case lr.CommitSHA == pr.HeadSHA:
			lr.LinesChangedSince = new(int)
		case lr.CommitSHA != "":
			// The count comes from a comparison (see countSince).
			lr.ChangesSinceURL = c.changesSinceURL(pr.URL, lr.CommitSHA, pr.HeadSHA)
		}
		pr.LastReview = lr
	}
}

// noteThreadActivity moves LastReviewerActivityAt to the latest thread
// comment by someone other than the author. It runs once all threads are
// fetched.
func noteThreadActivity(pr *domain.PullRequest) {
	for _, th := range pr.Threads {
		if th.LastCommentAuthor == "" || strings.EqualFold(th.LastCommentAuthor, pr.Author) || th.LastCommentAt.IsZero() {
			continue
		}
		if pr.LastReviewerActivityAt == nil || th.LastCommentAt.After(*pr.LastReviewerActivityAt) {
			at := th.LastCommentAt
			pr.LastReviewerActivityAt = &at
		}
	}
}

func reviewerState(s string) domain.ReviewerState {
	switch s {
	case "APPROVED":
		return domain.ReviewerApproved
	case "CHANGES_REQUESTED":
		return domain.ReviewerChangesRequested
	case "COMMENTED", "DISMISSED":
		return domain.ReviewerCommented
	default:
		return domain.ReviewerPending
	}
}

// approvalRequirement reads the required approval count from the base
// branch's rules (rulesets, readable with read access) and its classic
// branch protection (readable by admins only), and GitHub's verdict from
// reviewDecision, which is null when no review is required.
func approvalRequirement(g *gqlPR, approvals int) domain.ApprovalRequirement {
	required, known := 0, false
	if br := g.BaseRef; br != nil {
		if br.Rules != nil {
			for _, r := range br.Rules.Nodes {
				if r.Type == "PULL_REQUEST" && r.Parameters != nil && r.Parameters.RequiredApprovingReviewCount != nil {
					required, known = max(required, *r.Parameters.RequiredApprovingReviewCount), true
				}
			}
		}
		if bp := br.BranchProtectionRule; bp != nil && bp.RequiredApprovingReviewCount != nil {
			required, known = max(required, *bp.RequiredApprovingReviewCount), true
		}
	}
	decision := ""
	if g.ReviewDecision != nil {
		decision = *g.ReviewDecision
	}
	switch {
	case known && required > 0:
		met := approvals >= required
		if decision != "" {
			met = decision == "APPROVED"
		}
		return domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: required, Met: met}
	case decision != "":
		return domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: decision == "APPROVED"}
	default:
		return domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired, Met: true}
	}
}

func mergeState(s string) domain.MergeState {
	switch s {
	case "MERGEABLE":
		return domain.MergeClean
	case "CONFLICTING":
		return domain.MergeConflicts
	default:
		return domain.MergeUnknown
	}
}

// failedConclusions are the check run conclusions GitHub counts as failing.
var failedConclusions = []string{"FAILURE", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE"}

func checkState(rollup string) domain.CheckState {
	switch rollup {
	case "SUCCESS":
		return domain.ChecksPassing
	case "FAILURE", "ERROR":
		return domain.ChecksFailing
	case "PENDING", "EXPECTED":
		return domain.ChecksPending
	default:
		return domain.ChecksNone
	}
}

func checkStatus(r *gqlRollup, checksURL string) domain.CheckStatus {
	if r == nil {
		return domain.CheckStatus{State: domain.ChecksNone}
	}
	st := domain.CheckStatus{State: checkState(r.State), URL: checksURL}
	if st.State == domain.ChecksFailing && r.Contexts != nil {
		for _, n := range r.Contexts.Nodes {
			var u string
			switch {
			case n.Typename == "CheckRun" && slices.Contains(failedConclusions, n.Conclusion):
				u = n.DetailsURL
				if u == "" {
					u = n.URL
				}
			case n.Typename == "StatusContext" && (n.State == "FAILURE" || n.State == "ERROR"):
				u = n.TargetURL
			default:
				continue
			}
			if u != "" {
				st.FailingURL = u
				break
			}
		}
	}
	return st
}

func nativeStack(e *gqlStackEntry) *domain.StackMembership {
	if e == nil || e.Stack.ID == "" {
		return nil
	}
	return &domain.StackMembership{
		Stack: domain.Stack{
			ID:         e.Stack.ID,
			Native:     true,
			Number:     e.Stack.Number,
			BaseBranch: e.Stack.BaseRefName,
			Size:       e.Stack.Size,
		},
		Position: e.Position,
	}
}
