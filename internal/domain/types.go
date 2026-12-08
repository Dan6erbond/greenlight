// Package domain holds the provider-neutral types shared by the providers, the
// core service, the configuration and the Wails bindings. The JSON tags are
// camelCase so the generated TypeScript models read naturally.
package domain

import (
	"strings"
	"time"
)

// Account is one login known to the gh or glab CLI on one host.
type Account struct {
	Provider ProviderKind `json:"provider"`
	Host     string       `json:"host"`
	Login    string       `json:"login"`
	// Active is true for the account the CLI uses by default on this host.
	Active bool `json:"active"`
}

// Key identifies the account, for example "github:github.com/octocat".
func (a Account) Key() string {
	return strings.ToLower(string(a.Provider) + ":" + a.Host + "/" + a.Login)
}

// AccountProblem is a reason discovery found fewer accounts than it might
// have: a CLI that is missing or failed, or a host whose login is not usable.
// Message is written by Greenlight and never contains CLI output or tokens.
type AccountProblem struct {
	Provider ProviderKind `json:"provider"`
	// Host is empty when the problem concerns the whole CLI.
	Host    string             `json:"host"`
	Kind    AccountProblemKind `json:"kind"`
	Message string             `json:"message"`
}

// AccountDiscovery is the result of listing accounts: every usable account,
// plus the problems that kept others from being listed.
type AccountDiscovery struct {
	Accounts []Account        `json:"accounts"`
	Problems []AccountProblem `json:"problems"`
}

// RepoRef points at a repo through the account used to read it. It is what a
// dashboard stores for each pinned repo, so it also carries config tags.
type RepoRef struct {
	Provider ProviderKind `json:"provider" mapstructure:"provider" yaml:"provider"`
	Host     string       `json:"host" mapstructure:"host" yaml:"host"`
	// Account is the login of the account used to read the repo.
	Account string `json:"account" mapstructure:"account" yaml:"account"`
	// FullPath is "owner/name" on GitHub and the full project path on GitLab.
	FullPath string `json:"fullPath" mapstructure:"fullPath" yaml:"fullPath"`
}

// Key is the stable repo key used for repo settings in the config, for example
// "github:github.com/owner/name". It is lower-cased because both forges treat
// paths case-insensitively and Viper lower-cases map keys when reading.
func (r RepoRef) Key() string {
	return strings.ToLower(string(r.Provider) + ":" + r.Host + "/" + r.FullPath)
}

// PRRef identifies one pull request for a light, batched fetch such as
// Provider.ViewedStates.
type PRRef struct {
	Repo   RepoRef `json:"repo"`
	Number int     `json:"number"`
	// ID is the provider's global id, the same as PullRequest.ID.
	ID string `json:"id"`
}

