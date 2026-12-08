// Package auth discovers the accounts the gh and glab CLIs are logged in to
// and fetches their tokens on demand. Tokens are kept in memory only and are
// never logged or put into error messages or problems.
package auth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sync/singleflight"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// DefaultTimeout bounds every CLI call except the per-host glab check. gh's
// status checks each login over the network, so it needs more than a local
// lookup.
const DefaultTimeout = 20 * time.Second

// DefaultHostTimeout bounds the per-host `glab auth status --hostname` check,
// which is only needed when glab's config has credentials for a host but no
// login name. Each host gets its own timeout, so one unreachable host does
// not cost the others.
const DefaultHostTimeout = 8 * time.Second

// Discoverer lists accounts and hands out tokens. It is safe for concurrent use.
type Discoverer struct {
	run         Runner
	timeout     time.Duration
	hostTimeout time.Duration

	mu     sync.Mutex
	tokens map[string]string // by domain.Account.Key()
	flight singleflight.Group
}

// New returns a Discoverer that runs the real CLIs.
func New() *Discoverer { return NewWithRunner(ExecRunner{}, DefaultTimeout) }

// NewWithRunner lets tests replace the CLIs. The per-host glab check uses the
// shorter of timeout and DefaultHostTimeout.
func NewWithRunner(r Runner, timeout time.Duration) *Discoverer {
	return &Discoverer{
		run:         r,
		timeout:     timeout,
		hostTimeout: min(timeout, DefaultHostTimeout),
		tokens:      map[string]string{},
	}
}

// Accounts lists every usable account gh and glab know, GitHub first, sorted
// by host and login, together with the problems that kept other accounts
// from being listed: a CLI that is missing or failed, or a host whose login
// failed. One CLI's problems never hide the other CLI's accounts.
func (d *Discoverer) Accounts(ctx context.Context) domain.AccountDiscovery {
	type result struct {
		accs     []domain.Account
		problems []domain.AccountProblem
	}
	var gh, gl result
	var wg sync.WaitGroup
	wg.Go(func() { gh.accs, gh.problems = d.GitHubAccounts(ctx) })
	wg.Go(func() { gl.accs, gl.problems = d.GitLabAccounts(ctx) })
	wg.Wait()

	accs := slices.Concat(gh.accs, gl.accs)
	slices.SortStableFunc(accs, func(a, b domain.Account) int {
		return cmp.Or(
			cmp.Compare(a.Provider, b.Provider),
			cmp.Compare(strings.ToLower(a.Host), strings.ToLower(b.Host)),
			cmp.Compare(strings.ToLower(a.Login), strings.ToLower(b.Login)),
		)
	})
	problems := slices.Concat(gh.problems, gl.problems)
	if accs == nil {
		accs = []domain.Account{}
	}
	if problems == nil {
		problems = []domain.AccountProblem{}
	}
	return domain.AccountDiscovery{Accounts: accs, Problems: problems}
}

// ghStatus is the shape of `gh auth status --json hosts`.
type ghStatus struct {
	Hosts map[string][]struct {
		State  string `json:"state"`
		Active bool   `json:"active"`
		Host   string `json:"host"`
		Login  string `json:"login"`
	} `json:"hosts"`
}

// GitHubAccounts lists the gh accounts that are logged in successfully, and
// a problem for each login that failed or for gh itself.
func (d *Discoverer) GitHubAccounts(ctx context.Context) ([]domain.Account, []domain.AccountProblem) {
	const p = domain.ProviderGitHub
	out, err := d.runCLI(ctx, d.timeout, "gh", "auth", "status", "--json", "hosts")
	if err != nil {
		return nil, []domain.AccountProblem{cliProblem(p, "gh", "auth status", err)}
	}
	var st ghStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, []domain.AccountProblem{{Provider: p, Kind: domain.ProblemCLIFailed,
			Message: "gh auth status printed output Greenlight could not read. Is gh up to date?"}}
	}
	var accs []domain.Account
	var problems []domain.AccountProblem
	for _, host := range sortedKeys(st.Hosts) {
		for _, e := range st.Hosts[host] {
			h := cmp.Or(e.Host, host)
			switch {
			case e.State == "success" && e.Login != "":
				accs = append(accs, domain.Account{Provider: p, Host: h, Login: e.Login, Active: e.Active})
			case e.State == "timeout":
				problems = append(problems, domain.AccountProblem{Provider: p, Host: h, Kind: domain.ProblemCLIFailed,
					Message: fmt.Sprintf("gh could not reach %s to check %s.", h, loginOrUnknown(e.Login))})
			default:
				problems = append(problems, domain.AccountProblem{Provider: p, Host: h, Kind: domain.ProblemNotLoggedIn,
					Message: fmt.Sprintf("The login %s on %s failed. Run gh auth login --hostname %s.", loginOrUnknown(e.Login), h, h)})
			}
		}
	}
	if len(accs) == 0 && len(problems) == 0 {
		problems = append(problems, domain.AccountProblem{Provider: p, Kind: domain.ProblemNotLoggedIn,
			Message: "gh is not logged in to any host. Run gh auth login."})
	}
	return accs, problems
}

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

