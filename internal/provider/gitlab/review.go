package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	gl "gitlab.com/gitlab-org/api/client-go"
	"golang.org/x/sync/errgroup"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// fillLastReview sets the account's last review and infers the viewed
// files. GitLab keeps its "Viewed" checkboxes in the browser only, so a file
// counts as viewed when it is unchanged between the diff version the
// account last reviewed and the latest version.
//
// The last review is the account's latest review verdict or new thread on
// a diff line (see reviewNote). A diff note names the head commit of the
// version it was left on, which picks that version; a verdict is mapped to
// the newest diff version created at or before it. When the snapshot in old
// was built from the same review and the same head commit, and its result
// is complete, the result is kept without asking GitLab again.
//
// When GitLab fails to list the versions or to compare them, or the review
// is older than the oldest version GitLab lists, the count of lines changed
// since stays unknown (nil) and the review incomplete (see
// incompleteReview), so the next refresh tries again. A comparison GitLab
// cannot make (404) drops the "changes since" link instead.
func (c *Client) fillLastReview(ctx context.Context, s *repoSync, pr *domain.PullRequest, rv ownReview, old *domain.PullRequest) {
	if rv.At.IsZero() {
		return
	}
	if old != nil && old.LastReview != nil && old.LastReview.At.Equal(rv.At) && old.HeadSHA == pr.HeadSHA &&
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

	lr := &domain.LastReview{At: rv.At}
	pr.LastReview = lr
	versions, err := c.diffVersions(ctx, s, pr.Number)
	if err != nil || len(versions) == 0 {
		c.log.Debug("reading the diff versions failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
		return
	}
	reviewed := reviewedVersion(versions, rv)
	if reviewed == nil {
		c.log.Debug("the last review is older than the oldest diff version listed", "repo", s.ref.Key(), "number", pr.Number)
		return
	}
	// GitLab lists the versions newest first.
	latest := versions[0]
	lr.CommitSHA = reviewed.HeadCommitSHA
	if reviewed.ID == latest.ID || reviewed.HeadCommitSHA == pr.HeadSHA {
		lr.LinesChangedSince = new(int)
		for i := range pr.Files {
			pr.Files[i].Viewed = true
		}
		return
	}
	lr.ChangesSinceURL = changesSinceURL(pr.URL, latest.ID, reviewed.HeadCommitSHA)
	since, changed, err := c.compare(ctx, s.ref.FullPath, reviewed.HeadCommitSHA, pr.HeadSHA, pr.Files)
	if err != nil {
		// Without the comparison nothing is known to be unchanged.
		if notFound(err) {
			lr.ChangesSinceURL = ""
		}
		c.log.Debug("comparing the reviewed version with the head failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
		return
	}
	lines := since.Lines()
	lr.LinesChangedSince = &lines
	for i := range pr.Files {
		pr.Files[i].Viewed = !changed[pr.Files[i].Path]
	}
}

// fillDeleted sets which of the merge request's files are deleted, and joins
// renamed files that the detail query reports as two. The diffStats of the
// detail query do not say either, so it asks GitLab's REST list of the merge
// request's diffs, but only when a file has no added lines, as a deleted one
// and the old path of a rename never have. The answers in the snapshot in old are kept while
// the head commit is the same. When GitLab fails to answer, the files stay
// unknown and the next refresh tries once more; after that only a manual
// refresh or a new head commit does. A merge request without diffs (404),
// and a file GitLab leaves out of the list, count as not deleted.
func (c *Client) fillDeleted(ctx context.Context, s *repoSync, pr *domain.PullRequest, old *domain.PullRequest) {
	known := map[string]bool{}
	if old != nil && old.HeadSHA == pr.HeadSHA {
		for _, f := range old.Files {
			if f.Deleted != nil {
				known[f.Path] = *f.Deleted
			}
		}
	}
	ask := slices.ContainsFunc(pr.Files, func(f domain.ChangedFile) bool {
		_, ok := known[f.Path]
		return !ok && f.Additions == 0
	})
	if ask {
		mr := s.ref.Key() + "!" + strconv.Itoa(pr.Number)
		if c.deletedFailures.get(mr, pr.HeadSHA) > 1 && !provider.ManualRefresh(ctx) {
			return
		}
		deleted, renames, err := c.fileChanges(ctx, s.ref.FullPath, pr.Number)
		if err != nil && !notFound(err) {
			if ctx.Err() == nil {
				c.deletedFailures.add(mr, pr.HeadSHA)
			}
			c.log.Debug("reading the deleted files failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
			return
		}
		known = deleted
		pr.Files = joinRenames(pr.Files, renames)
	}
	for i := range pr.Files {
		d := known[pr.Files[i].Path]
		pr.Files[i].Deleted = &d
	}
}

// retryDeleted fills in which files are deleted for unchanged merge requests
// whose snapshots do not know it, a few at a time.
func (c *Client) retryDeleted(ctx context.Context, ts []target) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for _, t := range ts {
		s := t.sync
		s.mu.Lock()
		pr := s.prs[t.l.Number]
		s.mu.Unlock()
		g.Go(func() error {
			pr.Files = slices.Clone(pr.Files)
			c.fillDeleted(gctx, s, &pr, &pr)
			if !provider.UnknownDeletions(pr) {
				s.set(pr)
			}
			return nil
		})
	}
	_ = g.Wait()
}

// rename is a file the merge request renames, with the lines it changes
// besides; known is false when GitLab left its diff out.
type rename struct {
	from, to           string
	additions, deleted int
	known              bool
}

// fileChanges returns the paths of the files the merge request deletes, and
// the files it renames.
func (c *Client) fileChanges(ctx context.Context, project string, number int) (map[string]bool, []rename, error) {
	deleted := map[string]bool{}
	var renames []rename
	opt := &gl.ListMergeRequestDiffsOptions{ListOptions: gl.ListOptions{PerPage: diffsPage}}
	for {
		var next int64
		err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
			diffs, resp, err := c.api.MergeRequests.ListMergeRequestDiffs(project, int64(number), opt, opts...)
			for _, d := range diffs {
				switch {
				case d.DeletedFile:
					deleted[d.OldPath] = true
				case d.RenamedFile:
					r := rename{from: d.OldPath, to: d.NewPath, known: d.Diff != ""}
					r.additions, r.deleted = countDiffLines(d.Diff)
					renames = append(renames, r)
				}
			}
			if resp != nil {
				next = resp.NextPage
			}
			return resp, err
		})
		if err != nil || next == 0 {
			return deleted, renames, err
		}
		opt.Page = next
	}
}

