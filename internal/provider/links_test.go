package provider

import (
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

type testLinks struct{}

func (testLinks) User(login string) string      { return "u/" + login }
func (testLinks) Repo(path string) string       { return "r/" + path }
func (testLinks) Branch(path, b string) string  { return "r/" + path + "/b/" + b }
func (testLinks) DiffFile(url, p string) string { return url + "#" + p }

func TestApplyLinks(t *testing.T) {
	repo := domain.RepoRef{Provider: "github", Host: "github.com", FullPath: "acme/app"}
	items := []domain.ReviewItem{{Repo: repo, PRs: []domain.PullRequest{
		{Number: 1, Author: "alice", BaseBranch: "main", HeadBranch: "feat"},
		{Number: 2, Author: "bob", BaseBranch: "main", HeadBranch: "fork-branch", CrossRepository: true},
	}}}
	out := ApplyLinks(testLinks{}, repo, items)
	p1, p2 := out[0].PRs[0], out[0].PRs[1]
	if p1.AuthorURL != "u/alice" || p1.BaseBranchURL != "r/acme/app/b/main" || p1.HeadBranchURL != "r/acme/app/b/feat" {
		t.Errorf("same-repo links = %q, %q, %q", p1.AuthorURL, p1.BaseBranchURL, p1.HeadBranchURL)
	}
	if p2.HeadBranchURL != "" || p2.BaseBranchURL != "r/acme/app/b/main" {
		t.Errorf("fork links = %q, %q; the source branch of a fork must have none", p2.BaseBranchURL, p2.HeadBranchURL)
	}
	if items[0].PRs[0].AuthorURL != "" {
		t.Error("the input items were changed")
	}
}
