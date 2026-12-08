package core

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/config"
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
		{"braces match alternatives", "*.{min.js,min.css}", "static/app.min.css", true},
		{"braces do not match other names", "*.{min.js,min.css}", "static/app.js", false},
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
	m := NewIgnoreMatcher([]string{"[unclosed", "# a comment", "  ", "*.lock", "!keep.lock", "/"})
	want := []InvalidGlob{
		{Glob: "[unclosed", Reason: ReasonInvalidSyntax},
		{Glob: "!keep.lock", Reason: ReasonNegationUnsupported},
		{Glob: "/", Reason: ReasonInvalidSyntax},
	}
	if got := m.Invalid(); !slices.Equal(got, want) {
		t.Errorf("Invalid() = %v", got)
	}
	if !m.Match("x/keep.lock") {
		t.Error("a negation must not un-ignore anything")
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

// The shipped defaults must all compile, and the directory ones must match
// at any depth.
func TestShippedDefaultGlobs(t *testing.T) {
	m := NewIgnoreMatcher(config.DefaultIgnoreGlobs)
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
	m := NewIgnoreMatcher(config.DefaultIgnoreGlobs)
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
		[]string{"*.snap", "go.sum"},
		[]string{" go.sum ", "fixtures/**", ""},
		[]string{"*.snap", "api/gen/**"},
	)
	want := []string{"*.snap", "go.sum", "fixtures/**", "api/gen/**"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
