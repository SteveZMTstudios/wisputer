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
	"sync/atomic"
	"time"

	"wisputer/internal/auth"
	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
	"wisputer/internal/system"
	"wisputer/web"
)

const cookieName = "wisputer_session"

// Server owns all HTTP handlers and the shared services behind them.
type Server struct {
	cfgMu       sync.RWMutex
	cfg         *config.Config
	cfgPath     string
	prefsMu     sync.RWMutex
	prefLang    string
	P           gh0st.Paths
	Runner      runner.Runner
	Helper      gh0st.Helper
	Sudoer      gh0st.Sudoer
	Sys         *system.Collector
	Sessions    *auth.Store
	LoginLim    *auth.Limiter
	PrivLim     *auth.Limiter
	Pairs       *auth.Pairing
	Passkeys    *auth.PasskeyStore
	webauthn    *webauthnManager
	WebAuthnLim *auth.WindowLimiter
	Jobs        *JobManager
	Uploads     *UploadStore
	Pages       map[string]*template.Template
	Icons       map[string]template.HTML
	Version     string
	web         *webRuntime
	vdesk       *vdeskManager
	cam         webcamManager
	find        findController
	apt         aptCacheState
	termActive  atomic.Int32

	// fileRoots overrides the probed home/volume/system roots in tests.
	fileRoots []allowedRoot

	allowed        []*net.IPNet
	trustedProxies []*net.IPNet
	now            func() time.Time
	log            *slog.Logger
	termSem        chan struct{}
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

// New builds a Server, creates its state directories and parses templates.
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
	trusted, err := config.ParseCIDRs(cfg.TrustedProxies)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.Paths.StateDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(o.Paths.StateDir, "uploads"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(o.Paths.StateDir, "jobs"), 0o700); err != nil {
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
		Helper:      gh0st.Helper{Runner: r, P: o.Paths, User: cfg.Auth.DeviceUser},
		Sudoer:      gh0st.Sudoer{Runner: r, P: o.Paths, User: cfg.Auth.DeviceUser},
		Sessions:    auth.NewStore(filepath.Join(o.Paths.StateDir, "sessions.json")),
		LoginLim:    auth.NewLimiter(cfg.Limits.LoginFailures, time.Duration(cfg.Limits.LoginBackoffSeconds)*time.Second, time.Duration(cfg.Limits.LoginBackoffMax)*time.Second),
		PrivLim:     auth.NewLimiter(cfg.Limits.LoginFailures, time.Duration(cfg.Limits.LoginBackoffSeconds)*time.Second, time.Duration(cfg.Limits.LoginBackoffMax)*time.Second),
		Pairs:       auth.NewPairing(),
		Passkeys:    auth.NewPasskeyStore(filepath.Join(o.Paths.StateDir, "passkeys.json")),
		webauthn:    newWebauthnManager(),
		WebAuthnLim: auth.NewWindowLimiter(20, time.Minute),
		Version:     o.Version, allowed: allowed, trustedProxies: trusted, now: nowf, log: logger,
		termSem: make(chan struct{}, cfg.Limits.MaxTerminalSessions),
	}
	s.Sys = &system.Collector{Runner: r, Paths: o.Paths}
	s.prefLang = s.loadPrefs()
	s.Jobs = NewJobManager(filepath.Join(o.Paths.StateDir, "jobs"), o.Paths.Home, logger)
	s.Uploads = NewUploadStore(filepath.Join(o.Paths.StateDir, "uploads"), cfg.Limits.MaxUploadMB)
	s.web = newWebRuntime(s, logger, filepath.Join(o.Paths.StateDir, "web.json"))
	s.vdesk = newVdeskManager(o.Paths)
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

// SetConfig replaces dynamically-read configuration fields (used by tests).
// Changing device_user or service-level limits requires a restart because
// authentication helpers and the terminal semaphore are initialized at start.
func (s *Server) SetConfig(cfg *config.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	allowed, err := config.ParseCIDRs(cfg.AllowedCIDRs)
	if err != nil {
		return err
	}
	trusted, err := config.ParseCIDRs(cfg.TrustedProxies)
	if err != nil {
		return err
	}
	s.cfgMu.Lock()
	s.cfg = cfg
	s.allowed = allowed
	s.trustedProxies = trusted
	s.cfgMu.Unlock()
	if s.Uploads != nil {
		s.Uploads.SetMaxBytes(int64(cfg.Limits.MaxUploadMB) << 20)
	}
	return nil
}

// Close waits briefly for background jobs to finish logging (they keep
// running in their own processes; this only stops job goroutines cleanly).
func (s *Server) Close() {
	if s.web != nil {
		s.web.close()
	}
	s.Jobs.Close()
	if s.vdesk != nil {
		s.vdesk.Close()
	}
}

func (s *Server) nowTime() time.Time { return s.now() }

// Handler returns the main HTTP handler with all middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", staticHandler())

	mux.HandleFunc("GET /lang/{code}", s.handleLang)
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginPost)
	mux.HandleFunc("POST /passkeys/login/options", s.handlePasskeyLoginOptions)
	mux.HandleFunc("POST /passkeys/login/verify", s.handlePasskeyLoginVerify)
	mux.HandleFunc("POST /passkeys/register/options", s.requireAuth(s.requireCSRF(s.handlePasskeyRegisterOptions)))
	mux.HandleFunc("POST /passkeys/register/verify", s.requireAuth(s.requireCSRF(s.handlePasskeyRegisterVerify)))
	mux.HandleFunc("POST /passkeys/delete", s.requireAuth(s.requireCSRF(s.handlePasskeyDelete)))
	mux.HandleFunc("POST /logout", s.requireAuth(s.requireCSRF(s.handleLogout)))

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
	mux.HandleFunc("POST /store/action", s.requireAuth(s.requireCSRF(s.handleStoreActionForm)))
	mux.HandleFunc("GET /store/status/fragment", s.requireAuth(s.handleStoreStatusFragment))

	mux.HandleFunc("GET /packages", s.requireAuth(s.handlePackages))
	mux.HandleFunc("GET /packages/info", s.requireAuth(s.handlePackageInfoModal))
	mux.HandleFunc("GET /packages/upload/modal", s.requireAuth(s.handlePackageUploadModal))
	mux.HandleFunc("GET /packages/config/modal", s.requireAuth(s.handlePackageConfigModal))
	mux.HandleFunc("POST /packages/upload", s.requireAuth(s.requireCSRF(s.handleUpload)))
	mux.HandleFunc("POST /packages/install", s.requireAuth(s.requireCSRF(s.handleInstallUpload)))
	mux.HandleFunc("POST /packages/remove", s.requireAuth(s.requireCSRF(s.handleRemovePackage)))
	mux.HandleFunc("POST /packages/install-name", s.requireAuth(s.requireCSRF(s.handlePackageInstallName)))
	mux.HandleFunc("POST /packages/apt-update", s.requireAuth(s.requireCSRF(s.handlePackageAptUpdate)))
	mux.HandleFunc("POST /packages/source-save", s.requireAuth(s.requireCSRF(s.handlePackageSourceSave)))
	mux.HandleFunc("POST /packages/uploads/{id}/discard", s.requireAuth(s.requireCSRF(s.handleDiscardUpload)))
	mux.HandleFunc("POST /system/update/action", s.requireAuth(s.requireCSRF(s.handleUpdateActionForm)))

	mux.HandleFunc("GET /logs", s.requireAuth(s.handleLogs))
	mux.HandleFunc("GET /logs/fragment", s.requireAuth(s.handleLogsFragment))

	mux.HandleFunc("GET /processes", s.requireAuth(s.handleProcesses))
	mux.HandleFunc("GET /processes/fragment", s.requireAuth(s.handleProcessesFragment))
	mux.HandleFunc("POST /processes/signal", s.requireAuth(s.requireCSRF(s.handleProcessSignalForm)))

	mux.HandleFunc("GET /services", s.requireAuth(s.handleServices))
	mux.HandleFunc("GET /services/fragment", s.requireAuth(s.handleServicesFragment))
	mux.HandleFunc("POST /services/action", s.requireAuth(s.requireCSRF(s.handleServiceActionForm)))

	mux.HandleFunc("GET /terminal", s.requireAuth(s.handleTerminalPage))
	mux.HandleFunc("GET /ws/terminal", s.handleTerminalWS)
	mux.HandleFunc("GET /desktop", s.requireAuth(s.handleDesktopPage))
	mux.HandleFunc("GET /virtual-desktop", s.requireAuth(s.handleVdeskPage))
	mux.HandleFunc("GET /ws/vdesk", s.handleVdeskWS)
	mux.HandleFunc("GET /webcam", s.requireAuth(s.handleWebcamPage))
	mux.HandleFunc("POST /webcam/token/rotate", s.requireAuth(s.requireCSRF(s.handleWebcamRotateToken)))
	mux.HandleFunc("GET /webcam/stream", s.requireAuthOrWebcamToken(s.handleWebcamStream))
	mux.HandleFunc("GET /webcam/snapshot", s.requireAuthOrWebcamToken(s.handleWebcamSnapshot))
	mux.HandleFunc("GET /api/webcam/stream", s.requireAuthOrWebcamToken(s.handleWebcamStream))
	mux.HandleFunc("GET /api/webcam/snapshot", s.requireAuthOrWebcamToken(s.handleWebcamSnapshot))
	mux.HandleFunc("GET /webcam/audio", s.requireAuthOrWebcamToken(s.handleWebcamAudio))
	mux.HandleFunc("GET /api/webcam/audio", s.requireAuthOrWebcamToken(s.handleWebcamAudio))
	mux.HandleFunc("GET /files", s.requireAuth(s.handleFiles))
	mux.HandleFunc("GET /files/download", s.requireAuth(s.handleFileDownload))
	mux.HandleFunc("GET /files/archive", s.requireAuth(s.handleFileArchive))
	mux.HandleFunc("GET /files/preview", s.requireAuth(s.handleFilePreview))
	mux.HandleFunc("POST /files/batch", s.requireAuth(s.requireCSRF(s.handleFilesBatch)))
	mux.HandleFunc("POST /files/mount", s.requireAuth(s.requireCSRF(s.handleFileMount)))
	mux.HandleFunc("POST /files/mkdir", s.requireAuth(s.requireCSRF(s.handleFilesMkdir)))
	mux.HandleFunc("POST /files/upload", s.requireAuth(s.requireCSRF(s.handleFilesUpload)))
	mux.HandleFunc("POST /files/rename", s.requireAuth(s.requireCSRF(s.handleFilesRename)))
	mux.HandleFunc("POST /files/delete", s.requireAuth(s.requireCSRF(s.handleFilesDelete)))
	mux.HandleFunc("POST /files/copy", s.requireAuth(s.requireCSRF(s.handleFilesCopy)))
	mux.HandleFunc("POST /files/move", s.requireAuth(s.requireCSRF(s.handleFilesMove)))
	mux.HandleFunc("GET /files/edit", s.requireAuth(s.handleFileEdit))
	mux.HandleFunc("POST /files/save", s.requireAuth(s.requireCSRF(s.handleFileSave)))
	mux.HandleFunc("POST /find/sound", s.requireAuth(s.requireCSRF(s.handleFindSound)))
	mux.HandleFunc("POST /find/stop", s.requireAuth(s.requireCSRF(s.handleFindStop)))
	mux.HandleFunc("GET /packages/jobs/{id}/modal", s.requireAuth(s.handlePackageJobModal))
	mux.HandleFunc("GET /packages/jobs/{id}/fragment", s.requireAuth(s.handlePackageJobFragment))

	mux.HandleFunc("GET /settings", s.requireAuth(s.handleSettings))
	mux.HandleFunc("POST /settings/web/toggle", s.requireAuth(s.requireCSRF(s.handleWebToggleForm)))
	mux.HandleFunc("POST /settings/cert/refresh", s.requireAuth(s.requireCSRF(s.handleCertRefreshForm)))
	mux.HandleFunc("POST /settings/sessions/{id}/revoke", s.requireAuth(s.requireCSRF(s.handleRevokeSession)))
	mux.HandleFunc("POST /settings/sessions/revoke-others", s.requireAuth(s.requireCSRF(s.handleRevokeOthers)))

	s.apiRoutes(mux, true)

	return s.securityHeaders(s.lanOnly(mux))
}

