package core

import (
	"slices"
	"testing"
)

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
			[]string{"src/__generated__/**", "!src/__generated__/custom.ts", "!pnpm-lock.yaml"},
		},
		{
			"unspecified also clears",
			"docs/** linguist-documentation linguist-generated\ndocs/api.md !linguist-generated\n",
			[]string{"docs/**", "!docs/api.md"},
		},
		{
			"other linguist attributes are ignored",
			"vendor/** linguist-vendored\n*.ipynb linguist-language=Python\nthird_party/** -linguist-detectable\n",
			nil,
		},
		{
			"the last mention on a line wins",
			"gen/** linguist-generated -linguist-generated\n",
			[]string{"!gen/**"},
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
		{"empty file", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GeneratedIgnoreGlobs(tt.content); !slices.Equal(got, tt.want) {
				t.Errorf("GeneratedIgnoreGlobs() = %q, want %q", got, tt.want)
			}
		})
	}
}

// The generated globs work with the ignore matcher, including negations
// that override the app defaults.
func TestGeneratedGlobsInTheMatcher(t *testing.T) {
	attrs := "src/__generated__/** linguist-generated\nsrc/__generated__/custom.ts -linguist-generated\ngo.sum -linguist-generated\n"
	m := NewIgnoreMatcher(MergeIgnoreGlobs([]string{"go.sum", "*.snap"}, nil, GeneratedIgnoreGlobs(attrs)))
	for path, want := range map[string]bool{
		"src/__generated__/types.ts":  true,
		"src/__generated__/custom.ts": false,
		"go.sum":                      false, // the repo says it is not generated
		"a.snap":                      true,
		"src/app.ts":                  false,
	} {
		if got := m.Match(path); got != want {
			t.Errorf("Match(%q) = %v, want %v", path, got, want)
		}
	}
}
