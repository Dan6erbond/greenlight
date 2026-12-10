package core

import (
	"cmp"
	"slices"
	"time"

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
//   - Recently updated: the latest update of a counted pull request first,
//     so stale items come last.
//   - Newest: the latest created counted pull request first.
//   - Closest to merge: the highest readiness first, then the fewest open
//     readiness checks.
func sortItems(items []ItemView, s domain.Sort) {
	slices.SortStableFunc(items, func(a, b ItemView) int {
		var c int
		switch s {
		case domain.SortQuickWins:
			c = cmp.Or(
				boolFirst(attention(a), attention(b)),
				cmp.Compare(a.Review.CountedRemainingLines, b.Review.CountedRemainingLines),
			)
		case domain.SortNeedsMyAction:
			c = cmp.Or(
				boolFirst(a.Readiness.NeedsMyAction, b.Readiness.NeedsMyAction),
				boolFirst(a.Readiness.ReadyToMerge, b.Readiness.ReadyToMerge),
			)
		case domain.SortRecentlyUpdated:
			c = latest(b, updatedAt).Compare(latest(a, updatedAt))
		case domain.SortNewest:
			c = latest(b, createdAt).Compare(latest(a, createdAt))
		case domain.SortClosestToMerge:
			c = cmp.Or(
				cmp.Compare(readiness(b), readiness(a)),
				cmp.Compare(openChecks(a), openChecks(b)),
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

func updatedAt(pv PRView) time.Time { return pv.UpdatedAt }
func createdAt(pv PRView) time.Time { return pv.CreatedAt }

// latest is the latest time of the item's counted (not dimmed) pull requests.
func latest(iv ItemView, at func(PRView) time.Time) time.Time {
	var out time.Time
	for _, pv := range iv.PRs {
		if !pv.Dimmed && at(pv).After(out) {
			out = at(pv)
		}
	}
	return out
}

func readiness(iv ItemView) float64 {
	if iv.Readiness == nil {
		return 0
	}
	return iv.Readiness.Readiness
}

// openChecks counts the readiness checks that do not pass, over the item's
// counted pull requests.
func openChecks(iv ItemView) int {
	n := 0
	for _, pv := range iv.PRs {
		if pv.Dimmed || pv.Mine == nil {
			continue
		}
		for _, c := range pv.Mine.Checks {
			if !c.Passed {
				n++
			}
		}
	}
	return n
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
