//go:build linux

package gh0st

import (
	"context"
	"fmt"

	"golang.org/x/sys/unix"

	"wisputer/internal/runner"
)

const (
	klogActionReadAll    = 3
	klogActionSizeBuffer = 10
	klogMaxRead          = 512 * 1024
)

// readKernelLogBuffer reads the kernel ring buffer in-process via syslog(2),
// using CAP_SYSLOG in the daemon without leaking that capability to children.
func readKernelLogBuffer(ctx context.Context, _ runner.Runner) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	size, err := unix.Klogctl(klogActionSizeBuffer, nil)
	if err != nil || size <= 0 {
		return nil, fmt.Errorf("query kernel log size: %w", err)
	}
	if size > klogMaxRead {
		size = klogMaxRead
	}
	buf := make([]byte, size)
	n, err := unix.Klogctl(klogActionReadAll, buf)
	if err != nil {
		return nil, err
	}
	if n < 0 {
		return nil, fmt.Errorf("klogctl returned %d", n)
	}
	if n > len(buf) {
		n = len(buf)
	}
	return buf[:n], nil
}
