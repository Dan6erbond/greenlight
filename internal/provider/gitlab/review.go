package gitlab

import (
	"context"
	"fmt"
	"strings"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// fillLastReview sets the account's last review and infers the viewed
// files. GitLab keeps its "Viewed" checkboxes in the browser only, so a file
// counts as viewed when it is unchanged between the diff version the
// account last reviewed and the latest version.
//
// The last review is the account's latest comment, approval, withdrawn
// approval or change request (reviewedAt). It is mapped to the newest diff
// version created at or before that moment. When the snapshot in old was
// built from the same review and the same head commit, and its result is
// complete, the result is kept without asking GitLab again.
//
// When GitLab fails to list the versions or to compare them, the count of
// lines changed since stays unknown (nil) and the review incomplete (see
// incompleteReview), so the next refresh tries again. A comparison GitLab
// cannot make (404) drops the "changes since" link instead.
func (c *Client) fillLastReview(ctx context.Context, s *repoSync, pr *domain.PullRequest, reviewedAt time.Time, old *domain.PullRequest) {
	if reviewedAt.IsZero() {
		return
	}
	if old != nil && old.LastReview != nil && old.LastReview.At.Equal(reviewedAt) && old.HeadSHA == pr.HeadSHA &&
		!incompleteReview(old.LastReview) {
		lr := *old.LastReview
		pr.LastReview = &lr
		viewed := map[string]bool{}
		for _, f := range old.Files {
			viewed[f.Path] = f.Viewed
		}
		for i := range pr.Files {
			pr.Files[i].Viewed = viewed[pr.Files[i].Path]
		}
		return
	}

	lr := &domain.LastReview{At: reviewedAt}
	pr.LastReview = lr
	versions, err := c.diffVersions(ctx, s.ref.FullPath, pr.Number)
	if err != nil || len(versions) == 0 {
		c.log.Debug("reading the diff versions failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
		return
	}
	// GitLab lists the versions newest first.
	latest := versions[0]
	reviewed := versions[len(versions)-1]
	for _, v := range versions {
		if v.CreatedAt != nil && !v.CreatedAt.After(reviewedAt) {
			reviewed = v
			break
		}
	}
	lr.CommitSHA = reviewed.HeadCommitSHA
	if reviewed.ID == latest.ID || reviewed.HeadCommitSHA == pr.HeadSHA {
		lr.LinesChangedSince = new(int)
		for i := range pr.Files {
			pr.Files[i].Viewed = true
		}
		return
	}
	lr.ChangesSinceURL = changesSinceURL(pr.URL, latest.ID, reviewed.HeadCommitSHA)
	changed, lines, err := c.compare(ctx, s.ref.FullPath, reviewed.HeadCommitSHA, pr.HeadSHA)
	if err != nil {
		// Without the comparison nothing is known to be unchanged.
		if notFound(err) {
			lr.ChangesSinceURL = ""
		}
		c.log.Debug("comparing the reviewed version with the head failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
		return
	}
	lr.LinesChangedSince = &lines
	for i := range pr.Files {
		pr.Files[i].Viewed = !changed[pr.Files[i].Path]
	}
}

// incompleteReview reports whether a last review lacks what a failed
// request left out: the reviewed version (the versions could not be read)
// or the count of lines changed since while the comparison may still
// answer.
func incompleteReview(lr *domain.LastReview) bool {
	return lr != nil && (lr.CommitSHA == "" || (lr.ChangesSinceURL != "" && lr.LinesChangedSince == nil))
}

// diffVersions lists a merge request's diff versions, newest first.
func (c *Client) diffVersions(ctx context.Context, project string, number int) ([]*gl.MergeRequestDiffVersion, error) {
	var out []*gl.MergeRequestDiffVersion
	opt := &gl.GetMergeRequestDiffVersionsOptions{ListOptions: gl.ListOptions{PerPage: versionsPage}}
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		v, resp, err := c.api.MergeRequests.GetMergeRequestDiffVersions(project, int64(number), opt, opts...)
		out = v
		return resp, err
	})
	return out, err
}

// compare diffs two commits directly (not from their merge base), as
// GitLab's version comparison does, and returns the changed paths (old and
// new) and the added plus deleted lines.
func (c *Client) compare(ctx context.Context, project, from, to string) (map[string]bool, int, error) {
	var cmp *gl.Compare
	opt := &gl.CompareOptions{From: gl.Ptr(from), To: gl.Ptr(to), Straight: gl.Ptr(true)}
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		v, resp, err := c.api.Repositories.Compare(project, opt, opts...)
		cmp = v
		return resp, err
	})
	if err != nil {
		return nil, 0, err
	}
	if cmp == nil {
		return nil, 0, fmt.Errorf("GitLab returned no comparison")
	}
	changed := map[string]bool{}
	lines := 0
	for _, d := range cmp.Diffs {
		if d == nil {
			continue
		}
		changed[d.OldPath], changed[d.NewPath] = true, true
		lines += countDiffLines(d.Diff)
	}
	return changed, lines, nil
}

// countDiffLines counts the added and deleted lines of a unified diff as
// GitLab returns it: hunks only, without the ---/+++ file header, so every
// line starting with + or - is a changed line.
func countDiffLines(diff string) int {
	n := 0
	for line := range strings.SplitSeq(diff, "\n") {
		if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
			n++
		}
	}
	return n
}

// divergedCount asks GitLab how many commits the merge request's head is
// behind its target branch.
func (c *Client) divergedCount(ctx context.Context, project string, number int) (int, error) {
	var mr *gl.MergeRequest
	opt := &gl.GetMergeRequestsOptions{IncludeDivergedCommitsCount: gl.Ptr(true)}
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		v, resp, err := c.api.MergeRequests.GetMergeRequest(project, int64(number), opt, opts...)
		mr = v
		return resp, err
	})
	if err != nil {
		return 0, err
	}
	if mr == nil {
		return 0, fmt.Errorf("GitLab returned no merge request")
	}
	return int(mr.DivergedCommitsCount), nil
}
