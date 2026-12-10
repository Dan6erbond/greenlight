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
		MyOpenThreads:   []ThreadView{},
	}
	t := &r.Totals
	var cats map[string]*CategoryTotals
	for _, f := range pr.Files {
		lines := f.Additions + f.Deletions
		if b.leftOut(f.Path) {
			t.ExcludedFiles++
			t.ExcludedLines += lines
			continue
		}
		t.Files++
		t.Additions += f.Additions
		t.Deletions += f.Deletions
		if f.Viewed {
			t.ViewedFiles++
			t.ViewedLines += lines
		}
		if key := b.categories.Match(f.Path); key != "" {
			if cats == nil {
				cats = map[string]*CategoryTotals{}
			}
			c := cats[key]
			if c == nil {
				ct := b.categories.newTotals(key)
				c = &ct
				cats[key] = c
			}
			c.Files++
			c.Lines += lines
			if f.Viewed {
				c.ViewedFiles++
				c.ViewedLines += lines
			}
		}
	}
	if cats != nil {
		for _, key := range b.categories.order {
			if c := cats[key]; c != nil {
				t.Categories = append(t.Categories, *c)
			}
		}
	}
	t.Lines = t.Additions + t.Deletions
	finishTotals(t)

	if lr := pr.LastReview; lr != nil {
		switch {
		case lr.LinesChangedSince != nil:
			if *lr.LinesChangedSince > 0 {
				t.ReReview = true
				n := *lr.LinesChangedSince
				r.LinesSinceReview = &n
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

// finishTotals derives the remaining counts, per category too, and the
// progress ratios.
func finishTotals(t *ReviewTotals) {
	t.RemainingFiles = t.Files - t.ViewedFiles
	t.RemainingLines = t.Lines - t.ViewedLines
	t.CountedRemainingLines = t.RemainingLines
	if t.Categories == nil {
		t.Categories = []CategoryTotals{}
	}
	for i := range t.Categories {
		c := &t.Categories[i]
		c.RemainingFiles = c.Files - c.ViewedFiles
		c.RemainingLines = c.Lines - c.ViewedLines
		if !c.CountInEstimate {
			t.CountedRemainingLines -= c.RemainingLines
		}
	}
	t.LinesProgress = ratio(t.ViewedLines, t.Lines)
	t.FilesProgress = ratio(t.ViewedFiles, t.Files)
}

// addTotals adds src's counts and flags to dst; the caller finishes dst.
func addTotals(dst *ReviewTotals, src ReviewTotals) {
	dst.Files += src.Files
	dst.ViewedFiles += src.ViewedFiles
	dst.Additions += src.Additions
	dst.Deletions += src.Deletions
	dst.Lines += src.Lines
	dst.ViewedLines += src.ViewedLines
	dst.ExcludedFiles += src.ExcludedFiles
	dst.ExcludedLines += src.ExcludedLines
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
		h.RemainingLines += iv.Review.CountedRemainingLines
		h.RemainingFiles += iv.Review.RemainingFiles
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
