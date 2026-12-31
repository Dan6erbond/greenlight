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
// approval, its withdrawal, a change request and a submitted review ("left
// review comments").
var reviewActions = []string{"approved", "unapproved", "requested_changes", "reviewed"}

// isReviewVerdict reports whether a note is one of the reviewActions.
func isReviewVerdict(n gqlNote) bool {
	return n.System && n.SystemNoteMetadata != nil && slices.Contains(reviewActions, n.SystemNoteMetadata.Action)
}

// isReviewActivity reports whether a note is a comment or a review verdict,
// as opposed to an event such as a push or a title change.
func isReviewActivity(n gqlNote) bool {
	return !n.System || isReviewVerdict(n)
}

// ownReview is the account's last review as the discussions show it: when
// it was left and, when it was a comment on a diff line, the head commit of
// the version it was left on.
type ownReview struct {
	At  time.Time
	SHA string
}

// reviewNote reports whether note i of discussion d is a review of its
// author's: a review verdict (see reviewActions), or the diff note that
// starts a thread on a line. Replies in existing threads and general
// comments are not reviews. A diff note also returns the head commit of
// the version it was left on.
func reviewNote(d gqlDiscussion, i int) (bool, string) {
	n := d.Notes.Nodes[i]
	if isReviewVerdict(n) {
		return true, ""
	}
	if n.System || i != 0 || n.Position == nil {
		return false, ""
	}
	return true, n.Position.DiffRefs.HeadSha
}

// threadEnds returns the first and last notes of a thread by people, so a
// system note such as "changed this line in version 3", which GitLab adds
// to a thread on a push, is neither its start nor its last comment. A
// thread of system notes only keeps its own ends.
func threadEnds(notes []gqlNote) (first, last gqlNote) {
	var people []gqlNote
	for _, n := range notes {
		if !n.System {
			people = append(people, n)
		}
	}
	if len(people) == 0 {
		people = notes
	}
	return people[0], people[len(people)-1]
}

// changesSinceURL is GitLab's comparison of two merge request versions: the
// latest version (diff_id) against the head commit of the version reviewed
// (start_sha), as GitLab's own version picker links it.
func changesSinceURL(mrURL string, latestVersion int64, reviewedSHA string) string {
	return strings.TrimRight(mrURL, "/") + "/diffs?diff_id=" + strconv.FormatInt(latestVersion, 10) + "&start_sha=" + reviewedSHA
}

// toPullRequest turns a merge request as the detail query selects it into
// the domain type, relative to the client's account, and returns the
// account's last review (zero if never). Files are not marked viewed
// and LastReview is not set yet: both need the diff versions (see
// fillLastReview). Discussions are the ones fetched so far; the caller
// appends further pages before calling it.
func (c *Client) toPullRequest(g *gqlMR, discussions []gqlDiscussion) (domain.PullRequest, ownReview) {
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

	// The latest comment or review verdict per person, the account's last
	// review, and the threads.
	activity := map[string]time.Time{}
	bots := map[string]bool{}
	var mine ownReview
	for _, d := range discussions {
		for i, n := range d.Notes.Nodes {
			login := strings.ToLower(username(n.Author))
			if login == "" || !isReviewActivity(n) {
				continue
			}
			at := parseTime(n.CreatedAt)
			if at.After(activity[login]) {
				activity[login] = at
			}
			if n.Author.Bot {
				bots[login] = true
			}
			if c.isViewer(login) && at.After(mine.At) {
				if ok, sha := reviewNote(d, i); ok {
					mine = ownReview{At: at, SHA: sha}
				}
			}
		}
		if !d.Resolvable || len(d.Notes.Nodes) == 0 {
			continue
		}
		first, last := threadEnds(d.Notes.Nodes)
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
		if strings.EqualFold(login, author) || bots[login] {
			continue
		}
		if pr.LastReviewerActivityAt == nil || at.After(*pr.LastReviewerActivityAt) {
			t := at
			pr.LastReviewerActivityAt = &t
		}
	}

	c.fillReviewers(&pr, g, activity)
	return pr, mine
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

// blockers sets which merge requests GitLab wants merged before this one. A
// closed one still blocks. They come from the listing, because merging one
// does not move the updatedAt of those it blocks.
func (g gqlListed) blockers(pr *domain.PullRequest) {
	pr.BlockedBy, pr.HiddenBlockers = nil, 0
	b := g.BlockingMergeRequests
	if b == nil {
		return
	}
	pr.HiddenBlockers = b.HiddenCount
	for _, mr := range b.VisibleMergeRequests {
		if mr.State != "merged" {
			pr.BlockedBy = append(pr.BlockedBy, domain.Blocker{Title: mr.Title, URL: mr.WebURL})
		}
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
	case "MANUAL":
		// Blocked on a manual job, possibly after a job that may not fail
		// failed. The listing does not read the jobs, so it cannot tell (see
		// patchVolatile).
		if p.Jobs != nil && slices.ContainsFunc(p.Jobs.Nodes, func(j job) bool { return !j.AllowFailure }) {
			return domain.ChecksFailing
		}
		return domain.ChecksManual
	default:
		// CREATED, WAITING_FOR_RESOURCE, PREPARING, WAITING_FOR_CALLBACK,
		// PENDING, RUNNING and SCHEDULED.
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
