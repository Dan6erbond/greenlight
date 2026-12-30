package core

import (
	"cmp"
	"slices"
	"strings"
)

// Category is a named group of changed files, such as "Tests". A file in a
// category stays visible and counted, unlike an ignored file, but its lines
// are reported per category so the frontend can draw them in the category's
// colour. Globs follow the same .gitignore rules as the ignore globs (see
// IgnoreMatcher), as if they were the lines of one .gitignore file.
type Category struct {
	Name string `json:"name"`
	// Color is one of the palette's named tones, such as "yellow".
	Color string   `json:"color"`
	Globs []string `json:"globs"`
	// CountsAsProgress makes the category's unviewed files count as viewed
	// (see FileRules.ConsideredViewed): they raise the progress and stay out
	// of the lines left and the time estimate. Off, they are ordinary
	// unviewed files.
	CountsAsProgress bool `json:"countsAsProgress"`
}

// CategoryKey is how categories are matched across levels: by name,
// ignoring case and surrounding whitespace.
func CategoryKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// CategoryMatcher assigns a changed file to at most one category.
type CategoryMatcher struct {
	// rules are checked in order; the first that matches wins.
	rules []categoryRule
	// info is the effective name, colour and switch per key.
	info map[string]Category
	// ranks are the display positions per key.
	ranks map[string]categoryRank
}

// categoryRank is a category's display position: the level that first names
// it (0 for the app) and its position in that level.
type categoryRank struct{ level, position int }

type categoryRule struct {
	key     string
	matcher *IgnoreMatcher
}

// NewCategoryMatcher builds a matcher from the category levels, broadest
// first (app, then dashboard, then repo). The levels add up: a category
// named at several levels gathers all their globs. A file matched by several
// categories counts in the most specific level's category, and within one
// level in the first listed. The most specific level that names a category
// also decides its colour and "Counts as progress" switch, because that is
// where the user last edited it. Display order is the order in which the
// categories first appear, broadest level first.
func NewCategoryMatcher(levels ...[]Category) *CategoryMatcher {
	m := &CategoryMatcher{info: map[string]Category{}, ranks: map[string]categoryRank{}}
	for l, level := range levels {
		for i, c := range level {
			key := CategoryKey(c.Name)
			if key == "" {
				continue
			}
			if _, ok := m.info[key]; !ok {
				m.ranks[key] = categoryRank{l, i}
			}
			m.info[key] = Category{Name: strings.TrimSpace(c.Name), Color: c.Color, CountsAsProgress: c.CountsAsProgress}
		}
	}
	for i := len(levels) - 1; i >= 0; i-- {
		for _, c := range levels[i] {
			key := CategoryKey(c.Name)
			if key == "" || len(c.Globs) == 0 {
				continue
			}
			m.rules = append(m.rules, categoryRule{key: key, matcher: NewIgnoreMatcher(c.Globs)})
		}
	}
	return m
}

// Match returns the key of the category path belongs to, or "".
func (m *CategoryMatcher) Match(path string) string {
	if m == nil {
		return ""
	}
	for _, r := range m.rules {
		if r.matcher.Match(path) {
			return r.key
		}
	}
	return ""
}

// Invalid returns the category globs that were skipped, with the reason.
func (m *CategoryMatcher) Invalid() []InvalidGlob {
	out := []InvalidGlob{}
	if m == nil {
		return out
	}
	for _, r := range m.rules {
		out = append(out, r.matcher.Invalid()...)
	}
	return out
}

// newTotals starts the counts of one category.
func (m *CategoryMatcher) newTotals(key string) CategoryTotals {
	c := m.info[key]
	return CategoryTotals{Key: key, Name: c.Name, Color: c.Color, CountsAsProgress: c.CountsAsProgress, rank: m.ranks[key]}
}

// CategoryTotals are the line and file counts of one category within a pull
// request, a stack or a dashboard. Repos that give a category of the same
// name another colour or switch keep an entry of their own.
//
// Files is ViewedFiles, CountedFiles and RemainingFiles together, and the
// same goes for the lines. A file that counts as viewed because it is
// deleted is not in any category; ReviewTotals counts it separately.
type CategoryTotals struct {
	// Key identifies the category across repos and levels (its name in lower
	// case); Name is how it is shown.
	Key              string `json:"key"`
	Name             string `json:"name"`
	Color            string `json:"color"`
	CountsAsProgress bool   `json:"countsAsProgress"`
	Files            int    `json:"files"`
	ViewedFiles      int    `json:"viewedFiles"`
	Lines            int    `json:"lines"`
	ViewedLines      int    `json:"viewedLines"`
	// CountedFiles and CountedLines are not viewed yet but count as viewed,
	// because the switch is on.
	CountedFiles   int `json:"countedFiles"`
	CountedLines   int `json:"countedLines"`
	RemainingFiles int `json:"remainingFiles"`
	RemainingLines int `json:"remainingLines"`

	rank categoryRank
}

// compareCategories is the display order: by rank, then by name. The rest
// only keeps the order of entries with the same name stable.
func compareCategories(a, b CategoryTotals) int {
	return cmp.Or(
		cmp.Compare(a.rank.level, b.rank.level),
		cmp.Compare(a.rank.position, b.rank.position),
		cmp.Compare(a.Key, b.Key),
		cmp.Compare(a.Name, b.Name),
		cmp.Compare(a.Color, b.Color),
		boolFirst(a.CountsAsProgress, b.CountsAsProgress),
	)
}

// addCategory adds one category's counts to list, merging it with the entry
// of the same name, colour and switch. A merged entry takes the name and
// rank that come first in the display order, so the result does not depend
// on the order of the additions.
func addCategory(list []CategoryTotals, c CategoryTotals) []CategoryTotals {
	i := slices.IndexFunc(list, func(o CategoryTotals) bool {
		return o.Key == c.Key && o.Color == c.Color && o.CountsAsProgress == c.CountsAsProgress
	})
	if i < 0 {
		return append(list, c)
	}
	o := &list[i]
	if compareCategories(c, *o) < 0 {
		o.Name, o.rank = c.Name, c.rank
	}
	o.Files += c.Files
	o.ViewedFiles += c.ViewedFiles
	o.CountedFiles += c.CountedFiles
	o.RemainingFiles += c.RemainingFiles
	o.Lines += c.Lines
	o.ViewedLines += c.ViewedLines
	o.CountedLines += c.CountedLines
	o.RemainingLines += c.RemainingLines
	return list
}
