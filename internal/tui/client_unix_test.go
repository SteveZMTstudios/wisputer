//go:build unix

package tui

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestClientOverUnixSocket(t *testing.T) {
	f := &fakeDaemon{password: "pass4"}
	sock := filepath.Join(t.TempDir(), "ctl.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: f}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	c := NewClient(sock)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var sys apiSystem
	if err := c.Get(ctx, "/api/system", "en", &sys); err != nil {
		t.Fatalf("Get over unix socket: %v", err)
	}
	if sys.Hostname != "cardputer" {
		t.Errorf("hostname = %q", sys.Hostname)
	}
	// An error envelope is mapped to *APIError with code/status.
	err = c.Post(ctx, "/api/system/update/action", "en", map[string]any{"action": "install"}, nil)
	ae, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err = %T %v, want *APIError", err, err)
	}
	if ae.Status != 401 || ae.Code != "reauth_required" {
		t.Errorf("APIError = %+v", ae)
	}
	// A connection to a missing socket produces an error, not a panic.
	bad := NewClient(filepath.Join(t.TempDir(), "missing.sock"))
	if err := bad.Get(ctx, "/api/system", "en", &sys); err == nil {
		t.Error("missing socket dial unexpectedly succeeded")
	}
}
