package core

import (
	"cmp"
	"slices"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// sortItems orders the items in place. Every sort breaks ties by the longest
// wait, then by repo and pull request number, so the order is stable across
// refreshes.
//
//   - Quick wins: items with an author reply awaiting you or a re-review
//     first, then the least remaining lines.
//   - Waiting longest: the earliest WaitingSince first.
//   - Needs my action: items where a pull request needs your action first,
//     then items with a pull request ready to merge, then the items waiting
//     on others; within each group the longest wait first.
func sortItems(items []ItemView, s domain.Sort) {
	slices.SortStableFunc(items, func(a, b ItemView) int {
		var c int
		switch s {
		case domain.SortQuickWins:
			c = cmp.Or(
				boolFirst(attention(a), attention(b)),
				cmp.Compare(a.Review.RemainingLines, b.Review.RemainingLines),
			)
		case domain.SortNeedsMyAction:
			c = cmp.Or(
				boolFirst(a.Readiness.NeedsMyAction, b.Readiness.NeedsMyAction),
				boolFirst(a.Readiness.ReadyToMerge, b.Readiness.ReadyToMerge),
			)
		}
		return cmp.Or(
			c,
			a.WaitingSince.Compare(b.WaitingSince),
			cmp.Compare(a.Repo.Key, b.Repo.Key),
			cmp.Compare(a.PRs[0].Number, b.PRs[0].Number),
		)
	})
}

func attention(iv ItemView) bool {
	return iv.Review != nil && (iv.Review.AuthorReplied || iv.Review.ReReview)
}

// boolFirst orders true before false.
func boolFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}
