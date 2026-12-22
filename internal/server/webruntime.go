package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/i18n"
)

// WebStatus reports whether the browser-facing server is enabled and actually
// listening. The local Unix socket and TUI stay available when the web server
// is off, so the panel can be switched off and back on from the device.
type WebStatus struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Listen  string `json:"listen"`
	Scheme  string `json:"scheme"`
	TLS     bool   `json:"tls"`
	Error   string `json:"error,omitempty"`
}

type webStateFile struct {
	Enabled *bool `json:"enabled"`
}

// webRuntime owns the browser listener. It can start, stop or reload the
// listener without stopping the daemon or the local control socket.
type webRuntime struct {
	s         *Server
	log       *slog.Logger
	statePath string

	mu       sync.Mutex
	enabled  bool
	running  bool
	listen   string
	scheme   string
	lastErr  string
	ln       net.Listener
	httpSrv  *http.Server
	started  bool
	stateErr string
}

func newWebRuntime(s *Server, log *slog.Logger, statePath string) *webRuntime {
	rt := &webRuntime{s: s, log: log, statePath: statePath, enabled: true}
	if data, err := os.ReadFile(statePath); err == nil {
		var st webStateFile
		if json.Unmarshal(data, &st) == nil && st.Enabled != nil {
			rt.enabled = *st.Enabled
		}
	}
	return rt
}

func (rt *webRuntime) schemeLocked() string {
	if rt.s.Config().TLS.Enabled {
		return "https"
	}
	return "http"
}

func (rt *webRuntime) status() WebStatus {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	cfg := rt.s.Config()
	st := WebStatus{
		Enabled: rt.enabled,
		Running: rt.running,
		Listen:  cfg.Listen,
		Scheme:  rt.schemeLocked(),
		TLS:     cfg.TLS.Enabled,
		Error:   rt.lastErr,
	}
	if rt.running && rt.listen != "" {
		st.Listen = rt.listen
	}
	if rt.running && rt.scheme != "" {
		st.Scheme = rt.scheme
	}
	if st.Error == "" {
		st.Error = rt.stateErr
	}
	return st
}

func (rt *webRuntime) saveState(enabled bool) error {
	if rt.statePath == "" {
		return nil
	}
	data, err := json.Marshal(webStateFile{Enabled: &enabled})
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(rt.statePath), 0o700); err != nil {
		return err
	}
	if err := config.WriteAtomic(rt.statePath, data, 0o600); err != nil {
		return fmt.Errorf("save web state: %w", err)
	}
	return nil
}

// setEnabled persists the desired state, then starts or stops the listener.
func (rt *webRuntime) setEnabled(enabled bool) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if err := rt.saveState(enabled); err != nil {
		return err
	}
	rt.enabled = enabled
	rt.stateErr = ""
	if !enabled {
		rt.stopLocked(400 * time.Millisecond)
		rt.log.Info("web panel disabled")
		return nil
	}
	if rt.running {
		return nil
	}
	if err := rt.startLocked(); err != nil {
		rt.log.Error("web panel start failed", "err", err)
		return err
	}
	return nil
}

// startLocked starts the browser listener. The caller holds rt.mu.
func (rt *webRuntime) startLocked() error {
	cfg := rt.s.Config()
	scheme := "http"
	if cfg.TLS.Enabled {
		scheme = "https"
		if cfg.TLS.Tailscale {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			_, err := config.EnsureTailscaleCert(ctx, cfg.TLS.Cert, cfg.TLS.Key, "", cfg.TLS.MinValidity(), false, time.Now())
			cancel()
			if err != nil {
				rt.lastErr = "tailscale certificate: " + err.Error()
				return fmt.Errorf("tailscale certificate: %w", err)
			}
		}
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		rt.lastErr = err.Error()
		return fmt.Errorf("listen %s: %w", cfg.Listen, err)
	}
	if cfg.TLS.Enabled {
		tc, err := config.LoadTLSReloading(cfg.TLS.Cert, cfg.TLS.Key)
		if err != nil {
			_ = ln.Close()
			rt.lastErr = err.Error()
			return fmt.Errorf("load TLS certificate: %w", err)
		}
		ln = tls.NewListener(ln, tc)
	}
	httpSrv := &http.Server{
		Handler:           rt.s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	rt.ln = ln
	rt.httpSrv = httpSrv
	rt.running = true
	rt.lastErr = ""
	rt.listen = ln.Addr().String()
	rt.scheme = scheme
	rt.log.Info("web panel listening", "addr", rt.listen, "scheme", scheme)
	go func(srv *http.Server, l net.Listener) {
		err := srv.Serve(l)
		rt.mu.Lock()
		if rt.httpSrv == srv {
			rt.running = false
			rt.ln = nil
			rt.httpSrv = nil
			if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				rt.lastErr = err.Error()
			}
		}
		rt.mu.Unlock()
	}(httpSrv, ln)
	return nil
}

