package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Runner runs a CLI and returns its standard output. Tests replace it.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ErrCLINotFound means the CLI is not installed or not on PATH.
var ErrCLINotFound = errors.New("CLI not found")

// ExitError is a CLI that ran but exited with a non-zero code. Stdout is kept
// because gh and glab print valid status JSON even when one host fails.
type ExitError struct {
	Name   string
	Code   int
	Stdout []byte
	Stderr string
}

func (e *ExitError) Error() string {
	msg := fmt.Sprintf("%s exited with code %d", e.Name, e.Code)
	if e.Stderr != "" {
		msg += ": " + e.Stderr
	}
	return msg
}

// waitDelay bounds how long Run waits for the CLI's output pipes to close
// after the process exited or was killed. Without it, a grandchild that
// inherited the pipes (a credential helper, a keyring daemon) would keep Run
// waiting long after the timeout.
const waitDelay = 2 * time.Second

// ExecRunner runs real processes without opening a console window.
type ExecRunner struct{}

// Run implements Runner. The returned error never contains stdout, which may
// hold a token for the token commands.
func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	path, err := lookPath(name)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = waitDelay
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s %s: %w", name, firstArgs(args), ctx.Err())
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil, &ExitError{
			Name:   name + " " + firstArgs(args),
			Code:   exitErr.ExitCode(),
			Stdout: stdout.Bytes(),
			Stderr: strings.TrimSpace(stderr.String()),
		}
	}
	if err != nil {
		return nil, fmt.Errorf("running %s: %w", name, err)
	}
	return stdout.Bytes(), nil
}

// lookPath finds a CLI on PATH and, on macOS and Linux, also in the usual
// install folders. A desktop app started from the Dock or a desktop launcher
// does not inherit the shell's PATH, so Homebrew's and pipx-style folders are
// often missing from it.
func lookPath(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	if runtime.GOOS != "windows" {
		if p, ok := findExecutable(name, fallbackDirs()); ok {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: %w", name, ErrCLINotFound)
}

// fallbackDirs are searched after PATH on macOS and Linux.
func fallbackDirs() []string {
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}

// findExecutable returns the first regular, executable file called name in
// dirs.
func findExecutable(name string, dirs []string) (string, bool) {
	for _, dir := range dirs {
		p := filepath.Join(dir, name)
		info, err := os.Stat(p)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}

// firstArgs names the subcommand for error messages, without flag values.
func firstArgs(args []string) string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		out = append(out, a)
	}
	return strings.Join(out, " ")
}
