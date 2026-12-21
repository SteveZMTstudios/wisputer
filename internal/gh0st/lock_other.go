//go:build !unix

package gh0st

import (
	"fmt"
	"os"
	"sync"
)

var fallbackMu sync.Mutex

// withFileLock on non-Unix hosts only serializes goroutines in this process;
// production always runs on Linux where lock_unix.go provides flock.
func withFileLock(path string, fn func() error) error {
	fallbackMu.Lock()
	defer fallbackMu.Unlock()
	if err := fn(); err != nil {
		return fmt.Errorf("locked update: %w", err)
	}
	return nil
}

// OwnerUID is unavailable off Unix.
func OwnerUID(fi os.FileInfo) (uid uint32, mode os.FileMode) {
	return ^uint32(0), fi.Mode().Perm()
}
