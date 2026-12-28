package server

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"wisputer/internal/auth"
	"wisputer/internal/gh0st"
)

// vdeskManager runs a headless sway + wayvnc session on demand and stops it
// after the last browser disconnects and the idle timeout passes.
type vdeskManager struct {
	mu       sync.Mutex
	paths    gh0st.Paths
	port     int
	stopFn   func()
	clients  int
	starting bool
	stopping bool
	stopCh   chan struct{}
	closed   bool
	waitCh   chan struct{}
	idle     *time.Timer
}

func newVdeskManager(p gh0st.Paths) *vdeskManager {
	return &vdeskManager{paths: p}
}

func (m *vdeskManager) acquire(ctx context.Context) (int, error) {
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return 0, context.Canceled
		}
		if m.idle != nil {
			m.idle.Stop()
			m.idle = nil
		}
		if m.stopping {
			ch := m.stopCh
			m.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		if m.stopFn != nil {
			port := m.port
			m.clients++
			m.mu.Unlock()
			// stopFn is only a liveness hint. Probe the loopback port so a
			// crashed wayvnc/sway does not serve repeated 502s for 90 seconds.
			if portOpen(port) {
				return port, nil
			}
			m.mu.Lock()
			if m.clients > 0 {
				m.clients--
			}
			var fn func()
			if m.stopFn != nil && m.port == port {
				fn = m.stopFn
				m.stopFn = nil
				m.port = 0
				m.stopping = true
				m.stopCh = make(chan struct{})
			}
			m.mu.Unlock()
			if fn != nil {
				fn()
				m.finishStopping()
			}
			continue
		}
		if m.starting {
			ch := m.waitCh
			m.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		m.starting = true
		m.waitCh = make(chan struct{})
		ch := m.waitCh
		m.mu.Unlock()

		port, stop, err := startVirtualDesktop(ctx, m.paths)

		m.mu.Lock()
		m.starting = false
		closed := m.closed
		if err == nil && !closed {
			m.port = port
			m.stopFn = stop
		}
		close(ch)
		m.mu.Unlock()
		if stop != nil && (err != nil || closed) {
			stop()
		}
		if closed {
			return 0, context.Canceled
		}
		if err != nil {
			return 0, err
		}
	}
}

func (m *vdeskManager) release() {
	m.mu.Lock()
	if m.clients > 0 {
		m.clients--
	}
	if m.clients == 0 && m.stopFn != nil {
		if m.idle != nil {
			m.idle.Stop()
		}
		m.idle = time.AfterFunc(90*time.Second, func() {
			m.mu.Lock()
			var fn func()
			if m.clients == 0 && m.stopFn != nil {
				fn = m.stopFn
				m.stopFn = nil
				m.port = 0
				m.stopping = true
				m.stopCh = make(chan struct{})
			}
			m.mu.Unlock()
			if fn != nil {
				fn()
				m.finishStopping()
			}
		})
	}
	m.mu.Unlock()
}

func (m *vdeskManager) finishStopping() {
	m.mu.Lock()
	if m.stopping {
		m.stopping = false
		if m.stopCh != nil {
			close(m.stopCh)
			m.stopCh = nil
		}
	}
	m.mu.Unlock()
}

func portOpen(port int) bool {
	if port <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (m *vdeskManager) Close() {
	m.mu.Lock()
	m.closed = true
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	stop := m.stopFn
	m.stopFn = nil
	m.port = 0
	m.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *Server) handleDesktopPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	s.renderPage(w, r, http.StatusOK, "desktop.html", tr.T("桌面", "Desktop"), "desktop", nil)
}

func (s *Server) handleVdeskPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	s.renderPage(w, r, http.StatusOK, "virtual_desktop.html", tr.T("虚拟桌面", "Virtual desktop"), "vdesk", nil)
}

func (s *Server) handleVdeskWS(w http.ResponseWriter, r *http.Request) {
	var sess *auth.Session
	if c, err := r.Cookie(cookieName); err == nil {
		if rec, ok := s.Sessions.Lookup(c.Value, s.nowTime()); ok {
			sess = rec
		}
	}
	if sess == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !s.sameOrigin(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	if err := auth.CheckCSRF(sess, r.URL.Query().Get("csrf")); err != nil {
		http.Error(w, "bad csrf token", http.StatusForbidden)
		return
	}
	ctx := r.Context()
	port, err := s.vdesk.acquire(ctx)
	if err != nil {
		s.log.Warn("virtual desktop unavailable", "err", err)
		http.Error(w, "virtual desktop unavailable", http.StatusServiceUnavailable)
		return
	}
	defer s.vdesk.release()

	var d net.Dialer
	d.Timeout = 5 * time.Second
	conn, err := d.DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		http.Error(w, "virtual desktop connection failed", http.StatusBadGateway)
		return
	}
	defer conn.Close()

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, Subprotocols: []string{"binary"}})
	if err != nil {
		return
	}
	defer ws.Close(websocket.StatusNormalClosure, "bye")
	ws.SetReadLimit(16 << 20)

	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		buf := make([]byte, 64*1024)
		for {
			n, rerr := conn.Read(buf)
			if n > 0 {
				wctx, wcancel := context.WithTimeout(watchCtx, 10*time.Second)
				werr := ws.Write(wctx, websocket.MessageBinary, buf[:n])
				wcancel()
				if werr != nil {
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	for {
		typ, msg, rerr := ws.Read(watchCtx)
		if rerr != nil {
			break
		}
		if typ != websocket.MessageBinary {
			continue
		}
		if _, werr := conn.Write(msg); werr != nil {
			break
		}
	}
	cancel()
	_ = conn.Close()
	<-done
}
