package domain

import "regexp"

// ProviderKind identifies a provider (a kind of forge). It is an open
// identifier, not a closed list: GitHub and GitLab are built in, and another
// provider (Gitea, Forgejo) brings its own kind without the core service or
// the frontend having to know it. Code that needs to know what a forge can do
// asks for the provider's Capabilities instead of comparing kinds.
type ProviderKind string

// The built-in provider kinds.
const (
	ProviderGitHub ProviderKind = "github"
	ProviderGitLab ProviderKind = "gitlab"
)

var providerKindPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Valid reports whether p is a well-formed provider kind: lower-case letters,
// digits, "-" and "_", starting with a letter. It does not say whether a
// provider of that kind is registered; the provider registry knows that.
func (p ProviderKind) Valid() bool { return providerKindPattern.MatchString(string(p)) }

// SourceKind names where a server and its accounts came from. Like
// ProviderKind it is open: each provider brings its own sources.
type SourceKind string

// The built-in sources.
const (
	// SourceGitHubCLI reads the logins of the gh command line tool.
	SourceGitHubCLI SourceKind = "gh"
	// SourceGitLabCLI reads the logins of the glab command line tool.
	SourceGitLabCLI SourceKind = "glab"
	// SourceManual is a server added in Greenlight with a stored token. It
	// does not exist yet; the constant reserves the name. It ranks before
	// every other source of its provider (see provider.Registry).
	SourceManual SourceKind = "manual"
)

// DashboardMode decides what a dashboard shows: other people's pull requests
// to review, or your own pull requests and their merge readiness.
type DashboardMode string

const (
	ModeReviewing DashboardMode = "reviewing" // "Reviewing"
	ModeMyPRs     DashboardMode = "my_prs"    // "My PRs"
)

// Filter is the pull request filter of a "Reviewing" dashboard.
type Filter string

const (
	FilterNeedsMyReview Filter = "needs_my_review" // review requested or assigned
	FilterNotMine       Filter = "not_mine"        // not authored by you
	FilterAllOpen       Filter = "all_open"
)

// Sort is the order of a dashboard's items.
type Sort string

const (
	SortQuickWins      Sort = "quick_wins"      // Reviewing default: author replies and re-reviews first, then least left
	SortWaitingLongest Sort = "waiting_longest" // Reviewing alternative
	SortNeedsMyAction  Sort = "needs_my_action" // My PRs default

	// Alternative in both modes.
	SortNewest Sort = "newest" // opened, newest first

	// My PRs alternatives.
	SortRecentlyUpdated Sort = "recently_updated" // latest activity first, so stale ones come last
	SortClosestToMerge  Sort = "closest_to_merge" // highest readiness first, then fewest open checks
)

// ReviewerState is a reviewer's current verdict on a pull request.
type ReviewerState string

const (
	ReviewerPending          ReviewerState = "pending"
	ReviewerApproved         ReviewerState = "approved"
	ReviewerChangesRequested ReviewerState = "changes_requested"
	ReviewerCommented        ReviewerState = "commented"
)

// CheckState summarises the checks of a pull request's head commit: GitHub's
// status checks, a GitLab pipeline, or whatever a forge runs on a commit.
type CheckState string

const (
	ChecksPassing CheckState = "passing"
	ChecksFailing CheckState = "failing"
	ChecksPending CheckState = "pending"
	// ChecksManual: nothing runs, and the rest waits for someone to start a
	// job. It is not passed.
	ChecksManual CheckState = "manual"
	ChecksNone   CheckState = "none"
)

// MergeState says whether a pull request merges cleanly into its base.
type MergeState string

const (
	MergeClean     MergeState = "clean"
	MergeConflicts MergeState = "conflicts"
	MergeUnknown   MergeState = "unknown"
)

// ApprovalRequirementKind says what a forge reports about the approvals a
// pull request needs before it may be merged.
type ApprovalRequirementKind string

const (
	// ApprovalsNotRequired: the forge requires no approval.
	ApprovalsNotRequired ApprovalRequirementKind = "none"
	// ApprovalsCount: the forge requires a known number of approvals
	// (ApprovalRequirement.Required) and says whether the requirement is met
	// (ApprovalRequirement.Met), which can take more than the count, for
	// example GitLab's code owner rules.
	ApprovalsCount ApprovalRequirementKind = "count"
	// ApprovalsVerdict: the forge requires approvals but only says whether
	// the requirement is met (ApprovalRequirement.Met), not how many it
	// needs. GitHub's reviewDecision is such a verdict; the required count
	// itself needs admin rights to read.
	ApprovalsVerdict ApprovalRequirementKind = "verdict"
)

// ViewedFilesSupport says how a forge knows which files you have viewed.
type ViewedFilesSupport string

const (
	// ViewedFilesNative: the forge stores a per-file "Viewed" state.
	ViewedFilesNative ViewedFilesSupport = "native"
	// ViewedFilesInferred: the provider infers it, for example from the files
	// unchanged since the version you last reviewed.
	ViewedFilesInferred ViewedFilesSupport = "inferred"
	// ViewedFilesUnsupported: nothing is known; every file counts as unviewed.
	ViewedFilesUnsupported ViewedFilesSupport = "unsupported"
)

// ProblemKind says why discovery found fewer servers or accounts than it
// might have.
type ProblemKind string

const (
	// ProblemSourceMissing: the tool behind a source is not installed, for
	// example the gh or glab command line tool.
	ProblemSourceMissing ProblemKind = "source_missing"
	// ProblemNotLoggedIn: a login is missing, failed or has no usable token.
	ProblemNotLoggedIn ProblemKind = "not_logged_in"
	// ProblemSourceFailed: the source could not be read, for example because
	// the command line tool failed, timed out or printed something unreadable.
	ProblemSourceFailed ProblemKind = "source_failed"
)

// Valid reports whether m is a known dashboard mode.
func (m DashboardMode) Valid() bool { return m == ModeReviewing || m == ModeMyPRs }

// Valid reports whether f is a known filter.
func (f Filter) Valid() bool {
	return f == FilterNeedsMyReview || f == FilterNotMine || f == FilterAllOpen
}

// Valid reports whether s is a known sort.
func (s Sort) Valid() bool {
	switch s {
	case SortQuickWins, SortWaitingLongest, SortNeedsMyAction, SortRecentlyUpdated, SortNewest, SortClosestToMerge:
		return true
	}
	return false
}

// FitsMode reports whether s is one of mode's sorts: "Quick wins", "Waiting
// longest" and "Newest" for "Reviewing"; "Needs my action", "Recently updated",
// "Newest" and "Closest to merge" for "My PRs".
func (s Sort) FitsMode(mode DashboardMode) bool {
	switch mode {
	case ModeReviewing:
		return s == SortQuickWins || s == SortWaitingLongest || s == SortNewest
	case ModeMyPRs:
		return s == SortNeedsMyAction || s == SortRecentlyUpdated || s == SortNewest || s == SortClosestToMerge
	}
	return false
}
