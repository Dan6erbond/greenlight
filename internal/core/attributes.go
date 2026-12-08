package core

import (
	"bufio"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitattributes"
)

// linguistGenerated is the attribute GitHub's Linguist (and GitLab, which
// follows it) uses to collapse generated files in diffs.
const linguistGenerated = "linguist-generated"

// GeneratedPattern is one .gitattributes line that sets or clears
// linguist-generated.
type GeneratedPattern struct {
	// Pattern is the path pattern as written in .gitattributes.
	Pattern string `json:"pattern"`
	// Generated is true for "linguist-generated" and
	// "linguist-generated=true", false for "-linguist-generated",
	// "!linguist-generated" and "linguist-generated=false".
	Generated bool `json:"generated"`
}

// LinguistGenerated reads the content of a repo's root .gitattributes with
// go-git's gitattributes parser and returns the lines that set or clear
// linguist-generated, in file order (a later line overrides an earlier one,
// as in git). Lines git would reject (an invalid attribute name) are skipped
// rather than failing the whole file, and macro definitions ("[attr]...")
// are skipped; a macro that sets linguist-generated is not expanded.
func LinguistGenerated(content string) []GeneratedPattern {
	var out []GeneratedPattern
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		ma, err := gitattributes.ParseAttributesLine(sc.Text(), nil, true)
		if err != nil || ma.Name == "" || ma.Pattern == nil {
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
			out = append(out, GeneratedPattern{Pattern: ma.Name, Generated: generated})
		}
	}
	return out
}

// GeneratedIgnoreGlobs turns the linguist-generated lines of a repo's
// .gitattributes into ignore globs for IgnoreMatcher: a generated pattern
// as it is, a cleared one negated with "!", so it un-ignores what an earlier
// line ignored, or what the app defaults or the repo settings ignored,
// because MergeIgnoreGlobs puts the generated globs last. Providers call it
// with the .gitattributes content they fetched.
func GeneratedIgnoreGlobs(content string) []string {
	var out []string
	for _, p := range LinguistGenerated(content) {
		if p.Generated {
			out = append(out, p.Pattern)
		} else {
			out = append(out, "!"+p.Pattern)
		}
	}
	return out
}
