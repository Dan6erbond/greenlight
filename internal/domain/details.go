package domain

import (
	"slices"
	"time"
)

// The types in this file hold what a popover or sheet shows beyond a pull
// request's cached snapshot. They are read when it opens and never stored.

// ApprovalRules are a pull request's approval rules.
type ApprovalRules struct {
	// Rules are the named rules, each with its own number of approvals, on
	// forges that have them.
	Rules []ApprovalRule `json:"rules"`
	// Conditions apply to the approvals as a whole.
	Conditions []ApprovalCondition `json:"conditions"`
}

// ApprovalRule is a named rule that asks a group of people for approvals.
type ApprovalRule struct {
	Name string `json:"name"`
	// Required is the number of approvals the rule needs; 0 makes it
	// optional.
	Required int  `json:"required"`
	Met      bool `json:"met"`
	// ApprovedBy and Eligible are logins. Eligible is empty when anyone who
	// may approve counts.
	ApprovedBy []string `json:"approvedBy"`
	Eligible   []string `json:"eligible"`
}

// ApprovalCondition is something the base branch's rules ask of approvals.
type ApprovalCondition string

const (
	// ApprovalCodeOwners needs an approval by an owner of the changed files.
	ApprovalCodeOwners ApprovalCondition = "code_owners"
	// ApprovalLastPush needs an approval by someone other than the last
	// person to push.
	ApprovalLastPush ApprovalCondition = "last_push"
	// ApprovalStaleDismissed drops approvals when new commits are pushed.
	ApprovalStaleDismissed ApprovalCondition = "stale_dismissed"
)

// JobState is the state of a job or of a run of jobs.
type JobState string

const (
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
	JobRunning   JobState = "running"
	JobPending   JobState = "pending"
	JobCanceled  JobState = "canceled"
	JobSkipped   JobState = "skipped"
	// JobManual waits for someone to start it.
	JobManual JobState = "manual"
	// JobNeutral finished without a verdict.
	JobNeutral JobState = "neutral"
)

// CheckRuns are the runs behind a pull request's check status.
type CheckRuns struct {
	Runs []CheckRun `json:"runs"`
	// Truncated is true when the forge has more jobs than were read.
	Truncated bool `json:"truncated"`
	// Unreadable is true when the account may not read some of the jobs.
	Unreadable bool `json:"unreadable"`
}

// CheckRun is a pipeline or workflow run with its jobs.
type CheckRun struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// State is empty for jobs that belong to no run.
	State      JobState   `json:"state"`
	StartedAt  *time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Jobs       []Job      `json:"jobs"`
}

// Job is one job of a run, or an external status.
type Job struct {
	Name string `json:"name"`
	// Stage is the pipeline stage; empty on forges without stages.
	Stage string `json:"stage"`
	// Description is the status's own text, where the forge has one.
	Description string     `json:"description"`
	URL         string     `json:"url"`
	State       JobState   `json:"state"`
	StartedAt   *time.Time `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	// MayFail is true when the run passes even if the job fails.
	MayFail bool `json:"mayFail"`
}

// Discussion is a review thread with its comments.
type Discussion struct {
	ID  string `json:"id"`
	URL string `json:"url"`
	// Path and Line are the place in the diff it is about; empty and 0 for
	// a thread on the pull request as a whole or on a whole file.
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Resolved bool   `json:"resolved"`
	// Outdated is true when the commented lines changed since, on forges
	// that say so.
	Outdated bool      `json:"outdated"`
	Comments []Comment `json:"comments"`
	// Truncated is true when the thread has more comments than were read.
	Truncated bool `json:"truncated"`
}

// Comment is one comment of a discussion.
type Comment struct {
	Author    string    `json:"author"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"createdAt"`
	// HTML is the comment as the forge renders it. It is not safe to show
	// before it is sanitized.
	HTML string `json:"html"`
}

// Person is what a card about someone shows beyond their login.
type Person struct {
	// Name is the display name; empty when they set none.
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl"`
}

// RepoInfo is what a card about a repo shows beyond its path.
type RepoInfo struct {
	Description   string `json:"description"`
	DefaultBranch string `json:"defaultBranch"`
}

// BranchInfo describes a pull request's two branches.
type BranchInfo struct {
	// Head and Base are the latest commits of the source and target
	// branches; nil when the forge no longer has the branch.
	Head *Commit `json:"head"`
	Base *Commit `json:"base"`
	// Ahead is the number of commits the pull request adds, Behind the
	// number the target branch has gained since.
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
}

// Commit is one commit of a branch.
type Commit struct {
	SHA    string    `json:"sha"`
	Title  string    `json:"title"`
	Author string    `json:"author"`
	At     time.Time `json:"at"`
}

// Activity is what happened lately on a pull request, with its labels and
// milestone.
type Activity struct {
	// Events are the latest first; runs of the same kind by the same person
	// are one event, at the time of the last.
	Events []ActivityEvent `json:"events"`
	Labels []string        `json:"labels"`
	// Milestone is nil when the pull request has none.
	Milestone *Milestone `json:"milestone"`
}

// ActivityKind says what someone did.
type ActivityKind string

const (
	ActivityPushed           ActivityKind = "pushed"
	ActivityCommented        ActivityKind = "commented"
	ActivityReviewed         ActivityKind = "reviewed"
	ActivityApproved         ActivityKind = "approved"
	ActivityUnapproved       ActivityKind = "unapproved"
	ActivityChangesRequested ActivityKind = "changes_requested"
)

// ActivityEvent is one thing someone did on a pull request.
type ActivityEvent struct {
	Kind   ActivityKind `json:"kind"`
	Author string       `json:"author"`
	At     time.Time    `json:"at"`
	URL    string       `json:"url"`
}

// Milestone is the milestone a pull request belongs to.
type Milestone struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	// DueOn is a date such as 2026-12-24; empty without one.
	DueOn string `json:"dueOn"`
}

// maxActivity is how many events LatestActivity keeps.
const maxActivity = 15

// LatestActivity turns events, oldest first, into Activity.Events.
func LatestActivity(events []ActivityEvent) []ActivityEvent {
	out := []ActivityEvent{}
	for _, e := range slices.Backward(events) {
		if n := len(out); n > 0 && out[n-1].Kind == e.Kind && out[n-1].Author == e.Author {
			continue
		}
		if len(out) == maxActivity {
			break
		}
		out = append(out, e)
	}
	return out
}