// joinRenames makes one file of each renamed file that the diffStats list as
// two. They only recognise a rename when most of the file stayed the same;
// otherwise the old path has all its lines deleted and the new one all its
// lines added, while GitLab's list of changes shows one file with the lines
// that really changed. Without that file's diff its lines stay the sum.
func joinRenames(files []domain.ChangedFile, renames []rename) []domain.ChangedFile {
	index := make(map[string]int, len(files))
	for i, f := range files {
		index[f.Path] = i
	}
	drop := map[int]bool{}
	files = slices.Clone(files)
	for _, r := range renames {
		from, ok := index[r.from]
		to, ok2 := index[r.to]
		if !ok || !ok2 || from == to {
			continue
		}
		f := &files[to]
		if r.known {
			f.Additions, f.Deletions = r.additions, r.deleted
		} else {
			f.Additions += files[from].Additions
			f.Deletions += files[from].Deletions
		}
		drop[from] = true
	}
	out := files[:0]
	for i, f := range files {
		if !drop[i] {
			out = append(out, f)
		}
	}
	return out
}

// reviewedVersion picks the diff version (newest first) a review was left
// on: the newest one with the diff note's head commit or, for a verdict or
// a head commit no version has, the newest one created at or before the
// review. It returns nil when the review is older than every version.
func reviewedVersion(versions []*gl.MergeRequestDiffVersion, rv ownReview) *gl.MergeRequestDiffVersion {
	if rv.SHA != "" {
		for _, v := range versions {
			if v.HeadCommitSHA == rv.SHA {
				return v
			}
		}
	}
	for _, v := range versions {
		if v.CreatedAt != nil && !v.CreatedAt.After(rv.At) {
			return v
		}
	}
	return nil
}

