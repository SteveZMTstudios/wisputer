//go:build !unix

package server

import (
	"context"
	"errors"
)

// ServeLocal is only implemented on Unix hosts.
func (s *Server) ServeLocal(ctx context.Context) error {
	return errors.New("local control socket is only supported on Unix")
}
