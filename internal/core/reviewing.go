package core

import (
	"math"
	"slices"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// reviewFigures computes the "Reviewing" figures of one pull request and the
// time it has been waiting for your review.
func (b itemBuilder) reviewFigures(pr domain.PullRequest) (*PRReview, time.Time) {
	r := &PRReview{
		ReviewRequested: pr.ReviewRequested,
		Assigned:        pr.Assigned,
		LastReview:      pr.LastReview,
		Approval:        b.approvalStatus(pr),
		Reviewers:       append([]domain.Reviewer{}, pr.Reviewers...),
		MyOpenThreads:   []ThreadView{},
	}
	t := &r.Totals
	considered := map[string]ConsideredReason{}
	for _, c := range b.rules.ConsideredViewed(pr.Files) {
		considered[c.File.Path] = c.Reason
		t.MarkableFiles++
	}
	for _, f := range pr.Files {
		lines := f.Additions + f.Deletions
		if b.rules.leftOut(f.Path) {
			t.ExcludedFiles++
			t.ExcludedLines += lines
			continue
		}
		one := ReviewTotals{Files: 1, Additions: f.Additions, Deletions: f.Deletions, Lines: lines}
		var cat CategoryTotals
		key := b.rules.categories.Match(f.Path)
		if key != "" {
			cat = b.rules.categories.newTotals(key)
			cat.Files, cat.Lines = 1, lines
		}
		switch reason := considered[f.Path]; {
		case f.Viewed:
			one.ViewedFiles, one.ViewedLines = 1, lines
			cat.ViewedFiles, cat.ViewedLines = 1, lines
		case reason == ConsideredDeleted:
			one.CountedFiles, one.CountedLines = 1, lines
			one.DeletedFiles, one.DeletedLines = 1, lines
			key = ""
		case reason == ConsideredCategory:
			one.CountedFiles, one.CountedLines = 1, lines
			cat.CountedFiles, cat.CountedLines = 1, lines
		default:
			one.RemainingFiles, one.RemainingLines = 1, lines
			cat.RemainingFiles, cat.RemainingLines = 1, lines
		}
		if key != "" {
			one.Categories = []CategoryTotals{cat}
		}
		addTotals(t, one)
	}
	finishTotals(t)

	if lr := pr.LastReview; lr != nil {
		switch {
		case lr.LinesChangedSince != nil:
			if *lr.LinesChangedSince > 0 {
				t.ReReview = true
				n := *lr.LinesChangedSince
				r.LinesSinceReview = &n
			} else if since := pr.ChangesSinceReview; since != nil && len(since.Files) > 0 {
				// Files changed without a line, such as a new image or a rename.
				t.ReReview = true
			}
		case lr.CommitSHA != "" && lr.CommitSHA != pr.HeadSHA:
			// The head moved since the review, by an unknown count.
			t.ReReview = true
		}
	}

	// On a forge without thread resolution no thread is ever settled, so
	// threads cannot await anyone and are left out.
	for _, th := range pr.Threads {
		if !b.caps.ThreadResolution || !th.StartedByMe || th.Resolved {
			continue
		}
		tv := threadView(th)
		tv.AuthorReplied = !th.LastCommentByMe && sameLogin(th.LastCommentAuthor, pr.Author)
		if tv.AuthorReplied {
			r.AuthorRepliedThreads++
		}
		r.MyOpenThreads = append(r.MyOpenThreads, tv)
	}
	slices.SortStableFunc(r.MyOpenThreads, func(a, b ThreadView) int {
		return a.LastCommentAt.Compare(b.LastCommentAt)
	})
	t.AuthorReplied = r.AuthorRepliedThreads > 0

	waiting := pr.CreatedAt
	if pr.ReviewRequestedAt != nil {
		waiting = *pr.ReviewRequestedAt
	}
	return r, waiting
}

// finishTotals derives the progress ratios and puts the categories in
// display order.
func finishTotals(t *ReviewTotals) {
	if t.Categories == nil {
		t.Categories = []CategoryTotals{}
	}
	slices.SortFunc(t.Categories, compareCategories)
	t.LinesProgress = ratio(t.ViewedLines+t.CountedLines, t.Lines)
	t.FilesProgress = ratio(t.ViewedFiles+t.CountedFiles, t.Files)
}

// addTotals adds src's counts and flags to dst; the caller finishes dst.
func addTotals(dst *ReviewTotals, src ReviewTotals) {
	dst.Files += src.Files
	dst.ViewedFiles += src.ViewedFiles
	dst.CountedFiles += src.CountedFiles
	dst.DeletedFiles += src.DeletedFiles
	dst.RemainingFiles += src.RemainingFiles
	dst.Additions += src.Additions
	dst.Deletions += src.Deletions
	dst.Lines += src.Lines
	dst.ViewedLines += src.ViewedLines
	dst.CountedLines += src.CountedLines
	dst.DeletedLines += src.DeletedLines
	dst.RemainingLines += src.RemainingLines
	dst.ExcludedFiles += src.ExcludedFiles
	dst.ExcludedLines += src.ExcludedLines
	dst.MarkableFiles += src.MarkableFiles
	for _, c := range src.Categories {
		dst.Categories = addCategory(dst.Categories, c)
	}
	dst.AuthorReplied = dst.AuthorReplied || src.AuthorReplied
	dst.ReReview = dst.ReReview || src.ReReview
}

// sumReview adds up the non-dimmed pull requests of an item.
func sumReview(prs []PRView) *ReviewTotals {
	sum := &ReviewTotals{}
	for _, pv := range prs {
		if pv.Dimmed || pv.Review == nil {
			continue
		}
		addTotals(sum, pv.Review.Totals)
	}
	finishTotals(sum)
	return sum
}

func reviewingHeader(items []ItemView, pace int) *ReviewingHeader {
	if pace <= 0 {
		pace = DefaultReadingPace
	}
	h := &ReviewingHeader{ReadingPace: pace}
	for _, iv := range items {
		addTotals(&h.Totals, *iv.Review)
		for _, pv := range iv.PRs {
			if pv.Dimmed {
				continue
			}
			h.PRCount++
			if pv.Review.Totals.AuthorReplied {
				h.AuthorRepliedCount++
			}
			if pv.Review.Totals.ReReview {
				h.ReReviewCount++
			}
		}
	}
	finishTotals(&h.Totals)
	h.RemainingLines, h.RemainingFiles = h.Totals.RemainingLines, h.Totals.RemainingFiles
	h.EstimateMinutes = EstimateMinutes(h.RemainingLines, pace)
	return h
}

// EstimateMinutes is the reading time for lines at pace lines per hour,
// rounded up to the next whole minute, so any remaining line shows at least
// one minute. A pace that is not positive uses
// DefaultReadingPace.
func EstimateMinutes(lines, pace int) int {
	if pace <= 0 {
		pace = DefaultReadingPace
	}
	if lines <= 0 {
		return 0
	}
	return int(math.Ceil(float64(lines) * 60 / float64(pace)))
}