// Repo is a search result for the repo picker.
type Repo struct {
	Ref           RepoRef `json:"ref"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	URL           string  `json:"url"`
	DefaultBranch string  `json:"defaultBranch"`
	Private       bool    `json:"private"`
	Archived      bool    `json:"archived"`
}

// Stack is a chain of pull requests where each one's base is the head of the
// one below it.
type Stack struct {
	// ID is stable across refreshes: the native stack id, or for an inferred
	// stack the repo key plus the bottom pull request's number.
	ID string `json:"id"`
	// Native is true for GitHub's own stacks, false for inferred ones.
	Native bool `json:"native"`
	// Number is GitHub's stack number; zero for inferred stacks.
	Number     int    `json:"number"`
	BaseBranch string `json:"baseBranch"`
	Size       int    `json:"size"`
	URL        string `json:"url"`
}

// ReviewItem is either a single pull request or a stack of them.
type ReviewItem struct {
	Repo RepoRef `json:"repo"`
	// Stack is nil for a single pull request.
	Stack *Stack `json:"stack"`
	// PRs has one entry for a single pull request, and the stack's pull
	// requests in stack order (bottom first) for a stack.
	PRs []PullRequest `json:"prs"`
}

// PullRequest is a GitHub pull request or a GitLab merge request, with every
// fact the dashboards need, relative to the account that read it.
//
// Every person in it (Author, Reviewer.Login, Thread.LastCommentAuthor) is a
// login (username), never a display name, because the core service compares
// them, for example to detect that the author replied in a thread you started
// and is now waiting for you.
type PullRequest struct {
	// ID is the provider's global id (GraphQL node id on GitHub, gid on GitLab).
	ID     string `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	// Author is the author's login (username).
	Author     string    `json:"author"`
	Draft      bool      `json:"draft"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	BaseBranch string    `json:"baseBranch"`
	HeadBranch string    `json:"headBranch"`
	HeadSHA    string    `json:"headSha"`

	// ReviewRequestedAt is when the account's review was last requested:
	// the latest review-request event on GitHub, the reviewer data on GitLab.
	// Nil when no review is requested. In "Reviewing" mode, how long a pull
	// request has been waiting counts from ReviewRequestedAt and falls back to
	// CreatedAt when it is nil.
	ReviewRequestedAt *time.Time `json:"reviewRequestedAt"`
	// LastReviewerActivityAt is, for "My PRs", the latest review, review
	// comment or approval by anyone other than the author; nil if none yet.
	// "Waiting since last reviewer activity" counts from it.
	LastReviewerActivityAt *time.Time `json:"lastReviewerActivityAt"`

	// ReviewRequested and Assigned are relative to the account.
	ReviewRequested bool `json:"reviewRequested"`
	Assigned        bool `json:"assigned"`
	AuthoredByMe    bool `json:"authoredByMe"`

	Files []ChangedFile `json:"files"`
	// LastReview is the account's own last review; nil if it never reviewed.
	LastReview *LastReview `json:"lastReview"`
	Reviewers  []Reviewer  `json:"reviewers"`
	Threads    []Thread    `json:"threads"`
	CI         CIStatus    `json:"ci"`

	Approvals       int        `json:"approvals"`
	ApprovalsNeeded int        `json:"approvalsNeeded"`
	Mergeable       MergeState `json:"mergeable"`
	// BehindBy is the number of commits the head is behind the base branch.
	BehindBy int `json:"behindBy"`
}

// ChangedFile is one file in a pull request's diff.
type ChangedFile struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// Viewed is GitHub's "Viewed" tick, or on GitLab inferred from the file
	// being unchanged since the version the account last reviewed.
	Viewed bool `json:"viewed"`
}

// LastReview describes the account's most recent review of a pull request.
type LastReview struct {
	At time.Time `json:"at"`
	// CommitSHA is the head commit the review was left on.
	CommitSHA string `json:"commitSha"`
	// ChangesSinceURL opens the diff between the reviewed commit and the head.
	ChangesSinceURL string `json:"changesSinceUrl"`
	// LinesChangedSince counts added plus deleted lines since the review.
	LinesChangedSince int `json:"linesChangedSince"`
}

// Reviewer is a requested or participating reviewer and their verdict.
type Reviewer struct {
	// Login is the reviewer's username, compared against Author and thread
	// comment authors; Name is the display name, for showing only.
	Login string        `json:"login"`
	Name  string        `json:"name"`
	State ReviewerState `json:"state"`
	// LastActivityAt is the reviewer's last review or comment; nil if none.
	LastActivityAt *time.Time `json:"lastActivityAt"`
}

// Thread is a resolvable review thread (a discussion on GitLab).
type Thread struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Resolved bool   `json:"resolved"`
	// StartedByMe is true when the account wrote the thread's first comment.
	StartedByMe bool `json:"startedByMe"`
	// LastCommentAuthor is the login (username) of the latest comment's author.
	LastCommentAuthor string    `json:"lastCommentAuthor"`
	LastCommentAt     time.Time `json:"lastCommentAt"`
	// LastCommentByMe is true when the account wrote the latest comment, so an
	// unresolved thread I started where this is false awaits my answer.
	LastCommentByMe bool `json:"lastCommentByMe"`
}

// CIStatus summarises the checks or pipeline of the head commit.
type CIStatus struct {
	State CIState `json:"state"`
	// URL links to the checks page or pipeline.
	URL string `json:"url"`
	// FailingJobURL links to the first failing job when State is failing.
	FailingJobURL string `json:"failingJobUrl"`
}
