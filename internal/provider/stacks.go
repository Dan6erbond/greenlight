package provider

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// GroupStacks groups the open pull requests of one repo into review items:
// native stacks first, then inferred ones, then single pull requests.
//
// A pull request with NativeStack belongs to that stack, ordered by
// position, and is never inferred a second time. A native stack keeps its
// forge figures (number, base branch, size) even when only some of its pull
// requests are still open.
//
// The other pull requests are chained by branch: a pull request whose base
// branch is the head branch of another open pull request (one whose head
// lives in this repo, not in a fork) sits on top of it. When several pull
// requests sit on the same one, the lowest number continues the stack and
// each other one starts a stack of its own, so a stack is always a straight
// chain. A chain of one is a single pull request. An inferred stack's ID is
// the repo key plus the bottom pull request's number.
//
// The repo's default branch (defaultBranch, "" when unknown) is never a
// stack parent: a pull request from it (for example main into production)
// is a release, not the bottom of every pull request into main.
//
// Items come in the order of their bottom pull request's number.
func GroupStacks(repo domain.RepoRef, prs []domain.PullRequest, defaultBranch string) []domain.ReviewItem {
	prs = slices.Clone(prs)
	slices.SortFunc(prs, func(a, b domain.PullRequest) int { return cmp.Compare(a.Number, b.Number) })

	type group struct {
		stack *domain.Stack
		prs   []domain.PullRequest
		pos   []int
	}
	native := map[string]*group{}
	var nativeOrder []string
	var rest []domain.PullRequest
	for _, pr := range prs {
		ns := pr.NativeStack
		if ns == nil || ns.Stack.ID == "" {
			rest = append(rest, pr)
			continue
		}
		g := native[ns.Stack.ID]
		if g == nil {
			s := ns.Stack
			s.Native = true
			g = &group{stack: &s}
			native[s.ID] = g
			nativeOrder = append(nativeOrder, s.ID)
		}
		g.prs = append(g.prs, pr)
		g.pos = append(g.pos, ns.Position)
	}

	var items []domain.ReviewItem
	for _, id := range nativeOrder {
		g := native[id]
		idx := make([]int, len(g.prs))
		for i := range idx {
			idx[i] = i
		}
		slices.SortStableFunc(idx, func(a, b int) int { return cmp.Compare(g.pos[a], g.pos[b]) })
		ordered := make([]domain.PullRequest, len(idx))
		for i, j := range idx {
			ordered[i] = g.prs[j]
		}
		items = append(items, domain.ReviewItem{Repo: repo, Stack: g.stack, PRs: ordered})
	}

	// byHead maps a head branch of a pull request from this repo (not a
	// fork) to that pull request; children maps a pull request to those
	// based on its head branch, in number order.
	byHead := map[string]int{}
	for i, pr := range rest {
		if pr.CrossRepository || pr.HeadBranch == "" || pr.HeadBranch == defaultBranch {
			continue
		}
		if _, dup := byHead[pr.HeadBranch]; !dup {
			byHead[pr.HeadBranch] = i
		}
	}
	children := map[int][]int{}
	hasParent := make([]bool, len(rest))
	for i, pr := range rest {
		if p, ok := byHead[pr.BaseBranch]; ok && p != i {
			children[p] = append(children[p], i)
			hasParent[i] = true
		}
	}
	used := make([]bool, len(rest))
	var chain func(start int) []domain.PullRequest
	var starts []int
	chain = func(start int) []domain.PullRequest {
		var out []domain.PullRequest
		for cur := start; ; {
			used[cur] = true
			out = append(out, rest[cur])
			next := -1
			for _, c := range children[cur] {
				if used[c] {
					continue
				}
				if next < 0 {
					next = c
				} else {
					starts = append(starts, c)
				}
			}
			if next < 0 {
				return out
			}
			cur = next
		}
	}
	for i := range rest {
		if !hasParent[i] {
			starts = append(starts, i)
		}
	}
	var inferred []domain.ReviewItem
	for len(starts) > 0 {
		s := starts[0]
		starts = starts[1:]
		if used[s] {
			continue
		}
		inferred = append(inferred, itemFor(repo, chain(s)))
	}
	// Branches that form a cycle have no bottom; take them in number order.
	for i := range rest {
		if !used[i] {
			inferred = append(inferred, itemFor(repo, chain(i)))
		}
	}
	items = append(items, inferred...)
	slices.SortStableFunc(items, func(a, b domain.ReviewItem) int {
		return cmp.Compare(a.PRs[0].Number, b.PRs[0].Number)
	})
	return items
}

func itemFor(repo domain.RepoRef, chain []domain.PullRequest) domain.ReviewItem {
	if len(chain) == 1 {
		return domain.ReviewItem{Repo: repo, PRs: chain}
	}
	return domain.ReviewItem{
		Repo: repo,
		Stack: &domain.Stack{
			ID:         repo.Key() + "#" + strconv.Itoa(chain[0].Number),
			BaseBranch: chain[0].BaseBranch,
			Size:       len(chain),
		},
		PRs: chain,
	}
}
