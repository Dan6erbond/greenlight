package github

import (
	"strings"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// Links implements provider.Linker: GitHub's pages under the server's web
// root, which is https://github.com or a GitHub Enterprise host.
func (*Provider) Links(server domain.Server) provider.Links {
	return links{root: provider.WebRoot(server)}
}

type links struct{ root string }

// User is the profile page, https://<host>/<login>. An app account, whose
// login ends in "[bot]", has its page at /apps/<name> instead.
func (l links) User(login string) string {
	if login == "" {
		return ""
	}
	if app, ok := strings.CutSuffix(login, "[bot]"); ok {
		return l.root + "/apps/" + provider.EscapePath(app)
	}
	return l.root + "/" + provider.EscapePath(login)
}

// Repo is https://<host>/<owner>/<repo>.
func (l links) Repo(fullPath string) string {
	if fullPath == "" {
		return ""
	}
	return l.root + "/" + provider.EscapePath(strings.Trim(fullPath, "/"))
}

// Branch is https://<host>/<owner>/<repo>/tree/<branch>.
func (l links) Branch(fullPath, branch string) string {
	if fullPath == "" || branch == "" {
		return ""
	}
	return l.Repo(fullPath) + "/tree/" + provider.EscapePath(branch)
}
