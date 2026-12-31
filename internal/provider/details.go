package provider

import (
	"context"
	"errors"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// The interfaces in this file read what a popover or sheet shows beyond the
// cached snapshot. A client implements those its forge can answer; the
// dashboard service leaves the part out for a client that does not. They are
// only called when the popover or sheet opens, never by a sync.

// RangeReader lists what changed since the account's last review.
type RangeReader interface {
	// FilesSinceReview compares the commit of pr.LastReview with pr's head and
	// returns the changed files among pr's own, with the lines each gained
	// and lost in between. It fails when pr has no comparable last review.
	FilesSinceReview(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.FileRange, error)
}

// ErrNotComparable means the forge can no longer compare the reviewed commit
// with the head, or there is no reviewed commit.
var ErrNotComparable = errors.New("the commit you last reviewed can no longer be compared with the latest one")

// Comparable reports whether pr has a last review whose commit can be
// compared with the head (the clients drop the link when it cannot).
func Comparable(pr domain.PullRequest) bool {
	return pr.LastReview != nil && pr.LastReview.CommitSHA != "" && pr.LastReview.ChangesSinceURL != ""
}

// ApprovalRuleReader reads the approval rules of a pull request.
type ApprovalRuleReader interface {
	ApprovalRules(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.ApprovalRules, error)
}

// CheckReader reads the runs and jobs behind a pull request's check status.
type CheckReader interface {
	Checks(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.CheckRuns, error)
}

// DiscussionReader reads a pull request's review threads with their
// comments, in the forge's order. Comments outside a thread that can be
// resolved are left out.
type DiscussionReader interface {
	Discussions(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) ([]domain.Discussion, error)
}

// CardReader reads what the hover cards on a pull request's author, repo and
// branches show.
type CardReader interface {
	Author(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.Person, error)
	RepoInfo(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.RepoInfo, error)
	Branches(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.BranchInfo, error)
}

// ActivityReader reads what happened lately on a pull request: pushes,
// comments and reviews, with its labels and milestone.
type ActivityReader interface {
	Activity(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.Activity, error)
}