// GitLabAccounts lists the glab accounts from glab's config file without
// network access: glab keeps one account per host, with the login under
// "user" and the token either in the file or, with use_keyring, in the OS
// keyring. Only a host with credentials but no stored login is checked with
// `glab auth status --hostname`, each with its own short timeout. Hosts
// without credentials and without a login (glab's built-in gitlab.com entry)
// are skipped.
//
// The config file is located with `glab config path`, which honours
// GLAB_CONFIG_DIR and XDG_CONFIG_HOME. glab 1.130 uses
// %LOCALAPPDATA%\glab-cli\config.yml on Windows and
// ~/.config/glab-cli/config.yml on macOS and Linux.
func (d *Discoverer) GitLabAccounts(ctx context.Context) ([]domain.Account, []domain.AccountProblem) {
	const p = domain.ProviderGitLab
	out, err := d.runCLI(ctx, d.timeout, "glab", "config", "path")
	if err != nil {
		return nil, []domain.AccountProblem{cliProblem(p, "glab", "config path", err)}
	}
	path := strings.TrimSpace(string(out))
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, []domain.AccountProblem{{Provider: p, Kind: domain.ProblemNotLoggedIn,
			Message: "glab has no config file yet, so it is not logged in. Run glab auth login."}}
	}
	if err != nil {
		return nil, []domain.AccountProblem{{Provider: p, Kind: domain.ProblemCLIFailed,
			Message: fmt.Sprintf("Greenlight could not read glab's config file %s.", path)}}
	}
	var cfg glabConfig
	// The YAML error is not passed on: it can quote values, and the file may
	// hold tokens.
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, []domain.AccountProblem{{Provider: p, Kind: domain.ProblemCLIFailed,
			Message: fmt.Sprintf("glab's config file %s is not valid YAML.", path)}}
	}

	type slot struct {
		acc     *domain.Account
		problem *domain.AccountProblem
	}
	hosts := sortedKeys(cfg.Hosts)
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
			slots[i].problem = &domain.AccountProblem{Provider: p, Host: host, Kind: domain.ProblemNotLoggedIn,
				Message: fmt.Sprintf("glab knows %s on %s but has no token for it. Run glab auth login --hostname %s.", user, host, host)}
		case user != "":
			slots[i].acc = &domain.Account{Provider: p, Host: host, Login: user, Active: true}
		default:
			wg.Go(func() { slots[i].acc, slots[i].problem = d.glabHostLogin(ctx, host) })
		}
	}
	wg.Wait()

	var accs []domain.Account
	var problems []domain.AccountProblem
	for _, s := range slots {
		if s.acc != nil {
			accs = append(accs, *s.acc)
		}
		if s.problem != nil {
			problems = append(problems, *s.problem)
		}
	}
	if len(accs) == 0 && len(problems) == 0 {
		problems = append(problems, domain.AccountProblem{Provider: p, Kind: domain.ProblemNotLoggedIn,
			Message: "glab is not logged in to any host. Run glab auth login."})
	}
	return accs, problems
}

// glabHostLogin asks glab for the login of one host whose config entry has
// credentials but no user name.
func (d *Discoverer) glabHostLogin(ctx context.Context, host string) (*domain.Account, *domain.AccountProblem) {
	const p = domain.ProviderGitLab
	out, err := d.runCLI(ctx, d.hostTimeout, "glab", "auth", "status", "--hostname", host, "--output", "json")
	if err != nil {
		prob := cliProblem(p, "glab", "auth status", err)
		prob.Host = host
		return nil, &prob
	}
	var st glabStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, &domain.AccountProblem{Provider: p, Host: host, Kind: domain.ProblemCLIFailed,
			Message: "glab auth status printed output Greenlight could not read. Is glab up to date?"}
	}
	for _, h := range st.Hosts {
		if h.State == "success" && h.User != "" {
			return &domain.Account{Provider: p, Host: host, Login: h.User, Active: true}, nil
		}
	}
	return nil, &domain.AccountProblem{Provider: p, Host: host, Kind: domain.ProblemNotLoggedIn,
		Message: fmt.Sprintf("The glab login on %s failed. Run glab auth login --hostname %s.", host, host)}
}

