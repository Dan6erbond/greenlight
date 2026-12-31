package gitlab

import (
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

func TestLinks(t *testing.T) {
	var _ provider.Linker = (*Provider)(nil)
	selfHosted := (&Provider{}).Links(domain.Server{Host: "git.example.com", WebURL: "http://git.example.com/"})
	cases := []struct{ name, got, want string }{
		{"user", selfHosted.User("jdoe"), "http://git.example.com/jdoe"},
		{"project in a subgroup", selfHosted.Repo("group/sub/app"), "http://git.example.com/group/sub/app"},
		{"branch", selfHosted.Branch("group/sub/app", "feat/x"), "http://git.example.com/group/sub/app/-/tree/feat/x"},
		{"no web root falls back to https", (&Provider{}).Links(domain.Server{Host: "gitlab.com"}).User("jdoe"), "https://gitlab.com/jdoe"},
		{"file in the diff", selfHosted.DiffFile("http://git.example.com/g/app/-/merge_requests/1", "a.go"), "http://git.example.com/g/app/-/merge_requests/1/diffs#1bf4fdcca6c69b16320601b75601e06a8a68d102"},
		{"no username", selfHosted.User(""), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}
