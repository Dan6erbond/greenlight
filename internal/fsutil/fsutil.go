// Package fsutil holds small file helpers the standard library lacks.
//
// It is hand-written on purpose: github.com/natefinch/atomic writes a file
// atomically but does not retry a replace that Windows refuses while another
// process briefly holds the target open, and github.com/google/renameio does
// not support Windows at all. The retry is the part Greenlight needs.
package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes data to a temporary file next to path, flushes it to
// disk and renames it over path, so a crash or a full disk never leaves a
// half-written file. On Windows the rename is retried a few times while
// another process (an editor, a virus scanner, a file indexer or sync client)
// briefly holds path open.
func WriteFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := RenameWithRetry(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
