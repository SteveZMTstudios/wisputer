//go:build unix

package gh0st

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// withFileLock takes an exclusive flock on path while fn runs. If the lock is
// held by another process it waits up to 5 seconds (Gh0st's LOCK_WAIT_MS),
// then proceeds without the lock, mirroring gh0st_core::config::Lock's
// best-effort behaviour.
func withFileLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fn()
	}
	defer f.Close()
	deadline := time.Now().Add(5 * time.Second)
	locked := false
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			locked = true
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if locked {
		defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
	}
	if err := fn(); err != nil {
		return fmt.Errorf("locked update: %w", err)
	}
	return nil
}

// OwnerUID returns the file owner uid and permission bits. os.FileInfo.Sys()
// on Unix returns *syscall.Stat_t (not *unix.Stat_t), so assert that type.
func OwnerUID(fi os.FileInfo) (uid uint32, mode os.FileMode) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Uid, fi.Mode().Perm()
	}
	return ^uint32(0), fi.Mode().Perm()
}
