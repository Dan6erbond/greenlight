package core

import "github.com/Dan6erbond/greenlight/internal/domain"

// ConsideredReason says why a file you have not viewed counts as viewed.
type ConsideredReason string

const (
	// ConsideredIgnored: an ignore glob or a linguist-generated line matches
	// the file. Ignored files are also left out of the totals.
	ConsideredIgnored ConsideredReason = "ignored"
	// ConsideredDeleted: the pull request deletes the file.
	ConsideredDeleted ConsideredReason = "deleted"
	// ConsideredCategory: the file is in a category whose "Counts as
	// progress" switch is on.
	ConsideredCategory ConsideredReason = "category"
)

// ConsideredFile is a file that is not viewed yet but counts as viewed.
type ConsideredFile struct {
	File   domain.ChangedFile
	Reason ConsideredReason
}

// FileRules are what decides how a repo's changed files count: its ignore
// globs, its linguist-generated lines and its file categories from every
// level.
type FileRules struct {
	ignore     *IgnoreMatcher
	generated  *GeneratedMatcher
	categories *CategoryMatcher
}

// FileRules returns the repo's rules, given the app-wide file categories and
// those of the dashboard that shows it.
func (r RepoInput) FileRules(app, dashboard []Category) FileRules {
	return FileRules{
		ignore:     NewIgnoreMatcher(r.IgnoreGlobs),
		generated:  NewGeneratedMatcher(r.Generated),
		categories: NewCategoryMatcher(app, dashboard, r.Categories),
	}
}

// ConsideredViewed returns the files that are not viewed yet but count as
// viewed, in their order, each with the reason. It is the one place that
// decides this: the progress, the lines left, the time estimate and marking
// files as viewed on the forge all follow it. A file with several reasons
// gets the first of ignored, deleted and category.
func (r FileRules) ConsideredViewed(files []domain.ChangedFile) []ConsideredFile {
	var out []ConsideredFile
	for _, f := range files {
		if f.Viewed {
			continue
		}
		switch {
		case r.leftOut(f.Path):
			out = append(out, ConsideredFile{f, ConsideredIgnored})
		case f.IsDeleted():
			out = append(out, ConsideredFile{f, ConsideredDeleted})
		case r.categories.info[r.categories.Match(f.Path)].CountsAsProgress:
			out = append(out, ConsideredFile{f, ConsideredCategory})
		}
	}
	return out
}

// leftOut reports whether a changed file is left out of the totals: the
// ignore globs match it, or the repo's .gitattributes marks it generated.
func (r FileRules) leftOut(path string) bool {
	return r.ignore.Match(path) || r.generated.Match(path)
}
