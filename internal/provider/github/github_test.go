package github

import (
	"context"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli/clitest"
	"github.com/Dan6erbond/greenlight/internal/domain"
)

const ghStatusCmd = "gh auth status --json hosts"

func TestDiscoverGroupsLoginsPerHost(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{ghStatusCmd: {Out: []byte(`{"hosts":{
 "github.com":[
  {"state":"success","active":true,"host":"github.com","login":"Work"},
  {"state":"success","active":false,"host":"github.com","login":"alice"}],
 "ghe.example.com":[
  {"state":"success","active":true,"host":"ghe.example.com","login":"bob"}],
 "acme.ghe.com":[
  {"state":"timeout","active":true,"host":"acme.ghe.com","login":"carol"}]}}`)}}}
	servers, problems := NewGHSource(r, time.Second).Discover(context.Background())
	if len(servers) != 2 {
		t.Fatalf("servers = %+v; want github.com and ghe.example.com", servers)
	}
	byHost := map[string]domain.Server{}
	for _, s := range servers {
		byHost[s.Host] = s
	}
	if s := byHost["github.com"]; s.APIBaseURL != "https://api.github.com" || s.WebURL != "https://github.com" || len(s.Accounts) != 2 {
		t.Errorf("github.com = %+v", s)
	}
	if s := byHost["ghe.example.com"]; s.APIBaseURL != "https://ghe.example.com/api/v3" || len(s.Accounts) != 1 {
		t.Errorf("ghe.example.com = %+v", s)
	}
	if len(problems) != 1 || problems[0].Host != "acme.ghe.com" || problems[0].Kind != domain.ProblemSourceFailed {
		t.Errorf("problems = %+v; want the timed-out host", problems)
	}
}

func TestAPIBaseURL(t *testing.T) {
	for host, want := range map[string]string{
		"github.com":      "https://api.github.com",
		"GitHub.com":      "https://api.github.com",
		"acme.ghe.com":    "https://api.acme.ghe.com",
		"git.example.com": "https://git.example.com/api/v3",
	} {
		if got := apiBaseURL(host); got != want {
			t.Errorf("apiBaseURL(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestDiscoverWithoutLogins(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{ghStatusCmd: {Out: []byte(`{"hosts":{}}`)}}}
	servers, problems := NewGHSource(r, time.Second).Discover(context.Background())
	if len(servers) != 0 || len(problems) != 1 || problems[0].Kind != domain.ProblemNotLoggedIn {
		t.Fatalf("Discover() = %+v, %+v", servers, problems)
	}
}

func TestGraphQLURL(t *testing.T) {
	for host, want := range map[string]string{
		"github.com":      "https://api.github.com/graphql",
		"acme.ghe.com":    "https://api.acme.ghe.com/graphql",
		"Acme.GHE.com":    "https://api.Acme.GHE.com/graphql",
		"git.example.com": "https://git.example.com/api/graphql",
	} {
		if got := graphQLURL(host); got != want {
			t.Errorf("graphQLURL(%q) = %q, want %q", host, got, want)
		}
	}
}

// Native stacks exist on github.com and *.ghe.com only, not on GitHub
// Enterprise Server; the rest of the set is the same everywhere.
func TestCapabilitiesPerHost(t *testing.T) {
	for host, stacks := range map[string]bool{
		"github.com":      true,
		"acme.ghe.com":    true,
		"git.example.com": false,
		"ghe.com.example": false,
	} {
		c := capabilities(host)
		if c.NativeStacks != stacks || !c.ThreadResolution || !c.ApprovalVerdict || c.ViewedFiles != domain.ViewedFilesNative {
			t.Errorf("capabilities(%q) = %+v; want native stacks %v", host, c, stacks)
		}
	}
	if (&Provider{}).Capabilities() != capabilities("github.com") {
		t.Error("the provider's default set must be github.com's")
	}
}

func TestDiscoveredServersCarryURLsAndCapabilities(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{ghStatusCmd: {Out: []byte(`{"hosts":{
 "github.com":[{"state":"success","active":true,"host":"github.com","login":"a"}],
 "ghe.example.com":[{"state":"success","active":true,"host":"ghe.example.com","login":"b"}]}}`)}}}
	servers, _ := NewGHSource(r, time.Second).Discover(context.Background())
	byHost := map[string]domain.Server{}
	for _, s := range servers {
		byHost[s.Host] = s
	}
	if s := byHost["github.com"]; s.GraphQLURL != "https://api.github.com/graphql" || !s.Capabilities.NativeStacks {
		t.Errorf("github.com = %+v", s)
	}
	if s := byHost["ghe.example.com"]; s.GraphQLURL != "https://ghe.example.com/api/graphql" || s.Capabilities.NativeStacks || !s.Capabilities.ThreadResolution {
		t.Errorf("ghe.example.com = %+v", s)
	}
}
