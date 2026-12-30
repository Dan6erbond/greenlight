package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/core"
	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// CategoryColors are the palette's named tones a category can take, in the
// order the swatch picker shows them. The frontend defines each as a CSS
// variable for light and dark.
var CategoryColors = []string{"yellow", "orange", "pink", "purple", "blue", "teal", "green", "gray"}

// MaxCategories is the most categories at one level (the app, one dashboard
// or one repo).
const MaxCategories = 50

// Category is a named group of changed files, such as "Tests", with globs, a
// colour and whether its files count as progress without being viewed.
// Categories are set app-wide, per dashboard and per repo; see core.NewCategoryMatcher for how
// the levels add up.
type Category struct {
	Name string `json:"name" yaml:"name"`
	// Color is one of CategoryColors.
	Color string `json:"color" yaml:"color"`
	// Globs follow the ignore globs' .gitignore rules.
	Globs []string `json:"globs" yaml:"globs"`
	// CountsAsProgress makes the category's unviewed files count as progress
	// straight away and keeps them out of the lines left and the time
	// estimate; see core.FileRules.ConsideredViewed.
	CountsAsProgress bool `json:"countsAsProgress" yaml:"countsAsProgress"`
}

// UnmarshalYAML reads a category from an export file. Files from before the
// switch became "Counts as progress" carry countInEstimate instead; such a
// category gets the new switch on, as the database migration does.
func (c *Category) UnmarshalYAML(unmarshal func(any) error) error {
	type plain Category
	var file struct {
		plain           `yaml:",inline"`
		CountInEstimate *bool `yaml:"countInEstimate"`
	}
	if err := unmarshal(&file); err != nil {
		return err
	}
	*c = Category(file.plain)
	if file.CountInEstimate != nil {
		c.CountsAsProgress = true
	}
	return nil
}

// CoreCategories turns stored categories into the core service's.
func CoreCategories(in []Category) []core.Category {
	out := make([]core.Category, len(in))
	for i, c := range in {
		out[i] = core.Category{Name: c.Name, Color: c.Color, Globs: c.Globs, CountsAsProgress: c.CountsAsProgress}
	}
	return out
}

// shippedCategories are the shipped defaults as store categories.
func shippedCategories() []Category {
	out := make([]Category, len(defaults.Categories))
	for i, c := range defaults.Categories {
		out[i] = Category{Name: c.Name, Color: c.Color, Globs: slices.Clone(c.Globs), CountsAsProgress: c.CountsAsProgress}
	}
	return out
}

