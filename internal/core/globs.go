package core

import (
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// IgnoreMatcher decides whether a changed file is left out of the counts. It
// is built once per repo from the repo's effective ignore globs.
//
// The patterns follow doublestar syntax (`**`, `*`, `?`, `[...]`, `{a,b}`)
// with .gitignore-style anchoring, so the same rules serve the shipped
// defaults, the repo settings and the linguist-generated paths from
// .gitattributes:
//
//   - A trailing "/" means "directory": the pattern only matches paths that
//     continue below it ("dist/" ignores "dist/app.js", not a file named
//     "dist"). A trailing "/**" means the same.
//   - A pattern without a slash, once the trailing "/" or "/**" is removed
//     ("pnpm-lock.yaml", "*.snap", "dist/", "__generated__/"), matches a file
//     or directory name at any depth; a matching directory ignores everything
//     below it.
//   - A pattern that still contains a slash ("docs/api.md", "src/*.pb.go",
//     "src/gen/", "api/**") is anchored at the repo root, as in .gitignore. A
//     leading "/" anchors explicitly ("/dist/" only matches the top-level
//     dist directory) and is dropped.
//   - A pattern starting with "**/" ("**/gen/**") matches at any depth.
//   - Backslashes are read as path separators and turned into "/", so a
//     Windows path such as `src\gen\` works. This means a backslash cannot
//     escape a special character; use a character class such as `[*]`
//     instead.
//   - Negation ("!keep.me") is not supported. Such a pattern is skipped and
//     reported by Invalid, so the settings UI can say why it has no effect.
//
// Matching is case-sensitive, like git on Linux and both forges' diff paths.
type IgnoreMatcher struct {
	patterns []string
	invalid  []InvalidGlob
}

// InvalidGlob is an ignore glob that was skipped, with the reason, so the
// settings UI can point at it.
type InvalidGlob struct {
	Glob   string `json:"glob"`
	Reason string `json:"reason"`
}

// Reasons reported for skipped globs.
const (
	ReasonNegationUnsupported = "negation with \"!\" is not supported; remove the pattern instead"
	ReasonInvalidSyntax       = "the pattern is not valid glob syntax"
)

// NewIgnoreMatcher compiles globs. Empty globs and "#" comments are skipped;
// invalid and unsupported ones are skipped and reported by Invalid.
func NewIgnoreMatcher(globs []string) *IgnoreMatcher {
	m := &IgnoreMatcher{}
	for _, raw := range globs {
		g := strings.TrimSpace(raw)
		if g == "" || strings.HasPrefix(g, "#") {
			continue
		}
		if strings.HasPrefix(g, "!") {
			m.invalid = append(m.invalid, InvalidGlob{Glob: g, Reason: ReasonNegationUnsupported})
			continue
		}
		patterns := expandGlob(strings.ReplaceAll(g, `\`, "/"))
		if len(patterns) == 0 || !doublestar.ValidatePattern(patterns[0]) {
			m.invalid = append(m.invalid, InvalidGlob{Glob: g, Reason: ReasonInvalidSyntax})
			continue
		}
		m.patterns = append(m.patterns, patterns...)
	}
	return m
}

// expandGlob turns one user pattern (with forward slashes) into the
// doublestar patterns that give it the .gitignore-style anchoring described
// on IgnoreMatcher. It returns nil for a pattern that is only slashes.
func expandGlob(g string) []string {
	rooted := strings.HasPrefix(g, "/")
	g = strings.TrimLeft(g, "/")
	dirOnly := strings.HasSuffix(g, "/")
	g = strings.TrimRight(g, "/")
	if g == "" {
		return nil
	}
	// Anchoring is decided before a trailing "/**" is taken off, so "api/**"
	// stays anchored like "api/" with a slash in the middle would be.
	anchored := rooted || strings.Contains(g, "/")
	if rest, ok := strings.CutSuffix(g, "/**"); ok && rest != "" && rest != "**" {
		g, dirOnly = rest, true
	}
	if !anchored {
		// A name: a file or directory of that name at any depth.
		g = "**/" + g
	}
	if dirOnly {
		// The path has to continue below the directory.
		return []string{g + "/*/**"}
	}
	return []string{g, g + "/**"}
}

// Match reports whether path (relative to the repo root) is ignored.
// Backslashes in path are read as separators.
func (m *IgnoreMatcher) Match(path string) bool {
	if m == nil || len(m.patterns) == 0 {
		return false
	}
	path = strings.TrimPrefix(strings.ReplaceAll(path, `\`, "/"), "/")
	for _, p := range m.patterns {
		if ok, _ := doublestar.Match(p, path); ok {
			return true
		}
	}
	return false
}

// Invalid returns the globs that were skipped, with the reason, in input
// order. It never returns nil.
func (m *IgnoreMatcher) Invalid() []InvalidGlob {
	if m == nil {
		return []InvalidGlob{}
	}
	out := slices.Clone(m.invalid)
	if out == nil {
		out = []InvalidGlob{}
	}
	return out
}

// MergeIgnoreGlobs builds a repo's effective ignore globs from the app-wide
// defaults, the repo's own globs and the repo's linguist-generated paths. It
// trims whitespace, drops empty entries and duplicates, and keeps the first
// occurrence's order.
func MergeIgnoreGlobs(appDefaults, repoGlobs, generatedPaths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{appDefaults, repoGlobs, generatedPaths} {
		for _, g := range list {
			g = strings.TrimSpace(g)
			if g == "" || seen[g] {
				continue
			}
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}
