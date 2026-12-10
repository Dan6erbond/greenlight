package core

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func repoRef(path string) domain.RepoRef {
	return domain.RepoRef{Provider: domain.ProviderGitHub, Host: "github.com", Account: viewer, FullPath: path}
}

// TestJSONRoundTrip checks that every list is serialised as [] and the
// invalid-globs map as {}, never null, and that the view survives a round
// trip unchanged.
func TestJSONRoundTrip(t *testing.T) {
	listKeys := map[string]bool{
		"items": true, "prs": true, "myOpenThreads": true, "threadsAwaitingMe": true,
		"actionReasons": true, "reviewers": true, "checks": true,
	}
	for _, mode := range []domain.DashboardMode{domain.ModeReviewing, domain.ModeMyPRs} {
		t.Run(string(mode), func(t *testing.T) {
			// A pull request with no files, reviewers or threads, a dimmed one
			// and a stack, so every list is present in its emptiest form.
			in := input(mode,
				single(newPR(1, mine())),
				stack("s", newPR(2, mine()), newPR(3, author("bob"))),
			)
			v := BuildDashboard(in)
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}

			var generic map[string]any
			if err := json.Unmarshal(raw, &generic); err != nil {
				t.Fatal(err)
			}
			if m, ok := generic["invalidIgnoreGlobs"].(map[string]any); !ok || len(m) != 0 {
				t.Errorf("invalidIgnoreGlobs = %#v, want {}", generic["invalidIgnoreGlobs"])
			}
			seen := map[string]bool{}
			var walk func(key string, x any)
			walk = func(key string, x any) {
				if listKeys[key] {
					seen[key] = true
					if _, ok := x.([]any); !ok {
						t.Errorf("%q = %#v, want a list", key, x)
					}
				}
				switch x := x.(type) {
				case map[string]any:
					for k, v := range x {
						walk(k, v)
					}
				case []any:
					for _, v := range x {
						walk("", v)
					}
				}
			}
			walk("", generic)
			want := []string{"items", "prs"}
			if mode == domain.ModeReviewing {
				want = append(want, "myOpenThreads")
			} else {
				want = append(want, "threadsAwaitingMe", "actionReasons", "reviewers", "checks")
			}
			for _, k := range want {
				if !seen[k] {
					t.Errorf("list %q not in the JSON", k)
				}
			}

			var back DashboardView
			if err := json.Unmarshal(raw, &back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back, v) {
				t.Errorf("round trip changed the view\n got %+v\nwant %+v", back, v)
			}
		})
	}

	// An empty dashboard still has [] items.
	raw, _ := json.Marshal(BuildDashboard(DashboardInput{Now: now}))
	var generic map[string]any
	_ = json.Unmarshal(raw, &generic)
	if items, ok := generic["items"].([]any); !ok || len(items) != 0 {
		t.Errorf("empty dashboard items = %#v", generic["items"])
	}
}

