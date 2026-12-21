//go:build unix

package gh0st

import "golang.org/x/sys/unix"

func signalSIGHUP(pid int) error { return unix.Kill(pid, unix.SIGHUP) }
