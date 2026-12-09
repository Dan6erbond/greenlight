package provider

import (
	"reflect"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/store"
)

var stackRepo = domain.RepoRef{Provider: "github", Host: "github.com", Account: "me", FullPath: "o/r"}

func pr(n int, base, head string) domain.PullRequest {
	return domain.PullRequest{Number: n, BaseBranch: base, HeadBranch: head}
}

// shape renders items as the numbers of their pull requests, with a
// leading 0 marking a stack.
func shape(items []domain.ReviewItem) [][]int {
	var out [][]int
	for _, it := range items {
		var nums []int
		if it.Stack != nil {
			nums = append(nums, 0)
		}
		for _, p := range it.PRs {
			nums = append(nums, p.Number)
		}
		out = append(out, nums)
	}
	return out
}

func TestGroupStacksInfersChains(t *testing.T) {
	items := GroupStacks(stackRepo, []domain.PullRequest{
		pr(12, "b", "c"),
		pr(10, "main", "a"),
		pr(11, "a", "b"),
		pr(20, "main", "solo"),
	}, "")
	want := [][]int{{0, 10, 11, 12}, {20}}
	if got := shape(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("shape = %v, want %v", got, want)
	}
	s := items[0].Stack
	if s.Native || s.ID != "github:github.com/o/r#10" || s.BaseBranch != "main" || s.Size != 3 {
		t.Errorf("stack = %+v", s)
	}
}

func TestGroupStacksSplitsBranchingChains(t *testing.T) {
	// 2 and 3 both sit on 1: the lower number continues the stack, the
	// other starts its own with 4 on top.
	items := GroupStacks(stackRepo, []domain.PullRequest{
		pr(1, "main", "a"),
		pr(2, "a", "b"),
		pr(3, "a", "c"),
		pr(4, "c", "d"),
	}, "")
	want := [][]int{{0, 1, 2}, {0, 3, 4}}
	if got := shape(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("shape = %v, want %v", got, want)
	}
}

func TestGroupStacksIgnoresForkHeadsAndCycles(t *testing.T) {
	fork := pr(1, "main", "feature")
	fork.CrossRepository = true
	items := GroupStacks(stackRepo, []domain.PullRequest{
		fork,
		pr(2, "feature", "x"), // based on the repo's own "feature" branch, not the fork's
		pr(3, "q", "p"),
		pr(4, "p", "q"),
	}, "")
	want := [][]int{{1}, {2}, {0, 3, 4}}
	if got := shape(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("shape = %v, want %v", got, want)
	}
}

func TestGroupStacksUsesNativeStacksFirst(t *testing.T) {
	native := domain.Stack{ID: "S1", Number: 7, BaseBranch: "main", Size: 4}
	in := func(p domain.PullRequest, pos int) domain.PullRequest {
		p.NativeStack = &domain.StackMembership{Stack: native, Position: pos}
		return p
	}
	items := GroupStacks(stackRepo, []domain.PullRequest{
		in(pr(5, "x", "y"), 3),
		in(pr(3, "main", "x"), 2),
		// 6 is based on 5's head but 5 is in a native stack: no inference
		// across it.
		pr(6, "y", "z"),
		pr(8, "z", "w"),
	}, "")
	want := [][]int{{0, 3, 5}, {0, 6, 8}}
	if got := shape(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("shape = %v, want %v", got, want)
	}
	if s := items[0].Stack; !s.Native || s.Number != 7 || s.Size != 4 || s.ID != "S1" {
		t.Errorf("native stack = %+v", s)
	}
}

func TestChanged(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000)
	cached := map[int]store.CachedPullRequest{
		1: {PullRequest: domain.PullRequest{Number: 1, UpdatedAt: at, HeadSHA: "a"}},
		2: {PullRequest: domain.PullRequest{Number: 2, UpdatedAt: at, HeadSHA: "b"}},
	}
	unchanged, changed := Changed([]Listed{
		{Number: 1, UpdatedAt: at.UnixMilli(), HeadSHA: "a"},
		{Number: 2, UpdatedAt: at.UnixMilli(), HeadSHA: "new"},
		{Number: 3, UpdatedAt: at.UnixMilli(), HeadSHA: "c"},
	}, cached)
	if len(unchanged) != 1 || unchanged[0].Number != 1 || len(changed) != 2 {
		t.Fatalf("unchanged %v, changed %v", unchanged, changed)
	}
}

func TestGroupStacksNeverStacksOnTheDefaultBranch(t *testing.T) {
	// A release pull request from main into production, and three feature
	// pull requests into main: four single pull requests, not a stack of
	// the release with a feature on top.
	items := GroupStacks(stackRepo, []domain.PullRequest{
		pr(1, "production", "main"),
		pr(2, "main", "feature-a"),
		pr(3, "main", "feature-b"),
		pr(4, "main", "feature-c"),
	}, "main")
	want := [][]int{{1}, {2}, {3}, {4}}
	if got := shape(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("shape = %v, want %v", got, want)
	}
}