// LocalHandler returns a handler for the Unix control socket used by the TUI.
// It exposes only the JSON API, without cookie authentication: access is
// restricted by the socket's 0600 mode and SO_PEERCRED uid check.
func (s *Server) LocalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/pair/new", s.apiPairNew)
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
		// http.FileServer resolves paths relative to the FS root, so strip
		// the /static/ mount prefix before serving.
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
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'self'; base-uri 'none'; object-src 'none'; form-action 'self'")
		if s.requestIsHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

func (s *Server) fromTrustedProxy(r *http.Request) bool {
	remote := s.remoteIP(r)
	if remote == nil {
		return false
	}
	s.cfgMu.RLock()
	proxies := s.trustedProxies
	s.cfgMu.RUnlock()
	return len(proxies) > 0 && config.IPAllowed(remote, proxies)
}

func (s *Server) requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if s.fromTrustedProxy(r) {
		if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); strings.EqualFold(proto, "https") {
			return "https"
		}
	}
	return "http"
}

func (s *Server) requestIsHTTPS(r *http.Request) bool {
	return s.requestScheme(r) == "https"
}

func (s *Server) requestHost(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if s.fromTrustedProxy(r) {
		if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); forwarded != "" {
			return forwarded
		}
	}
	return host
}

func (s *Server) clientIP(r *http.Request) net.IP {
	remote := s.remoteIP(r)
	if remote == nil {
		return nil
	}
	s.cfgMu.RLock()
	proxies := s.trustedProxies
	s.cfgMu.RUnlock()
	if len(proxies) == 0 || !config.IPAllowed(remote, proxies) {
		return remote
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := net.ParseIP(strings.TrimSpace(parts[i]))
			if cand == nil {
				continue
			}
			if !config.IPAllowed(cand, proxies) {
				return cand
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if cand := net.ParseIP(xri); cand != nil {
			return cand
		}
	}
	return remote
}

func (s *Server) lanOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.Config()
		if cfg.LanOnly {
			ip := s.clientIP(r)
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

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var sess *auth.Session
		if c, err := r.Cookie(cookieName); err == nil {
			if rec, ok := s.Sessions.Lookup(c.Value, s.nowTime()); ok {
				sess = rec
			}
		}
		if sess == nil {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				s.writeError(w, r, http.StatusUnauthorized, "unauthorized", "login required", 0)
				return
			}
			if isHTMX(r) {
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxSession, sess)))
	}
}