// Token returns the account's token, asking the CLI the first time and
// keeping it in memory afterwards. Concurrent callers that miss the cache
// for the same account share one CLI call.
//
//   - GitHub: `gh auth token --hostname <host> --user <login>`.
//   - GitLab: `glab config get token --host <host>`, which glab 1.130 answers
//     from the OS keyring as well as from its config file.
func (d *Discoverer) Token(ctx context.Context, acc domain.Account) (string, error) {
	key := acc.Key()
	d.mu.Lock()
	tok, ok := d.tokens[key]
	d.mu.Unlock()
	if ok {
		return tok, nil
	}
	// The shared call must not fail for everyone because the first caller
	// gave up, so it runs without the caller's cancellation (runCLI still
	// applies the timeout) and each caller waits on its own context.
	ch := d.flight.DoChan(key, func() (any, error) {
		return d.fetchToken(context.WithoutCancel(ctx), acc)
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return "", res.Err
		}
		return res.Val.(string), nil
	case <-ctx.Done():
		return "", fmt.Errorf("getting the token for %s: %w", key, ctx.Err())
	}
}

func (d *Discoverer) fetchToken(ctx context.Context, acc domain.Account) (string, error) {
	key := acc.Key()
	var out []byte
	var err error
	switch acc.Provider {
	case domain.ProviderGitHub:
		out, err = d.runCLI(ctx, d.timeout, "gh", "auth", "token", "--hostname", acc.Host, "--user", acc.Login)
	case domain.ProviderGitLab:
		out, err = d.runCLI(ctx, d.timeout, "glab", "config", "get", "token", "--host", acc.Host)
	default:
		return "", fmt.Errorf("unknown provider %q", acc.Provider)
	}
	if err != nil {
		var exitErr *ExitError
		if errors.As(err, &exitErr) {
			exitErr.Stdout = nil // never keep a possible token around in an error
		}
		return "", fmt.Errorf("getting the token for %s: %w", key, err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", fmt.Errorf("getting the token for %s: the CLI returned no token", key)
	}
	d.mu.Lock()
	d.tokens[key] = tok
	d.mu.Unlock()
	return tok, nil
}

// Forget drops a cached token, for example after the API rejected it.
func (d *Discoverer) Forget(acc domain.Account) {
	d.mu.Lock()
	delete(d.tokens, acc.Key())
	d.mu.Unlock()
}

// runCLI runs a CLI with a timeout. gh and glab exit non-zero when any one
// host has a problem but still print the status JSON for all hosts, so a
// non-zero exit with JSON on stdout counts as success for status commands.
func (d *Discoverer) runCLI(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := d.run.Run(ctx, name, args...)
	var exitErr *ExitError
	if errors.As(err, &exitErr) && slices.Contains(args, "status") && json.Valid(exitErr.Stdout) {
		return exitErr.Stdout, nil
	}
	return out, err
}

// cliProblem turns a failed CLI call into a problem. Its message is built
// from the exit code and the first line of stderr only, never from stdout.
func cliProblem(p domain.ProviderKind, cli, subcommand string, err error) domain.AccountProblem {
	if errors.Is(err, ErrCLINotFound) {
		return domain.AccountProblem{Provider: p, Kind: domain.ProblemCLINotInstalled,
			Message: fmt.Sprintf("%s is not installed or not on the PATH.", cli)}
	}
	msg := fmt.Sprintf("%s %s failed", cli, subcommand)
	var exitErr *ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		msg += ": it did not answer in time"
	case errors.As(err, &exitErr):
		msg += fmt.Sprintf(" with exit code %d", exitErr.Code)
		if line := firstLine(exitErr.Stderr); line != "" {
			msg += ": " + line
		}
	}
	return domain.AccountProblem{Provider: p, Kind: domain.ProblemCLIFailed, Message: msg + "."}
}

// firstLine returns s's first non-empty line, cut to a readable length.
func firstLine(s string) string {
	for line := range strings.Lines(s) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > 200 {
			line = string(r[:200]) + "…"
		}
		return strings.TrimRight(line, ".")
	}
	return ""
}

func loginOrUnknown(login string) string { return cmp.Or(login, "(unknown login)") }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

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
