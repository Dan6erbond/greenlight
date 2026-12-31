package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	gl "gitlab.com/gitlab-org/api/client-go"

	"github.com/Dan6erbond/greenlight/internal/core"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/store"
)

// SearchRepos implements provider.Client. An empty query lists the projects
// the account is a member of, most recently active first. Otherwise it
// searches every project the account can read by name and, when the query
// contains a slash, by its group path ("group/sub/name").
func (c *Client) SearchRepos(ctx context.Context, query string) ([]domain.Repo, error) {
	query = strings.TrimSpace(query)
	opt := &gl.ListProjectsOptions{
		ListOptions: gl.ListOptions{PerPage: searchResults},
		OrderBy:     gl.Ptr("last_activity_at"),
	}
	if query == "" {
		opt.Membership = gl.Ptr(true)
	} else {
		opt.Search = gl.Ptr(query)
		if strings.Contains(query, "/") {
			opt.SearchNamespaces = gl.Ptr(true)
		}
	}
	var projects []*gl.Project
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		p, resp, err := c.api.Projects.ListProjects(opt, opts...)
		projects = p
		return resp, err
	})
	if err != nil {
		return nil, fmt.Errorf("searching projects: %w", err)
	}
	out := []domain.Repo{}
	for _, p := range projects {
		if p == nil || p.PathWithNamespace == "" {
			continue
		}
		out = append(out, domain.Repo{
			Ref: domain.RepoRef{
				Provider: domain.ProviderGitLab,
				Host:     c.server.Host,
				Account:  c.account.Login,
				FullPath: p.PathWithNamespace,
			},
			Name:          p.Name,
			Description:   p.Description,
			URL:           p.WebURL,
			DefaultBranch: p.DefaultBranch,
			Private:       p.Visibility != gl.PublicVisibility,
			Archived:      p.Archived,
		})
	}
	return out, nil
}

// GeneratedPatterns implements provider.Client. It only fetches
// .gitattributes again when the default branch moved since the cached copy
// was read. The head commit comes from the listing of the ReviewItems call
// before it, or from a small GraphQL query when there was none.
func (c *Client) GeneratedPatterns(ctx context.Context, repo domain.RepoRef) ([]domain.GeneratedPattern, error) {
	var head string
	if h, ok := c.defaultHeads.LoadAndDelete(repo.Key()); ok {
		head = h.(string)
	} else {
		var err error
		if head, err = c.defaultHead(ctx, repo); err != nil {
			return nil, err
		}
	}
	if head == "" {
		// An empty repo has no commits and no .gitattributes.
		return []domain.GeneratedPattern{}, nil
	}
	if ga, ok, err := c.deps.Cache.CachedGitAttributes(ctx, repo); err == nil && ok && ga.HeadSHA == head {
		return patterns(ga.Content), nil
	} else if err != nil {
		c.log.Warn("reading the cached .gitattributes failed", "repo", repo.Key(), "error", err)
	}

	var body []byte
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (*gl.Response, error) {
		b, resp, err := c.api.RepositoryFiles.GetRawFile(repo.FullPath, ".gitattributes", &gl.GetRawFileOptions{Ref: gl.Ptr(head)}, opts...)
		body = b
		return resp, err
	})
	content := ""
	switch {
	case notFound(err):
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

// defaultHead reads the head commit of a project's default branch; empty for
// an empty repo.
func (c *Client) defaultHead(ctx context.Context, repo domain.RepoRef) (string, error) {
	res, err := c.query(ctx, defaultHeadQuery, map[string]any{"p": repo.FullPath})
	if err != nil {
		return "", fmt.Errorf("reading the default branch of %s: %w", repo.FullPath, err)
	}
	var d struct {
		Project *struct {
			Repository *struct {
				LastCommit *struct {
					SHA string `json:"sha"`
				} `json:"lastCommit"`
			} `json:"repository"`
		} `json:"project"`
	}
	if err := json.Unmarshal(res.Data, &d); err != nil {
		return "", fmt.Errorf("reading GitLab's answer: %w", err)
	}
	if d.Project == nil {
		return "", fmt.Errorf("%s: %w", repo.FullPath, provider.ErrRepoNotFound)
	}
	if d.Project.Repository == nil || d.Project.Repository.LastCommit == nil {
		return "", nil
	}
	return d.Project.Repository.LastCommit.SHA, nil
}

func patterns(content string) []domain.GeneratedPattern {
	p := core.LinguistGenerated(content)
	if p == nil {
		p = []domain.GeneratedPattern{}
	}
	return p
}

// ViewedStates implements provider.Client without asking GitLab: the
// viewed state is inferred from the version the account last reviewed,
// and everything that moves it (a review, a comment, an approval, a push)
// changes the merge request's updatedAt, so ReviewItems already keeps it
// current. It returns the files of the cached snapshots, keyed by
// PullRequest.ID.
func (c *Client) ViewedStates(ctx context.Context, prs []domain.PRRef) (map[string][]domain.ChangedFile, error) {
	out := map[string][]domain.ChangedFile{}
	byRepo := map[string][]domain.PRRef{}
	repos := map[string]domain.RepoRef{}
	for _, p := range prs {
		r := p.Repo
		if r.Account == "" {
			r.Account = c.account.Login
		}
		k := r.Key() + "|" + strings.ToLower(r.Account)
		repos[k] = r
		byRepo[k] = append(byRepo[k], p)
	}
	for k, refs := range byRepo {
		cached, err := c.deps.Cache.CachedPullRequests(ctx, repos[k])
		if err != nil {
			return out, fmt.Errorf("reading cached merge requests: %w", err)
		}
		for _, cp := range cached {
			for _, ref := range refs {
				if (ref.ID != "" && ref.ID == cp.PullRequest.ID) || (ref.ID == "" && ref.Number == cp.PullRequest.Number) {
					out[cp.PullRequest.ID] = cp.PullRequest.Files
				}
			}
		}
	}
	return out, nil
}
