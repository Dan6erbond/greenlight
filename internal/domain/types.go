// Package domain holds Greenlight's forge-neutral types, shared by the
// providers, the core service, the settings and the Wails bindings. They
// speak in Greenlight's own concepts (provider, server, account, repo, review
// item, stack, approval requirement, thread, check status); "pull request" is
// Greenlight's word for a change proposed for review, whatever the forge
// calls it (a GitHub pull request, a GitLab merge request). The JSON tags are
// camelCase so the generated TypeScript models read naturally.
package domain

import (
	"strings"
	"time"
)

// RepoRef points at a repo through the account used to read it. It is what a
// dashboard stores for each pinned repo, so it also carries config tags. It
// names the account by provider, host and login only, never by the source
// the login came from, so it survives switching how you log in.
type RepoRef struct {
	Provider ProviderKind `json:"provider" mapstructure:"provider" yaml:"provider"`
	Host     string       `json:"host" mapstructure:"host" yaml:"host"`
	// Account is the login of the account used to read the repo.
	Account string `json:"account" mapstructure:"account" yaml:"account"`
	// FullPath is the repo's path on its server, with every namespace level:
	// "owner/name", or "group/subgroup/name" on forges with nested groups.
	FullPath string `json:"fullPath" mapstructure:"fullPath" yaml:"fullPath"`
}

// Key is the stable repo key used for repo settings, for example
// "github:github.com/owner/name". It is lower-cased because forges treat
// paths case-insensitively.
func (r RepoRef) Key() string {
	return strings.ToLower(string(r.Provider) + ":" + r.Host + "/" + r.FullPath)
}

// AccountRef is the account used to read the repo, as the provider registry
// needs it to hand out a token or a client.
func (r RepoRef) AccountRef() Account {
	return Account{Provider: r.Provider, Host: r.Host, Login: r.Account}
}

// PRRef identifies one pull request for a light, batched fetch such as
// Client.ViewedStates.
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
	// Native is true for a stack the forge itself reports (see
	// Capabilities.NativeStacks), false for one inferred from branch chains.
	Native bool `json:"native"`
	// Number is the forge's stack number; zero for inferred stacks.
	Number     int    `json:"number"`
	BaseBranch string `json:"baseBranch"`
	Size       int    `json:"size"`
	URL        string `json:"url"`
}

// StackMembership is a pull request's place in a native stack.
type StackMembership struct {
	// Stack is the native stack (Native is true).
	Stack Stack `json:"stack"`
	// Position orders the stack's pull requests, bottom first.
	Position int `json:"position"`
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

// PullRequest is a change proposed for review (a GitHub pull request, a
// GitLab merge request, or the equivalent on another forge), with every fact
// the dashboards need, relative to the account that read it.
//
// Every person in it (Author, Reviewer.Login, Thread.LastCommentAuthor) is a
// login (username), never a display name, because the core service compares
// them, for example to detect that the author replied in a thread you started
// and is now waiting for you.
type PullRequest struct {
	// ID is the provider's global id for the pull request, for example a
	// GraphQL node id.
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
	// CrossRepository is true when the head branch lives in another repo (a
	// fork), so no other pull request of the repo can be stacked on it.
	CrossRepository bool `json:"crossRepository"`
	// NativeStack places the pull request in a stack the forge itself
	// reports (see Capabilities.NativeStacks); nil when it is in none. The
	// provider groups the pull requests of a native stack by it, and only
	// infers stacks for the others.
	NativeStack *StackMembership `json:"nativeStack"`

	// ReviewRequestedAt is when the account's review was last requested; nil
	// when no review is requested or the forge does not say when. In
	// "Reviewing" mode, how long a pull request has been waiting counts from
	// ReviewRequestedAt and falls back to CreatedAt when it is nil.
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
	// ChangesSinceReview is what changed between the commit of LastReview and
	// the head, for a provider that infers the viewed files from it (see
	// ViewedFilesInferred): those files are the ones not viewed, and
	// LastReview.LinesChangedSince is the sum of its lines. Nil when it is not
	// known or nothing was pushed since the review.
	ChangesSinceReview *FileRange `json:"changesSinceReview"`

	Reviewers   []Reviewer  `json:"reviewers"`
	Threads     []Thread    `json:"threads"`
	CheckStatus CheckStatus `json:"checkStatus"`

	// Approvals counts the current approvals.
	Approvals int `json:"approvals"`
	// ApprovalRequirement is what the forge reports about the approvals the
	// pull request needs. The core service may replace it with the repo's
	// "Required approvals" setting.
	ApprovalRequirement ApprovalRequirement `json:"approvalRequirement"`
	MergeState          MergeState          `json:"mergeState"`
	// CommitsBehind is the number of commits the head is behind the base
	// branch; zero when the forge does not report it (see
	// Capabilities.CommitsBehind).
	CommitsBehind int `json:"commitsBehind"`
	// BaseSHA is the base branch's head commit that CommitsBehind was counted
	// against, so a provider that has to count it with an extra request knows
	// when the count went stale; empty when the provider does not track it.
	BaseSHA string `json:"baseSha"`
	// BlockedBy are the pull requests that must be merged before this one,
	// and HiddenBlockers counts those the account may not see. Merged ones are
	// left out. Both are empty when the forge does not report them (see
	// Capabilities.Blockers).
	BlockedBy      []Blocker `json:"blockedBy"`
	HiddenBlockers int       `json:"hiddenBlockers"`

	// AuthorURL, BaseBranchURL and HeadBranchURL are the web pages of the
	// author's profile and of the target and source branches; empty when the
	// forge's page is not known (for example the source branch of a fork).
	// They are filled from the provider's link patterns when the view is
	// built (see provider.ApplyLinks), not stored with the snapshot.
	AuthorURL     string `json:"authorUrl"`
	BaseBranchURL string `json:"baseBranchUrl"`
	HeadBranchURL string `json:"headBranchUrl"`
}

// Blocker is an open pull request, of any repo, that must be merged before
// another one.
type Blocker struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// ApprovalRequirement is what a forge reports about the approvals a pull
// request needs. The zero value (an empty Kind) means the provider did not
// say, and counts as no approval required.
type ApprovalRequirement struct {
	Kind ApprovalRequirementKind `json:"kind"`
	// Required is the number of approvals needed, for ApprovalsCount only.
	Required int `json:"required"`
	// Met is the forge's own verdict on whether the requirement is met, for
	// ApprovalsVerdict and ApprovalsCount. With a count, it decides whenever
	// the repo follows the forge, because the forge knows rules the count does
	// not show: GitLab's
	// approvals_left == 0 also covers approval rules such as code owners, so
	// two approvals of two required can still be not met.
	Met bool `json:"met"`
}

// GeneratedPattern is one .gitattributes line that sets or clears
// linguist-generated, which GitHub's Linguist (and GitLab, which follows it)
// uses to collapse generated files in diffs. A provider fetches a repo's
// .gitattributes and returns these, in file order.
type GeneratedPattern struct {
	// Pattern is the path pattern as written in .gitattributes, with
	// .gitattributes (not .gitignore) semantics.
	Pattern string `json:"pattern"`
	// Generated is true for "linguist-generated" and
	// "linguist-generated=true", false for "-linguist-generated",
	// "!linguist-generated" and "linguist-generated=false".
	Generated bool `json:"generated"`
}

// ChangedFile is one file in a pull request's diff.
type ChangedFile struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// Viewed is the forge's per-file "Viewed" state, or inferred by the
	// provider (see Capabilities.ViewedFiles), for example from the file being
	// unchanged since the version the account last reviewed.
	Viewed bool `json:"viewed"`
	// Deleted says whether the pull request deletes the file. It is nil when
	// that is not known: the forge could not be asked, or the file comes from
	// a snapshot cached before Greenlight recorded it. Such a snapshot is
	// fetched again on the next sync (see provider.Changed).
	Deleted *bool `json:"deleted"`
}