// sameOrigin checks Origin / Sec-Fetch-Site for state-changing browser
// requests. Requests without Origin (curl, scripts) are allowed; cookie
// carrying cross-site requests always carry Origin in modern browsers.
func hostNameOnly(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(host, ".")
}

func originHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "null") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return hostNameOnly(u.Host)
}

// sameOrigin accepts same-host requests even behind TLS reverse proxies or
// privacy browsers that omit/rewrite ports, Origin or Sec-Fetch-Site. A
// present Origin with a different host is always refused, as is a cross-site
// Fetch Metadata request without a matching Origin.
func (s *Server) sameOrigin(r *http.Request) bool {
	want := hostNameOnly(r.Host)
	forwarded := ""
	if s.fromTrustedProxy(r) {
		forwarded = originHost(r.Header.Get("X-Forwarded-Host"))
	}
	origin := r.Header.Get("Origin")
	if origin != "" {
		if originHost(origin) == "" {
			// Origin: null cannot be compared; fall through to Fetch Metadata.
		} else {
			got := originHost(origin)
			if got == want || (forwarded != "" && got == forwarded) {
				return true
			}
			return false
		}
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		if got := originHost(ref); got != "" && (got == want || (forwarded != "" && got == forwarded)) {
			return true
		}
	}
	return !strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site")
}

