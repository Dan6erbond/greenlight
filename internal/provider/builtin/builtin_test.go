package builtin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/cli/clitest"
	"github.com/Dan6erbond/greenlight/internal/domain"
)

const ghJSON = `{"hosts":{"github.com":[
 {"state":"success","active":true,"host":"github.com","login":"Work"},
 {"state":"success","active":false,"host":"github.com","login":"alice"},
 {"state":"error","active":false,"host":"github.com","login":"expired"}]}}`

const glabConfigYAML = `hosts:
    gitlab.com:
        token:
        user:
    git.example.com:
        use_keyring: "true"
        user: bob
    plain.example.com:
        token: glpat-not-a-real-token
    gone.example.com:
        user: carol
`

const (
	ghStatusCmd = "gh auth status --json hosts"
	glabPath    = "glab config path"
	plainCheck  = "glab auth status --hostname plain.example.com --output json"
	ghToken     = "gh auth token --hostname github.com --user alice"
	glabToken   = "glab config get token --host git.example.com"
)

func plainOK() clitest.Call {
	return clitest.Call{Out: []byte(`{"hosts":[{"host":"plain.example.com","state":"success","user":"dave","token_source":"config"}]}`)}
}

// accounts flattens a discovery into "provider:host/login (sources)" lines.
func accounts(d domain.Discovery) []string {
	var out []string
	for _, p := range d.Providers {
		for _, s := range p.Servers {
			for _, a := range s.Accounts {
				out = append(out, fmt.Sprintf("%s:%s/%s (%v, active %v)", a.Provider, a.Host, a.Login, a.Sources, a.Active))
			}
		}
	}
	return out
}

func TestDiscoverMergesBothCLIs(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		ghStatusCmd: {Out: []byte(ghJSON)},
		glabPath:    clitest.File(t, "config.yml", glabConfigYAML),
		plainCheck:  plainOK(),
	}}
	got := NewWithRunner(r, time.Second).Discover(context.Background())
	if len(got.Providers) != 2 || got.Providers[0].Kind != domain.ProviderGitHub || got.Providers[1].Kind != domain.ProviderGitLab {
		t.Fatalf("providers = %+v; want GitHub, then GitLab", got.Providers)
	}
	want := []string{
		"github:github.com/alice ([gh], active false)",
		"github:github.com/Work ([gh], active true)",
		"gitlab:git.example.com/bob ([glab], active true)",
		"gitlab:plain.example.com/dave ([glab], active true)",
	}
	if fmt.Sprint(accounts(got)) != fmt.Sprint(want) {
		t.Fatalf("accounts = %v\nwant %v", accounts(got), want)
	}
	gh, gl := got.Providers[0], got.Providers[1]
	if !gh.Enabled || gh.Name != "GitHub" || gh.Capabilities.ViewedFiles != domain.ViewedFilesNative {
		t.Errorf("GitHub status = %+v", gh)
	}
	if gl.Capabilities.ViewedFiles != domain.ViewedFilesInferred || gl.Capabilities.NativeStacks {
		t.Errorf("GitLab capabilities = %+v", gl.Capabilities)
	}
	// The expired gh login and the glab user without a token.
	if len(gh.Problems) != 1 || gh.Problems[0].Kind != domain.ProblemNotLoggedIn || gh.Problems[0].Source != domain.SourceGitHubCLI ||
		gh.Problems[0].Provider != domain.ProviderGitHub || gh.Problems[0].Host != "github.com" {
		t.Errorf("GitHub problems = %+v", gh.Problems)
	}
	if len(gl.Problems) != 1 || gl.Problems[0].Host != "gone.example.com" || gl.Problems[0].Provider != domain.ProviderGitLab {
		t.Errorf("GitLab problems = %+v", gl.Problems)
	}
	if s := gh.Servers[0]; s.Provider != domain.ProviderGitHub || !slices.Equal(s.Sources, []domain.SourceKind{domain.SourceGitHubCLI}) ||
		s.Key() != "github:github.com" || !s.Capabilities.NativeStacks || s.GraphQLURL != "https://api.github.com/graphql" {
		t.Errorf("GitHub server = %+v", s)
	}
}

