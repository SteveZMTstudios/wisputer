//go:build !linux

package gh0st

// DropAmbientCaps is a no-op outside Linux.
func DropAmbientCaps() error { return nil }
