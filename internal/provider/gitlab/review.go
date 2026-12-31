package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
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
// was built from the same review, head commit and target branch, and its
// result is complete, the result is kept without asking GitLab again.
//
// The viewed files and the count of lines changed since both come from
// PullRequest.ChangesSinceReview, which the snapshot keeps, so two versions
// are compared only once (see changesSince).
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
		old.BaseBranch == pr.BaseBranch && !incompleteReview(*old) {
		lr := *old.LastReview
		pr.LastReview, pr.ChangesSinceReview = &lr, old.ChangesSinceReview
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
	pr.LastReview, pr.ChangesSinceReview = lr, nil
	versions, err := c.diffVersions(ctx, s.ref, pr.Number)
	if err != nil || len(versions) == 0 {
		if rv.SHA != "" {
			// The next refresh needs the commit to map the review again: by
			// time alone, it could pick a version pushed before the comment
			// that the account had not seen.
			lr.CommitSHA, lr.ChangesSinceURL = rv.SHA, strings.TrimRight(pr.URL, "/")+"/diffs?start_sha="+rv.SHA
		}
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
	// A new target branch makes a new version with the same head commit, which
	// can have files the reviewed one did not.
	if reviewed.ID == latest.ID || (reviewed.HeadCommitSHA == pr.HeadSHA && reviewed.BaseCommitSHA == latest.BaseCommitSHA) {
		lr.LinesChangedSince = new(int)
		for i := range pr.Files {
			pr.Files[i].Viewed = true
		}
		return
	}
	lr.ChangesSinceURL = changesSinceURL(pr.URL, latest.ID, reviewed.HeadCommitSHA)
	since, err := c.changesSince(ctx, s.ref.FullPath, pr.Number, reviewed, latest, pr.Files)
	if err != nil {
		// Without the comparison nothing is known to be unchanged.
		if notFound(err) {
			lr.ChangesSinceURL = ""
		}
		c.log.Debug("comparing the reviewed version with the head failed", "repo", s.ref.Key(), "number", pr.Number, "error", err)
		return
	}
	pr.ChangesSinceReview = &since
	lines := since.Lines()
	lr.LinesChangedSince = &lines
	changed := map[string]bool{}
	for _, f := range since.Files {
		changed[f.Path] = true
	}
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
					r.additions, r.deleted = fileDiff{Diff: d.Diff}.countLines()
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
// on: the one with the diff note's head commit or, for a verdict or a head
// commit no version has, the newest one created at or before the review. Of
// several versions with the head commit, which a new target branch makes, it
// takes the newest that is not newer than the review. It returns nil when the
// review is older than every version.
func reviewedVersion(versions []*gl.MergeRequestDiffVersion, rv ownReview) *gl.MergeRequestDiffVersion {
	if rv.SHA != "" {
		var found *gl.MergeRequestDiffVersion
		for _, v := range versions {
			if v.HeadCommitSHA != rv.SHA {
				continue
			}
			found = v
			if v.CreatedAt != nil && !v.CreatedAt.After(rv.At) {
				break
			}
		}
		if found != nil {
			return found
		}
	}
	for _, v := range versions {
		if v.CreatedAt != nil && !v.CreatedAt.After(rv.At) {
			return v
		}
	}
	return nil
}

// incompleteReview reports whether the last review lacks what a failed
// request left out: the reviewed version (the versions could not be read,
// or none is as old as the review) or the changes since while GitLab may
// still answer. Snapshots of older builds lack the changes too, so they are
// compared again once.
func incompleteReview(pr domain.PullRequest) bool {
	lr := pr.LastReview
	return lr != nil && (lr.CommitSHA == "" || (lr.ChangesSinceURL != "" && pr.ChangesSinceReview == nil))
}

// diffVersions lists a merge request's diff versions, newest first: the
// first versionsPage of them.
func (c *Client) diffVersions(ctx context.Context, repo domain.RepoRef, number int) ([]*gl.MergeRequestDiffVersion, error) {
	var out []*gl.MergeRequestDiffVersion
	var next int64
	opt := &gl.GetMergeRequestDiffVersionsOptions{ListOptions: gl.ListOptions{PerPage: versionsPage}}
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		v, resp, err := c.api.MergeRequests.GetMergeRequestDiffVersions(repo.FullPath, int64(number), opt, opts...)
		out = v
		if resp != nil {
			next = resp.NextPage
		}
		return resp, err
	})
	if err == nil && next > 0 {
		c.log.Warn("the merge request has more diff versions than Greenlight reads; older reviews are not mapped",
			"repo", repo.Key(), "number", number, "read", len(out))
	}
	return out, err
}

