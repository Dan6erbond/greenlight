package gitlab

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/cli/clitest"
	"github.com/Dan6erbond/greenlight/internal/domain"
)

const (
	glabPath   = "glab config path"
	plainCheck = "glab auth status --hostname plain.example.com --output json"
)

func TestDiscoverNeedsNoNetworkWhenTheConfigHasTheLogin(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath: clitest.File(t, "config.yml", "hosts:\n  git.example.com:\n    use_keyring: true\n    user: bob\n    api_host: api.example.com\n"),
	}}
	servers, problems := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(servers) != 1 || len(problems) != 0 {
		t.Fatalf("Discover() = %+v, %+v; want one server and no problems", servers, problems)
	}
	s := servers[0]
	if s.Host != "git.example.com" || s.WebURL != "https://git.example.com" || s.APIBaseURL != "https://api.example.com/api/v4" ||
		len(s.Accounts) != 1 || s.Accounts[0].Login != "bob" || !s.Accounts[0].Active {
		t.Fatalf("server = %+v", s)
	}
	if calls := r.Calls(); len(calls) != 1 {
		t.Fatalf("CLI calls = %v; want only glab config path", calls)
	}
}

func TestDiscoverUsesTheAPIProtocol(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath: clitest.File(t, "config.yml", "hosts:\n  local.test:\n    token: x\n    user: bob\n    api_protocol: http\n"),
	}}
	servers, _ := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(servers) != 1 || servers[0].APIBaseURL != "http://local.test/api/v4" || servers[0].WebURL != "http://local.test" {
		t.Fatalf("servers = %+v", servers)
	}
}

// glabConfigYAML mirrors glab 1.130's config.yml: the built-in gitlab.com
// entry without credentials, a keyring login with a user, a plaintext token
// without a user, and a user whose token is gone.
const glabConfigYAML = `git_protocol: ssh
host: git.example.com
hosts:
    gitlab.com:
        api_protocol: https
        api_host: gitlab.com
        token:
        user:
        use_keyring:
        custom_headers: []
    git.example.com:
        use_keyring: "true"
        api_host: git.example.com
        user: bob
    plain.example.com:
        token: glpat-not-a-real-token
    gone.example.com:
        user: carol
`

func TestUnreachableHostKeepsTheOthers(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath:   clitest.File(t, "config.yml", glabConfigYAML),
		plainCheck: {Wait: true}, // never answers
	}}
	s := NewGlabSource(r, time.Second)
	s.SetHostTimeout(50 * time.Millisecond)
	start := time.Now()
	servers, problems := s.Discover(context.Background())
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("the per-host check did not use its own short timeout")
	}
	if len(servers) != 1 || servers[0].Accounts[0].Login != "bob" {
		t.Fatalf("servers = %+v; want bob's despite the hanging host", servers)
	}
	var found bool
	for _, p := range problems {
		if p.Host == "plain.example.com" && p.Kind == domain.ProblemSourceFailed {
			found = true
		}
	}
	if !found {
		t.Fatalf("problems = %+v; want a failure for plain.example.com", problems)
	}
}

func TestFailedHostCheckIsNotLoggedIn(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath: clitest.File(t, "config.yml", "hosts:\n  plain.example.com:\n    token: x\n"),
		plainCheck: {Err: &cli.ExitError{Name: "glab auth status", Code: 1,
			Stdout: []byte(`{"hosts":[{"host":"plain.example.com","state":"error"}]}`)}},
	}}
	servers, problems := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(servers) != 0 || len(problems) != 1 || problems[0].Kind != domain.ProblemNotLoggedIn || problems[0].Host != "plain.example.com" {
		t.Fatalf("Discover() = %v, %+v; want one not-logged-in problem", servers, problems)
	}
}

func TestWithoutLoginsReportsNotLoggedIn(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath: clitest.File(t, "config.yml", "hosts:\n  gitlab.com:\n    token:\n    user:\n"),
	}}
	servers, problems := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(servers) != 0 || len(problems) != 1 || problems[0].Kind != domain.ProblemNotLoggedIn || problems[0].Host != "" {
		t.Fatalf("Discover() = %v, %+v; want one source-wide not-logged-in problem", servers, problems)
	}
}

func TestBrokenConfigNeverLeaksItsContent(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath: clitest.File(t, "config.yml", "hosts:\n  h:\n    token: secret-value\n   bad: [\n"),
	}}
	_, problems := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(problems) != 1 || problems[0].Kind != domain.ProblemSourceFailed || strings.Contains(problems[0].Message, "secret") {
		t.Fatalf("problems = %+v; want one failure without the file's content", problems)
	}
}

func TestMissingConfigFileIsNotLoggedIn(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{glabPath: {Out: []byte(t.TempDir() + "/missing.yml")}}}
	_, problems := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(problems) != 1 || problems[0].Kind != domain.ProblemNotLoggedIn {
		t.Fatalf("problems = %+v", problems)
	}
}

// glab's api_host can name another host than the web host, for example an
// API behind a separate name; the REST and GraphQL endpoints follow it, the
// web URL and the account's host do not.
func TestAPIHostDiffersFromHost(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath: clitest.File(t, "config.yml", "hosts:\n  gitlab.example.com:\n    token: x\n    user: bob\n    api_host: gitlab-api.internal.example.com:8443\n"),
	}}
	servers, problems := NewGlabSource(r, time.Second).Discover(context.Background())
	if len(servers) != 1 || len(problems) != 0 {
		t.Fatalf("Discover() = %+v, %+v", servers, problems)
	}
	s := servers[0]
	if s.Host != "gitlab.example.com" || s.WebURL != "https://gitlab.example.com" ||
		s.APIBaseURL != "https://gitlab-api.internal.example.com:8443/api/v4" ||
		s.GraphQLURL != "https://gitlab-api.internal.example.com:8443/api/graphql" ||
		s.Accounts[0].Host != "gitlab.example.com" {
		t.Fatalf("server = %+v", s)
	}
	if s.Capabilities != (domain.Capabilities{}) {
		t.Errorf("capabilities = %+v; want zero, so the registry applies the provider's set", s.Capabilities)
	}
}

func TestGraphQLURLWithoutAPIHost(t *testing.T) {
	s := server("gitlab.com", map[string]any{}, "bob")
	if s.APIBaseURL != "https://gitlab.com/api/v4" || s.GraphQLURL != "https://gitlab.com/api/graphql" {
		t.Errorf("server = %+v", s)
	}
	s = server("local.test", map[string]any{"api_protocol": "http"}, "bob")
	if s.GraphQLURL != "http://local.test/api/graphql" {
		t.Errorf("server = %+v", s)
	}
}