// loginOriginAllowed is the relaxed same-origin check for the login form:
// browsers and privacy proxies sometimes omit Origin or send Origin: null.
// A concrete Origin with another host is still refused.
func (s *Server) loginOriginAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return !strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site")
	}
	if strings.EqualFold(origin, "null") {
		return true
	}
	got := originHost(origin)
	if got == "" {
		return true
	}
	want := hostNameOnly(r.Host)
	if got == want {
		return true
	}
	if s.fromTrustedProxy(r) {
		if f := originHost(r.Header.Get("X-Forwarded-Host")); f != "" && got == f {
			return true
		}
	}
	return false
}

func (s *Server) requireCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := sessionFrom(r)
		if sess == nil {
			s.writeError(w, r, http.StatusUnauthorized, "unauthorized", "login required", 0)
			return
		}
		if !s.sameOrigin(r) {
			s.writeError(w, r, http.StatusForbidden, "bad_origin", "cross-site request refused", 0)
			return
		}
		tok := r.Header.Get("X-CSRF-Token")
		if tok == "" {
			ct := r.Header.Get("Content-Type")
			switch {
			case strings.HasPrefix(ct, "application/x-www-form-urlencoded"):
				// Form encoding can expand a value several times over; the
				// configured body limit still caps the raw request body.
				r.Body = http.MaxBytesReader(w, r.Body, s.formBodyLimit(r.URL.Path))
				_ = r.ParseForm()
				tok = r.PostForm.Get("_csrf")
			case strings.HasPrefix(ct, "multipart/form-data"):
				// Non-HTMX multipart forms carry the token as a form field, so
				// the body has to be parsed here. Apply the upload limit first so
				// an oversized body is rejected before touching disk.
				r.Body = http.MaxBytesReader(w, r.Body, s.maxUploadBytes()+(4<<20))
				if err := r.ParseMultipartForm(8 << 20); err == nil {
					tok = r.FormValue("_csrf")
				}
				if r.MultipartForm != nil {
					defer r.MultipartForm.RemoveAll()
				}
			}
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

func (s *Server) writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	s.writeJSON(w, status, apiEnvelope{OK: false, Error: &apiError{Code: code, Message: msg}})
}

