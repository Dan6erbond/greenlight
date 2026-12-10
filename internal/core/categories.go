package core

import "strings"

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
	// CountInEstimate decides whether the category's lines count towards the
	// time estimate and the "lines left" headline. They are drawn either way.
	CountInEstimate bool `json:"countInEstimate"`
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
	// order lists the keys in display order.
	order []string
}

type categoryRule struct {
	key     string
	matcher *IgnoreMatcher
}

// NewCategoryMatcher builds a matcher from the category levels, broadest
// first (app, then dashboard, then repo). The levels add up: a category
// named at several levels gathers all their globs. A file matched by several
// categories counts in the most specific level's category, and within one
// level in the first listed. The most specific level that names a category
// also decides its colour and "Count in the estimate" switch, because that is
// where the user last edited it. Display order is the order in which the
// categories first appear, broadest level first.
func NewCategoryMatcher(levels ...[]Category) *CategoryMatcher {
	m := &CategoryMatcher{info: map[string]Category{}}
	for _, level := range levels {
		for _, c := range level {
			key := CategoryKey(c.Name)
			if key == "" {
				continue
			}
			if _, ok := m.info[key]; !ok {
				m.order = append(m.order, key)
			}
			m.info[key] = Category{Name: strings.TrimSpace(c.Name), Color: c.Color, CountInEstimate: c.CountInEstimate}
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
	return CategoryTotals{Key: key, Name: c.Name, Color: c.Color, CountInEstimate: c.CountInEstimate}
}

// rank is the display position of a category key.
func (m *CategoryMatcher) rank(key string) int {
	for i, k := range m.order {
		if k == key {
			return i
		}
	}
	return len(m.order)
}

// CategoryTotals are the line and file counts of one category within a pull
// request, a stack or a dashboard.
type CategoryTotals struct {
	// Key identifies the category across repos and levels (its name in lower
	// case); Name is how it is shown.
	Key             string `json:"key"`
	Name            string `json:"name"`
	Color           string `json:"color"`
	CountInEstimate bool   `json:"countInEstimate"`
	Files           int    `json:"files"`
	ViewedFiles     int    `json:"viewedFiles"`
	RemainingFiles  int    `json:"remainingFiles"`
	Lines           int    `json:"lines"`
	ViewedLines     int    `json:"viewedLines"`
	RemainingLines  int    `json:"remainingLines"`
}

// addCategory adds one category's counts to list, merging by key and keeping
// the order of first appearance. The remaining counts are derived later by
// finishTotals.
func addCategory(list []CategoryTotals, c CategoryTotals) []CategoryTotals {
	for i := range list {
		if list[i].Key == c.Key {
			list[i].Files += c.Files
			list[i].ViewedFiles += c.ViewedFiles
			list[i].Lines += c.Lines
			list[i].ViewedLines += c.ViewedLines
			return list
		}
	}
	c.RemainingFiles, c.RemainingLines = 0, 0
	return append(list, c)
}
