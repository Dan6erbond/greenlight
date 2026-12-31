package core

import (
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// The view model is what the frontend renders. It is JSON-tagged in camelCase
// and carries no provider-specific details beyond links and the capabilities of
// each repo's server, which the frontend adapts to (for example by hiding
// "commits behind" on a forge that does not report it).
//
// Times are absolute timestamps (time.Time, serialised as RFC 3339), never
// durations. The frontend derives "waiting 3 h" from them and from the clock,
// so the labels keep ticking between refreshes; GeneratedAt is the "now" the
// view was built with, for tests and for showing the age of the data.

// DashboardView is the whole dashboard for one mode.
type DashboardView struct {
	Mode domain.DashboardMode `json:"mode"`
	// Filter is the filter actually applied; it is only meaningful in
	// "Reviewing" mode and is empty in "My PRs" mode.
	Filter domain.Filter `json:"filter"`
	Sort   domain.Sort   `json:"sort"`
	// ShowDrafts is the dashboard's drafts setting, applied in both modes.
	ShowDrafts bool `json:"showDrafts"`
	// GeneratedAt is the "now" the view was computed for.
	GeneratedAt time.Time `json:"generatedAt"`

	// Reviewing is set in "Reviewing" mode, MyPRs in "My PRs" mode.
	Reviewing *ReviewingHeader `json:"reviewing"`
	MyPRs     *MyPRsHeader     `json:"myPrs"`

	Items []ItemView `json:"items"`

	// InvalidIgnoreGlobs lists the ignore globs that were skipped (invalid
	// syntax), with the reason, per repo key, so the settings UI can point at
	// them. Repos without one are absent.
	InvalidIgnoreGlobs map[string][]InvalidGlob `json:"invalidIgnoreGlobs"`
	// InvalidCategoryGlobs lists the skipped category globs per repo key,
	// like InvalidIgnoreGlobs.
	InvalidCategoryGlobs map[string][]InvalidGlob `json:"invalidCategoryGlobs"`
}

// ReviewingHeader is the dashboard total of a "Reviewing" dashboard, over the
// pull requests that pass the filter (dimmed ones are not counted).
type ReviewingHeader struct {
	// RemainingLines and RemainingFiles are Totals' remaining counts: what is
	// left to read.
	RemainingLines int `json:"remainingLines"`
	RemainingFiles int `json:"remainingFiles"`
	// EstimateMinutes is RemainingLines divided by ReadingPace, in whole
	// minutes, rounded up so any remaining line shows at least one minute.
	EstimateMinutes int `json:"estimateMinutes"`
	// ReadingPace is the lines per hour the estimate used.
	ReadingPace int `json:"readingPace"`
	PRCount     int `json:"prCount"`
	// AuthorRepliedCount counts pull requests with at least one thread you
	// started where the author replied and the thread is still unresolved.
	AuthorRepliedCount int `json:"authorRepliedCount"`
	// ReReviewCount counts pull requests you reviewed before that changed
	// since.
	ReReviewCount int `json:"reReviewCount"`
	// Totals are the line and file counts summed over the dashboard's items
	// (dimmed pull requests left out), for the dashboard-level progress.
	Totals ReviewTotals `json:"totals"`
}

// MyPRsHeader is the headline of a "My PRs" dashboard, counted per pull
// request (not per stack), over your own pull requests.
type MyPRsHeader struct {
	// NeedYouCount counts pull requests where NeedsMyAction is true.
	NeedYouCount int `json:"needYouCount"`
	// WaitingOnReviewersCount counts pull requests where WaitingOnReviewers
	// is true.
	WaitingOnReviewersCount int `json:"waitingOnReviewersCount"`
	// ReadyCount counts pull requests whose checks all pass, including
	// those still blocked by an open pull request below them in a stack.
	ReadyCount int `json:"readyCount"`
	PRCount    int `json:"prCount"`
	// Readiness is the mean merge readiness of the counted pull requests,
	// from 0 to 1, for the dashboard-level progress; 0 when there are none.
	Readiness float64 `json:"readiness"`
}

// RepoView names the repo an item belongs to.
type RepoView struct {
	// Key is the stable repo key, as in the config's repo settings.
	Key      string              `json:"key"`
	Provider domain.ProviderKind `json:"provider"`
	Host     string              `json:"host"`
	FullPath string              `json:"fullPath"`
	// URL is the repo's web page; empty when it is not known.
	URL string `json:"url"`
	// Capabilities are what the repo's server can report.
	Capabilities domain.Capabilities `json:"capabilities"`
}

// StackView describes a stack of pull requests.
type StackView struct {
	ID         string `json:"id"`
	Native     bool   `json:"native"`
	Number     int    `json:"number"`
	BaseBranch string `json:"baseBranch"`
	URL        string `json:"url"`
}

// ItemView is one row of the dashboard: a single pull request (Stack nil, one
// entry in PRs) or a stack with its pull requests in order, bottom first.
type ItemView struct {
	// Key is unique within the dashboard and stable across refreshes.
	Key   string     `json:"key"`
	Repo  RepoView   `json:"repo"`
	Stack *StackView `json:"stack"`
	PRs   []PRView   `json:"prs"`

	// WaitingSince is the earliest WaitingSince of the item's non-dimmed pull
	// requests; it drives the "longest wait" sorts.
	WaitingSince time.Time `json:"waitingSince"`

	// Review is set in "Reviewing" mode: the sums over the item's non-dimmed
	// pull requests (for a single pull request, its own figures).
	Review *ReviewTotals `json:"review"`
	// Readiness is set in "My PRs" mode: the combined readiness of the item's
	// non-dimmed pull requests.
	Readiness *ItemReadiness `json:"readiness"`
}

// PRView is one pull request with the figures of the dashboard's mode.
type PRView struct {
	ID         string    `json:"id"`
	Number     int       `json:"number"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	Author     string    `json:"author"`
	Draft      bool      `json:"draft"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	BaseBranch string    `json:"baseBranch"`
	HeadBranch string    `json:"headBranch"`
	// AuthorURL, BaseBranchURL and HeadBranchURL are the web pages of the
	// author's profile and the target and source branches; empty when not
	// known, so the frontend shows plain text.
	AuthorURL     string `json:"authorUrl"`
	BaseBranchURL string `json:"baseBranchUrl"`
	HeadBranchURL string `json:"headBranchUrl"`

	// Dimmed is true for a pull request inside a kept stack that does not pass
	// the filter, the drafts rule or the excluded authors (or, in "My PRs"
	// mode, is not yours). It is shown for context but not counted in any
	// total, sort key or header figure. A frontend that prefers to hide such
	// pull requests can drop them on this flag. A dimmed pull request keeps
	// its basic fields and, in "Reviewing" mode, its own Review figures, but
	// in "My PRs" mode Mine is nil: readiness, needed actions and "blocked by
	// below" only make sense for your own pull requests.
	Dimmed bool `json:"dimmed"`

	// WaitingSince is, in "Reviewing" mode, when your review was last
	// requested (falling back to CreatedAt); in "My PRs" mode, the last
	// reviewer activity (falling back to CreatedAt).
	WaitingSince time.Time `json:"waitingSince"`

	CheckStatus domain.CheckStatus `json:"checkStatus"`

	// Review is set in "Reviewing" mode, Mine in "My PRs" mode (nil for a
	// dimmed pull request).
	Review *PRReview `json:"review"`
	Mine   *PRMine   `json:"mine"`
}

// ReviewTotals are the line and file counts of a pull request, a stack or a
// dashboard, after ignored files are left out.
//
// Every counted file is either viewed, counted as viewed without being so
// (see FileRules.ConsideredViewed), or remaining, so Files is ViewedFiles,
// CountedFiles and RemainingFiles together, and the same goes for the lines.
type ReviewTotals struct {
	Files int `json:"files"`
	// ViewedFiles are the files really viewed.
	ViewedFiles int `json:"viewedFiles"`
	// CountedFiles are not viewed yet but count as viewed: deleted files and
	// files of categories with "Counts as progress" on.
	CountedFiles int `json:"countedFiles"`
	// DeletedFiles is the part of CountedFiles that is deleted; the rest is
	// split over Categories.
	DeletedFiles   int `json:"deletedFiles"`
	RemainingFiles int `json:"remainingFiles"`
	Additions      int `json:"additions"`
	Deletions      int `json:"deletions"`
	// Lines is Additions plus Deletions.
	Lines        int `json:"lines"`
	ViewedLines  int `json:"viewedLines"`
	CountedLines int `json:"countedLines"`
	DeletedLines int `json:"deletedLines"`
	// RemainingLines are left to read. They feed the time estimate and the
	// "Quick wins" sort.
	RemainingLines int `json:"remainingLines"`
	// LinesProgress and FilesProgress are the share viewed or counted as
	// viewed. They run from 0 to 1. They are 1 when there
	// is nothing to review (no lines or no files left after exclusion).
	LinesProgress float64 `json:"linesProgress"`
	FilesProgress float64 `json:"filesProgress"`
	// ExcludedFiles and ExcludedLines count the files the ignore globs left
	// out, so the totals can be reconciled with the forge's web UI.
	ExcludedFiles int `json:"excludedFiles"`
	ExcludedLines int `json:"excludedLines"`
	// MarkableFiles are all the files FileRules.ConsideredViewed returns,
	// ignored ones included: those that marking as viewed on the forge covers.
	MarkableFiles int `json:"markableFiles"`
	// Categories are the counts per file category, for the categories that
	// have files here, in display order. Their files and lines are part of
	// the totals above; the uncategorized rest is the difference.
	Categories []CategoryTotals `json:"categories"`
	// AuthorReplied is true when at least one counted pull request has a
	// thread awaiting your answer; ReReview when at least one changed since
	// your last review. Together they put the item first in "Quick wins".
	AuthorReplied bool `json:"authorReplied"`
	ReReview      bool `json:"reReview"`
}

// PRReview is the "Reviewing" mode figures of one pull request.
type PRReview struct {
	Totals          ReviewTotals `json:"totals"`
	ReviewRequested bool         `json:"reviewRequested"`
	Assigned        bool         `json:"assigned"`
	// Approval is the approvals against the effective requirement, the same
	// as in "My PRs" mode.
	Approval  ApprovalStatus    `json:"approval"`
	Reviewers []domain.Reviewer `json:"reviewers"`
	// LastReview is your last review (time, reviewed commit, "changes since"
	// link, lines changed since); nil if you never reviewed.
	LastReview *domain.LastReview `json:"lastReview"`
	// LinesSinceReview is LastReview.LinesChangedSince when ReReview is true,
	// and nil otherwise, when the count is unknown (the head moved since the
	// review, but the forge could not count by how much), or when files changed
	// without a changed line, such as an image. It counts
	// every changed line, ignored files included, because the provider
	// reports it as one number.
	LinesSinceReview *int `json:"linesSinceReview"`
	// MyOpenThreads are the unresolved threads you started, oldest activity
	// first. AuthorRepliedThreads counts those flagged AuthorReplied.
	MyOpenThreads        []ThreadView `json:"myOpenThreads"`
	AuthorRepliedThreads int          `json:"authorRepliedThreads"`
}

// ThreadView is a review thread the frontend lists and links to.
type ThreadView struct {
	ID                string    `json:"id"`
	URL               string    `json:"url"`
	LastCommentAuthor string    `json:"lastCommentAuthor"`
	LastCommentAt     time.Time `json:"lastCommentAt"`
	// AuthorReplied is true, in "Reviewing" mode, when the pull request's
	// author wrote the last comment of an unresolved thread you started: the
	// author is waiting for your reply.
	AuthorReplied bool `json:"authorReplied"`
}

// ReadinessCheckKind names one of the merge-readiness checks.
type ReadinessCheckKind string

const (
	CheckApprovals ReadinessCheckKind = "approvals"
	CheckThreads   ReadinessCheckKind = "threads"
	CheckCI        ReadinessCheckKind = "ci"
	CheckConflicts ReadinessCheckKind = "conflicts"
)

// ReadinessCheck is one line of the merge-readiness task list.
type ReadinessCheck struct {
	Kind   ReadinessCheckKind `json:"kind"`
	Passed bool               `json:"passed"`
	// Done and Total are the numbers behind the check: approvals given of
	// those required (Total is 0 when none are required or the forge only
	// gives a verdict; PRMine.Approval says which), threads resolved of all
	// threads; for CI and conflicts 1 of 1 when the check passes and 0 of 1
	// when it does not.
	Done  int `json:"done"`
	Total int `json:"total"`
	// Ratio is the check's share of done, from 0 to 1.
	Ratio float64 `json:"ratio"`
}

// ActionReason says why a pull request of yours needs your action.
type ActionReason string

const (
	ReasonChangesRequested ActionReason = "changes_requested"
	ReasonCIFailing        ActionReason = "ci_failing"
	ReasonConflicts        ActionReason = "conflicts"
	ReasonThreadAwaitsYou  ActionReason = "thread_awaits_you"
)

// PRMine is the "My PRs" mode figures of one of your pull requests.
type PRMine struct {
	// Readiness is the mean of the checks' ratios, from 0 to 1.
	Readiness float64 `json:"readiness"`
	// Ready is true when all checks pass.
	Ready bool `json:"ready"`
	// Checks lists approvals, threads, CI and conflicts, in that order. The
	// threads check is left out when the forge cannot resolve threads
	// (Capabilities.ThreadResolution). They are the one source of truth for
	// readiness; Approval explains the approvals check.
	Checks []ReadinessCheck `json:"checks"`
	// Approval is the approvals against the effective requirement.
	Approval ApprovalStatus `json:"approval"`
	// BlockedByBelow is true for a pull request in a stack whose own checks
	// all pass but whose base pull request (the one below) is still open.
	BlockedByBelow bool `json:"blockedByBelow"`
	// BlockedBy are the open pull requests the forge wants merged first, and
	// HiddenBlockers counts those your account may not see. They are no
	// readiness check, because nothing on this pull request resolves them.
	BlockedBy      []domain.Blocker `json:"blockedBy"`
	HiddenBlockers int              `json:"hiddenBlockers"`
	// ReadyToMerge is true when all checks pass and the pull request is
	// neither a draft, which the forges refuse to merge, nor blocked by one
	// below or by another one, so it can be merged now.
	ReadyToMerge bool `json:"readyToMerge"`

	NeedsMyAction bool           `json:"needsMyAction"`
	ActionReasons []ActionReason `json:"actionReasons"`
	// WaitingOnReviewers is true when the pull request does not need your
	// action and a reviewer owes something: approvals are missing, or an
	// unresolved thread has your comment last.
	WaitingOnReviewers bool `json:"waitingOnReviewers"`

	Reviewers       []domain.Reviewer `json:"reviewers"`
	OpenThreads     int               `json:"openThreads"`
	ResolvedThreads int               `json:"resolvedThreads"`
	// ThreadsAwaitingMe are the unresolved threads whose last comment is by
	// someone else.
	ThreadsAwaitingMe []ThreadView      `json:"threadsAwaitingMe"`
	MergeState        domain.MergeState `json:"mergeState"`
	CommitsBehind     int               `json:"commitsBehind"`
}

// ApprovalStatus is a pull request's approvals against the requirement that
// applies to it: the repo's "Required approvals" setting when it is a fixed
// number, otherwise what the forge reports.
type ApprovalStatus struct {
	// Given is the number of current approvals.
	Given int `json:"given"`
	// Requirement is the effective requirement. A fixed setting of zero is
	// ApprovalsNotRequired, a fixed number above zero is ApprovalsCount, and
	// a forge that reported nothing counts as ApprovalsNotRequired.
	Requirement domain.ApprovalRequirement `json:"requirement"`
	// FromSetting is true when the repo's setting replaced the forge's
	// requirement.
	FromSetting bool `json:"fromSetting"`
	// Met is true when the requirement is met, not counting change requests.
	Met bool `json:"met"`
	// ChangesRequested is true when a reviewer requested changes, which
	// fails the approvals check even when Met is true.
	ChangesRequested bool `json:"changesRequested"`
}

// ItemReadiness is the combined "My PRs" state of an item's non-dimmed pull
// requests (for a single pull request, its own).
type ItemReadiness struct {
	// Readiness is the mean of the pull requests' readiness.
	Readiness float64 `json:"readiness"`
	// Ready is true when every counted pull request is ready.
	Ready         bool `json:"ready"`
	ReadyCount    int  `json:"readyCount"`
	PRCount       int  `json:"prCount"`
	NeedsMyAction bool `json:"needsMyAction"`
	// ReadyToMerge is true when at least one counted pull request is ready to
	// merge (in a stack, only the bottom one can be).
	ReadyToMerge bool `json:"readyToMerge"`
}
