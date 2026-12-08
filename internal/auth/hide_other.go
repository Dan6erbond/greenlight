//go:build !windows

package auth

import "os/exec"

// hideWindow is only needed on Windows.
func hideWindow(*exec.Cmd) {}
