// Package cli runs the command line tools that the built-in sources read
// (gh, glab): without a console window, with timeouts, and without ever
// putting a token into an error, a log or a problem. It also holds the token
// cache the sources share.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// DefaultTimeout bounds every CLI call that has no shorter timeout of its
// own. gh's status checks each login over the network, so it needs more than
// a local lookup.
const DefaultTimeout = 20 * time.Second

// Tool runs one CLI.
type Tool struct {
	// Name is the executable, for example "gh".
	Name    string
	Runner  Runner
	Timeout time.Duration
}

// Run runs the tool with its own timeout.
func (t Tool) Run(ctx context.Context, args ...string) ([]byte, error) {
	return t.RunWithTimeout(ctx, t.Timeout, args...)
}

// RunWithTimeout runs the tool with the given timeout. gh and glab exit
// non-zero when any one host has a problem but still print the status JSON
// for all hosts, so a non-zero exit with JSON on stdout counts as success for
// status commands.
func (t Tool) RunWithTimeout(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := t.Runner.Run(ctx, t.Name, args...)
	var exitErr *ExitError
	if errors.As(err, &exitErr) && slices.Contains(args, "status") && json.Valid(exitErr.Stdout) {
		return exitErr.Stdout, nil
	}
	return out, err
}

// Token runs a command that prints a token and returns the trimmed token.
// The error never carries the command's stdout, which may hold the token.
func (t Tool) Token(ctx context.Context, what string, args ...string) (string, error) {
	out, err := t.Run(ctx, args...)
	if err != nil {
		var exitErr *ExitError
		if errors.As(err, &exitErr) {
			exitErr.Stdout = nil // never keep a possible token around in an error
		}
		return "", fmt.Errorf("getting the token for %s: %w", what, err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", fmt.Errorf("getting the token for %s: %s returned no token", what, t.Name)
	}
	return tok, nil
}

// Problem turns a failed CLI call into a discovery problem. Its message is
// built from the exit code and the first line of stderr only, never from
// stdout.
func Problem(p domain.ProviderKind, src domain.SourceKind, cli, subcommand string, err error) domain.Problem {
	if errors.Is(err, ErrCLINotFound) {
		return domain.Problem{Provider: p, Source: src, Kind: domain.ProblemSourceMissing,
			Message: fmt.Sprintf("%s is not installed or not on the PATH.", cli)}
	}
	msg := fmt.Sprintf("%s %s failed", cli, subcommand)
	var exitErr *ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		msg += ": it did not answer in time"
	case errors.Is(err, context.Canceled):
		msg += ": the request was cancelled"
	case errors.As(err, &exitErr):
		msg += fmt.Sprintf(" with exit code %d", exitErr.Code)
		if line := FirstLine(exitErr.Stderr); line != "" {
			msg += ": " + line
		}
	}
	return domain.Problem{Provider: p, Source: src, Kind: domain.ProblemSourceFailed, Message: msg + "."}
}

// FirstLine returns s's first non-empty line, cut to a readable length.
func FirstLine(s string) string {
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

// Tokens caches tokens in memory, by account key. Concurrent callers that
// miss the cache for the same account share one fetch. It is safe for
// concurrent use; the zero value is ready to use.
type Tokens struct {
	mu     sync.Mutex
	tokens map[string]string
	flight singleflight.Group
}

// Get returns the cached token for key, or calls fetch once for all
// concurrent callers and caches its result. The shared fetch must not fail
// for everyone because the first caller gave up, so it runs without the
// caller's cancellation (the fetch applies its own timeout) and each caller
// waits on its own context.
func (t *Tokens) Get(ctx context.Context, key string, fetch func(context.Context) (string, error)) (string, error) {
	t.mu.Lock()
	tok, ok := t.tokens[key]
	t.mu.Unlock()
	if ok {
		return tok, nil
	}
	ch := t.flight.DoChan(key, func() (any, error) {
		tok, err := fetch(context.WithoutCancel(ctx))
		if err != nil {
			return "", err
		}
		t.mu.Lock()
		if t.tokens == nil {
			t.tokens = map[string]string{}
		}
		t.tokens[key] = tok
		t.mu.Unlock()
		return tok, nil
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

// Forget drops a cached token, for example after the API rejected it.
func (t *Tokens) Forget(key string) {
	t.mu.Lock()
	delete(t.tokens, key)
	t.mu.Unlock()
}

// SortedKeys returns m's keys in order.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