func TestDiscoverReportsMissingCLI(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{ghStatusCmd: {Out: []byte(ghJSON)}}}
	got := NewWithRunner(r, time.Second).Discover(context.Background())
	if n := len(accounts(got)); n != 2 {
		t.Fatalf("accounts = %v; want the two GitHub accounts", accounts(got))
	}
	gl := got.Providers[1]
	if len(gl.Problems) != 1 || gl.Problems[0].Kind != domain.ProblemSourceMissing {
		t.Fatalf("GitLab problems = %+v; want glab reported as not installed", gl.Problems)
	}
}

func TestDiscoverReportsFailureButKeepsOtherCLI(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		ghStatusCmd: {Err: &cli.ExitError{Name: "gh auth status", Code: 1, Stdout: []byte("not json"), Stderr: "boom\nmore"}},
		glabPath:    clitest.File(t, "config.yml", glabConfigYAML),
		plainCheck:  plainOK(),
	}}
	got := NewWithRunner(r, time.Second).Discover(context.Background())
	if n := len(accounts(got)); n != 2 {
		t.Fatalf("accounts = %v; want the two GitLab accounts", accounts(got))
	}
	p := got.Providers[0].Problems[0]
	if p.Kind != domain.ProblemSourceFailed || !strings.Contains(p.Message, "boom") || strings.Contains(p.Message, "more") || strings.Contains(p.Message, "not json") {
		t.Fatalf("GitHub problem = %+v; want a gh failure with only stderr's first line", p)
	}
}

func TestDiscoverNeverReturnsNil(t *testing.T) {
	got := NewWithRunner(&clitest.Runner{}, time.Second).Discover(context.Background())
	for _, p := range got.Providers {
		if p.Servers == nil || p.Problems == nil || len(p.Problems) != 1 {
			t.Fatalf("provider %s = %#v; want empty servers and one missing-CLI problem", p.Kind, p)
		}
	}
}

func TestDisabledProviderIsNotAsked(t *testing.T) {
	r := &clitest.Runner{Answers: map[string]clitest.Call{ghStatusCmd: {Out: []byte(ghJSON)}}}
	reg := NewWithRunner(r, time.Second)
	reg.SetEnabled(map[domain.ProviderKind]bool{domain.ProviderGitLab: false})
	got := reg.Discover(context.Background())
	gl := got.Providers[1]
	if gl.Enabled || len(gl.Servers) != 0 || len(gl.Problems) != 0 {
		t.Fatalf("disabled GitLab = %+v", gl)
	}
	if r.Count(glabPath) != 0 {
		t.Fatal("discovery ran glab although GitLab is disabled")
	}
	if _, err := reg.Token(context.Background(), domain.Account{Provider: domain.ProviderGitLab, Host: "h"}); err == nil {
		t.Fatal("Token() handed out a token of a disabled provider")
	}
}

// The accounts as a pinned repo names them: provider, host and login only.
var (
	ghAcc = domain.Account{Provider: domain.ProviderGitHub, Host: "github.com", Login: "alice"}
	glAcc = domain.Account{Provider: domain.ProviderGitLab, Host: "git.example.com", Login: "bob"}
)

// withLogins adds the discovery answers a token lookup needs: the registry
// discovers a provider before it hands out the first token of an account.
func withLogins(t *testing.T, answers map[string]clitest.Call) map[string]clitest.Call {
	answers[ghStatusCmd] = clitest.Call{Out: []byte(ghJSON)}
	answers[glabPath] = clitest.File(t, "config.yml", glabConfigYAML)
	answers[plainCheck] = plainOK()
	return answers
}

func TestTokenIsFetchedOnceAndTrimmed(t *testing.T) {
	r := &clitest.Runner{Answers: withLogins(t, map[string]clitest.Call{
		ghToken:   {Out: []byte("gho_fake\n")},
		glabToken: {Out: []byte("glpat-fake\r\n")},
	})}
	reg := NewWithRunner(r, time.Second)
	for range 2 {
		if tok, err := reg.Token(context.Background(), ghAcc); err != nil || tok != "gho_fake" {
			t.Fatalf("GitHub token = %q, %v", tok, err)
		}
		if tok, err := reg.Token(context.Background(), glAcc); err != nil || tok != "glpat-fake" {
			t.Fatalf("GitLab token = %q, %v", tok, err)
		}
	}
	if r.Count(ghToken) != 1 || r.Count(glabToken) != 1 || r.Count(ghStatusCmd) != 1 || r.Count(glabPath) != 1 {
		t.Fatalf("CLI calls = %v; want one discovery and one token call per account (tokens cached)", r.Calls())
	}
	reg.Forget(ghAcc)
	if _, err := reg.Token(context.Background(), ghAcc); err != nil || r.Count(ghToken) != 2 {
		t.Fatalf("Forget did not drop the cached token: %v, %d token calls", err, r.Count(ghToken))
	}
	if r.Count(ghStatusCmd) != 1 {
		t.Fatal("Forget must not make the registry discover again")
	}
}

