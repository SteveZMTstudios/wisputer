//go:build !unix

package server

import "net/http"

// handleTerminalWS is unavailable on non-Unix hosts; the daemon only targets
// Linux (Cardputer Zero arm64 / Debian 13).
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "terminal is only available on Linux", http.StatusNotImplemented)
}