// fileDiff is one file of a version or a comparison. GitLab leaves Diff
// empty for a file that is too large and, in a comparison, collapses the
// files after the first ones; the library's Diff type has neither flag.
type fileDiff struct {
	OldPath     string `json:"old_path"`
	NewPath     string `json:"new_path"`
	Diff        string `json:"diff"`
	Mode        string `json:"b_mode"`
	DeletedFile bool   `json:"deleted_file"`
	Collapsed   bool   `json:"collapsed"`
	TooLarge    bool   `json:"too_large"`
}

// leftOut reports whether GitLab left the file's diff out.
func (d fileDiff) leftOut() bool { return d.Diff == "" && (d.Collapsed || d.TooLarge) }

// readable reports whether the diff shows what changed in the file.
func (d fileDiff) readable() bool {
	return !d.leftOut() && !strings.HasPrefix(d.Diff, "Binary files ")
}

// lines returns the lines the diff adds and those it deletes, each ending
// with a line break. A diff as
// GitLab returns it has hunks only, without the ---/+++ file header, so every
// line starting with + or - is a changed line.
func (d fileDiff) lines() (added, deleted string) {
	var a, r strings.Builder
	for line := range strings.SplitSeq(d.Diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+"):
			a.WriteString(line + "\n")
		case strings.HasPrefix(line, "-"):
			r.WriteString(line + "\n")
		}
	}
	return a.String(), r.String()
}

// countLines counts the lines the diff adds and deletes.
func (d fileDiff) countLines() (added, deleted int) {
	a, r := d.lines()
	return strings.Count(a, "\n"), strings.Count(r, "\n")
}

// byPath indexes diffs by their new path and, where no other file has it, by
// their old one.
func byPath(diffs []fileDiff) map[string]fileDiff {
	m := make(map[string]fileDiff, len(diffs))
	for _, d := range diffs {
		m[d.NewPath] = d
	}
	for _, d := range diffs {
		if _, ok := m[d.OldPath]; !ok {
			m[d.OldPath] = d
		}
	}
	return m
}

// changesSince returns which of the merge request's files changed between
// two of its versions, with the lines each gained and lost.
//
// When both versions start from the same commit, that is what GitLab's
// comparison of their head commits says, for one request. After a rebase, or
// when the target branch was merged in, that comparison also has everything
// the target branch gained, and GitLab leaves most of a large one out. The
// diffs stored with the two versions have only the merge request's own files,
// so they are compared with each other instead, for one request each: a file
// changed when it adds or deletes other lines than before, wherever they
// moved to. GitLab leaves only the largest files and binary ones out of those;
// for them, the comparison of the head commits decides after all, and a file
// it leaves out as well counts with all of its lines in the merge request.
func (c *Client) changesSince(ctx context.Context, project string, number int, reviewed, latest *gl.MergeRequestDiffVersion, files []domain.ChangedFile) (domain.FileRange, error) {
	out := domain.FileRange{Files: []domain.RangeFile{}}
	var cmp *comparison
	if reviewed.BaseCommitSHA == latest.BaseCommitSHA {
		var err error
		if cmp, err = c.compare(ctx, project, reviewed.HeadCommitSHA, latest.HeadCommitSHA); err != nil {
			return out, err
		}
		if cmp.complete(files) {
			for _, f := range files {
				if rf, ok := cmp.file(f); ok {
					out.Files = append(out.Files, rf)
				}
			}
			return out, nil
		}
	}
	before, err := c.versionDiffs(ctx, project, number, reviewed.ID)
	if err != nil {
		return out, err
	}
	after, err := c.versionDiffs(ctx, project, number, latest.ID)
	if err != nil {
		return out, err
	}
	overflow := strings.HasPrefix(reviewed.State, "overflow")
	sameHead := reviewed.HeadCommitSHA == latest.HeadCommitSHA
	for _, f := range files {
		now, listed := after[f.Path]
		then, known := before[f.Path]
		if !known && listed {
			then, known = before[now.OldPath]
		}
		switch {
		case !known && (sameHead || listed && !overflow):
			// The merge request did not change the file yet. A version past
			// GitLab's limits (overflow) may just not list it, which the
			// comparison can tell unless both have the same head commit.
			out.Files = append(out.Files, domain.RangeFile{Path: f.Path, Additions: f.Additions, Deletions: f.Deletions})
		case listed && known && now.readable() && then.readable():
			if rf, ok := changedBetween(then, now); ok {
				rf.Path = f.Path
				out.Files = append(out.Files, rf)
			}
		default:
			if cmp == nil {
				if cmp, err = c.compare(ctx, project, reviewed.HeadCommitSHA, latest.HeadCommitSHA); err != nil {
					return out, err
				}
			}
			if rf, ok := cmp.file(f); ok {
				out.Files = append(out.Files, rf)
			}
		}
	}
	return out, nil
}

