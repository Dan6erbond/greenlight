package domain

// ProviderKind names the forge a repo or account belongs to.
type ProviderKind string

const (
	ProviderGitHub ProviderKind = "github"
	ProviderGitLab ProviderKind = "gitlab"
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
)

// ReviewerState is a reviewer's current verdict on a pull request.
type ReviewerState string

const (
	ReviewerPending          ReviewerState = "pending"
	ReviewerApproved         ReviewerState = "approved"
	ReviewerChangesRequested ReviewerState = "changes_requested"
	ReviewerCommented        ReviewerState = "commented"
)

// CIState summarises the checks or pipeline of a pull request's head commit.
type CIState string

const (
	CIPassing CIState = "passing"
	CIFailing CIState = "failing"
	CIPending CIState = "pending"
	CINone    CIState = "none"
)

// MergeState says whether a pull request merges cleanly into its base.
type MergeState string

const (
	MergeClean     MergeState = "clean"
	MergeConflicts MergeState = "conflicts"
	MergeUnknown   MergeState = "unknown"
)

// AccountProblemKind says why account discovery could not use a CLI or a host.
type AccountProblemKind string

const (
	ProblemCLINotInstalled AccountProblemKind = "cli_not_installed" // "CLI not installed"
	ProblemNotLoggedIn     AccountProblemKind = "not_logged_in"     // "not logged in or token invalid"
	ProblemCLIFailed       AccountProblemKind = "cli_failed"        // "CLI failed"
)

// The All* lists feed Wails' EnumBind, so the generated TypeScript models
// contain real enums, and give validation code one source of truth.

var AllProviderKinds = []struct {
	Value  ProviderKind
	TSName string
}{{ProviderGitHub, "GitHub"}, {ProviderGitLab, "GitLab"}}

var AllDashboardModes = []struct {
	Value  DashboardMode
	TSName string
}{{ModeReviewing, "Reviewing"}, {ModeMyPRs, "MyPRs"}}

var AllFilters = []struct {
	Value  Filter
	TSName string
}{{FilterNeedsMyReview, "NeedsMyReview"}, {FilterNotMine, "NotMine"}, {FilterAllOpen, "AllOpen"}}

var AllSorts = []struct {
	Value  Sort
	TSName string
}{{SortQuickWins, "QuickWins"}, {SortWaitingLongest, "WaitingLongest"}, {SortNeedsMyAction, "NeedsMyAction"}}

var AllReviewerStates = []struct {
	Value  ReviewerState
	TSName string
}{{ReviewerPending, "Pending"}, {ReviewerApproved, "Approved"}, {ReviewerChangesRequested, "ChangesRequested"}, {ReviewerCommented, "Commented"}}

var AllCIStates = []struct {
	Value  CIState
	TSName string
}{{CIPassing, "Passing"}, {CIFailing, "Failing"}, {CIPending, "Pending"}, {CINone, "None"}}

var AllMergeStates = []struct {
	Value  MergeState
	TSName string
}{{MergeClean, "Clean"}, {MergeConflicts, "Conflicts"}, {MergeUnknown, "Unknown"}}

var AllAccountProblemKinds = []struct {
	Value  AccountProblemKind
	TSName string
}{{ProblemCLINotInstalled, "CLINotInstalled"}, {ProblemNotLoggedIn, "NotLoggedIn"}, {ProblemCLIFailed, "CLIFailed"}}

// Valid reports whether p is a known provider kind.
func (p ProviderKind) Valid() bool { return p == ProviderGitHub || p == ProviderGitLab }

// Valid reports whether m is a known dashboard mode.
func (m DashboardMode) Valid() bool { return m == ModeReviewing || m == ModeMyPRs }

// Valid reports whether f is a known filter.
func (f Filter) Valid() bool {
	return f == FilterNeedsMyReview || f == FilterNotMine || f == FilterAllOpen
}

// Valid reports whether s is a known sort.
func (s Sort) Valid() bool {
	return s == SortQuickWins || s == SortWaitingLongest || s == SortNeedsMyAction
}
