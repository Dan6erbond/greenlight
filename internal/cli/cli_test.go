package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

func TestProblemUsesOnlyTheFirstStderrLine(t *testing.T) {
	err := &ExitError{Name: "gh auth status", Code: 1, Stdout: []byte("secret"), Stderr: "boom\nmore"}
	p := Problem(domain.ProviderGitHub, domain.SourceGitHubCLI, "gh", "auth status", err)
	if p.Kind != domain.ProblemSourceFailed || !strings.Contains(p.Message, "boom") ||
		strings.Contains(p.Message, "more") || strings.Contains(p.Message, "secret") {
		t.Fatalf("Problem() = %+v; want a failure with only stderr's first line", p)
	}
	missing := Problem(domain.ProviderGitLab, domain.SourceGitLabCLI, "glab", "config path", errors.Join(ErrCLINotFound))
	if missing.Kind != domain.ProblemSourceMissing || missing.Source != domain.SourceGitLabCLI {
		t.Fatalf("Problem() for a missing CLI = %+v", missing)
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
