//go:build !windows

package fsutil

import "os"

// RenameWithRetry is a plain rename outside Windows, where replacing a file
// that another process has open succeeds.
func RenameWithRetry(from, to string) error { return os.Rename(from, to) }