func TestTokenNeedsAKnownAccount(t *testing.T) {
	acc := ghAcc
	acc.Login = "nobody"
	r := &clitest.Runner{Answers: withLogins(t, map[string]clitest.Call{})}
	if _, err := NewWithRunner(r, time.Second).Token(context.Background(), acc); err == nil {
		t.Fatal("Token() handed out a token for a login no source knows")
	}
	if r.Count("gh auth token --hostname github.com --user nobody") != 0 {
		t.Fatal("Token() asked gh for a login gh does not know")
	}
}

func TestConcurrentTokenRequestsShareOneCLICall(t *testing.T) {
	r := &clitest.Runner{Answers: withLogins(t, map[string]clitest.Call{ghToken: {Out: []byte("gho_fake\n"), Delay: 50 * time.Millisecond}})}
	reg := NewWithRunner(r, time.Second)
	var wg sync.WaitGroup
	var bad atomic.Int32
	for range 10 {
		wg.Go(func() {
			if tok, err := reg.Token(context.Background(), ghAcc); err != nil || tok != "gho_fake" {
				bad.Add(1)
			}
		})
	}
	wg.Wait()
	if bad.Load() != 0 {
		t.Fatalf("%d callers got a wrong token or an error", bad.Load())
	}
	if n := r.Count(ghToken); n != 1 {
		t.Fatalf("gh auth token ran %d times; want 1", n)
	}
}

func TestTokenCallerCancellationDoesNotFailOthers(t *testing.T) {
	r := &clitest.Runner{Answers: withLogins(t, map[string]clitest.Call{ghToken: {Out: []byte("gho_fake"), Delay: 100 * time.Millisecond}})}
	reg := NewWithRunner(r, time.Second)
	reg.Discover(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { _, err := reg.Token(ctx, ghAcc); first <- err }()
	time.Sleep(10 * time.Millisecond)
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller got %v; want context.Canceled", err)
	}
	if tok, err := reg.Token(context.Background(), ghAcc); err != nil || tok != "gho_fake" {
		t.Fatalf("second caller got %q, %v", tok, err)
	}
	if n := r.Count(ghToken); n != 1 {
		t.Fatalf("gh auth token ran %d times; want 1", n)
	}
}

func TestTokenErrorsNeverCarryStdout(t *testing.T) {
	acc := domain.Account{Provider: domain.ProviderGitLab, Host: "h", Login: "x"}
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath:                         clitest.File(t, "config.yml", hostH),
		"glab config get token --host h": {Err: &cli.ExitError{Name: "glab config", Code: 1, Stdout: []byte("secret"), Stderr: "boom"}},
	}}
	_, err := NewWithRunner(r, time.Second).Token(context.Background(), acc)
	var exitErr *cli.ExitError
	if err == nil || !errors.As(err, &exitErr) || exitErr.Stdout != nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("Token() error = %v; want an ExitError without stdout", err)
	}
}

func TestTokenRejectsEmptyOutput(t *testing.T) {
	acc := domain.Account{Provider: domain.ProviderGitLab, Host: "h", Login: "x"}
	r := &clitest.Runner{Answers: map[string]clitest.Call{
		glabPath:                         clitest.File(t, "config.yml", hostH),
		"glab config get token --host h": {Out: []byte("\n")},
	}}
	if _, err := NewWithRunner(r, time.Second).Token(context.Background(), acc); err == nil {
		t.Fatal("Token() accepted empty output")
	}
}

// hostH is a glab config with one login, x on host h.
const hostH = `hosts:
    h:
        token: x
        user: x
`