// normalizeCategories trims one level's categories and reports empty and
// duplicate names (ignoring case), unknown colours, invalid globs and too
// many entries.
func normalizeCategories(p *problems, in []Category, label string) []Category {
	if p.tooMany(len(in), MaxCategories, "the file categories of "+label) {
		return nil
	}
	out := make([]Category, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, c := range in {
		c.Name = strings.TrimSpace(c.Name)
		key := core.CategoryKey(c.Name)
		name := fmt.Sprintf("the file category %q of %s", c.Name, label)
		switch {
		case c.Name == "":
			p.add("a file category of %s has no name", label)
			continue
		case p.tooLong(c.Name, "a file category name of "+label):
			continue
		case seen[key]:
			p.add("%s has the file category %q twice", label, c.Name)
			continue
		}
		seen[key] = true
		if !slices.Contains(CategoryColors, c.Color) {
			p.add("%s has the unknown colour %q", name, c.Color)
		}
		c.Globs = normalizeGlobs(p, c.Globs, "the globs of "+name)
		for _, bad := range core.NewIgnoreMatcher(c.Globs).Invalid() {
			p.add("%s has the glob %q, which is not valid: %s", name, bad.Glob, bad.Reason)
		}
		out = append(out, c)
	}
	return out
}

// categoryRow is the part shared by the three category tables.
type categoryRow struct {
	Name             string
	Color            string
	CountsAsProgress int64
	Globs            string
}

func categoryFromRow(r categoryRow) (Category, error) {
	var globs []string
	if err := json.Unmarshal([]byte(r.Globs), &globs); err != nil {
		return Category{}, fmt.Errorf("reading the globs of the file category %q: %w", r.Name, err)
	}
	if globs == nil {
		globs = []string{}
	}
	return Category{Name: r.Name, Color: r.Color, Globs: globs, CountsAsProgress: r.CountsAsProgress != 0}, nil
}

// globsJSON encodes a category's globs for its row.
func globsJSON(globs []string) string {
	if globs == nil {
		globs = []string{}
	}
	b, _ := json.Marshal(globs) // a []string always encodes
	return string(b)
}

func readAppCategories(ctx context.Context, q *db.Queries) ([]Category, error) {
	rows, err := q.ListAppCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the app-wide file categories: %w", err)
	}
	out := make([]Category, 0, len(rows))
	for _, r := range rows {
		c, err := categoryFromRow(categoryRow{Name: r.Name, Color: r.Color, CountsAsProgress: r.CountsAsProgress, Globs: r.Globs})
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func writeAppCategories(ctx context.Context, q *db.Queries, cats []Category) error {
	if err := q.DeleteAppCategories(ctx); err != nil {
		return fmt.Errorf("saving the app-wide file categories: %w", err)
	}
	for i, c := range cats {
		if err := q.InsertAppCategory(ctx, db.InsertAppCategoryParams{
			Position: int64(i), Name: c.Name, Color: c.Color, CountsAsProgress: boolInt(c.CountsAsProgress), Globs: globsJSON(c.Globs),
		}); err != nil {
			return fmt.Errorf("saving the app-wide file category %q: %w", c.Name, err)
		}
	}
	return nil
}

// dashboardCategories groups category rows by dashboard id.
func dashboardCategories(rows []db.DashboardCategory) (map[int64][]Category, error) {
	out := map[int64][]Category{}
	for _, r := range rows {
		c, err := categoryFromRow(categoryRow{Name: r.Name, Color: r.Color, CountsAsProgress: r.CountsAsProgress, Globs: r.Globs})
		if err != nil {
			return nil, err
		}
		out[r.DashboardID] = append(out[r.DashboardID], c)
	}
	return out, nil
}

func writeDashboardCategories(ctx context.Context, q *db.Queries, id int64, cats []Category) error {
	if err := q.DeleteDashboardCategories(ctx, id); err != nil {
		return fmt.Errorf("saving the file categories of dashboard %d: %w", id, err)
	}
	for i, c := range cats {
		if err := q.InsertDashboardCategory(ctx, db.InsertDashboardCategoryParams{
			DashboardID: id, Position: int64(i), Name: c.Name, Color: c.Color,
			CountsAsProgress: boolInt(c.CountsAsProgress), Globs: globsJSON(c.Globs),
		}); err != nil {
			return fmt.Errorf("saving the file category %q of dashboard %d: %w", c.Name, id, err)
		}
	}
	return nil
}

// repoCategories groups category rows by repo settings id.
func repoCategories(rows []db.RepoCategory) (map[int64][]Category, error) {
	out := map[int64][]Category{}
	for _, r := range rows {
		c, err := categoryFromRow(categoryRow{Name: r.Name, Color: r.Color, CountsAsProgress: r.CountsAsProgress, Globs: r.Globs})
		if err != nil {
			return nil, err
		}
		out[r.RepoSettingsID] = append(out[r.RepoSettingsID], c)
	}
	return out, nil
}

func writeRepoCategories(ctx context.Context, q *db.Queries, id int64, cats []Category) error {
	if err := q.DeleteRepoCategories(ctx, id); err != nil {
		return fmt.Errorf("saving the file categories of a repo: %w", err)
	}
	for i, c := range cats {
		if err := q.InsertRepoCategory(ctx, db.InsertRepoCategoryParams{
			RepoSettingsID: id, Position: int64(i), Name: c.Name, Color: c.Color,
			CountsAsProgress: boolInt(c.CountsAsProgress), Globs: globsJSON(c.Globs),
		}); err != nil {
			return fmt.Errorf("saving the file category %q of a repo: %w", c.Name, err)
		}
	}
	return nil
}

// mergeShippedCategories adds the shipped categories missing from cats (by
// name, ignoring case) and the shipped globs missing from a category of the
// same name, keeping the user's order, colours and switches. It returns the
// merged list and how many categories and globs were added.
func mergeShippedCategories(cats []Category) ([]Category, int) {
	out := slices.Clone(cats)
	added := 0
	for _, def := range shippedCategories() {
		i := slices.IndexFunc(out, func(c Category) bool { return core.CategoryKey(c.Name) == core.CategoryKey(def.Name) })
		if i < 0 {
			out = append(out, def)
			added++
			continue
		}
		c := out[i]
		c.Globs = slices.Clone(c.Globs)
		for _, g := range def.Globs {
			if !slices.Contains(c.Globs, g) {
				c.Globs = append(c.Globs, g)
				added++
			}
		}
		out[i] = c
	}
	return out, added
}
