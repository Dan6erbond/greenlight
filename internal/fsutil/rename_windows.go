//go:build windows

package fsutil

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// Windows error codes a rename returns while another process (an editor, a
// virus scanner, a file indexer or sync client) briefly holds the target open.
const (
	errorAccessDenied     syscall.Errno = 5
	errorSharingViolation syscall.Errno = 32
)

const (
	renameAttempts = 5
	renamePause    = 50 * time.Millisecond
)

// RenameWithRetry renames from to to, replacing to. When the target is
// briefly locked it retries a few times with a short pause, and gives up with
// the last error otherwise.
func RenameWithRetry(from, to string) error {
	var err error
	for attempt := range renameAttempts {
		if attempt > 0 {
			time.Sleep(renamePause)
		}
		err = os.Rename(from, to)
		if err == nil || !(errors.Is(err, errorAccessDenied) || errors.Is(err, errorSharingViolation)) {
			return err
		}
	}
	return err
}
