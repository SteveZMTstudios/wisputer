//go:build !unix

package system

import "errors"

// SignalProcess is unavailable on non-Unix hosts.
func SignalProcess(pid, sig int) error {
	return errors.New("signals are not supported on this platform")
}
