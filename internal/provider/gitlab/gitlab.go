// Package gitlab is the built-in GitLab provider: gitlab.com and
// self-hosted GitLab instances. Its servers and accounts come from the glab
// CLI.
package gitlab

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

// DefaultHostTimeout bounds the per-host `glab auth status --hostname`
// check, which is only needed when glab's config has credentials for a host
// but no login name. Each host gets its own timeout, so one unreachable host
// does not cost the others.
const DefaultHostTimeout = 8 * time.Second

// Provider is the GitLab provider.
type Provider struct {
	glab            *GlabSource
	deletedFailures failureCounts
}

// New returns the GitLab provider reading the glab CLI through r.
func New(r cli.Runner, timeout time.Duration) *Provider {
	return &Provider{glab: NewGlabSource(r, timeout)}
}

// Kind implements provider.Provider.
func (*Provider) Kind() domain.ProviderKind { return domain.ProviderGitLab }

// Name implements provider.Provider.
func (*Provider) Name() string { return "GitLab" }

// Capabilities implements provider.Provider. GitLab keeps the "Viewed"
// checkboxes in the browser only, so the provider infers them from the
// version you last reviewed. It has no native stacks, reports the required
// approval count and whether the merge request is approved (approvals_left,
// which covers approval rules such as code owners), resolves discussions and
// reports commits behind (diverged commits). It reports the merge requests
// that block another one, which GitLab offers from the Premium tier on; on
// GitLab Free none has any. The set is the same for every
// server: the client does not probe the server's edition or version, and
// assumes GitLab 19.2 Enterprise Edition. On GitLab Free, which has no
// approval rules, approvalsRequired reads 0, so the requirement shows as a
// plain verdict.
func (*Provider) Capabilities() domain.Capabilities {
	return domain.Capabilities{
		ViewedFiles:      domain.ViewedFilesInferred,
		NativeStacks:     false,
		ApprovalCount:    true,
		ApprovalVerdict:  true,
		ThreadResolution: true,
		CommitsBehind:    true,
		Blockers:         true,
	}
}

// Sources implements provider.Provider.
func (p *Provider) Sources() []provider.Source { return []provider.Source{p.glab} }

// Client implements provider.Provider.
func (p *Provider) Client(server domain.Server, account domain.Account, tokens provider.TokenSource, deps provider.Deps) (provider.Client, error) {
	if server.APIBaseURL == "" {
		return nil, fmt.Errorf("the GitLab server %s has no API URL", server.Host)
	}
	c, err := NewClient(server, account, tokens, deps)
	if err != nil {
		return nil, err
	}
	c.deletedFailures = &p.deletedFailures
	return c, nil
}

// GlabSource discovers the hosts and logins of the glab CLI.
type GlabSource struct {
	glab        cli.Tool
	hostTimeout time.Duration
	tokens      cli.Tokens
}

// NewGlabSource returns the glab source. timeout bounds each glab call; the
// per-host check uses the shorter of timeout and DefaultHostTimeout.
func NewGlabSource(r cli.Runner, timeout time.Duration) *GlabSource {
	return &GlabSource{
		glab:        cli.Tool{Name: "glab", Runner: r, Timeout: timeout},
		hostTimeout: min(timeout, DefaultHostTimeout),
	}
}

// SetHostTimeout changes the per-host check's timeout, for tests.
func (s *GlabSource) SetHostTimeout(d time.Duration) { s.hostTimeout = d }

// Kind implements provider.Source.
func (*GlabSource) Kind() domain.SourceKind { return domain.SourceGitLabCLI }

// glabConfig is the part of glab's config.yml that discovery reads. Values
// are decoded loosely because glab writes some booleans as strings.
type glabConfig struct {
	Hosts map[string]map[string]any `yaml:"hosts"`
}

// glabStatus is the shape of `glab auth status --hostname <host> --output json`.
type glabStatus struct {
	Hosts []struct {
		Host  string `json:"host"`
		State string `json:"state"`
		User  string `json:"user"`
	} `json:"hosts"`
}

