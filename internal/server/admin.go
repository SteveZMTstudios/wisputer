package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"wisputer/internal/config"
)

// adminAuthFile is the web-managed override for the standalone admin password.
// It lives under the daemon's state directory (0600) so the web UI can set or
// clear the admin password without editing the root-owned configuration file.
type adminAuthFile struct {
	AdminPasswordHash string `json:"admin_password_hash"`
}

func (s *Server) adminHashPath() string { return filepath.Join(s.P.StateDir, "admin.json") }

// adminHash returns the effective admin password hash: the web-managed
// override when present (even if empty, meaning "disabled"), otherwise the
// seed from /etc/wisputer/config.json.
func (s *Server) adminHash() string {
	data, err := os.ReadFile(s.adminHashPath())
	if err == nil {
		var f adminAuthFile
		if json.Unmarshal(data, &f) == nil {
			return f.AdminPasswordHash
		}
	}
	return s.Config().Auth.AdminPasswordHash
}

// setAdminHash stores (or clears, with hash=="") the web-managed admin hash.
func (s *Server) setAdminHash(hash string) error {
	data, err := json.MarshalIndent(adminAuthFile{AdminPasswordHash: hash}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return config.WriteAtomic(s.adminHashPath(), data, 0o600)
}

var errAdminPassword = errors.New("admin password policy")
