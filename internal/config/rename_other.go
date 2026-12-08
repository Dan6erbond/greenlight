//go:build !windows

package config

import "os"

// renameWithRetry is a plain rename outside Windows, where replacing a file
// that another process has open succeeds.
func renameWithRetry(from, to string) error { return os.Rename(from, to) }
