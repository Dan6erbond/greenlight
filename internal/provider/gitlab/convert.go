package gitlab

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func username(u *user) string {
	if u == nil {
		return ""
	}
	return u.Username
}

// reviewActions are the system note actions that count as reviewing: an
// approval, its withdrawal and a change request. Every comment counts too.
var reviewActions = []string{"approved", "unapproved", "requested_changes"}

// isReviewActivity reports whether a note is a comment or a review verdict,
// as opposed to an event such as a push or a title change.
func isReviewActivity(n gqlNote) bool {
	if !n.System {
		return true
	}
	return n.SystemNoteMetadata != nil && slices.Contains(reviewActions, n.SystemNoteMetadata.Action)
}

// changesSinceURL is GitLab's comparison of two merge request versions: the
// latest version (diff_id) against the head commit of the version reviewed
// (start_sha), as GitLab's own version picker links it.
func changesSinceURL(mrURL string, latestVersion int64, reviewedSHA string) string {
	return strings.TrimRight(mrURL, "/") + "/diffs?diff_id=" + strconv.FormatInt(latestVersion, 10) + "&start_sha=" + reviewedSHA
}

// toPullRequest turns a merge request as the detail query selects it into
// the domain type, relative to the client's account, and returns when the
// account last reviewed it (zero if never). Files are not marked viewed
// and LastReview is not set yet: both need the diff versions (see
// fillLastReview). Discussions are the ones fetched so far; the caller
// appends further pages before calling it.
func (c *Client) toPullRequest(g *gqlMR, discussions []gqlDiscussion) (domain.PullRequest, time.Time) {
	number, _ := strconv.Atoi(g.IID)
	author := username(g.Author)
	pr := domain.PullRequest{
		ID:           g.ID,
		Number:       number,
		Title:        g.Title,
		URL:          g.WebURL,
		Author:       author,
		Draft:        g.Draft,
		CreatedAt:    parseTime(g.CreatedAt),
		UpdatedAt:    parseTime(g.UpdatedAt),
		BaseBranch:   g.TargetBranch,
		HeadBranch:   g.SourceBranch,
		HeadSHA:      g.DiffHeadSha,
		AuthoredByMe: c.isViewer(author),
		Files:        []domain.ChangedFile{},
		Reviewers:    []domain.Reviewer{},
		Threads:      []domain.Thread{},
		CheckStatus:  c.checkStatus(g.HeadPipeline, true),
		MergeState:   mergeState(g.Conflicts, g.DetailedMergeStatus),
	}
	if g.SourceProjectID != nil && g.TargetProjectID != nil && *g.SourceProjectID != *g.TargetProjectID {
		pr.CrossRepository = true
	}
	for _, a := range g.Assignees.Nodes {
		if c.isViewer(a.Username) {
			pr.Assigned = true
		}
	}
	for _, f := range g.DiffStats {
		pr.Files = append(pr.Files, domain.ChangedFile{Path: f.Path, Additions: f.Additions, Deletions: f.Deletions})
	}

	// The latest comment or review verdict per person, and the threads.
	activity := map[string]time.Time{}
	for _, d := range discussions {
		for _, n := range d.Notes.Nodes {
			login := strings.ToLower(username(n.Author))
			if login == "" || !isReviewActivity(n) {
				continue
			}
			if at := parseTime(n.CreatedAt); at.After(activity[login]) {
				activity[login] = at
			}
		}
		if !d.Resolvable || len(d.Notes.Nodes) == 0 {
			continue
		}
		first, last := d.Notes.Nodes[0], d.Notes.Nodes[len(d.Notes.Nodes)-1]
		th := domain.Thread{
			ID:                d.ID,
			URL:               first.URL,
			Resolved:          d.Resolved,
			StartedByMe:       c.isViewer(username(first.Author)),
			LastCommentAuthor: username(last.Author),
			LastCommentAt:     parseTime(last.CreatedAt),
		}
		th.LastCommentByMe = c.isViewer(th.LastCommentAuthor)
		pr.Threads = append(pr.Threads, th)
	}
	for login, at := range activity {
		if strings.EqualFold(login, author) {
			continue
		}
		if pr.LastReviewerActivityAt == nil || at.After(*pr.LastReviewerActivityAt) {
			t := at
			pr.LastReviewerActivityAt = &t
		}
	}

	c.fillReviewers(&pr, g, activity)
	return pr, activity[strings.ToLower(c.account.Login)]
}

