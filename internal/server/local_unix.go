//go:build unix

package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"wisputer/internal/gh0st"
)

// peerAllowed reports whether a connecting uid may use the local control
// socket: the daemon's own uid, or the device user when the daemon runs as
// root.
func peerAllowed(uid uint32, deviceUID int) bool {
	if int(uid) == os.Geteuid() {
		return true
	}
	return os.Geteuid() == 0 && int(uid) == deviceUID
}

type peerListener struct {
	net.Listener
	deviceUID int
}

func (l *peerListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uc, ok := c.(*net.UnixConn)
		if !ok {
			c.Close()
			continue
		}
		uid, err := peerUID(uc)
		if err != nil || !peerAllowed(uid, l.deviceUID) {
			c.Close()
			continue
		}
		return c, nil
	}
}

func peerUID(c *net.UnixConn) (uint32, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		cred, sockErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if sockErr != nil {
		return 0, sockErr
	}
	return cred.Uid, nil
}

// ServeLocal listens on the Unix control socket used by the TUI and serves
// the local JSON API until ctx is cancelled. Access is restricted to the
// daemon's uid (or the device user when running as root) by socket mode and
// SO_PEERCRED.
func (s *Server) ServeLocal(ctx context.Context) error {
	cfg := s.Config()
	dir := s.P.RuntimeDir
	if dir == "" {
		return errors.New("runtime dir is empty")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root := gh0st.IsRoot()
	deviceUID := -1
	if root {
		uid, err := gh0st.DeviceUID(cfg.Auth.DeviceUser)
		if err != nil {
			return fmt.Errorf("resolve device user: %w", err)
		}
		deviceUID = uid
	}
	if root {
		// The daemon is root but the TUI runs as the device user: the
		// directory must be reachable and the socket owned by that user so
		// the 0600 mode authenticates the local user.
		_ = os.Chmod(dir, 0o755)
		_ = os.Chown(dir, deviceUID, -1)
	} else {
		_ = os.Chmod(dir, 0o700)
	}
	path := s.P.SocketPath()
	// Remove a stale socket left by a previous process. If another instance
	// is alive its bind happened before this unlink in practice only if the
	// unit restarted; the flock below prevents two daemons sharing the path.
	lockPath := filepath.Join(dir, "local.lock")
	lockF, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lockF.Close()
	if err := unix.Flock(int(lockF.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errors.New("another wisputer local socket is already active")
	}
	defer unix.Flock(int(lockF.Fd()), unix.LOCK_UN)
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if root {
		_ = os.Chown(path, deviceUID, -1)
		_ = os.Chmod(path, 0o600)
	} else {
		_ = os.Chmod(path, 0o600)
	}
	defer os.Remove(path)
	pl := &peerListener{Listener: ln, deviceUID: deviceUID}
	srv := &http.Server{
		Handler:           s.LocalHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	err = srv.Serve(pl)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
