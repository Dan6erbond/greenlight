package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/core"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

const repoFields = `nameWithOwner name description url isPrivate isArchived defaultBranchRef { name }`

// viewerReposQuery lists the account's own and organisation repos, most
// recently pushed first, for the repo picker before anything is typed.
var viewerReposQuery = `query {
  ` + rateLimitField + `
  viewer { repositories(first: ` + strconv.Itoa(searchResults) + `, orderBy: {field: PUSHED_AT, direction: DESC},
    affiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], ownerAffiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER]) {
    nodes { ` + repoFields + ` } } }
}`

var searchReposQuery = `query($q: String!) {
  ` + rateLimitField + `
  search(type: REPOSITORY, query: $q, first: ` + strconv.Itoa(searchResults) + `) { nodes { ... on Repository { ` + repoFields + ` } } }
}`

type gqlRepo struct {
	NameWithOwner    string `json:"nameWithOwner"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	URL              string `json:"url"`
	IsPrivate        bool   `json:"isPrivate"`
	IsArchived       bool   `json:"isArchived"`
	DefaultBranchRef *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
}

// searchQuery turns what the user typed into GitHub's repository search
// syntax. "owner/part" searches the owner's repos for part; an owner alone
// ("owner/") lists the owner's repos. Forks are included.
func searchQuery(input string) string {
	input = strings.TrimSpace(input)
	if owner, rest, ok := strings.Cut(input, "/"); ok && owner != "" && !strings.ContainsAny(owner, " :") {
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return "user:" + owner + " fork:true"
		}
		return rest + " in:name user:" + owner + " fork:true"
	}
	return input + " in:name fork:true"
}

// SearchRepos implements provider.Client. An empty query lists the
// account's own and organisation repos, most recently pushed first.
func (c *Client) SearchRepos(ctx context.Context, query string) ([]domain.Repo, error) {
	var res gqlResult
	var err error
	if strings.TrimSpace(query) == "" {
		res, err = c.query(ctx, viewerReposQuery, nil)
	} else {
		res, err = c.query(ctx, searchReposQuery, map[string]any{"q": searchQuery(query)})
	}
	if err != nil {
		return nil, fmt.Errorf("searching repos: %w", err)
	}
	var d struct {
		Viewer *struct {
			Repositories struct{ Nodes []*gqlRepo } `json:"repositories"`
		} `json:"viewer"`
		Search *struct{ Nodes []*gqlRepo } `json:"search"`
	}
	if err := json.Unmarshal(res.Data, &d); err != nil {
		return nil, fmt.Errorf("reading GitHub's search results: %w", err)
	}
	var nodes []*gqlRepo
	switch {
	case d.Viewer != nil:
		nodes = d.Viewer.Repositories.Nodes
	case d.Search != nil:
		nodes = d.Search.Nodes
	}
	out := []domain.Repo{}
	for _, n := range nodes {
		// Search results the account cannot see come back empty.
		if n == nil || n.NameWithOwner == "" {
			continue
		}
		r := domain.Repo{
			Ref: domain.RepoRef{
				Provider: domain.ProviderGitHub,
				Host:     c.server.Host,
				Account:  c.account.Login,
				FullPath: n.NameWithOwner,
			},
			Name:        n.Name,
			Description: n.Description,
			URL:         n.URL,
			Private:     n.IsPrivate,
			Archived:    n.IsArchived,
		}
		if n.DefaultBranchRef != nil {
			r.DefaultBranch = n.DefaultBranchRef.Name
		}
		out = append(out, r)
	}
	return out, nil
}

// GeneratedPatterns implements provider.Client. It asks for the default
// branch's head commit, which GitHub answers with a free 304 while it is
// unchanged, and only fetches .gitattributes again when the commit moved
// since the cached copy was read.
func (c *Client) GeneratedPatterns(ctx context.Context, repo domain.RepoRef) ([]domain.GeneratedPattern, error) {
	owner, name, err := splitPath(repo.FullPath)
	if err != nil {
		return nil, err
	}
	_, body, err := c.get(ctx, c.restURL(nil, "repos", owner, name, "commits", "HEAD"), "application/vnd.github.sha")
	switch {
	case isStatus(err, http.StatusConflict):
		// An empty repo has no commits and no .gitattributes.
		return []domain.GeneratedPattern{}, nil
	case isStatus(err, http.StatusNotFound, http.StatusGone):
		return nil, fmt.Errorf("%s: %w", repo.FullPath, provider.ErrRepoNotFound)
	case err != nil:
		return nil, fmt.Errorf("reading the default branch of %s: %w", repo.FullPath, err)
	}
	head := strings.TrimSpace(string(body))
	if ga, ok, err := c.deps.Cache.CachedGitAttributes(ctx, repo); err == nil && ok && ga.HeadSHA == head {
		return patterns(ga.Content), nil
	} else if err != nil {
		c.log.Warn("reading the cached .gitattributes failed", "repo", repo.Key(), "error", err)
	}

	content := ""
	_, body, err = c.get(ctx, c.restURL(url.Values{"ref": {head}}, "repos", owner, name, "contents", ".gitattributes"), "application/vnd.github.raw+json")
	switch {
	case isStatus(err, http.StatusNotFound):
		// No .gitattributes; cached as empty.
	case err != nil:
		return nil, fmt.Errorf("reading the .gitattributes of %s: %w", repo.FullPath, err)
	default:
		content = string(body)
	}
	if len(content) <= store.MaxGitAttributesBytes {
		if err := c.deps.Cache.SaveGitAttributes(ctx, repo, store.GitAttributes{HeadSHA: head, Content: content, FetchedAt: c.deps.Clock.Now()}); err != nil {
			c.log.Warn("caching the .gitattributes failed", "repo", repo.Key(), "error", err)
		}
	}
	return patterns(content), nil
}

func patterns(content string) []domain.GeneratedPattern {
	p := core.LinguistGenerated(content)
	if p == nil {
		p = []domain.GeneratedPattern{}
	}
	return p
}