// fillReviewers sets the reviewers and their states, the account's review
// request, and the approvals with their requirement.
func (c *Client) fillReviewers(pr *domain.PullRequest, g *gqlMR, activity map[string]time.Time) {
	approvedBy := map[string]bool{}
	for _, a := range g.ApprovedBy.Nodes {
		approvedBy[strings.ToLower(a.Username)] = true
	}
	seen := map[string]bool{}
	add := func(login, name string, state domain.ReviewerState) {
		k := strings.ToLower(login)
		r := domain.Reviewer{Login: login, Name: name, State: state}
		if approvedBy[k] {
			r.State = domain.ReviewerApproved
		}
		if at, ok := activity[k]; ok {
			t := at
			r.LastActivityAt = &t
		}
		seen[k] = true
		pr.Reviewers = append(pr.Reviewers, r)
	}
	for _, rv := range g.Reviewers.Nodes {
		if rv.Username == "" || seen[strings.ToLower(rv.Username)] {
			continue
		}
		state := ""
		var updated string
		if rv.MergeRequestInteraction != nil {
			state, updated = rv.MergeRequestInteraction.ReviewState, rv.MergeRequestInteraction.UpdatedAt
		}
		add(rv.Username, rv.Name, reviewerState(state))
		if c.isViewer(rv.Username) && awaitingReview(state) && !approvedBy[strings.ToLower(rv.Username)] {
			pr.ReviewRequested = true
			if at := parseTime(updated); !at.IsZero() {
				pr.ReviewRequestedAt = &at
			}
		}
	}
	// Approvers who are not reviewers, for example code owners who approved
	// on their own.
	for _, a := range g.ApprovedBy.Nodes {
		if a.Username != "" && !seen[strings.ToLower(a.Username)] {
			add(a.Username, a.Name, domain.ReviewerApproved)
		}
	}

	pr.Approvals = len(g.ApprovedBy.Nodes)
	pr.ApprovalRequirement = approvalRequirement(g)
}

// awaitingReview reports whether a reviewer's state means the review is
// still to do: not reviewed yet, started but not submitted, or an approval
// taken back.
func awaitingReview(state string) bool {
	switch state {
	case "REVIEWED", "APPROVED", "REQUESTED_CHANGES":
		return false
	}
	return true
}

func reviewerState(s string) domain.ReviewerState {
	switch s {
	case "APPROVED":
		return domain.ReviewerApproved
	case "REQUESTED_CHANGES":
		return domain.ReviewerChangesRequested
	case "REVIEWED":
		return domain.ReviewerCommented
	default:
		return domain.ReviewerPending
	}
}

// approvalRequirement reads GitLab's approval figures: approvalsRequired is
// the sum over the approval rules (zero on GitLab Free and without rules),
// and approved says whether every rule is satisfied, code owners included.
func approvalRequirement(g *gqlMR) domain.ApprovalRequirement {
	required := 0
	if g.ApprovalsRequired != nil {
		required = *g.ApprovalsRequired
	}
	met := g.Approved
	if g.ApprovalsLeft != nil && *g.ApprovalsLeft > 0 {
		met = false
	}
	switch {
	case required > 0:
		return domain.ApprovalRequirement{Kind: domain.ApprovalsCount, Required: required, Met: met}
	case !met:
		return domain.ApprovalRequirement{Kind: domain.ApprovalsVerdict, Met: false}
	default:
		return domain.ApprovalRequirement{Kind: domain.ApprovalsNotRequired, Met: true}
	}
}

// mergeState says whether the merge request merges cleanly. GitLab's
// detailed merge status also covers approvals, threads and pipelines, which
// Greenlight checks on their own, so only conflicts and the states where
// GitLab has not checked yet matter here.
func mergeState(conflicts bool, detailed string) domain.MergeState {
	switch {
	case conflicts || detailed == "CONFLICT":
		return domain.MergeConflicts
	case detailed == "UNCHECKED" || detailed == "CHECKING" || detailed == "PREPARING" || detailed == "":
		return domain.MergeUnknown
	default:
		return domain.MergeClean
	}
}

func checkState(p *pipeline) domain.CheckState {
	if p == nil {
		return domain.ChecksNone
	}
	switch p.Status {
	case "SUCCESS":
		return domain.ChecksPassing
	case "FAILED", "CANCELED", "CANCELING":
		return domain.ChecksFailing
	case "SKIPPED", "":
		return domain.ChecksNone
	default:
		// CREATED, WAITING_FOR_RESOURCE, PREPARING, WAITING_FOR_CALLBACK,
		// PENDING, RUNNING, MANUAL and SCHEDULED.
		return domain.ChecksPending
	}
}

// checkStatus summarises the head pipeline. withJobs is true when the
// pipeline was read with its failed jobs, so the first one that may not
// fail becomes the failing link.
func (c *Client) checkStatus(p *pipeline, withJobs bool) domain.CheckStatus {
	st := domain.CheckStatus{State: checkState(p)}
	if st.State == domain.ChecksNone {
		return st
	}
	st.URL = c.webURL(p.Path)
	if st.State == domain.ChecksFailing && withJobs && p.Jobs != nil {
		for _, j := range p.Jobs.Nodes {
			if !j.AllowFailure && j.WebPath != "" {
				st.FailingURL = c.webURL(j.WebPath)
				break
			}
		}
		if st.FailingURL == "" && len(p.Jobs.Nodes) > 0 {
			st.FailingURL = c.webURL(p.Jobs.Nodes[0].WebPath)
		}
	}
	return st
}
