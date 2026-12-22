//go:build linux

package gh0st

import "golang.org/x/sys/unix"

// DropAmbientCaps clears the ambient capability set after startup. The daemon
// keeps its already-effective permitted caps (for example CAP_SYSLOG for
// Klogctl), but child processes no longer inherit them across exec.
func DropAmbientCaps() error {
	return unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0)
}
