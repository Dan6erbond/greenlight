//go:build !windows

package cli

import "os/exec"

// hideWindow is only needed on Windows.
func hideWindow(*exec.Cmd) {}
