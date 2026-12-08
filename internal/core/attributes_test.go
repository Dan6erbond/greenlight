package core

import (
	"runtime"
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/defaults"
	"github.com/Dan6erbond/greenlight/internal/domain"
)

// patterns writes generated lines as their pattern and cleared ones with a
// leading "-", for short expectations.
func patterns(ps []domain.GeneratedPattern) []string {
	var out []string
	for _, p := range ps {
		if p.Generated {
			out = append(out, p.Pattern)
		} else {
			out = append(out, "-"+p.Pattern)
		}
	}
	return out
}

func TestLinguistGenerated(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{
			// The shape of many Go and protobuf repos.
			"set and value true",
			"# Generated code\n*.pb.go linguist-generated=true\napi/gen/** linguist-generated\n*.go text eol=lf\n",
			[]string{"*.pb.go", "api/gen/**"},
		},
		{
			// A frontend repo that marks its GraphQL output and lock file but
			// wants the hand-written file in the same folder counted.
			"unset and false negate",
			"src/__generated__/** linguist-generated\nsrc/__generated__/custom.ts -linguist-generated\npnpm-lock.yaml linguist-generated=false\n",
			[]string{"src/__generated__/**", "-src/__generated__/custom.ts", "-pnpm-lock.yaml"},
		},
		{
			"unspecified also clears",
			"docs/** linguist-documentation linguist-generated\ndocs/api.md !linguist-generated\n",
			[]string{"docs/**", "-docs/api.md"},
		},
		{
			"other linguist attributes are ignored",
			"vendor/** linguist-vendored\n*.ipynb linguist-language=Python\nthird_party/** -linguist-detectable\n",
			nil,
		},
		{
			"the last mention on a line wins",
			"gen/** linguist-generated -linguist-generated\n",
			[]string{"-gen/**"},
		},
		{
			"macros are skipped, quoted patterns are unquoted",
			"[attr]gen linguist-generated\n\"my files/*.g.cs\" linguist-generated\n",
			[]string{"my files/*.g.cs"},
		},
		{
			"an invalid line does not hide the rest",
			"bad.txt l*nguist\n*.gen.ts linguist-generated\n",
			[]string{"*.gen.ts"},
		},
		{
			"Windows line endings and odd spacing",
			"\t*.designer.cs   linguist-generated=TRUE \r\n\r\n  # comment\r\n",
			[]string{"*.designer.cs"},
		},
		{
			// git ignores negative patterns in .gitattributes.
			"negative patterns are skipped",
			"!keep.go linguist-generated\n*.gen.go linguist-generated\n",
			[]string{"*.gen.go"},
		},
		{
			"escapes are kept as written",
			`\*.txt linguist-generated` + "\n",
			[]string{`\*.txt`},
		},
		{"empty file", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := patterns(LinguistGenerated(tt.content)); !slices.Equal(got, tt.want) {
				t.Errorf("LinguistGenerated() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestGeneratedMatcher checks that .gitattributes patterns follow the
// attributes rules, not the .gitignore rules, and that the last matching
// line wins.
func TestGeneratedMatcher(t *testing.T) {
	tests := []struct {
		name  string
		attrs string
		path  string
		match bool
	}{
		{"a name matches at any depth", "*.pb.go linguist-generated", "api/v1/x.pb.go", true},
		{"a directory name does not apply to paths inside it", "vendor linguist-generated", "vendor/x.go", false},
		{"a directory name still matches a file of that name", "vendor linguist-generated", "a/vendor", true},
		{"a star does not cross directories", "api/gen/* linguist-generated", "api/gen/sub/x.go", false},
		{"a star matches within its directory", "api/gen/* linguist-generated", "api/gen/x.go", true},
		{"a trailing slash matches nothing", "dist/ linguist-generated", "dist/app.js", false},
		{"a trailing slash does not match the name either", "dist/ linguist-generated", "dist", false},
		{"a trailing double star matches everything inside", "vendor/** linguist-generated", "vendor/a/b.go", true},
		{"a pattern with a slash is anchored", "gen/** linguist-generated", "x/gen/a.go", false},
		{"a leading slash anchors a name", "/x.go linguist-generated", "x.go", true},
		{"a leading slash does not match deeper", "/x.go linguist-generated", "a/x.go", false},
		// go-git's limitations, accepted rather than worked around.
		{"a double star inside a segment matches nothing", "src/**.ts linguist-generated", "src/a.ts", false},
		{"a double star before a name matches nothing", "**.min.js linguist-generated", "a.min.js", false},
		{"an exclamation mark in a class is literal", "*.[!j]s linguist-generated", "a.js", true},
		{"an exclamation mark class does not negate", "*.[!j]s linguist-generated", "a.ts", false},
		{"a caret negates a class", "*.[^j]s linguist-generated", "a.ts", true},
		{"a closing bracket first in a class is not supported", "[]a].txt linguist-generated", "a.txt", false},
		// On Windows filepath.Match ignores escapes, so the escaped star
		// matches nothing there; elsewhere it is a literal star.
		{"an escaped star is literal except on Windows", `\*.txt linguist-generated`, "*.txt", runtime.GOOS != "windows"},
		{"an escaped star does not match other names", `\*.txt linguist-generated`, "a.txt", false},
		{"the last matching line wins", "gen/** linguist-generated\ngen/keep.go -linguist-generated", "gen/keep.go", false},
		{"an earlier clear is overridden", "gen/keep.go -linguist-generated\ngen/** linguist-generated", "gen/keep.go", true},
		{"a negative pattern is ignored", "*.go linguist-generated\n!keep.go -linguist-generated", "keep.go", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewGeneratedMatcher(LinguistGenerated(tt.attrs))
			if got := m.Match(tt.path); got != tt.match {
				t.Errorf("attrs %q, path %q: got %v, want %v", tt.attrs, tt.path, got, tt.match)
			}
		})
	}
	var nilMatcher *GeneratedMatcher
	if nilMatcher.Match("a") || NewGeneratedMatcher(nil).Match("a") {
		t.Error("an empty matcher must match nothing")
	}
}

// A file is left out when the ignore globs or the generated lines say so.
// A cleared linguist-generated only cancels a generated line, never a repo
// glob or an app default.
func TestGeneratedAndIgnoreGlobsCombine(t *testing.T) {
	attrs := "src/gql/** linguist-generated\n" +
		"src/gql/custom.ts -linguist-generated\n" +
		"vendor/** -linguist-generated\n" +
		"*.min.js -linguist-generated\n" +
		"api/gen/* linguist-generated\n" +
		"vendor linguist-generated\n" +
		"dist/ linguist-generated\n"
	v := BuildDashboard(DashboardInput{
		Mode: domain.ModeReviewing,
		Now:  now,
		Repos: []RepoInput{{
			Repo:        testRepo,
			Viewer:      viewer,
			IgnoreGlobs: MergeIgnoreGlobs(defaults.IgnoreGlobs, []string{"vendor/**"}),
			Generated:   LinguistGenerated(attrs),
			Items: []domain.ReviewItem{single(newPR(1,
				file("src/gql/types.ts", 1, 0, false),     // generated
				file("src/gql/custom.ts", 2, 0, false),    // cleared, counted
				file("vendor/x/y.go", 4, 0, false),        // repo glob, not un-ignored
				file("web/app.min.js", 8, 0, false),       // default, not un-ignored
				file("api/gen/sub/x.go", 16, 0, false),    // the star does not cross directories
				file("api/gen/x.go", 32, 0, false),        // generated
				file("lib/dist-notes/a.md", 64, 0, false), // "dist/" matches nothing
			))},
			Capabilities: allCaps,
		}},
	})
	tot := v.Items[0].Review
	if tot.Files != 3 || tot.Lines != 82 || tot.ExcludedFiles != 4 || tot.ExcludedLines != 45 {
		t.Errorf("totals = %+v; want custom.ts, api/gen/sub/x.go and dist-notes counted", *tot)
	}

	// The cases from the matcher's contract, one path each.
	gen := NewGeneratedMatcher(LinguistGenerated(attrs))
	ignore := NewIgnoreMatcher(MergeIgnoreGlobs(defaults.IgnoreGlobs, []string{"vendor/**"}))
	for path, want := range map[string]bool{
		"vendor/x.go":      true, // ignored by the repo glob, "vendor" itself generates nothing
		"api/gen/sub/x.go": false,
		"dist/app.js":      true, // ignored by the default "dist/", not by the generated line
		"a.min.js":         true,
	} {
		if got := ignore.Match(path) || gen.Match(path); got != want {
			t.Errorf("%q left out = %v, want %v", path, got, want)
		}
	}
	for _, path := range []string{"vendor/x.go", "dist/app.js", "api/gen/sub/x.go"} {
		if gen.Match(path) {
			t.Errorf("the generated matcher says %q is generated", path)
		}
	}
}
