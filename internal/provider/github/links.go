package github

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// Links implements provider.Linker: GitHub's pages under the server's web
// root, which is https://github.com or a GitHub Enterprise host.
func (*Provider) Links(server domain.Server) provider.Links {
	return links{root: provider.WebRoot(server), changes: changesPage(server.Host)}
}

type links struct {
	root string
	// changes is the segment of a pull request's diff page (see changesPage).
	changes string
}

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

// DiffFile is the pull request's diff page at the file's anchor, which is the
// SHA-256 of its path.
func (l links) DiffFile(prURL, path string) string {
	if prURL == "" || path == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(path))
	return strings.TrimRight(prURL, "/") + l.changes + "#diff-" + hex.EncodeToString(sum[:])
}
