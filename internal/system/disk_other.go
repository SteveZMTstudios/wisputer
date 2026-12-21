//go:build !unix

package system

import "errors"

func statfs(string) (DiskStat, error) {
	return DiskStat{}, errors.New("statfs unsupported on this platform")
}
