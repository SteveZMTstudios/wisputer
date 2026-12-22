//go:build !unix

package server

import "errors"

func diskSpace(path string) (total, free, avail uint64, err error) {
	return 0, 0, 0, errors.New("disk space is available only on Unix hosts")
}
