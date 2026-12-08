// Package builtin wires Greenlight's built-in providers into a registry:
// GitHub first, then GitLab.
package builtin

import (
	"time"

	"github.com/Dan6erbond/greenlight/internal/cli"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/Dan6erbond/greenlight/internal/provider/github"
	"github.com/Dan6erbond/greenlight/internal/provider/gitlab"
)

// New returns a registry of the built-in providers reading the real CLIs.
func New() *provider.Registry { return NewWithRunner(cli.ExecRunner{}, cli.DefaultTimeout) }

// NewWithRunner lets tests replace the CLIs.
func NewWithRunner(r cli.Runner, timeout time.Duration) *provider.Registry {
	reg, err := provider.NewRegistry(github.New(r, timeout), gitlab.New(r, timeout))
	if err != nil {
		// The built-in providers have fixed, distinct kinds.
		panic(err)
	}
	return reg
}
