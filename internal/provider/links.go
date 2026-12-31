package provider

import (
	"net/url"
	"slices"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// Links builds the web pages of one server: a user's profile, a repo, a
// branch of a repo, and a file in the diff of a pull request. Each returns "" when the forge has no such page.
type Links interface {
	User(login string) string
	Repo(fullPath string) string
	Branch(fullPath, branch string) string
	DiffFile(prURL, path string) string
}

// Linker is implemented by a provider whose web pages follow a known
// pattern. The dashboards use it to link a pull request's author, repo and
// branches; a provider without it shows them as plain text.
type Linker interface {
	// Links returns the link builder of server, which carries the web root
	// (server.WebURL, for example a GitHub Enterprise Server or a
	// self-hosted GitLab).
	Links(server domain.Server) Links
}

// ApplyLinks returns the items with each pull request's author and branch
// links filled in from l. The source branch of a pull request from another
// repo (a fork) gets no link, because its repo is not known. The items are
// copied, so cached or shared slices are left alone.
func ApplyLinks(l Links, repo domain.RepoRef, items []domain.ReviewItem) []domain.ReviewItem {
	out := make([]domain.ReviewItem, len(items))
	for i, it := range items {
		it.PRs = slices.Clone(it.PRs)
		for j := range it.PRs {
			pr := &it.PRs[j]
			pr.AuthorURL = l.User(pr.Author)
			pr.BaseBranchURL = l.Branch(repo.FullPath, pr.BaseBranch)
			pr.HeadBranchURL = ""
			if !pr.CrossRepository {
				pr.HeadBranchURL = l.Branch(repo.FullPath, pr.HeadBranch)
			}
		}
		out[i] = it
	}
	return out
}

// WebRoot is the server's web root without a trailing slash, falling back to
// "https://<host>" when the server does not say.
func WebRoot(server domain.Server) string {
	if root := strings.TrimRight(server.WebURL, "/"); root != "" {
		return root
	}
	return "https://" + server.Host
}

// EscapePath escapes each "/"-separated segment of p for a URL path, keeping
// the slashes, so a branch such as "feature/a b" stays readable.
func EscapePath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}
