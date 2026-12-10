package gitlab

import (
	"strings"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// Links implements provider.Linker: GitLab's pages under the server's web
// root, which is https://gitlab.com or a self-hosted instance.
func (*Provider) Links(server domain.Server) provider.Links {
	return links{root: provider.WebRoot(server)}
}

type links struct{ root string }

// User is the profile page, https://<host>/<username>.
func (l links) User(username string) string {
	if username == "" {
		return ""
	}
	return l.root + "/" + provider.EscapePath(username)
}

// Repo is the project page, https://<host>/<group>/<project>, nested groups
// included.
func (l links) Repo(fullPath string) string {
	if fullPath == "" {
		return ""
	}
	return l.root + "/" + provider.EscapePath(strings.Trim(fullPath, "/"))
}

// Branch is https://<host>/<group>/<project>/-/tree/<branch>.
func (l links) Branch(fullPath, branch string) string {
	if fullPath == "" || branch == "" {
		return ""
	}
	return l.Repo(fullPath) + "/-/tree/" + provider.EscapePath(branch)
}
