package core

import (
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// The view model is what the frontend renders. It is JSON-tagged in camelCase
// and carries no provider-specific details beyond links.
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
	// syntax or an unsupported "!" negation), with the reason, per repo key,
	// so the settings UI can point at them. Repos without one are absent.
	InvalidIgnoreGlobs map[string][]InvalidGlob `json:"invalidIgnoreGlobs"`
}

// ReviewingHeader is the dashboard total of a "Reviewing" dashboard, over the
// pull requests that pass the filter (dimmed ones are not counted).
type ReviewingHeader struct {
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
}

// MyPRsHeader is the headline of a "My PRs" dashboard, counted per pull
// request (not per stack), over your own pull requests.
type MyPRsHeader struct {
	// NeedYouCount counts pull requests where NeedsMyAction is true.
	NeedYouCount int `json:"needYouCount"`
	// WaitingOnReviewersCount counts pull requests where WaitingOnReviewers
	// is true.
	WaitingOnReviewersCount int `json:"waitingOnReviewersCount"`
	// ReadyCount counts pull requests whose four checks all pass, including
	// those still blocked by an open pull request below them in a stack.
	ReadyCount int `json:"readyCount"`
	PRCount    int `json:"prCount"`
}

// RepoView names the repo an item belongs to.
type RepoView struct {
	// Key is the stable repo key, as in the config's repo settings.
	Key      string              `json:"key"`
	Provider domain.ProviderKind `json:"provider"`
	Host     string              `json:"host"`
	FullPath string              `json:"fullPath"`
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

	CI domain.CIStatus `json:"ci"`

	// Review is set in "Reviewing" mode, Mine in "My PRs" mode (nil for a
	// dimmed pull request).
	Review *PRReview `json:"review"`
	Mine   *PRMine   `json:"mine"`
}

// ReviewTotals are the line and file counts of a pull request, a stack or a
// dashboard, after ignored files are left out.
type ReviewTotals struct {
	Files          int `json:"files"`
	ViewedFiles    int `json:"viewedFiles"`
	RemainingFiles int `json:"remainingFiles"`
	Additions      int `json:"additions"`
	Deletions      int `json:"deletions"`
	// Lines is Additions plus Deletions.
	Lines          int `json:"lines"`
	ViewedLines    int `json:"viewedLines"`
	RemainingLines int `json:"remainingLines"`
	// LinesProgress and FilesProgress run from 0 to 1. They are 1 when there
	// is nothing to review (no lines or no files left after exclusion).
	LinesProgress float64 `json:"linesProgress"`
	FilesProgress float64 `json:"filesProgress"`
	// ExcludedFiles and ExcludedLines count the files the ignore globs left
	// out, so the totals can be reconciled with the forge's web UI.
	ExcludedFiles int `json:"excludedFiles"`
	ExcludedLines int `json:"excludedLines"`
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
	// Approvals and ApprovalsNeeded are the provider's raw numbers, shown as
	// they are. "My PRs" mode has no such fields: there the approvals check in
	// PRMine.Checks is authoritative (it expects at least one approval).
	Approvals       int `json:"approvals"`
	ApprovalsNeeded int `json:"approvalsNeeded"`
	// LastReview is your last review (time, reviewed commit, "changes since"
	// link, lines changed since); nil if you never reviewed.
	LastReview *domain.LastReview `json:"lastReview"`
	// LinesSinceReview is LastReview.LinesChangedSince when ReReview is true.
	// It counts every changed line, ignored files included, because the
	// provider reports it as one number.
	LinesSinceReview int `json:"linesSinceReview"`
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

// ReadinessCheckKind names one of the four merge-readiness checks.
type ReadinessCheckKind string

const (
	CheckApprovals ReadinessCheckKind = "approvals"
	CheckThreads   ReadinessCheckKind = "threads"
	CheckCI        ReadinessCheckKind = "ci"
	CheckConflicts ReadinessCheckKind = "conflicts"
)

// AllReadinessCheckKinds feeds Wails' EnumBind.
var AllReadinessCheckKinds = []struct {
	Value  ReadinessCheckKind
	TSName string
}{{CheckApprovals, "Approvals"}, {CheckThreads, "Threads"}, {CheckCI, "CI"}, {CheckConflicts, "Conflicts"}}

// ReadinessCheck is one line of the merge-readiness task list.
type ReadinessCheck struct {
	Kind   ReadinessCheckKind `json:"kind"`
	Passed bool               `json:"passed"`
	// Done and Total are the numbers behind the check: approvals given of
	// those required, threads resolved of all threads; for CI and conflicts
	// 1 of 1 when the check passes and 0 of 1 when it does not.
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

// AllActionReasons feeds Wails' EnumBind.
var AllActionReasons = []struct {
	Value  ActionReason
	TSName string
}{{ReasonChangesRequested, "ChangesRequested"}, {ReasonCIFailing, "CIFailing"}, {ReasonConflicts, "Conflicts"}, {ReasonThreadAwaitsYou, "ThreadAwaitsYou"}}

// PRMine is the "My PRs" mode figures of one of your pull requests.
type PRMine struct {
	// Readiness is the mean of the four checks' ratios, from 0 to 1.
	Readiness float64 `json:"readiness"`
	// Ready is true when all four checks pass.
	Ready bool `json:"ready"`
	// Checks lists approvals, threads, CI and conflicts, in that order. They
	// are the one source of truth for readiness: the approvals check carries
	// the approvals given (Done) and required (Total), where a repo that
	// requires none still expects one.
	Checks []ReadinessCheck `json:"checks"`
	// BlockedByBelow is true for a pull request in a stack whose own checks
	// all pass but whose base pull request (the one below) is still open.
	BlockedByBelow bool `json:"blockedByBelow"`
	// ReadyToMerge is true when all four checks pass and the pull request is
	// not blocked by one below, so it can be merged now.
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
	Mergeable         domain.MergeState `json:"mergeable"`
	CommitsBehind     int               `json:"commitsBehind"`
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