// incompleteReview reports whether a last review lacks what a failed
// request left out: the reviewed version (the versions could not be read,
// or none is as old as the review) or the count of lines changed since
// while the comparison may still answer.
func incompleteReview(lr *domain.LastReview) bool {
	return lr != nil && (lr.CommitSHA == "" || (lr.ChangesSinceURL != "" && lr.LinesChangedSince == nil))
}

// diffVersions lists a merge request's diff versions, newest first: the
// first versionsPage of them.
func (c *Client) diffVersions(ctx context.Context, s *repoSync, number int) ([]*gl.MergeRequestDiffVersion, error) {
	var out []*gl.MergeRequestDiffVersion
	var next int64
	opt := &gl.GetMergeRequestDiffVersionsOptions{ListOptions: gl.ListOptions{PerPage: versionsPage}}
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		v, resp, err := c.api.MergeRequests.GetMergeRequestDiffVersions(s.ref.FullPath, int64(number), opt, opts...)
		out = v
		if resp != nil {
			next = resp.NextPage
		}
		return resp, err
	})
	if err == nil && next > 0 {
		c.log.Warn("the merge request has more diff versions than Greenlight reads; older reviews are not mapped",
			"repo", s.ref.Key(), "number", number, "read", len(out))
	}
	return out, err
}

// errCompareTimeout is a comparison GitLab gave up on.
var errCompareTimeout = errors.New("GitLab timed out comparing the commits")

// compareDiff is one file of a comparison. GitLab fills Diff only for the
// first files and leaves the rest collapsed, and leaves a too large diff
// empty; the library's Diff type has neither flag.
type compareDiff struct {
	OldPath   string `json:"old_path"`
	NewPath   string `json:"new_path"`
	Diff      string `json:"diff"`
	Collapsed bool   `json:"collapsed"`
	TooLarge  bool   `json:"too_large"`
}

// compare diffs two commits directly (not from their merge base), as
// GitLab's version comparison does, and returns the changed files and paths,
// taking only the merge request's own files:
// after a rebase the two commits also differ by everything the target
// branch gained. A file whose diff GitLab left out (collapsed or too large)
// counts with all of its lines in the merge request. A comparison that
// timed out fails, so its count stays unknown.
func (c *Client) compare(ctx context.Context, project, from, to string, files []domain.ChangedFile) (domain.FileRange, map[string]bool, error) {
	var cmp struct {
		Diffs          []compareDiff `json:"diffs"`
		CompareTimeout bool          `json:"compare_timeout"`
	}
	opt := &gl.CompareOptions{From: gl.Ptr(from), To: gl.Ptr(to), Straight: gl.Ptr(true)}
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		req, err := c.api.NewRequest(http.MethodGet, "projects/"+gl.PathEscape(project)+"/repository/compare", opt, opts)
		if err != nil {
			return nil, err
		}
		return c.api.Do(req, &cmp)
	})
	if err != nil {
		return domain.FileRange{}, nil, err
	}
	if cmp.CompareTimeout {
		return domain.FileRange{}, nil, errCompareTimeout
	}
	own := make(map[string]domain.ChangedFile, len(files))
	for _, f := range files {
		own[f.Path] = f
	}
	out := domain.FileRange{Files: []domain.RangeFile{}}
	changed := map[string]bool{}
	for _, d := range cmp.Diffs {
		f, ok := own[d.NewPath]
		if !ok {
			if f, ok = own[d.OldPath]; !ok {
				continue
			}
		}
		changed[d.OldPath], changed[d.NewPath] = true, true
		rf := domain.RangeFile{Path: f.Path}
		if d.Diff == "" && (d.Collapsed || d.TooLarge) {
			rf.Additions, rf.Deletions, rf.WholeFile = f.Additions, f.Deletions, true
		} else {
			rf.Additions, rf.Deletions = countDiffLines(d.Diff)
		}
		out.Files = append(out.Files, rf)
	}
	return out, changed, nil
}

// countDiffLines counts the added and deleted lines of a unified diff as
// GitLab returns it: hunks only, without the ---/+++ file header, so every
// line starting with + or - is a changed line.
func countDiffLines(diff string) (added, deleted int) {
	for line := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			deleted++
		}
	}
	return added, deleted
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
