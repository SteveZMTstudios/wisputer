//go:build !unix

package system

import "errors"

func statfs(string) (DiskStat, error) {
	return DiskStat{}, errors.New("statfs unsupported on this platform")
}

// Statfs exposes the platform statfs implementation to other packages.
func Statfs(path string) (DiskStat, error) { return statfs(path) }
