package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"wisputer/internal/auth"
	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
	"wisputer/internal/system"
	"wisputer/web"
)

const cookieName = "wisputer_session"

// Server owns the HTTP handlers and shared read-only state collectors.
type Server struct {
	cfgMu    sync.RWMutex
	cfg      *config.Config
	cfgPath  string
	prefsMu  sync.RWMutex
	prefLang string
	P        gh0st.Paths
	Runner   runner.Runner
	Sys      *system.Collector
	Sessions *auth.Store
	Pages    map[string]*template.Template
	Icons    map[string]template.HTML
	Version  string
	web      *webRuntime

	allowed []*net.IPNet
	now     func() time.Time
	log     *slog.Logger
	termSem chan struct{}
}

// Options configures New.
type Options struct {
	Config     *config.Config
	ConfigPath string
	Paths      gh0st.Paths
	Runner     runner.Runner
	Version    string
	Now        func() time.Time
	Logger     *slog.Logger
}

// New builds a Server, creates its state directory and parses templates.
func New(o Options) (*Server, error) {
	cfg := o.Config
	if cfg == nil {
		cfg = config.Default()
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	r := o.Runner
	if r == nil {
		r = runner.OS{}
	}
	allowed, err := config.ParseCIDRs(cfg.AllowedCIDRs)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.Paths.StateDir, 0o700); err != nil {
		return nil, err
	}
	nowf := o.Now
	if nowf == nil {
		nowf = time.Now
	}
	logger := o.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	s := &Server{
		cfg: cfg, cfgPath: o.ConfigPath, P: o.Paths, Runner: r,
		Sessions: auth.NewStore(filepath.Join(o.Paths.StateDir, "sessions.json"),
			time.Duration(cfg.Session.IdleMinutes)*time.Minute, time.Duration(cfg.Session.AbsoluteHours)*time.Hour),
		Version: o.Version, allowed: allowed, now: nowf, log: logger,
		termSem: make(chan struct{}, cfg.Limits.MaxTerminalSessions),
	}
	s.Sys = &system.Collector{Runner: r, Paths: o.Paths}
	s.prefLang = s.loadPrefs()
	s.web = newWebRuntime(s, logger, filepath.Join(o.Paths.StateDir, "web.json"))
	if err := s.loadTemplates(); err != nil {
		return nil, err
	}
	return s, nil
}

// Config returns the active configuration.
func (s *Server) Config() *config.Config {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

// SetConfig replaces the configuration (tests and reloads).
func (s *Server) SetConfig(cfg *config.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	allowed, err := config.ParseCIDRs(cfg.AllowedCIDRs)
	if err != nil {
		return err
	}
	s.cfgMu.Lock()
	s.cfg = cfg
	s.allowed = allowed
	s.cfgMu.Unlock()
	s.Sessions.SetLifetimes(time.Duration(cfg.Session.IdleMinutes)*time.Minute, time.Duration(cfg.Session.AbsoluteHours)*time.Hour)
	return nil
}

// Close stops the browser listener.
func (s *Server) Close() {
	if s.web != nil {
		s.web.close()
	}
}

func (s *Server) nowTime() time.Time { return s.now() }

// Handler returns the main HTTP handler with all middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", staticHandler())

	mux.HandleFunc("GET /lang/{code}", s.handleLang)

	mux.HandleFunc("GET /{$}", s.requireAuth(s.handleDashboard))
	mux.HandleFunc("GET /dashboard/fragment", s.requireAuth(s.handleDashboardFragment))

	mux.HandleFunc("GET /apps", s.requireAuth(s.handleApps))
	mux.HandleFunc("GET /apps/{stem}", s.requireAuth(s.handleAppDetail))
	mux.HandleFunc("GET /apps/{stem}/icon", s.requireAuth(s.handleAppIcon))
	mux.HandleFunc("POST /apps/{stem}/action", s.requireAuth(s.requireCSRF(s.handleAppActionForm)))
	mux.HandleFunc("POST /apps/reload", s.requireAuth(s.requireCSRF(s.handleShellReloadForm)))

	mux.HandleFunc("GET /store", s.requireAuth(s.handleStore))
	mux.HandleFunc("GET /store/{pkg}", s.requireAuth(s.handleStoreDetail))
	mux.HandleFunc("GET /store/icon/{pkg}", s.requireAuth(s.handleStoreIcon))

	mux.HandleFunc("GET /packages", s.requireAuth(s.handlePackages))
	mux.HandleFunc("GET /packages/status/fragment", s.requireAuth(s.handlePackagesStatusFragment))

	mux.HandleFunc("GET /logs", s.requireAuth(s.handleLogs))
	mux.HandleFunc("GET /logs/fragment", s.requireAuth(s.handleLogsFragment))

	mux.HandleFunc("GET /processes", s.requireAuth(s.handleProcesses))
	mux.HandleFunc("GET /processes/fragment", s.requireAuth(s.handleProcessesFragment))
	mux.HandleFunc("POST /processes/signal", s.requireAuth(s.requireCSRF(s.handleProcessSignalForm)))

	mux.HandleFunc("GET /terminal", s.requireAuth(s.handleTerminalPage))
	mux.HandleFunc("GET /ws/terminal", s.handleTerminalWS)

	mux.HandleFunc("GET /settings", s.requireAuth(s.handleSettings))
	mux.HandleFunc("POST /settings/web/toggle", s.requireAuth(s.requireCSRF(s.handleWebToggleForm)))

	s.apiRoutes(mux, true)

	return s.securityHeaders(s.lanOnly(mux))
}