// IsDeleted reports whether the file is known to be deleted.
func (f ChangedFile) IsDeleted() bool { return f.Deleted != nil && *f.Deleted }

// LastReview describes the account's most recent review of a pull request.
type LastReview struct {
	At time.Time `json:"at"`
	// CommitSHA is the head commit the review was left on.
	CommitSHA string `json:"commitSha"`
	// ChangesSinceURL opens the diff between the reviewed commit and the head.
	ChangesSinceURL string `json:"changesSinceUrl"`
	// LinesChangedSince counts added plus deleted lines since the review.
	// It is nil when the count is unknown: the forge could not compare the
	// reviewed commit with the head (yet), or no commit is known.
	LinesChangedSince *int `json:"linesChangedSince"`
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

// Thread is a review thread (called a discussion on some forges).
type Thread struct {
	ID  string `json:"id"`
	URL string `json:"url"`
	// Resolved is always false on a forge without thread resolution (see
	// Capabilities.ThreadResolution).
	Resolved bool `json:"resolved"`
	// StartedByMe is true when the account wrote the thread's first comment.
	StartedByMe bool `json:"startedByMe"`
	// LastCommentAuthor is the login (username) of the latest comment's author.
	LastCommentAuthor string    `json:"lastCommentAuthor"`
	LastCommentAt     time.Time `json:"lastCommentAt"`
	// LastCommentByMe is true when the account wrote the latest comment, so an
	// unresolved thread I started where this is false awaits my answer.
	LastCommentByMe bool `json:"lastCommentByMe"`
}

// CheckStatus summarises the checks of the head commit (status checks, a
// pipeline).
type CheckStatus struct {
	State CheckState `json:"state"`
	// URL links to the checks page or pipeline.
	URL string `json:"url"`
	// FailingURL links to the first failing check or job when State is
	// failing.
	FailingURL string `json:"failingUrl"`
}

// FileRange is what changed between two commits of a pull request.
type FileRange struct {
	Files []RangeFile `json:"files"`
	// Truncated is true when the forge listed only the first files.
	Truncated bool `json:"truncated"`
}

// RangeFile is one file changed between two commits of a pull request. Path
// is the path of the pull request's own file.
type RangeFile struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// WholeFile is true when the forge left the file's diff out, so the lines
	// are those of the whole pull request instead.
	WholeFile bool `json:"wholeFile"`
}

// Lines is the added plus deleted lines of the range.
func (r FileRange) Lines() int {
	n := 0
	for _, f := range r.Files {
		n += f.Additions + f.Deletions
	}
	return n
}
