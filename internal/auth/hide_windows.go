//go:build windows

package auth

import (
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW from the Windows API.
const createNoWindow = 0x08000000

// hideWindow keeps a console CLI from flashing a terminal window, because a
// Wails app has no console of its own for the child to attach to.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
