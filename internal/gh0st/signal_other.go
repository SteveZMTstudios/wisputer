//go:build !unix

package gh0st

import "errors"

func signalSIGHUP(int) error { return errors.New("SIGHUP is only supported on Unix") }
