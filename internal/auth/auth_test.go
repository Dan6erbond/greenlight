package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

type call struct {
	out []byte
	err error
	// delay makes the call take a while, or block until the context ends
	// when wait is set.
	delay time.Duration
	wait  bool
}

// fakeRunner answers by the joined command line and records each call. A
// command line without an answer behaves like a missing CLI.
type fakeRunner struct {
	mu      sync.Mutex
	answers map[string]call
	calls   []string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	a, ok := f.answers[line]
	f.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%s: %w", name, ErrCLINotFound)
	}
	if a.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if a.delay > 0 {
		time.Sleep(a.delay)
	}
	return a.out, a.err
}

func (f *fakeRunner) count(line string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == line {
			n++
		}
	}
	return n
}

const ghJSON = `{"hosts":{"github.com":[
 {"state":"success","active":true,"host":"github.com","login":"Work"},
 {"state":"success","active":false,"host":"github.com","login":"alice"},
 {"state":"error","active":false,"host":"github.com","login":"expired"}]}}`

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

const ghStatusCmd = "gh auth status --json hosts"
const glabPath = "glab config path"
const plainCheck = "glab auth status --hostname plain.example.com --output json"

// writeGlabConfig writes a glab config into a temporary folder and returns
// the fake `glab config path` answer pointing at it.
func writeGlabConfig(t *testing.T, content string) call {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return call{out: []byte(p + "\n")}
}

func plainOK() call {
	return call{out: []byte(`{"hosts":[{"host":"plain.example.com","state":"success","user":"dave","token_source":"config"}]}`)}
}

func TestAccountsMergesBothCLIs(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		ghStatusCmd: {out: []byte(ghJSON)},
		glabPath:    writeGlabConfig(t, glabConfigYAML),
		plainCheck:  plainOK(),
	}}
	got := NewWithRunner(r, time.Second).Accounts(context.Background())
	want := []domain.Account{
		{Provider: domain.ProviderGitHub, Host: "github.com", Login: "alice"},
		{Provider: domain.ProviderGitHub, Host: "github.com", Login: "Work", Active: true},
		{Provider: domain.ProviderGitLab, Host: "git.example.com", Login: "bob", Active: true},
		{Provider: domain.ProviderGitLab, Host: "plain.example.com", Login: "dave", Active: true},
	}
	if fmt.Sprint(got.Accounts) != fmt.Sprint(want) {
		t.Fatalf("Accounts = %+v\nwant %+v", got.Accounts, want)
	}
	wantProblems := []struct {
		provider domain.ProviderKind
		host     string
		kind     domain.AccountProblemKind
	}{
		{domain.ProviderGitHub, "github.com", domain.ProblemNotLoggedIn},       // the expired gh login
		{domain.ProviderGitLab, "gone.example.com", domain.ProblemNotLoggedIn}, // user without token
	}
	if len(got.Problems) != len(wantProblems) {
		t.Fatalf("Problems = %+v; want %d", got.Problems, len(wantProblems))
	}
	for i, w := range wantProblems {
		p := got.Problems[i]
		if p.Provider != w.provider || p.Host != w.host || p.Kind != w.kind || p.Message == "" {
			t.Errorf("Problems[%d] = %+v; want %v %s %s", i, p, w.provider, w.host, w.kind)
		}
	}
}

func TestGitLabAccountsNeedNoNetworkWhenTheConfigHasTheLogin(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		glabPath: writeGlabConfig(t, "hosts:\n  git.example.com:\n    use_keyring: true\n    user: bob\n"),
	}}
	accs, problems := NewWithRunner(r, time.Second).GitLabAccounts(context.Background())
	if len(accs) != 1 || accs[0].Login != "bob" || len(problems) != 0 {
		t.Fatalf("GitLabAccounts() = %v, %v; want bob and no problems", accs, problems)
	}
	if len(r.calls) != 1 {
		t.Fatalf("CLI calls = %v; want only glab config path", r.calls)
	}
}

func TestGitLabUnreachableHostKeepsTheOthers(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		glabPath:   writeGlabConfig(t, glabConfigYAML),
		plainCheck: {wait: true}, // never answers
	}}
	d := NewWithRunner(r, time.Second)
	d.hostTimeout = 50 * time.Millisecond
	start := time.Now()
	accs, problems := d.GitLabAccounts(context.Background())
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("the per-host check did not use its own short timeout")
	}
	if len(accs) != 1 || accs[0].Login != "bob" {
		t.Fatalf("accounts = %v; want bob despite the hanging host", accs)
	}
	var found bool
	for _, p := range problems {
		if p.Host == "plain.example.com" && p.Kind == domain.ProblemCLIFailed {
			found = true
		}
	}
	if !found {
		t.Fatalf("problems = %+v; want a CLI failure for plain.example.com", problems)
	}
}

