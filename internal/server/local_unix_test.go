//go:build unix

package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeLocalSocketModeAndPeer(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- env.srv.ServeLocal(ctx) }()

	sock := env.paths.SocketPath()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("local socket %s did not appear", sock)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fi, err := os.Stat(sock); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode = %o, want 600", fi.Mode().Perm())
	}
	if fi, err := os.Stat(env.paths.RuntimeDir); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o700 {
		t.Errorf("runtime dir mode = %o, want 700", fi.Mode().Perm())
	}
	if fi, err := os.Stat(filepath.Join(env.paths.RuntimeDir, "local.lock")); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("local.lock mode = %o, want 600", fi.Mode().Perm())
	}

	// The socket speaks the JSON API without cookies/CSRF.
	hc := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", sock)
		},
	}, Timeout: 5 * time.Second}
	resp, err := hc.Get("http://wisputer.local/api/system")
	if err != nil {
		cancel()
		t.Fatalf("GET over socket: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("GET /api/system status = %d body=%s", resp.StatusCode, body)
	}
	var envlp struct {
		OK   bool            `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envlp); err != nil || !envlp.OK {
		t.Errorf("socket envelope = %s (%v)", body, err)
	}
	// A cookie-authenticated page route is not exposed on the local socket.
	resp, err = hc.Get("http://wisputer.local/login")
	if err != nil {
		cancel()
		t.Fatalf("GET /login over socket: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("local socket served /login: %d", resp.StatusCode)
	}

	// A POST needs no CSRF token.
	resp, err = hc.Post("http://wisputer.local/api/apps/zerodesk/action", "application/json",
		strings.NewReader(`{"action":"folder","value":"FromTUI"}`))
	if err != nil {
		cancel()
		t.Fatalf("POST over socket: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("POST action over socket = %d body=%s", resp.StatusCode, body)
	}
	if d := env.readDotted(env.paths.Config); d["gh0st.app.zerodesk_desktop.folder"] != "FromTUI" {
		t.Errorf("local action not applied: %#v", d["gh0st.app.zerodesk_desktop.folder"])
	}

	// Cancelling the context stops the listener and removes the socket.
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("ServeLocal returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeLocal did not stop")
	}
	if _, err := os.Lstat(sock); !os.IsNotExist(err) {
		t.Errorf("socket not cleaned up: %v", err)
	}

	// A second server cannot take over the socket while it is in the same
	// path (the flock is released on exit, so a fresh ServeLocal works).
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- env.srv.ServeLocal(ctx2) }()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel2()
	select {
	case <-done2:
	case <-time.After(3 * time.Second):
		t.Fatal("second ServeLocal did not stop")
	}
}

func TestPeerAllowedRules(t *testing.T) {
	me := uint32(os.Geteuid())
	if !peerAllowed(me, 1000) {
		t.Error("own uid rejected")
	}
	if os.Geteuid() != 0 && peerAllowed(me+1, 1000) {
		t.Error("other uid accepted while non-root")
	}
	if os.Geteuid() == 0 && !peerAllowed(1000, 1000) {
		t.Error("root daemon should accept the device user")
	}
}