// writeError is used by both JSON endpoints (when the request wants JSON) and
// HTMX/HTML form posts (which receive a small alert fragment or page error).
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

// redirectFlash sends the browser (or HTMX) to to with a short status message
// in the query string. Messages are always fixed strings chosen by handlers.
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
		// HTMX form posts target the modal root; redirect the whole page so
		// the new state is rendered fresh.
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

var validTones = map[string]bool{"success": true, "warning": true, "danger": true, "info": true}

// flashFromQuery reads the short ?msg=&tone= message set by redirectFlash.
func flashFromQuery(r *http.Request) *Flash {
	msg := strings.TrimSpace(r.URL.Query().Get("msg"))
	if msg == "" {
		return nil
	}
	if rs := []rune(msg); len(rs) > 240 {
		msg = string(rs[:240])
	}
	tone := r.URL.Query().Get("tone")
	if !validTones[tone] {
		tone = "info"
	}
	return &Flash{Tone: tone, Message: msg}
}

// listenTLS loads the certificate or returns nil for plain HTTP.
func (s *Server) TLSConfig() (*tls.Config, error) {
	cfg := s.Config()
	if !cfg.TLS.Enabled {
		return nil, nil
	}
	// Re-read the certificate files on change so a renewed Tailscale
	// certificate takes effect without restarting the daemon.
	return config.LoadTLSReloading(cfg.TLS.Cert, cfg.TLS.Key)
}

// maxUploadBytes is the configured upload limit with multipart overhead room.
func (s *Server) maxUploadBytes() int64 {
	n := s.Config().Limits.MaxUploadMB
	if n <= 0 {
		n = 256
	}
	return int64(n) << 20
}

// maxBodyBytes is the configured non-upload request body limit.
func (s *Server) maxBodyBytes() int64 {
	n := s.Config().Limits.MaxBodyKB
	if n <= 0 {
		n = 64
	}
	return int64(n) << 10
}

// formBodyLimit accounts for URL-encoding expansion and the larger text-editor
// and multi-select payloads that have their own documented limits.
func (s *Server) formBodyLimit(path string) int64 {
	switch path {
	case "/files/save":
		return maxEditBytes*6 + (64 << 10)
	case "/files/batch":
		return maxEditBytes * 4
	default:
		return s.maxBodyBytes() * 4
	}
}

// findSessionToken returns the raw cookie token from r.
func sessionToken(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: s.requestIsHTTPS(r), MaxAge: maxAge,
	})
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
