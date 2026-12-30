// Package github is the built-in GitHub provider: github.com, GitHub
// Enterprise Server and GitHub Enterprise Cloud with data residency
// (*.ghe.com). Its servers and accounts come from the gh CLI.
package github

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// Provider is the GitHub provider.
type Provider struct {
	gh *GHSource
}

// New returns the GitHub provider reading the gh CLI through r.
func New(r cli.Runner, timeout time.Duration) *Provider {
	return &Provider{gh: NewGHSource(r, timeout)}
}

// Kind implements provider.Provider.
func (*Provider) Kind() domain.ProviderKind { return domain.ProviderGitHub }

// Name implements provider.Provider.
func (*Provider) Name() string { return "GitHub" }

// Capabilities implements provider.Provider: the set of github.com (see
// capabilities).
func (*Provider) Capabilities() domain.Capabilities { return capabilities("github.com") }

// capabilities is what a GitHub host can report and take. GitHub stores the
// "Viewed" ticks and lets the API set them (markFileAsViewed), resolves review threads and reports commits behind (Ref.compare). It
// reports whether the approval requirement is met (reviewDecision) to
// everyone. The required count comes from the base branch's rulesets, which
// anyone who can read the repo sees, or its classic branch protection, which
// only admins see, so a count is not promised; the client reports one per
// pull request when it can read it. Native stacks exist on github.com and GitHub Enterprise Cloud
// with data residency (*.ghe.com) only, not on GitHub Enterprise Server.
func capabilities(host string) domain.Capabilities {
	return domain.Capabilities{
		ViewedFiles:      domain.ViewedFilesNative,
		NativeStacks:     isCloud(host),
		ApprovalCount:    false,
		ApprovalVerdict:  true,
		ThreadResolution: true,
		CommitsBehind:    true,
		MarkViewed:       true,
	}
}

// isCloud reports whether host is github.com or a GitHub Enterprise Cloud
// host with data residency (*.ghe.com), as opposed to GitHub Enterprise
// Server.
func isCloud(host string) bool {
	h := strings.ToLower(host)
	return h == "github.com" || strings.HasSuffix(h, ".ghe.com")
}

// Sources implements provider.Provider.
func (p *Provider) Sources() []provider.Source { return []provider.Source{p.gh} }

// Client implements provider.Provider.
func (*Provider) Client(server domain.Server, account domain.Account, tokens provider.TokenSource, deps provider.Deps) (provider.Client, error) {
	if server.APIBaseURL == "" || server.GraphQLURL == "" {
		return nil, fmt.Errorf("the GitHub server %s has no API URLs", server.Host)
	}
	return NewClient(server, account, tokens, deps), nil
}

// GHSource discovers the hosts and logins of the gh CLI.
type GHSource struct {
	gh     cli.Tool
	tokens cli.Tokens
}

// NewGHSource returns the gh source; timeout bounds each gh call.
func NewGHSource(r cli.Runner, timeout time.Duration) *GHSource {
	return &GHSource{gh: cli.Tool{Name: "gh", Runner: r, Timeout: timeout}}
}

// Kind implements provider.Source.
func (*GHSource) Kind() domain.SourceKind { return domain.SourceGitHubCLI }

// ghStatus is the shape of `gh auth status --json hosts`.
type ghStatus struct {
	Hosts map[string][]struct {
		State  string `json:"state"`
		Active bool   `json:"active"`
		Host   string `json:"host"`
		Login  string `json:"login"`
	} `json:"hosts"`
}

// Discover lists the hosts gh is logged in to successfully, each with its
// working logins, and a problem for each login that failed or for gh itself.
func (s *GHSource) Discover(ctx context.Context) ([]domain.Server, []domain.Problem) {
	const p, src = domain.ProviderGitHub, domain.SourceGitHubCLI
	out, err := s.gh.Run(ctx, "auth", "status", "--json", "hosts")
	if err != nil {
		return nil, []domain.Problem{cli.Problem(p, src, "gh", "auth status", err)}
	}
	var st ghStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, []domain.Problem{{Kind: domain.ProblemSourceFailed,
			Message: "gh auth status printed output Greenlight could not read. Is gh up to date?"}}
	}
	var servers []domain.Server
	var problems []domain.Problem
	for _, key := range cli.SortedKeys(st.Hosts) {
		var srv *domain.Server
		for _, e := range st.Hosts[key] {
			h := cmp.Or(e.Host, key)
			switch {
			case e.State == "success" && e.Login != "":
				if srv == nil {
					srv = &domain.Server{Host: h, WebURL: "https://" + h, APIBaseURL: apiBaseURL(h),
						GraphQLURL: graphQLURL(h), Capabilities: capabilities(h)}
				}
				srv.Accounts = append(srv.Accounts, domain.Account{Host: h, Login: e.Login, Active: e.Active})
			case e.State == "timeout":
				problems = append(problems, domain.Problem{Host: h, Kind: domain.ProblemSourceFailed,
					Message: fmt.Sprintf("gh could not reach %s to check %s.", h, loginOrUnknown(e.Login))})
			default:
				problems = append(problems, domain.Problem{Host: h, Kind: domain.ProblemNotLoggedIn,
					Message: fmt.Sprintf("The login %s on %s failed. Run gh auth login --hostname %s.", loginOrUnknown(e.Login), h, h)})
			}
		}
		if srv != nil {
			servers = append(servers, *srv)
		}
	}
	if len(servers) == 0 && len(problems) == 0 {
		problems = append(problems, domain.Problem{Kind: domain.ProblemNotLoggedIn,
			Message: "gh is not logged in to any host. Run gh auth login."})
	}
	return servers, problems
}

// apiBaseURL is the REST API root of a GitHub host: api.github.com for
// github.com, api.<tenant>.ghe.com for GitHub Enterprise Cloud with data
// residency, and /api/v3 on a GitHub Enterprise Server host.
func apiBaseURL(host string) string {
	h := strings.ToLower(host)
	switch {
	case h == "github.com":
		return "https://api.github.com"
	case strings.HasSuffix(h, ".ghe.com"):
		return "https://api." + host
	default:
		return "https://" + host + "/api/v3"
	}
}

// graphQLURL is the GraphQL endpoint of a GitHub host. It is not always the
// REST root plus "/graphql": GitHub Enterprise Server serves it at /api/graphql,
// beside /api/v3.
func graphQLURL(host string) string {
	if isCloud(host) {
		return apiBaseURL(host) + "/graphql"
	}
	return "https://" + host + "/api/graphql"
}

// Token returns the account's token from `gh auth token --hostname <host>
// --user <login>`, asking gh the first time and keeping it in memory
// afterwards. Concurrent callers share one gh call.
func (s *GHSource) Token(ctx context.Context, acc domain.Account) (string, error) {
	return s.tokens.Get(ctx, acc.Key(), func(ctx context.Context) (string, error) {
		return s.gh.Token(ctx, acc.Key(), "auth", "token", "--hostname", acc.Host, "--user", acc.Login)
	})
}

// Forget implements provider.Source.
func (s *GHSource) Forget(acc domain.Account) { s.tokens.Forget(acc.Key()) }

func loginOrUnknown(login string) string { return cmp.Or(login, "(unknown login)") }
