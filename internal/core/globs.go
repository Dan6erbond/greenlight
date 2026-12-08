package core

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// IgnoreMatcher decides whether a changed file is left out of the counts. It
// is built once per repo from the repo's effective ignore globs.
//
// The patterns are .gitignore patterns, matched by go-git's gitignore
// matcher, as if they were the lines of one .gitignore file at the repo root.
// The same rules serve the shipped defaults and the repo settings. The
// linguist-generated paths from .gitattributes follow the attributes rules
// instead and have their own GeneratedMatcher; a file is left out when either
// matcher says so.
//
//   - A pattern without a slash ("pnpm-lock.yaml", "*.snap") matches a file
//     or directory name at any depth; a matching directory ignores
//     everything below it.
//   - A trailing "/" means "directory": "dist/" ignores "dist/app.js" and
//     "web/dist/app.js", not a file named "dist".
//   - A pattern with a slash at the start or in the middle ("/go.sum",
//     "docs/api.md", "src/gen/") is anchored at the repo root.
//   - "**" matches any number of directories: "**/gen/**", "api/**/*.json".
//     A trailing "/**" matches everything inside a directory, but not a file
//     of that name, as in git.
//   - "*", "?" and "[...]" match within one path segment; "[^...]" is a
//     negated class. Braces ("{a,b}") have no special meaning, as in git.
//   - "!" negates: a later "!keep.lock" un-ignores what an earlier pattern
//     ignored. The last matching pattern wins, so order matters; see
//     MergeIgnoreGlobs. Unlike git, which never looks inside an excluded
//     directory, a negation can re-include a file inside an ignored
//     directory ("gen/" then "!gen/keep.go"), because each changed file is
//     matched by its full path.
//   - Empty lines and lines starting with "#" are skipped.
//   - Backslashes are read as path separators and turned into "/", so a
//     Windows path such as `src\gen\` works. This means a backslash cannot
//     escape a special character; use a character class such as `[*]`
//     instead.
//
// Matching is case-sensitive, like git on Linux and the forges' diff paths.
//
// Known limitations, accepted because they come from go-git's matcher (which
// matches each segment with filepath.Match) and Greenlight does not work
// around them:
//
//   - A "**" that is not a whole path segment does not behave like "*" as in
//     git: "src/**.ts" matches nothing. A leading "**" before a name
//     ("**.min.js") matches the name at any depth.
//   - "[!...]" is not a negated class as in git: "!" is a literal character,
//     so "*.[!j]s" matches "a.js" and "a.!s" but not "a.ts". Write
//     "[^...]" instead.
//   - A "]" as the first character of a class is not supported; such a glob
//     is reported as invalid.
type IgnoreMatcher struct {
	matcher gitignore.Matcher
	invalid []InvalidGlob
}

// InvalidGlob is an ignore glob that was skipped, with the reason, so the
// settings UI can point at it.
type InvalidGlob struct {
	Glob   string `json:"glob"`
	Reason string `json:"reason"`
}

// Reasons reported for skipped globs.
const (
	ReasonInvalidSyntax = "the pattern is not valid glob syntax"
	ReasonEmptyPattern  = "the pattern has no path in it"
)

// NewIgnoreMatcher compiles globs. Empty globs and "#" comments are skipped;
// invalid ones are skipped and reported by Invalid.
func NewIgnoreMatcher(globs []string) *IgnoreMatcher {
	m := &IgnoreMatcher{}
	var patterns []gitignore.Pattern
	for _, raw := range globs {
		g := strings.TrimSpace(raw)
		if g == "" || strings.HasPrefix(g, "#") {
			continue
		}
		p, reason := normalizePattern(strings.ReplaceAll(g, `\`, "/"))
		if reason != "" {
			m.invalid = append(m.invalid, InvalidGlob{Glob: g, Reason: reason})
			continue
		}
		patterns = append(patterns, gitignore.ParsePattern(p, nil))
	}
	if len(patterns) > 0 {
		m.matcher = gitignore.NewMatcher(patterns)
	}
	return m
}

// normalizePattern checks a pattern (with forward slashes) and rewrites a
// trailing "/**" into the equivalent directory pattern. go-git matches
// "dist/**" against a file named "dist" itself, which git does not, while
// its anchored directory pattern "/dist/" behaves like git's "dist/**". It
// returns a reason when the pattern is not usable.
func normalizePattern(g string) (string, string) {
	neg, body := "", g
	if rest, ok := strings.CutPrefix(body, "!"); ok {
		neg, body = "!", rest
	}
	if strings.Trim(body, "/") == "" {
		return "", ReasonEmptyPattern
	}
	for seg := range strings.SplitSeq(body, "/") {
		// go-git silently never matches a malformed segment; report it.
		if _, err := filepath.Match(seg, ""); err != nil {
			return "", ReasonInvalidSyntax
		}
	}
	if rest, ok := strings.CutSuffix(body, "/**"); ok && strings.Trim(rest, "/") != "" && rest != "**" {
		body = rest + "/"
		if !strings.Contains(rest, "/") {
			// "dist/**" is anchored because of its slash; "dist/" alone
			// would match at any depth, so anchor it explicitly.
			body = "/" + body
		}
	}
	return neg + body, ""
}

// Match reports whether path (relative to the repo root) is ignored.
// Backslashes in path are read as separators.
func (m *IgnoreMatcher) Match(path string) bool {
	if m == nil || m.matcher == nil {
		return false
	}
	path = strings.Trim(strings.ReplaceAll(path, `\`, "/"), "/")
	if path == "" {
		return false
	}
	return m.matcher.Match(strings.Split(path, "/"), false)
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
// defaults and the repo's own globs, in that order, so a later "!" negation
// in the repo settings can un-ignore what a default ignored. The repo's
// linguist-generated paths are not part of it: they go to a GeneratedMatcher,
// so a cleared linguist-generated can never un-ignore a default or a repo
// glob. It trims whitespace and drops empty entries and duplicates. A
// duplicate keeps its last position, because with "the last matching pattern
// wins" only the last copy of a pattern can decide a match, so the result
// matches exactly what the full list would.
func MergeIgnoreGlobs(appDefaults, repoGlobs []string) []string {
	var all []string
	for _, g := range slices.Concat(appDefaults, repoGlobs) {
		if g = strings.TrimSpace(g); g != "" {
			all = append(all, g)
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range slices.Backward(all) {
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	slices.Reverse(out)
	return out
}
