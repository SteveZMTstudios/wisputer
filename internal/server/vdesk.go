package server

import (
	"context"
	"encoding/json"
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
	waitCh   chan struct{}
	idle     *time.Timer
}

func newVdeskManager(p gh0st.Paths) *vdeskManager {
	return &vdeskManager{paths: p}
}

func (m *vdeskManager) acquire(ctx context.Context) (int, error) {
	for {
		m.mu.Lock()
		if m.idle != nil {
			m.idle.Stop()
			m.idle = nil
		}
		if m.stopFn != nil {
			m.clients++
			port := m.port
			m.mu.Unlock()
			return port, nil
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

		port, stop, err := startVirtualDesktop(m.paths)

		m.mu.Lock()
		m.starting = false
		if err == nil {
			m.port = port
			m.stopFn = stop
		}
		close(ch)
		m.mu.Unlock()
		if err != nil {
			return 0, err
		}
	}
}

func (m *vdeskManager) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients > 0 {
		m.clients--
	}
	if m.clients == 0 && m.stopFn != nil {
		if m.idle != nil {
			m.idle.Stop()
		}
		m.idle = time.AfterFunc(90*time.Second, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.clients == 0 && m.stopFn != nil {
				m.stopFn()
				m.stopFn = nil
				m.port = 0
			}
		})
	}
}

func (m *vdeskManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	if m.stopFn != nil {
		m.stopFn()
		m.stopFn = nil
		m.port = 0
	}
}

type vdeskPageData struct {
	Embedded bool
}

func (s *Server) handleDesktopPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	s.renderPage(w, r, http.StatusOK, "desktop.html", tr.T("桌面", "Desktop"), "desktop", nil)
}

func (s *Server) handleVdeskPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	s.renderPage(w, r, http.StatusOK, "virtual_desktop.html", tr.T("虚拟桌面", "Virtual desktop"), "vdesk", vdeskPageData{})
}

func (s *Server) handleVdeskWS(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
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
	if !sameOrigin(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.Close(websocket.StatusNormalClosure, "bye")
	ws.SetReadLimit(16 << 20)

	readCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	_, data, err := ws.Read(readCtx)
	cancel()
	if err != nil {
		return
	}
	var first struct {
		Type      string `json:"type"`
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(data, &first); err != nil || first.Type != "open" {
		_ = ws.Close(websocket.StatusPolicyViolation, "expected open message")
		return
	}
	if err := auth.CheckCSRF(sess, first.CSRFToken); err != nil {
		_ = ws.Close(websocket.StatusPolicyViolation, "bad csrf token")
		return
	}

	ctx := r.Context()
	port, err := s.vdesk.acquire(ctx)
	if err != nil {
		_ = s.sendWSJSON(ctx, ws, wsServerMsg{Type: "error", Message: tr.T("虚拟桌面启动失败：", "Failed to start the virtual desktop: ") + err.Error()})
		return
	}
	defer s.vdesk.release()

	var d net.Dialer
	d.Timeout = 5 * time.Second
	conn, err := d.DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		_ = s.sendWSJSON(ctx, ws, wsServerMsg{Type: "error", Message: tr.T("虚拟桌面连接失败：", "Cannot connect to the virtual desktop: ") + err.Error()})
		return
	}
	defer conn.Close()
	_ = s.sendWSJSON(ctx, ws, wsServerMsg{Type: "ready"})

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64*1024)
		for {
			n, rerr := conn.Read(buf)
			if n > 0 {
				wctx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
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
		typ, msg, rerr := ws.Read(ctx)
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
	_ = ws.Close(websocket.StatusNormalClosure, "bye")
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
}