func TestGitLabFailedHostCheckIsNotLoggedIn(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		glabPath: writeGlabConfig(t, "hosts:\n  plain.example.com:\n    token: x\n"),
		plainCheck: {err: &ExitError{Name: "glab auth status", Code: 1,
			Stdout: []byte(`{"hosts":[{"host":"plain.example.com","state":"error"}]}`)}},
	}}
	accs, problems := NewWithRunner(r, time.Second).GitLabAccounts(context.Background())
	if len(accs) != 0 || len(problems) != 1 || problems[0].Kind != domain.ProblemNotLoggedIn || problems[0].Host != "plain.example.com" {
		t.Fatalf("GitLabAccounts() = %v, %+v; want one not-logged-in problem", accs, problems)
	}
}

func TestGitLabWithoutLoginsReportsNotLoggedIn(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		glabPath: writeGlabConfig(t, "hosts:\n  gitlab.com:\n    token:\n    user:\n"),
	}}
	accs, problems := NewWithRunner(r, time.Second).GitLabAccounts(context.Background())
	if len(accs) != 0 || len(problems) != 1 || problems[0].Kind != domain.ProblemNotLoggedIn || problems[0].Host != "" {
		t.Fatalf("GitLabAccounts() = %v, %+v; want one CLI-wide not-logged-in problem", accs, problems)
	}
}

func TestGitLabBrokenConfigNeverLeaksItsContent(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		glabPath: writeGlabConfig(t, "hosts:\n  h:\n    token: secret-value\n   bad: [\n"),
	}}
	_, problems := NewWithRunner(r, time.Second).GitLabAccounts(context.Background())
	if len(problems) != 1 || problems[0].Kind != domain.ProblemCLIFailed || strings.Contains(problems[0].Message, "secret") {
		t.Fatalf("problems = %+v; want one CLI failure without the file's content", problems)
	}
}

func TestAccountsReportsMissingCLI(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{ghStatusCmd: {out: []byte(ghJSON)}}}
	got := NewWithRunner(r, time.Second).Accounts(context.Background())
	if len(got.Accounts) != 2 {
		t.Fatalf("Accounts = %v; want the two GitHub accounts", got.Accounts)
	}
	var missing bool
	for _, p := range got.Problems {
		if p.Provider == domain.ProviderGitLab && p.Kind == domain.ProblemCLINotInstalled {
			missing = true
		}
	}
	if !missing {
		t.Fatalf("Problems = %+v; want glab reported as not installed", got.Problems)
	}
}

func TestAccountsReportsFailureButKeepsOtherCLI(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		ghStatusCmd: {err: &ExitError{Name: "gh auth status", Code: 1, Stdout: []byte("not json"), Stderr: "boom\nmore"}},
		glabPath:    writeGlabConfig(t, glabConfigYAML),
		plainCheck:  plainOK(),
	}}
	got := NewWithRunner(r, time.Second).Accounts(context.Background())
	if len(got.Accounts) != 2 {
		t.Fatalf("Accounts = %v; want the two GitLab accounts", got.Accounts)
	}
	p := got.Problems[0]
	if p.Provider != domain.ProviderGitHub || p.Kind != domain.ProblemCLIFailed ||
		!strings.Contains(p.Message, "boom") || strings.Contains(p.Message, "more") || strings.Contains(p.Message, "not json") {
		t.Fatalf("Problems[0] = %+v; want a gh failure with only stderr's first line", p)
	}
}

func TestAccountsNeverReturnsNil(t *testing.T) {
	got := NewWithRunner(&fakeRunner{}, time.Second).Accounts(context.Background())
	if got.Accounts == nil || got.Problems == nil || len(got.Problems) != 2 {
		t.Fatalf("Accounts() = %#v; want empty slices and two missing-CLI problems", got)
	}
}

