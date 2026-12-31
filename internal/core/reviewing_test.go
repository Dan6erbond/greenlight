package core

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestReviewingExclusionCounts(t *testing.T) {
	pr := newPR(1,
		file("src/a.go", 10, 5, true),
		file("src/b.go", 20, 0, false),
		file("pnpm-lock.yaml", 500, 300, false),
		file("web/dist/app.js", 100, 0, true),
	)
	in := input(domain.ModeReviewing, single(pr))
	in.Repos[0].IgnoreGlobs = []string{"pnpm-lock.yaml", "dist/"}
	v := BuildDashboard(in)

	got := v.Items[0].PRs[0].Review.Totals
	want := ReviewTotals{
		Files: 2, ViewedFiles: 1, RemainingFiles: 1,
		Additions: 30, Deletions: 5, Lines: 35, ViewedLines: 15, RemainingLines: 20,
		LinesProgress: 15.0 / 35, FilesProgress: 0.5,
		ExcludedFiles: 2, ExcludedLines: 900,
		MarkableFiles: 1,
		Categories:    []CategoryTotals{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("totals\n got %+v\nwant %+v", got, want)
	}
	if v.Reviewing.RemainingLines != 20 || v.Reviewing.RemainingFiles != 1 {
		t.Errorf("header = %+v", *v.Reviewing)
	}
}

func TestReviewingNothingToReviewIsComplete(t *testing.T) {
	pr := newPR(1, file("go.sum", 50, 50, false))
	in := input(domain.ModeReviewing, single(pr))
	in.Repos[0].IgnoreGlobs = []string{"go.sum"}
	got := BuildDashboard(in).Items[0].PRs[0].Review.Totals
	if got.LinesProgress != 1 || got.FilesProgress != 1 || got.RemainingLines != 0 || got.ExcludedFiles != 1 {
		t.Errorf("totals = %+v", got)
	}
}

func TestReviewingFilters(t *testing.T) {
	items := []domain.ReviewItem{
		single(newPR(1, created(1), requested())),
		single(newPR(2, created(2), assigned())),
		single(newPR(3, created(3), mine())),
		single(newPR(4, created(4), author("bob"))),
		single(newPR(5, created(5), requested(), draft())),
		single(newPR(6, created(6), requested(), author("dependabot[bot]"))),
		single(newPR(7, created(7), author("Renovate"))),
	}
	tests := []struct {
		name       string
		filter     domain.Filter
		showDrafts bool
		want       []string
	}{
		{"needs my review", domain.FilterNeedsMyReview, false, []string{"1", "2"}},
		{"not mine", domain.FilterNotMine, false, []string{"1", "2", "4"}},
		{"all open", domain.FilterAllOpen, false, []string{"1", "2", "3", "4"}},
		{"all open with drafts", domain.FilterAllOpen, true, []string{"1", "2", "3", "4", "5"}},
		{"needs my review with drafts", domain.FilterNeedsMyReview, true, []string{"1", "2", "5"}},
		{"unknown filter means all open", "", false, []string{"1", "2", "3", "4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := input(domain.ModeReviewing, items...)
			in.Filter = tt.filter
			in.ShowDrafts = tt.showDrafts
			in.Sort = domain.SortWaitingLongest
			in.ExcludedAuthors = []string{"dependabot", "renovate"}
			if got := numbers(BuildDashboard(in)); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReviewingViewerFromLoginWithoutAuthoredByMe(t *testing.T) {
	in := input(domain.ModeReviewing, single(newPR(1, author("ME"))), single(newPR(2)))
	in.Filter = domain.FilterNotMine
	if got := numbers(BuildDashboard(in)); !slices.Equal(got, []string{"2"}) {
		t.Errorf("got %v", got)
	}
}

func TestReviewingStackAggregation(t *testing.T) {
	bottom := newPR(10, mine(), lines(100))
	middle := newPR(11, requested(), file("a.go", 30, 10, true), file("b.go", 20, 0, false))
	top := newPR(12, requested(), lines(5))
	unrelated := stack("other", newPR(20, mine(), lines(1)), newPR(21, author("bob"), lines(1)))

	in := input(domain.ModeReviewing, stack("s1", bottom, middle, top), unrelated)
	in.Filter = domain.FilterNeedsMyReview
	v := BuildDashboard(in)

	if got := numbers(v); !slices.Equal(got, []string{"10+11+12"}) {
		t.Fatalf("items = %v, the stack with no matching pull request must be dropped", got)
	}
	iv := v.Items[0]
	if iv.Stack == nil || iv.Stack.ID != "s1" {
		t.Fatalf("stack = %+v", iv.Stack)
	}
	dimmed := []bool{iv.PRs[0].Dimmed, iv.PRs[1].Dimmed, iv.PRs[2].Dimmed}
	if !slices.Equal(dimmed, []bool{true, false, false}) {
		t.Errorf("dimmed = %v", dimmed)
	}
	// The bottom pull request keeps its own figures but is not summed.
	if iv.PRs[0].Review.Totals.Lines != 100 {
		t.Errorf("dimmed pull request lost its own figures: %+v", iv.PRs[0].Review.Totals)
	}
	s := iv.Review
	if s.Files != 3 || s.Lines != 65 || s.ViewedLines != 40 || s.RemainingLines != 25 || s.RemainingFiles != 2 {
		t.Errorf("stack sums = %+v", *s)
	}
	if s.LinesProgress != 40.0/65 {
		t.Errorf("stack progress = %v", s.LinesProgress)
	}
	if v.Reviewing.RemainingLines != 25 || v.Reviewing.PRCount != 2 {
		t.Errorf("header = %+v", *v.Reviewing)
	}
}

func TestReviewingReReviewAndAuthorReply(t *testing.T) {
	tests := []struct {
		name          string
		pr            domain.PullRequest
		reReview      bool
		linesSince    int // -1 for unknown
		openThreads   int
		authorReplied int
	}{
		{"never reviewed", newPR(1), false, 0, 0, 0},
		{"reviewed, nothing changed since", newPR(1, lastReview(0)), false, 0, 0, 0},
		{"reviewed, lines changed since", newPR(1, lastReview(85)), true, 85, 0, 0},
		// The head moved, but the forge could not count by how much.
		{"reviewed, count unknown", newPR(1, lastReviewUncounted()), true, -1, 0, 0},
		{"reviewed, only an image changed since", newPR(1, lastReview(0), func(p *domain.PullRequest) {
			p.ChangesSinceReview = &domain.FileRange{Files: []domain.RangeFile{{Path: "logo.png"}}}
		}), true, -1, 0, 0},
		{
			"author replied in my unresolved thread",
			newPR(1, thread(domain.Thread{ID: "t", StartedByMe: true, LastCommentAuthor: "Alice"})),
			false, 0, 1, 1,
		},
		{
			"I wrote the last comment",
			newPR(1, thread(domain.Thread{ID: "t", StartedByMe: true, LastCommentAuthor: viewer, LastCommentByMe: true})),
			false, 0, 1, 0,
		},
		{
			"a third person replied",
			newPR(1, thread(domain.Thread{ID: "t", StartedByMe: true, LastCommentAuthor: "carol"})),
			false, 0, 1, 0,
		},
		{
			"author replied but resolved",
			newPR(1, thread(domain.Thread{ID: "t", StartedByMe: true, Resolved: true, LastCommentAuthor: "alice"})),
			false, 0, 0, 0,
		},
		{
			"thread started by someone else",
			newPR(1, thread(domain.Thread{ID: "t", LastCommentAuthor: "alice"})),
			false, 0, 0, 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := BuildDashboard(input(domain.ModeReviewing, single(tt.pr))).Items[0].PRs[0].Review
			got := 0
			switch {
			case r.LinesSinceReview != nil:
				got = *r.LinesSinceReview
			case r.Totals.ReReview:
				got = -1
			}
			if r.Totals.ReReview != tt.reReview || got != tt.linesSince {
				t.Errorf("reReview = %v, linesSince = %v", r.Totals.ReReview, r.LinesSinceReview)
			}
			if len(r.MyOpenThreads) != tt.openThreads || r.AuthorRepliedThreads != tt.authorReplied {
				t.Errorf("open threads = %d, author replied = %d", len(r.MyOpenThreads), r.AuthorRepliedThreads)
			}
			if r.Totals.AuthorReplied != (tt.authorReplied > 0) {
				t.Errorf("AuthorReplied flag = %v", r.Totals.AuthorReplied)
			}
		})
	}
}

func TestReviewingWaitingSince(t *testing.T) {
	v := BuildDashboard(input(domain.ModeReviewing,
		single(newPR(1, created(2), requestedAt(30))),
		single(newPR(2, created(5))),
	))
	byNumber := map[int]PRView{}
	for _, iv := range v.Items {
		byNumber[iv.PRs[0].Number] = iv.PRs[0]
	}
	if !byNumber[1].WaitingSince.Equal(at(30)) {
		t.Errorf("review requested: waiting since %v", byNumber[1].WaitingSince)
	}
	if !byNumber[2].WaitingSince.Equal(at(5)) {
		t.Errorf("no request: waiting since %v", byNumber[2].WaitingSince)
	}
}

func TestReviewingSorts(t *testing.T) {
	items := []domain.ReviewItem{
		single(newPR(1, created(1), lines(50))),
		single(newPR(2, created(2), lines(10))),
		single(newPR(3, created(3), lines(500), lastReview(20))),
		single(newPR(4, created(6), lines(200), thread(domain.Thread{StartedByMe: true, LastCommentAuthor: "alice"}))),
		single(newPR(5, created(0), lines(10), requestedAt(10))),
		stack("s", newPR(6, created(5), lines(3)), newPR(7, created(7), lines(4))),
	}
	tests := []struct {
		name string
		sort domain.Sort
		want []string
	}{
		{"quick wins", domain.SortQuickWins, []string{"4", "3", "6+7", "2", "5", "1"}},
		{"waiting longest", domain.SortWaitingLongest, []string{"1", "2", "3", "6+7", "4", "5"}},
		// The stack sorts by its newest pull request, not its first.
		{"newest", domain.SortNewest, []string{"6+7", "4", "3", "2", "1", "5"}},
		{"a My PRs sort falls back to quick wins", domain.SortNeedsMyAction, []string{"4", "3", "6+7", "2", "5", "1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := input(domain.ModeReviewing, items...)
			in.Sort = tt.sort
			v := BuildDashboard(in)
			if got := numbers(v); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
			want := tt.sort
			if !want.FitsMode(domain.ModeReviewing) {
				want = domain.SortQuickWins
			}
			if v.Sort != want {
				t.Errorf("effective sort = %v, want %v", v.Sort, want)
			}
		})
	}
}

func TestEstimateMinutes(t *testing.T) {
	tests := []struct {
		lines, pace, want int
	}{
		{0, 300, 0},
		{300, 300, 60},
		{1, 300, 1}, // 0.2 minutes rounds up: any line left shows a minute
		{3, 300, 1}, // 0.6 minutes rounds up
		{301, 300, 61},
		{450, 300, 90},
		{100, 0, 20},  // default pace of 300
		{100, -5, 20}, // default pace of 300
		{1000, 600, 100},
	}
	for _, tt := range tests {
		if got := EstimateMinutes(tt.lines, tt.pace); got != tt.want {
			t.Errorf("EstimateMinutes(%d, %d) = %d, want %d", tt.lines, tt.pace, got, tt.want)
		}
	}
}

func TestReviewingHeaderEstimate(t *testing.T) {
	in := input(domain.ModeReviewing,
		single(newPR(1, lines(250), file("x.go", 100, 0, true), lastReview(5))),
		single(newPR(2, lines(200), thread(domain.Thread{StartedByMe: true, LastCommentAuthor: "alice"}))),
	)
	in.ReadingPace = 600
	h := BuildDashboard(in).Reviewing
	want := ReviewingHeader{RemainingLines: 450, RemainingFiles: 2, EstimateMinutes: 45, ReadingPace: 600, PRCount: 2, AuthorRepliedCount: 1, ReReviewCount: 1,
		// The dashboard totals sum both pull requests: 550 lines of which the
		// viewed file's 100 are done, 1 of 3 files viewed.
		Totals: ReviewTotals{Files: 3, ViewedFiles: 1, RemainingFiles: 2, Additions: 550, Lines: 550, ViewedLines: 100,
			RemainingLines: 450, LinesProgress: 100.0 / 550, FilesProgress: 1.0 / 3, AuthorReplied: true, ReReview: true,
			Categories: []CategoryTotals{}}}
	if !reflect.DeepEqual(*h, want) {
		t.Errorf("header\n got %+v\nwant %+v", *h, want)
	}
}

func TestDuplicateItemsAndInvalidGlobs(t *testing.T) {
	in := input(domain.ModeReviewing, single(newPR(1)), single(newPR(1)))
	in.Repos[0].IgnoreGlobs = []string{"[bad"}
	v := BuildDashboard(in)
	if len(v.Items) != 1 {
		t.Errorf("duplicate item kept: %v", numbers(v))
	}
	if got := v.InvalidIgnoreGlobs[testRepo.Key()]; !slices.Equal(got, []InvalidGlob{{Glob: "[bad", Reason: ReasonInvalidSyntax}}) {
		t.Errorf("invalid globs = %v", v.InvalidIgnoreGlobs)
	}
	if v.MyPRs != nil || v.Reviewing == nil || !v.GeneratedAt.Equal(now) {
		t.Errorf("headers or time wrong: %+v", v)
	}
}