// Discover lists the glab hosts from glab's config file without network
// access: glab keeps one account per host, with the login under "user" and
// the token either in the file or, with use_keyring, in the OS keyring. Only
// a host with credentials but no stored login is checked with `glab auth
// status --hostname`, each with its own short timeout. Hosts without
// credentials and without a login (glab's built-in gitlab.com entry) are
// skipped.
//
// The config file is located with `glab config path`, which honours
// GLAB_CONFIG_DIR and XDG_CONFIG_HOME. glab 1.130 uses
// %LOCALAPPDATA%\glab-cli\config.yml on Windows and
// ~/.config/glab-cli/config.yml on macOS and Linux.
func (s *GlabSource) Discover(ctx context.Context) ([]domain.Server, []domain.Problem) {
	const p, src = domain.ProviderGitLab, domain.SourceGitLabCLI
	out, err := s.glab.Run(ctx, "config", "path")
	if err != nil {
		return nil, []domain.Problem{cli.Problem(p, src, "glab", "config path", err)}
	}
	path := strings.TrimSpace(string(out))
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, []domain.Problem{{Kind: domain.ProblemNotLoggedIn,
			Message: "glab has no config file yet, so it is not logged in. Run glab auth login."}}
	}
	if err != nil {
		return nil, []domain.Problem{{Kind: domain.ProblemSourceFailed,
			Message: fmt.Sprintf("Greenlight could not read glab's config file %s.", path)}}
	}
	var cfg glabConfig
	// The YAML error is not passed on: it can quote values, and the file may
	// hold tokens.
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, []domain.Problem{{Kind: domain.ProblemSourceFailed,
			Message: fmt.Sprintf("glab's config file %s is not valid YAML.", path)}}
	}

	type slot struct {
		srv     *domain.Server
		problem *domain.Problem
	}
	hosts := cli.SortedKeys(cfg.Hosts)
	slots := make([]slot, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		h := cfg.Hosts[host]
		user := yamlString(h["user"])
		hasCreds := yamlString(h["token"]) != "" || yamlBool(h["use_keyring"])
		switch {
		case !hasCreds && user == "":
			// glab's unused default entry.
		case !hasCreds:
			slots[i].problem = &domain.Problem{Host: host, Kind: domain.ProblemNotLoggedIn,
				Message: fmt.Sprintf("glab knows %s on %s but has no token for it. Run glab auth login --hostname %s.", user, host, host)}
		case user != "":
			slots[i].srv = server(host, h, user)
		default:
			wg.Go(func() {
				login, prob := s.hostLogin(ctx, host)
				if prob != nil {
					slots[i].problem = prob
					return
				}
				slots[i].srv = server(host, h, login)
			})
		}
	}
	wg.Wait()

	var servers []domain.Server
	var problems []domain.Problem
	for _, sl := range slots {
		if sl.srv != nil {
			servers = append(servers, *sl.srv)
		}
		if sl.problem != nil {
			problems = append(problems, *sl.problem)
		}
	}
	if len(servers) == 0 && len(problems) == 0 {
		problems = append(problems, domain.Problem{Kind: domain.ProblemNotLoggedIn,
			Message: "glab is not logged in to any host. Run glab auth login."})
	}
	return servers, problems
}

// server builds a server from a glab host entry. glab keeps one account
// per host, so it is the active one. The API host and protocol come from
// glab's api_host and api_protocol, which default to the host and https; the
// REST API lives under /api/v4 and GraphQL under /api/graphql of that host.
// The capabilities are left zero, so the server gets the provider's set.
func server(host string, entry map[string]any, login string) *domain.Server {
	proto := cmp.Or(strings.ToLower(yamlString(entry["api_protocol"])), "https")
	if proto != "http" {
		proto = "https"
	}
	apiRoot := proto + "://" + cmp.Or(yamlString(entry["api_host"]), host) + "/api"
	return &domain.Server{
		Host:       host,
		WebURL:     proto + "://" + host,
		APIBaseURL: apiRoot + "/v4",
		GraphQLURL: apiRoot + "/graphql",
		Accounts:   []domain.Account{{Host: host, Login: login, Active: true}},
	}
}

// hostLogin asks glab for the login of one host whose config entry has
// credentials but no user name.
func (s *GlabSource) hostLogin(ctx context.Context, host string) (string, *domain.Problem) {
	out, err := s.glab.RunWithTimeout(ctx, s.hostTimeout, "auth", "status", "--hostname", host, "--output", "json")
	if err != nil {
		prob := cli.Problem(domain.ProviderGitLab, domain.SourceGitLabCLI, "glab", "auth status", err)
		prob.Host = host
		return "", &prob
	}
	var st glabStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return "", &domain.Problem{Host: host, Kind: domain.ProblemSourceFailed,
			Message: "glab auth status printed output Greenlight could not read. Is glab up to date?"}
	}
	for _, h := range st.Hosts {
		if h.State == "success" && h.User != "" {
			return h.User, nil
		}
	}
	return "", &domain.Problem{Host: host, Kind: domain.ProblemNotLoggedIn,
		Message: fmt.Sprintf("The glab login on %s failed. Run glab auth login --hostname %s.", host, host)}
}

// Token returns the account's token from `glab config get token --host
// <host>`, which glab 1.130 answers from the OS keyring as well as from its
// config file. It asks glab the first time and keeps the token in memory
// afterwards; concurrent callers share one glab call.
func (s *GlabSource) Token(ctx context.Context, acc domain.Account) (string, error) {
	return s.tokens.Get(ctx, acc.Key(), func(ctx context.Context) (string, error) {
		return s.glab.Token(ctx, acc.Key(), "config", "get", "token", "--host", acc.Host)
	})
}

// Forget implements provider.Source.
func (s *GlabSource) Forget(acc domain.Account) { s.tokens.Forget(acc.Key()) }

// yamlString reads a scalar config value as a string; other types are empty.
func yamlString(v any) string {
	switch v := v.(type) {
	case string:
		return strings.TrimSpace(v)
	case nil:
		return ""
	case map[string]any, []any:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// yamlBool reads glab's true/false values, which it writes as strings.
func yamlBool(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}