// changedBetween compares a file's diffs in two versions and reports whether
// the merge request changes it differently. A line it no longer adds is a
// deletion, and one it no longer deletes an addition. The added and the
// deleted lines are compared apart, because which of them come first in a
// hunk can change without the lines changing. A new file mode, or a rename
// from another file, changes no line but is a change too.
func changedBetween(then, now fileDiff) (domain.RangeFile, bool) {
	addedThen, deletedThen := then.lines()
	addedNow, deletedNow := now.lines()
	added, unadded := lineChanges(addedThen, addedNow)
	deleted, restored := lineChanges(deletedThen, deletedNow)
	rf := domain.RangeFile{Additions: added + restored, Deletions: deleted + unadded}
	return rf, rf.Additions+rf.Deletions > 0 || then.OldPath != now.OldPath || then.NewPath != now.NewPath ||
		then.DeletedFile != now.DeletedFile || then.Mode != now.Mode
}

// lineChanges counts the lines to only has and those only from has.
func lineChanges(from, to string) (gained, lost int) {
	if from == to {
		return 0, 0
	}
	for _, d := range diff.DoWithTimeout(from, to, time.Second) {
		n := strings.Count(d.Text, "\n")
		switch d.Type {
		case diffmatchpatch.DiffInsert:
			gained += n
		case diffmatchpatch.DiffDelete:
			lost += n
		}
	}
	return gained, lost
}

// versionDiffs returns the files of one of the merge request's versions, all
// in one answer.
func (c *Client) versionDiffs(ctx context.Context, project string, number int, version int64) (map[string]fileDiff, error) {
	var v struct {
		Diffs []fileDiff `json:"diffs"`
	}
	err := c.get(ctx, fmt.Sprintf("projects/%s/merge_requests/%d/versions/%d", gl.PathEscape(project), number, version), nil, &v)
	return byPath(v.Diffs), err
}

// get reads a REST resource into out, for answers with fields the library's
// types lack.
func (c *Client) get(ctx context.Context, path string, opt, out any) error {
	return c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		req, err := c.api.NewRequest(http.MethodGet, path, opt, opts)
		if err != nil {
			return nil, err
		}
		return c.api.Do(req, out)
	})
}

// comparison is GitLab's comparison of two commits.
type comparison struct {
	files map[string]fileDiff
	// truncated is set when it passed GitLab's limits (1,000 files) or timed
	// out, so it may lack files.
	truncated bool
}

// compare diffs two commits directly (not from their merge base), as
// GitLab's version comparison does.
func (c *Client) compare(ctx context.Context, project, from, to string) (*comparison, error) {
	var cmp struct {
		Diffs          []fileDiff `json:"diffs"`
		CompareTimeout bool       `json:"compare_timeout"`
	}
	opt := &gl.CompareOptions{From: gl.Ptr(from), To: gl.Ptr(to), Straight: gl.Ptr(true)}
	if err := c.get(ctx, "projects/"+gl.PathEscape(project)+"/repository/compare", opt, &cmp); err != nil {
		return nil, err
	}
	return &comparison{files: byPath(cmp.Diffs), truncated: cmp.CompareTimeout}, nil
}

// complete reports whether the comparison has the diff of each of the files
// that changed.
func (c *comparison) complete(files []domain.ChangedFile) bool {
	return !c.truncated && !slices.ContainsFunc(files, func(f domain.ChangedFile) bool { return c.files[f.Path].leftOut() })
}

// file returns the file's changes, or false when it did not change. Without
// its diff, it counts with all of its lines in the merge request.
func (c *comparison) file(f domain.ChangedFile) (domain.RangeFile, bool) {
	d, ok := c.files[f.Path]
	if ok && d.NewPath != f.Path {
		// It moved to another file, which has the changed lines.
		return domain.RangeFile{Path: f.Path}, true
	}
	if (!ok && c.truncated) || d.leftOut() {
		return domain.RangeFile{Path: f.Path, Additions: f.Additions, Deletions: f.Deletions, WholeFile: true}, true
	}
	added, deleted := d.countLines()
	return domain.RangeFile{Path: f.Path, Additions: added, Deletions: deleted}, ok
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