// stopLocked stops accepting new connections at once and shuts the HTTP
// server down after delay so a response written by the toggling request can
// finish. The caller holds rt.mu.
func (rt *webRuntime) stopLocked(delay time.Duration) {
	if !rt.running {
		return
	}
	ln, srv := rt.ln, rt.httpSrv
	rt.running = false
	rt.ln = nil
	rt.httpSrv = nil
	rt.lastErr = ""
	if ln != nil {
		_ = ln.Close()
	}
	if srv == nil {
		return
	}
	go func() {
		if delay > 0 {
			time.Sleep(delay)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = srv.Close()
	}()
}

// start begins listening when the persisted state is enabled and arranges for
// the listener to stop when ctx is cancelled.
func (rt *webRuntime) start(ctx context.Context) {
	rt.mu.Lock()
	if rt.started {
		rt.mu.Unlock()
		return
	}
	rt.started = true
	if rt.enabled {
		if err := rt.startLocked(); err != nil {
			rt.log.Error("web panel not started; local TUI remains available", "err", err)
		}
	} else {
		rt.log.Info("web panel is disabled; local TUI remains available")
	}
	rt.mu.Unlock()
	go func() {
		<-ctx.Done()
		rt.mu.Lock()
		rt.stopLocked(0)
		rt.mu.Unlock()
	}()
}

func (rt *webRuntime) close() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.stopLocked(0)
}

// StartWeb starts the browser listener according to the persisted web state
// and stops it when ctx is cancelled. Failures are reported in WebStatus and
// logged; the daemon and local control socket keep running.
func (s *Server) StartWeb(ctx context.Context) { s.web.start(ctx) }

// WebStatus returns the current web panel state.
func (s *Server) WebStatus() WebStatus { return s.web.status() }

// SetWebEnabled persists the switch and starts or stops the browser listener.
func (s *Server) SetWebEnabled(enabled bool) error { return s.web.setEnabled(enabled) }

type webToggleReq struct {
	Enabled *bool `json:"enabled"`
}

func (s *Server) apiWeb(w http.ResponseWriter, r *http.Request) {
	s.writeData(w, http.StatusOK, s.WebStatus())
}

func (s *Server) apiWebToggle(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body webToggleReq
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.Enabled == nil {
		s.writeError(w, r, http.StatusBadRequest, "bad_request", tr.T("缺少 enabled 字段", "Missing enabled field"), 0)
		return
	}
	if err := s.SetWebEnabled(*body.Enabled); err != nil {
		s.writeError(w, r, http.StatusConflict, "web_start_failed", tr.T("Web 面板启动失败: ", "Failed to start the web panel: ")+err.Error(), 0)
		return
	}
	msg := tr.T("Web 面板已开启", "Web panel turned on")
	if !*body.Enabled {
		msg = tr.T("Web 面板已关闭；使用 TUI 或 wisputer web on 重新开启", "Web panel turned off; use the TUI or wisputer web on to enable it again")
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg, "web": s.WebStatus()})
}

func webOffPageHTML(tr i18n.Translator, listen string) string {
	title := tr.T("Web 面板已关闭", "Web panel turned off")
	body := tr.T("浏览器访问已经停止，本地 socket 与 TUI 继续运行。在设备上打开 Wisputer TUI 的“关于”页按 7，或用 SSH 运行 <code>wisputer web on</code> 重新开启。", "Browser access has stopped; the local socket and TUI keep running. Press 7 on the About page of the Wisputer TUI on the device, or run <code>wisputer web on</code> over SSH to enable it again.")
	note := tr.T("已保存的监听地址：", "Saved listen address: ")
	return "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>" +
		title + " · wisputer</title><style>body{font-family:system-ui,sans-serif;background:#f6f8fb;color:#182433;margin:0;display:flex;min-height:100vh;align-items:center;justify-content:center}.box{max-width:34rem;margin:1.5rem;padding:2rem;border-radius:8px;background:#fff;box-shadow:0 1px 3px rgba(0,0,0,.12)}h1{font-size:1.35rem;margin-top:0}p{line-height:1.6;color:#425466}code{background:#eef2f7;padding:.1rem .3rem;border-radius:4px}</style></head><body><div class=\"box\"><h1>" +
		title + "</h1><p>" + body + "</p><p>" + note + "<code>" + html.EscapeString(listen) + "</code></p></div></body></html>"
}

func (s *Server) handleWebToggleForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	on, err := parseOnOff(formField(r, "enabled"))
	if err != nil {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("需要一个开关值", "A switch value is required"))
		return
	}
	listen := s.web.status().Listen
	if err := s.SetWebEnabled(on); err != nil {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("Web 面板启动失败: ", "Failed to start the web panel: ")+err.Error())
		return
	}
	if !on {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, webOffPageHTML(tr, listen))
		return
	}
	s.redirectFlash(w, r, "/settings", "success", tr.T("Web 面板已开启。", "The web panel is on."))
}
