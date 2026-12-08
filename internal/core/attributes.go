package core

import (
	"bufio"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitattributes"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// linguistGenerated is the attribute GitHub's Linguist (and GitLab, which
// follows it) uses to collapse generated files in diffs.
const linguistGenerated = "linguist-generated"

// LinguistGenerated reads the content of a repo's root .gitattributes with
// go-git's gitattributes parser and returns the lines that set or clear
// linguist-generated, in file order (a later line overrides an earlier one,
// as in git). Lines git would reject (an invalid attribute name) are skipped
// rather than failing the whole file. Lines whose pattern starts with "!" are
// skipped too, because git ignores negative patterns in .gitattributes. Macro
// definitions ("[attr]...") are skipped; a macro that sets linguist-generated
// is not expanded. Patterns are returned as written, escapes included.
func LinguistGenerated(content string) []domain.GeneratedPattern {
	var out []domain.GeneratedPattern
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		ma, err := gitattributes.ParseAttributesLine(sc.Text(), nil, true)
		if err != nil || ma.Name == "" || ma.Pattern == nil || strings.HasPrefix(ma.Name, "!") {
			continue
		}
		generated, found := false, false
		for _, a := range ma.Attributes {
			if a.Name() != linguistGenerated {
				continue
			}
			switch {
			case a.IsSet():
				generated, found = true, true
			case a.IsValueSet():
				generated, found = strings.EqualFold(a.Value(), "true"), true
			case a.IsUnset(), a.IsUnspecified():
				generated, found = false, true
			}
		}
		if found {
			out = append(out, domain.GeneratedPattern{Pattern: ma.Name, Generated: generated})
		}
	}
	return out
}

// GeneratedMatcher decides whether a changed file is generated according to
// a repo's linguist-generated lines. It is separate from IgnoreMatcher
// because .gitattributes patterns follow the attributes rules, not the
// .gitignore rules, and because a cleared linguist-generated only cancels an
// earlier generated pattern, never an ignore glob from the app defaults or
// the repo settings.
//
// Matching uses go-git's gitattributes.Pattern, which implements git's
// attributes rules:
//
//   - A pattern without a slash ("*.pb.go", "vendor") matches the file name
//     at any depth, but never a directory: "vendor" does not apply to
//     "vendor/x.go". Use "vendor/**".
//   - A pattern with a slash is anchored at the repo root, and "*" stays
//     within one segment: "api/gen/*" does not apply to "api/gen/sub/x.go".
//   - A pattern with a trailing "/" matches nothing, as in git.
//   - "**" as a whole segment matches any number of directories.
//
// Escaped characters are kept as written and handed to go-git unchanged.
// The limitations of go-git's matcher are accepted, not worked around (see
// IgnoreMatcher for the first two): a "**" inside a segment ("src/**.ts")
// matches nothing; "[!...]" is not a negated class ("!" is literal); a "]"
// as the first character of a class makes the pattern match nothing; and
// because go-git matches with filepath.Match, which ignores escapes on
// Windows, an escaped pattern such as "\*.txt" matches nothing there.
//
// The lines are evaluated in file order and the last one that matches a path
// decides, as in git.
type GeneratedMatcher struct {
	rules []generatedRule
}

type generatedRule struct {
	pattern   gitattributes.Pattern
	generated bool
}

// NewGeneratedMatcher compiles a repo's linguist-generated lines, in file
// order, for example from LinguistGenerated. Lines git would never apply (an
// empty pattern, a "!" pattern or a trailing "/") are dropped.
func NewGeneratedMatcher(patterns []domain.GeneratedPattern) *GeneratedMatcher {
	m := &GeneratedMatcher{}
	for _, p := range patterns {
		pat := p.Pattern
		if strings.Trim(pat, "/") == "" || strings.HasPrefix(pat, "!") || strings.HasSuffix(pat, "/") {
			continue
		}
		m.rules = append(m.rules, generatedRule{
			pattern:   gitattributes.ParsePattern(pat, nil),
			generated: p.Generated,
		})
	}
	return m
}

// Match reports whether path (relative to the repo root) is generated.
// Backslashes in path are read as separators.
func (m *GeneratedMatcher) Match(path string) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	path = strings.Trim(strings.ReplaceAll(path, `\`, "/"), "/")
	if path == "" {
		return false
	}
	parts := strings.Split(path, "/")
	for i := len(m.rules) - 1; i >= 0; i-- {
		if m.rules[i].pattern.Match(parts) {
			return m.rules[i].generated
		}
	}
	return false
}
