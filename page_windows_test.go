package main

import (
	"testing"

	"github.com/Dan6erbond/greenlight/internal/store"
)

func TestPageURL(t *testing.T) {
	if got := pageURL(store.Page{DashboardID: 12}); got != "/#/dashboards/12" {
		t.Errorf("dashboard: %s", got)
	}
	repo := &store.RepoKey{ProviderKind: "gitlab", ServerHost: "git.example.com", RepoFullPath: "group/sub/project"}
	if got := pageURL(store.Page{Repo: repo}); got != "/#/repos/gitlab:git.example.com%2Fgroup%2Fsub%2Fproject" {
		t.Errorf("repo: %s", got)
	}
}
