//go:build !unix

package server

import (
	"errors"

	"wisputer/internal/gh0st"
)

func startVirtualDesktop(p gh0st.Paths) (int, func(), error) {
	return 0, nil, errors.New("the virtual desktop is only available on Linux")
}
