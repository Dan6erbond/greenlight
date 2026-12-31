package github

import (
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

func TestLinks(t *testing.T) {
	var _ provider.Linker = (*Provider)(nil)
	dotcom := (&Provider{}).Links(domain.Server{Host: "github.com", WebURL: "https://github.com/"})
	enterprise := (&Provider{}).Links(domain.Server{Host: "ghe.example.com", WebURL: "https://ghe.example.com"})
	noRoot := (&Provider{}).Links(domain.Server{Host: "github.com"})
	cases := []struct{ name, got, want string }{
		{"user", dotcom.User("octocat"), "https://github.com/octocat"},
		{"app account", dotcom.User("dependabot[bot]"), "https://github.com/apps/dependabot"},
		{"repo on Enterprise Server", enterprise.Repo("acme/app"), "https://ghe.example.com/acme/app"},
		{"branch on Enterprise Server", enterprise.Branch("acme/app", "main"), "https://ghe.example.com/acme/app/tree/main"},
		{"branch with a slash and a space", noRoot.Branch("acme/app", "feature/a b"), "https://github.com/acme/app/tree/feature/a%20b"},
		{"file in the diff", dotcom.DiffFile("https://github.com/acme/app/pull/1", "a.go"), "https://github.com/acme/app/pull/1/changes#diff-ffc4fd9bc24722ba464194a85b255d4b50945f3e68a120122e11f6cdae4a8c19"},
		{"file in the diff on Enterprise Server", enterprise.DiffFile("https://ghe.example.com/acme/app/pull/1", "a.go"), "https://ghe.example.com/acme/app/pull/1/files#diff-ffc4fd9bc24722ba464194a85b255d4b50945f3e68a120122e11f6cdae4a8c19"},
		{"no login", dotcom.User(""), ""},
		{"no branch", dotcom.Branch("acme/app", ""), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}
