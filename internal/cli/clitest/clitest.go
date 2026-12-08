// Package clitest provides a fake cli.Runner for the source tests.
package clitest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
)

// Call is the fake answer to one command line.
type Call struct {
	Out []byte
	Err error
	// Delay makes the call take a while; Wait makes it block until the
	// context ends.
	Delay time.Duration
	Wait  bool
}

// Runner answers by the joined command line ("gh auth status --json hosts")
// and records each call. A command line without an answer behaves like a
// missing CLI.
type Runner struct {
	mu      sync.Mutex
	Answers map[string]Call
	calls   []string
}

// Run implements cli.Runner.
func (f *Runner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	a, ok := f.Answers[line]
	f.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%s: %w", name, cli.ErrCLINotFound)
	}
	if a.Wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if a.Delay > 0 {
		time.Sleep(a.Delay)
	}
	return a.Out, a.Err
}

// Calls returns the command lines run so far.
func (f *Runner) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// Count returns how often line was run.
func (f *Runner) Count(line string) int {
	n := 0
	for _, c := range f.Calls() {
		if c == line {
			n++
		}
	}
	return n
}

// File writes content into a temporary file and returns a Call that prints
// its path, as `glab config path` does.
func File(t testing.TB, name, content string) Call {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Call{Out: []byte(p + "\n")}
}
