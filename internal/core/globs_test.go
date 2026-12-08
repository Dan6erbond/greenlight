package core

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/defaults"
)

func TestIgnoreMatcher(t *testing.T) {
	tests := []struct {
		name  string
		glob  string
		path  string
		match bool
	}{
		{"name matches at root", "pnpm-lock.yaml", "pnpm-lock.yaml", true},
		{"name matches at depth", "pnpm-lock.yaml", "web/app/pnpm-lock.yaml", true},
		{"name does not match a longer name", "pnpm-lock.yaml", "web/pnpm-lock.yaml.bak", false},
		{"star name matches at depth", "*.snap", "src/__snapshots__/a.test.ts.snap", true},
		{"star name matches at root", "*.snap", "a.snap", true},
		{"star name does not match other extensions", "*.snap", "src/a.snapshot", false},
		{"question mark matches one character", "file?.txt", "deep/file1.txt", true},
		{"question mark needs exactly one character", "file?.txt", "deep/file12.txt", false},
		{"braces are not alternatives, as in git", "*.{min.js,min.css}", "static/app.min.css", false},
		{"braces match only themselves", "*.{min.js,min.css}", "static/app.{min.js,min.css}", true},
		{"character class matches one of its characters", "*.[jt]s", "src/a.ts", true},
		{"character class does not match others", "*.[jt]s", "src/a.rs", false},
		{"character class escapes a star", "a[*].txt", "a*.txt", true},
		{"name matches a directory and its content", "node_modules", "pkg/node_modules/x/index.js", true},
		{"trailing double star matches at root", "dist/**", "dist/app.js", true},
		{"trailing double star is anchored, like gitignore", "dist/**", "packages/web/dist/app.js", false},
		{"trailing double star does not match a similar name", "dist/**", "distribution/app.js", false},
		{"trailing double star does not match the directory name as a file", "dist/**", "dist", false},
		{"anchored trailing double star with a path", "api/**", "api/v1/schema.json", true},
		{"anchored trailing double star with a path does not match deeper", "api/**", "services/api/v1/schema.json", false},
		{"generated directory with double star is anchored", "__generated__/**", "src/gql/__generated__/types.ts", false},
		{"trailing slash name means directory at any depth", "__generated__/", "src/__generated__/types.ts", true},
		{"trailing slash name matches at root", "dist/", "dist/app.js", true},
		{"trailing slash name matches at depth", "dist/", "packages/web/dist/app.js", true},
		{"trailing slash name does not match a file of that name", "dist/", "src/dist", false},
		{"trailing slash name does not match a similar name", "dist/", "distribution/app.js", false},
		{"trailing slash path is anchored", "src/gen/", "src/gen/a.go", true},
		{"trailing slash path does not match deeper", "src/gen/", "pkg/src/gen/a.go", false},
		{"trailing slash path does not match a file of that name", "src/gen/", "src/gen", false},
		{"path without trailing slash is anchored", "src/gen", "src/gen/a.go", true},
		{"path without trailing slash matches the file itself", "src/gen", "src/gen", true},
		{"path without trailing slash does not match deeper", "src/gen", "lib/src/gen/a.go", false},
		{"leading slash directory is anchored", "/dist/", "dist/app.js", true},
		{"leading slash directory does not match deeper", "/dist/", "web/dist/app.js", false},
		{"leading double star directory matches at root", "**/gen/**", "gen/a.go", true},
		{"leading double star directory matches at depth", "**/gen/**", "x/y/gen/z/a.go", true},
		{"leading double star directory does not match a file of that name", "**/gen/**", "x/gen", false},
		{"backslashes are path separators", `src\gen\`, "src/gen/a.go", true},
		{"backslash name pattern", `__generated__\`, "web/__generated__/a.ts", true},
		{"leading double star matches at root", "**/*.gen.go", "x.gen.go", true},
		{"leading double star matches at depth", "**/*.gen.go", "internal/x/y.gen.go", true},
		{"path pattern is anchored at the root", "docs/api.md", "docs/api.md", true},
		{"path pattern does not match deeper", "docs/api.md", "web/docs/api.md", false},
		{"anchored star pattern", "src/*.pb.go", "src/a.pb.go", true},
		{"anchored star does not cross directories", "src/*.pb.go", "src/x/a.pb.go", false},
		{"anchored path matches a directory's content", "proto/gen", "proto/gen/a.go", true},
		{"leading slash anchors a name", "/go.sum", "go.sum", true},
		{"leading slash does not match deeper", "/go.sum", "tools/go.sum", false},
		{"middle double star", "api/**/*.json", "api/v1/x/schema.json", true},
		{"matching is case-sensitive", "*.snap", "a.SNAP", false},
		{"empty pattern matches nothing", "", "a", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewIgnoreMatcher([]string{tt.glob})
			if got := m.Match(tt.path); got != tt.match {
				t.Errorf("glob %q, path %q: got %v, want %v", tt.glob, tt.path, got, tt.match)
			}
		})
	}
}

func TestIgnoreMatcherInvalidAndComments(t *testing.T) {
	m := NewIgnoreMatcher([]string{"[unclosed", "# a comment", "  ", "*.lock", "src/x[/y", "/", "!", "!//"})
	want := []InvalidGlob{
		{Glob: "[unclosed", Reason: ReasonInvalidSyntax},
		{Glob: "src/x[/y", Reason: ReasonInvalidSyntax},
		{Glob: "/", Reason: ReasonEmptyPattern},
		{Glob: "!", Reason: ReasonEmptyPattern},
		{Glob: "!//", Reason: ReasonEmptyPattern},
	}
	if got := m.Invalid(); !slices.Equal(got, want) {
		t.Errorf("Invalid() = %v", got)
	}
	if got := NewIgnoreMatcher(nil).Invalid(); got == nil || len(got) != 0 {
		t.Errorf("Invalid() without invalid globs = %#v, want an empty list", got)
	}
	if !m.Match("x/y.lock") {
		t.Error("valid glob after an invalid one should still match")
	}
	if m.Match("# a comment") {
		t.Error("comment lines must not be patterns")
	}
	var nilMatcher *IgnoreMatcher
	if nilMatcher.Match("a") {
		t.Error("nil matcher must match nothing")
	}
}

// TestIgnoreMatcherNegation checks .gitignore's "!": the last matching
// pattern wins, so a later negation un-ignores and a later pattern ignores
// again.
func TestIgnoreMatcherNegation(t *testing.T) {
	tests := []struct {
		name  string
		globs []string
		path  string
		match bool
	}{
		{"negation un-ignores a name", []string{"*.lock", "!keep.lock"}, "x/keep.lock", false},
		{"negation leaves other matches ignored", []string{"*.lock", "!keep.lock"}, "x/other.lock", true},
		{"a later pattern ignores again", []string{"*.lock", "!keep.lock", "x/keep.lock"}, "x/keep.lock", true},
		{"a negation before the pattern has no effect", []string{"!keep.lock", "*.lock"}, "keep.lock", true},
		{"anchored negation inside an ignored directory content", []string{"gen/**", "!gen/keep.go"}, "gen/keep.go", false},
		{"anchored negation leaves the rest of the directory", []string{"gen/**", "!gen/keep.go"}, "gen/other.go", true},
		{"negated directory content pattern", []string{"*.go", "!src/**"}, "src/a/b.go", false},
		{"negation alone ignores nothing", []string{"!*.go"}, "a.go", false},
		// Git never looks inside an excluded directory, so it cannot
		// re-include a file there; Greenlight matches each file's full path,
		// so the negation works.
		{"negation re-includes a file inside an ignored directory", []string{`gen\`, `!gen\keep.go`}, "gen/keep.go", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewIgnoreMatcher(tt.globs).Match(tt.path); got != tt.match {
				t.Errorf("globs %q, path %q: got %v, want %v", tt.globs, tt.path, got, tt.match)
			}
		})
	}
}

// The shipped defaults must all compile, and the directory ones must match
// at any depth.
func TestShippedDefaultGlobs(t *testing.T) {
	m := NewIgnoreMatcher(defaults.IgnoreGlobs)
	if bad := m.Invalid(); len(bad) > 0 {
		t.Fatalf("invalid shipped defaults: %v", bad)
	}
	for _, p := range []string{"web/dist/app.js", "vendor/x/y.go", "a/b/__generated__/t.ts", "pkg/__snapshots__/a.snap", "go.sum"} {
		if !m.Match(p) {
			t.Errorf("defaults do not ignore %q", p)
		}
	}
	if m.Match("src/distribution/app.js") {
		t.Error("defaults ignore a similar name")
	}
}

// BenchmarkIgnoreMatcherDefaults matches 5,000 paths against the shipped
// default globs.
func BenchmarkIgnoreMatcherDefaults(b *testing.B) {
	m := NewIgnoreMatcher(defaults.IgnoreGlobs)
	if len(m.Invalid()) > 0 {
		b.Fatalf("invalid defaults: %v", m.Invalid())
	}
	shapes := []string{
		"src/components/button/index.tsx",
		"internal/core/build.go",
		"web/app/pnpm-lock.yaml",
		"packages/ui/dist/index.min.js",
		"api/v1/gen/service.pb.go",
		"src/__generated__/graphql.ts",
		"docs/guide/getting-started.md",
		"vendor/github.com/x/y/z.go",
	}
	paths := make([]string, 5000)
	for i := range paths {
		paths[i] = fmt.Sprintf("d%d/%s", i%37, shapes[i%len(shapes)])
	}
	b.ResetTimer()
	for b.Loop() {
		for _, p := range paths {
			m.Match(p)
		}
	}
}

func TestMergeIgnoreGlobs(t *testing.T) {
	got := MergeIgnoreGlobs(
		[]string{"*.snap", "go.sum", "api/gen/**"},
		[]string{" go.sum ", "fixtures/**", "", "*.snap"},
	)
	// A duplicate keeps its last position.
	want := []string{"api/gen/**", "go.sum", "fixtures/**", "*.snap"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Merging must not change what the full list would match: a repo's negation
// of a default is kept after it, and a later repo copy of a negated pattern
// ignores again.
func TestMergeIgnoreGlobsKeepsNegationOrder(t *testing.T) {
	defaults := []string{"*.snap", "!keep.snap"}
	repo := []string{"!other.snap", "*.snap"}
	full := NewIgnoreMatcher(slices.Concat(defaults, repo))
	merged := NewIgnoreMatcher(MergeIgnoreGlobs(defaults, repo))
	for _, p := range []string{"keep.snap", "other.snap", "a.snap"} {
		if full.Match(p) != merged.Match(p) {
			t.Errorf("%q: full list %v, merged %v", p, full.Match(p), merged.Match(p))
		}
	}
	if !merged.Match("keep.snap") {
		t.Error("the later *.snap must ignore keep.snap again")
	}
}

// TestGlobEdgeCases documents how go-git's matcher treats the parts of git's
// glob syntax it reads differently. Greenlight accepts these limitations
// rather than rewriting the globs; the cases pin the behaviour so a go-git
// upgrade that changes it shows up here.
func TestGlobEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		glob  string
		path  string
		match bool
	}{
		// Git reads a "**" inside a segment as "*"; go-git never matches it.
		{"a double star inside a segment matches nothing", "src/**.ts", "src/a.ts", false},
		{"a double star inside a segment matches nothing deeper either", "src/**.ts", "src/x/a.ts", false},
		{"a leading double star before a name matches at any depth", "**.min.js", "web/app.min.js", true},
		{"a whole-segment double star spans directories", "src/**/a.ts", "src/x/y/a.ts", true},
		// Git reads "[!j]" as "not j"; go-git reads "!" as a literal.
		{"an exclamation mark in a class is literal", "*.[!j]s", "a.!s", true},
		{"an exclamation mark class matches its other characters", "*.[!j]s", "a.js", true},
		{"an exclamation mark class does not negate", "*.[!j]s", "a.ts", false},
		{"a caret negates a class", "*.[^j]s", "a.ts", true},
		{"a caret class excludes its characters", "*.[^j]s", "a.js", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewIgnoreMatcher([]string{tt.glob})
			if bad := m.Invalid(); len(bad) > 0 {
				t.Fatalf("glob %q reported invalid: %v", tt.glob, bad)
			}
			if got := m.Match(tt.path); got != tt.match {
				t.Errorf("glob %q, path %q: got %v, want %v", tt.glob, tt.path, got, tt.match)
			}
		})
	}

	// A closing bracket as the first character of a class is not supported,
	// and the glob is reported instead of silently matching nothing.
	if bad := NewIgnoreMatcher([]string{"[]a].txt"}).Invalid(); len(bad) != 1 || bad[0].Reason != ReasonInvalidSyntax {
		t.Errorf("Invalid() = %v; want []a].txt reported as invalid syntax", bad)
	}
}