// LocalHandler exposes the JSON API for the local Unix control socket. Access
// is restricted by socket mode and SO_PEERCRED.
func (s *Server) LocalHandler() http.Handler {
	mux := http.NewServeMux()
	s.apiRoutes(mux, false)
	return mux
}

func staticHandler() http.Handler {
	sub, err := fs.Sub(web.FS, "static")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/static/")
		if strings.Contains(p, "..") {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(p, "vendor/") || strings.Contains(p, "/") {
			w.Header().Set("Cache-Control", "public, max-age=604800")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + p
		r2.URL.RawPath = ""
		files.ServeHTTP(w, r2)
	})
}

// --- middleware -------------------------------------------------------------

type ctxKey int

const ctxSession ctxKey = 1

func sessionFrom(r *http.Request) *auth.Session {
	if v, ok := r.Context().Value(ctxSession).(*auth.Session); ok {
		return v
	}
	return nil
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

func (s *Server) lanOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.Config()
		if cfg.LanOnly {
			ip := clientIP(r)
			s.cfgMu.RLock()
			ok := config.IPAllowed(ip, s.allowed)
			s.cfgMu.RUnlock()
			if !ok {
				http.Error(w, "forbidden: source address is not in allowed_cidrs (LAN/Tailscale only)\n", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// requireAuth attaches a browser session. No password is involved: access is
// gated by the bind address, lan_only CIDRs and the OS account the service
// runs as. A session provides a per-browser CSRF token.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := s.nowTime()
		var sess *auth.Session
		if c, err := r.Cookie(cookieName); err == nil {
			if rec, ok := s.Sessions.Lookup(c.Value, now); ok {
				sess = rec
			}
		}
		if sess == nil {
			ip := "unknown"
			if pip := clientIP(r); pip != nil {
				ip = pip.String()
			}
			token, rec, err := s.Sessions.Create("web", ip, r.UserAgent(), now)
			if err != nil {
				s.log.Error("create browser session", "err", err)
				s.writeError(w, r, http.StatusInternalServerError, "failed", "cannot create browser session", 0)
				return
			}
			maxAge := -1
			if h := s.Config().Session.AbsoluteHours; h > 0 {
				maxAge = h * 3600
			}
			http.SetCookie(w, &http.Cookie{
				Name: cookieName, Value: token, Path: "/", HttpOnly: true,
				SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, MaxAge: maxAge,
			})
			sess = rec
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxSession, sess)))
	}
}

// sameOrigin checks Origin / Sec-Fetch-Site for state-changing browser
// requests.
func sameOrigin(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) requireCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := sessionFrom(r)
		if sess == nil {
			s.writeError(w, r, http.StatusUnauthorized, "unauthorized", "session missing", 0)
			return
		}
		if !sameOrigin(r) {
			s.writeError(w, r, http.StatusForbidden, "bad_origin", "cross-site request refused", 0)
			return
		}
		tok := r.Header.Get("X-CSRF-Token")
		if tok == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			_ = r.ParseForm()
			tok = r.PostForm.Get("_csrf")
		}
		if err := auth.CheckCSRF(sess, tok); err != nil {
			s.writeError(w, r, http.StatusForbidden, "bad_csrf", "missing or invalid CSRF token", 0)
			return
		}
		next(w, r)
	}
}

// --- response helpers -------------------------------------------------------

type apiError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RetryIn   int    `json:"retry_in,omitempty"`
	LockedFor int    `json:"locked_for,omitempty"`
}

type apiEnvelope struct {
	OK    bool      `json:"ok"`
	Data  any       `json:"data,omitempty"`
	Error *apiError `json:"error,omitempty"`
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) writeData(w http.ResponseWriter, status int, data any) {
	s.writeJSON(w, status, apiEnvelope{OK: true, Data: data})
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, status int, code, msg string, retry int) {
	if wantsJSON(r) {
		e := &apiError{Code: code, Message: msg, RetryIn: retry}
		s.writeJSON(w, status, apiEnvelope{OK: false, Error: e})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<div class="alert alert-danger" role="alert">%s</div>`, template.HTMLEscapeString(msg))
}

func wantsJSON(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

func (s *Server) redirectFlash(w http.ResponseWriter, r *http.Request, to, tone, msg string) {
	if msg != "" {
		q := url.Values{}
		q.Set("msg", msg)
		if tone == "" {
			tone = "success"
		}
		q.Set("tone", tone)
		if strings.Contains(to, "?") {
			to += "&" + q.Encode()
		} else {
			to += "?" + q.Encode()
		}
	}
	if isHTMX(r) && r.Header.Get("X-Wisputer-JSON") == "" {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

var validTones = map[string]bool{"success": true, "warning": true, "danger": true, "info": true}

func flashFromQuery(r *http.Request) *Flash {
	msg := strings.TrimSpace(r.URL.Query().Get("msg"))
	if msg == "" {
		return nil
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	tone := r.URL.Query().Get("tone")
	if !validTones[tone] {
		tone = "info"
	}
	return &Flash{Tone: tone, Message: msg}
}

func (s *Server) TLSConfig() (*tls.Config, error) {
	cfg := s.Config()
	if !cfg.TLS.Enabled {
		return nil, nil
	}
	return config.LoadTLSReloading(cfg.TLS.Cert, cfg.TLS.Key)
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func parseIntDefault(s string, def, min, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}