func TestReviewingPRWithoutFiles(t *testing.T) {
	v := BuildDashboard(input(domain.ModeReviewing, single(newPR(1))))
	got := v.Items[0].PRs[0].Review.Totals
	want := ReviewTotals{LinesProgress: 1, FilesProgress: 1, Categories: []CategoryTotals{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("totals\n got %+v\nwant %+v", got, want)
	}
	if h := v.Reviewing; h.RemainingLines != 0 || h.EstimateMinutes != 0 || h.PRCount != 1 {
		t.Errorf("header = %+v", *h)
	}
}

func TestReviewingStackWithZeroCountedLines(t *testing.T) {
	// The bottom pull request has lines but is dimmed; the counted ones have
	// none, so the stack is complete.
	in := input(domain.ModeReviewing, stack("s",
		newPR(1, lines(100)),
		newPR(2, requested()),
		newPR(3, requested(), file("go.sum", 40, 0, false)),
	))
	in.Filter = domain.FilterNeedsMyReview
	in.Repos[0].IgnoreGlobs = []string{"go.sum"}
	v := BuildDashboard(in)
	iv := v.Items[0]
	if !iv.PRs[0].Dimmed || iv.PRs[1].Dimmed || iv.PRs[2].Dimmed {
		t.Fatalf("dimmed = %v %v %v", iv.PRs[0].Dimmed, iv.PRs[1].Dimmed, iv.PRs[2].Dimmed)
	}
	s := *iv.Review
	if s.Lines != 0 || s.RemainingLines != 0 || s.LinesProgress != 1 || s.FilesProgress != 1 || s.ExcludedLines != 40 {
		t.Errorf("stack sums = %+v", s)
	}
	if h := v.Reviewing; h.RemainingLines != 0 || h.EstimateMinutes != 0 || h.PRCount != 2 {
		t.Errorf("header = %+v", *h)
	}
}

func TestDraftAndExcludedAuthorInStackAreDimmed(t *testing.T) {
	in := input(domain.ModeReviewing, stack("s",
		newPR(1, lines(10)),
		newPR(2, draft(), lines(20)),
		newPR(3, author("dependabot[bot]"), lines(30)),
	))
	in.ExcludedAuthors = []string{"dependabot"}
	v := BuildDashboard(in)
	if got := numbers(v); !slices.Equal(got, []string{"1+2+3"}) {
		t.Fatalf("items = %v", got)
	}
	iv := v.Items[0]
	dimmed := []bool{iv.PRs[0].Dimmed, iv.PRs[1].Dimmed, iv.PRs[2].Dimmed}
	if !slices.Equal(dimmed, []bool{false, true, true}) {
		t.Errorf("dimmed = %v", dimmed)
	}
	if iv.PRs[1].Review.Totals.Lines != 20 || iv.PRs[2].Review.Totals.Lines != 30 {
		t.Error("dimmed pull requests must keep their own Reviewing totals")
	}
	if iv.Review.Lines != 10 || v.Reviewing.PRCount != 1 || v.Reviewing.Totals.Lines != 10 {
		t.Errorf("stack lines = %d, header count = %d, header lines = %d",
			iv.Review.Lines, v.Reviewing.PRCount, v.Reviewing.Totals.Lines)
	}

	// In "My PRs" mode a draft of yours is dimmed when drafts are hidden and
	// gets no "My PRs" figures.
	my := BuildDashboard(input(domain.ModeMyPRs, stack("s", newPR(1, mine()), newPR(2, mine(), draft(), approvals(1, 1)))))
	pv := my.Items[0].PRs[1]
	if !pv.Dimmed || pv.Mine != nil {
		t.Errorf("draft in My PRs: dimmed = %v, mine = %+v", pv.Dimmed, pv.Mine)
	}
	if my.MyPRs.PRCount != 1 || my.Items[0].Readiness.PRCount != 1 ||
		my.MyPRs.Readiness != my.Items[0].PRs[0].Mine.Readiness {
		t.Errorf("header = %+v, readiness = %+v", *my.MyPRs, *my.Items[0].Readiness)
	}
}

func TestReposWithDifferentViewers(t *testing.T) {
	a, b, c := repoRef("acme/a"), repoRef("acme/b"), repoRef("acme/c")
	pr := func(n int, login string) domain.PullRequest { return newPR(n, author(login)) }
	in := DashboardInput{
		Mode: domain.ModeMyPRs,
		Now:  now,
		Repos: []RepoInput{
			{Repo: a, Viewer: "me", Items: []domain.ReviewItem{single(pr(1, "me")), single(pr(2, "bob"))}},
			{Repo: b, Viewer: "bob", Items: []domain.ReviewItem{single(pr(1, "me")), single(pr(2, "bob"))}},
			// No viewer login: only AuthoredByMe counts, and an empty author
			// never matches the empty login.
			{Repo: c, Viewer: "", Items: []domain.ReviewItem{single(pr(1, "me")), single(pr(2, "")), single(newPR(3, mine()))}},
		},
	}
	v := BuildDashboard(in)
	var got []string
	for _, iv := range v.Items {
		got = append(got, iv.Key)
	}
	slices.Sort(got)
	want := []string{a.Key() + "#1", b.Key() + "#2", c.Key() + "#3"}
	if !slices.Equal(got, want) {
		t.Errorf("items = %v, want %v", got, want)
	}

	// Threads are judged against each repo's own viewer.
	th := thread(domain.Thread{LastCommentAuthor: "bob"})
	in.Repos = []RepoInput{
		{Repo: a, Viewer: "me", Capabilities: allCaps, Items: []domain.ReviewItem{single(newPR(1, author("me"), th))}},
		{Repo: b, Viewer: "bob", Capabilities: allCaps, Items: []domain.ReviewItem{single(newPR(1, author("bob"), th, approvals(1, 1)))}},
	}
	for _, iv := range BuildDashboard(in).Items {
		m := iv.PRs[0].Mine
		switch iv.Repo.Key {
		case a.Key():
			if !m.NeedsMyAction {
				t.Error("repo a: bob's comment awaits me")
			}
		case b.Key():
			if m.NeedsMyAction || !m.WaitingOnReviewers {
				t.Errorf("repo b: bob is the viewer and answered last: needs action = %v, waiting = %v", m.NeedsMyAction, m.WaitingOnReviewers)
			}
		}
	}
}

func TestReviewRequestedWithoutTime(t *testing.T) {
	in := input(domain.ModeReviewing, single(newPR(1, created(3), requested())))
	in.Filter = domain.FilterNeedsMyReview
	v := BuildDashboard(in)
	if len(v.Items) != 1 {
		t.Fatalf("items = %v", numbers(v))
	}
	if pv := v.Items[0].PRs[0]; !pv.WaitingSince.Equal(at(3)) || !pv.Review.ReviewRequested {
		t.Errorf("waiting since = %v, requested = %v", pv.WaitingSince, pv.Review.ReviewRequested)
	}
}

func TestFinalTieBreakOnRepoAndNumber(t *testing.T) {
	a, b := repoRef("acme/a"), repoRef("acme/b")
	in := DashboardInput{
		Mode: domain.ModeReviewing,
		Sort: domain.SortWaitingLongest,
		Now:  now,
		Repos: []RepoInput{
			{Repo: b, Viewer: viewer, Items: []domain.ReviewItem{single(newPR(1))}},
			{Repo: a, Viewer: viewer, Items: []domain.ReviewItem{single(newPR(2)), single(newPR(1))}},
		},
	}
	var got []string
	for _, iv := range BuildDashboard(in).Items {
		got = append(got, iv.Key)
	}
	want := []string{a.Key() + "#1", a.Key() + "#2", b.Key() + "#1"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestItemKeyUsesNumber(t *testing.T) {
	p1, p2 := newPR(1), newPR(2)
	p1.ID, p2.ID = "", ""
	v := BuildDashboard(input(domain.ModeReviewing, single(p1), single(p2)))
	if got := numbers(v); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("pull requests without an ID collapsed: %v", got)
	}
	if v.Items[0].Key != testRepo.Key()+"#1" {
		t.Errorf("key = %q", v.Items[0].Key)
	}
}

func TestPRInStackAndAloneCountsOnce(t *testing.T) {
	for _, mode := range []domain.DashboardMode{domain.ModeReviewing, domain.ModeMyPRs} {
		t.Run(string(mode), func(t *testing.T) {
			v := BuildDashboard(input(mode,
				single(newPR(2, mine(), lines(5))),
				stack("s", newPR(1, mine(), lines(10)), newPR(2, mine(), lines(5))),
				single(newPR(2, mine(), lines(5))),
				single(newPR(3, mine(), lines(1))),
			))
			if got := numbers(v); len(got) != 2 || !slices.Contains(got, "1+2") || !slices.Contains(got, "3") {
				t.Errorf("items = %v", got)
			}
			if mode == domain.ModeReviewing && (v.Reviewing.PRCount != 3 || v.Reviewing.RemainingLines != 16) {
				t.Errorf("header = %+v", *v.Reviewing)
			}
			if mode == domain.ModeMyPRs && v.MyPRs.PRCount != 3 {
				t.Errorf("header = %+v", *v.MyPRs)
			}
		})
	}
}

func TestMyPRsSortReadyToMerge(t *testing.T) {
	v := BuildDashboard(input(domain.ModeMyPRs,
		single(newPR(1, mine(), reviewerActivity(5), approvals(0, 1))),                            // waiting on reviewers, longest wait
		single(newPR(2, mine(), reviewerActivity(40), approvals(1, 1))),                           // ready to merge
		single(newPR(3, mine(), reviewerActivity(50), approvals(1, 1), ci(domain.ChecksFailing))), // needs me
		single(newPR(4, mine(), reviewerActivity(10), approvals(1, 1))),                           // ready to merge, waiting longer
		// The bottom is ready to merge, so the stack is.
		stack("s", newPR(5, mine(), reviewerActivity(30), approvals(1, 1)), newPR(6, mine(), reviewerActivity(30), approvals(0, 1))),
		// Ready, but blocked by the one below: waiting on others.
		stack("t", newPR(7, mine(), reviewerActivity(20), approvals(0, 1)), newPR(8, mine(), reviewerActivity(20), approvals(1, 1))),
	))
	want := []string{"3", "4", "5+6", "2", "1", "7+8"}
	if got := numbers(v); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// Ready counts all four checks passing, the blocked one included.
	if h := *v.MyPRs; h != (MyPRsHeader{NeedYouCount: 1, WaitingOnReviewersCount: 3, ReadyCount: 4, PRCount: 8, Readiness: 0.875}) {
		t.Errorf("header = %+v", h)
	}
}