func TestTokenIsFetchedOnceAndTrimmed(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		"gh auth token --hostname github.com --user alice": {out: []byte("gho_fake\n")},
		"glab config get token --host git.example.com":     {out: []byte("glpat-fake\r\n")},
	}}
	d := NewWithRunner(r, time.Second)
	gh := domain.Account{Provider: domain.ProviderGitHub, Host: "github.com", Login: "alice"}
	gl := domain.Account{Provider: domain.ProviderGitLab, Host: "git.example.com", Login: "bob"}
	for range 2 {
		if tok, err := d.Token(context.Background(), gh); err != nil || tok != "gho_fake" {
			t.Fatalf("GitHub token = %q, %v", tok, err)
		}
		if tok, err := d.Token(context.Background(), gl); err != nil || tok != "glpat-fake" {
			t.Fatalf("GitLab token = %q, %v", tok, err)
		}
	}
	if len(r.calls) != 2 {
		t.Fatalf("CLI called %d times, want 2 (tokens cached): %v", len(r.calls), r.calls)
	}
	d.Forget(gh)
	if _, err := d.Token(context.Background(), gh); err != nil || len(r.calls) != 3 {
		t.Fatalf("Forget did not drop the cached token: %v, %d calls", err, len(r.calls))
	}
}

func TestConcurrentTokenRequestsShareOneCLICall(t *testing.T) {
	const line = "gh auth token --hostname github.com --user alice"
	r := &fakeRunner{answers: map[string]call{line: {out: []byte("gho_fake\n"), delay: 50 * time.Millisecond}}}
	d := NewWithRunner(r, time.Second)
	acc := domain.Account{Provider: domain.ProviderGitHub, Host: "github.com", Login: "alice"}
	var wg sync.WaitGroup
	var bad atomic.Int32
	for range 10 {
		wg.Go(func() {
			if tok, err := d.Token(context.Background(), acc); err != nil || tok != "gho_fake" {
				bad.Add(1)
			}
		})
	}
	wg.Wait()
	if bad.Load() != 0 {
		t.Fatalf("%d callers got a wrong token or an error", bad.Load())
	}
	if n := r.count(line); n != 1 {
		t.Fatalf("gh auth token ran %d times; want 1", n)
	}
}

func TestTokenCallerCancellationDoesNotFailOthers(t *testing.T) {
	const line = "gh auth token --hostname github.com --user alice"
	r := &fakeRunner{answers: map[string]call{line: {out: []byte("gho_fake"), delay: 100 * time.Millisecond}}}
	d := NewWithRunner(r, time.Second)
	acc := domain.Account{Provider: domain.ProviderGitHub, Host: "github.com", Login: "alice"}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { _, err := d.Token(ctx, acc); first <- err }()
	time.Sleep(10 * time.Millisecond)
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller got %v; want context.Canceled", err)
	}
	if tok, err := d.Token(context.Background(), acc); err != nil || tok != "gho_fake" {
		t.Fatalf("second caller got %q, %v", tok, err)
	}
	if n := r.count(line); n != 1 {
		t.Fatalf("gh auth token ran %d times; want 1", n)
	}
}

func TestTokenErrorsNeverCarryStdout(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{
		"glab config get token --host h": {err: &ExitError{Name: "glab config", Code: 1, Stdout: []byte("secret"), Stderr: "boom"}},
	}}
	_, err := NewWithRunner(r, time.Second).Token(context.Background(), domain.Account{Provider: domain.ProviderGitLab, Host: "h", Login: "x"})
	var exitErr *ExitError
	if err == nil || !errors.As(err, &exitErr) || exitErr.Stdout != nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("Token() error = %v; want an ExitError without stdout", err)
	}
}

func TestTokenRejectsEmptyOutput(t *testing.T) {
	r := &fakeRunner{answers: map[string]call{"glab config get token --host h": {out: []byte("\n")}}}
	if _, err := NewWithRunner(r, time.Second).Token(context.Background(), domain.Account{Provider: domain.ProviderGitLab, Host: "h"}); err == nil {
		t.Fatal("Token() accepted empty output")
	}
}

func TestFindExecutableInFallbackDirs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fallback folders and the executable bit only apply to macOS and Linux")
	}
	empty, withCLI := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "gh"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err) // not executable, so it must be skipped
	}
	want := filepath.Join(withCLI, "gh")
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := findExecutable("gh", []string{empty, withCLI}); !ok || got != want {
		t.Fatalf("findExecutable() = %q, %v; want %q", got, ok, want)
	}
	if _, ok := findExecutable("glab", []string{empty, withCLI}); ok {
		t.Fatal("findExecutable() found a CLI that does not exist")
	}
}
