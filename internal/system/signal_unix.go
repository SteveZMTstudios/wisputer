//go:build unix

package system

import (
	"errors"
	"syscall"
)

// SignalProcess sends sig to pid. Callers must check privileges first.
func SignalProcess(pid, sig int) error {
	if pid <= 1 {
		return errors.New("refusing to signal pid 1")
	}
	return syscall.Kill(pid, syscall.Signal(sig))
}
