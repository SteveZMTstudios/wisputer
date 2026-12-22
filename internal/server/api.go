package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
)

// apiRoutes registers the JSON API used by the TUI (over the Unix socket) and
// available to signed-in browsers/scripts. When protected is true every route
// is wrapped with cookie-session auth and CSRF; the local Unix socket mounts
// the same handlers without those checks (socket permissions authenticate the
// local user).
func (s *Server) apiRoutes(mux *http.ServeMux, protected bool) {
	wrapGet := func(h http.HandlerFunc) http.HandlerFunc {
		if protected {
			return s.requireAuth(h)
		}
		return h
	}
	wrapPost := func(h http.HandlerFunc) http.HandlerFunc {
		if protected {
			return s.requireAuth(s.requireCSRF(h))
		}
		return h
	}
	mux.HandleFunc("GET /api/system", wrapGet(s.apiSystem))
	mux.HandleFunc("GET /api/prefs", wrapGet(s.apiPrefs))
	mux.HandleFunc("POST /api/prefs", wrapPost(s.apiSetPrefs))
	mux.HandleFunc("GET /api/procs", wrapGet(s.apiProcesses))
	mux.HandleFunc("POST /api/procs/{pid}/signal", wrapPost(s.apiProcessSignal))
	mux.HandleFunc("GET /api/services", wrapGet(s.apiServices))
	mux.HandleFunc("POST /api/services/action", wrapPost(s.apiServiceAction))
	mux.HandleFunc("GET /api/web", wrapGet(s.apiWeb))
	mux.HandleFunc("POST /api/web/toggle", wrapPost(s.apiWebToggle))
	mux.HandleFunc("POST /api/cert/refresh", wrapPost(s.apiCertRefresh))
	mux.HandleFunc("GET /api/sessions", wrapGet(s.apiSessions))
	mux.HandleFunc("POST /api/sessions/{id}/revoke", wrapPost(s.apiRevokeSession))
	mux.HandleFunc("GET /api/apps", wrapGet(s.apiApps))
	mux.HandleFunc("POST /api/apps/{stem}/action", wrapPost(s.apiAppAction))
	mux.HandleFunc("POST /api/apps/reload", wrapPost(s.apiReloadShell))
	mux.HandleFunc("GET /api/store", wrapGet(s.apiStore))
	mux.HandleFunc("POST /api/store/action", wrapPost(s.apiStoreAction))
	mux.HandleFunc("GET /api/packages", wrapGet(s.apiPackages))
	mux.HandleFunc("POST /api/packages/remove", wrapPost(s.apiRemovePackage))
	mux.HandleFunc("GET /api/jobs/{id}", wrapGet(s.apiJob))
	mux.HandleFunc("GET /api/logs", wrapGet(s.apiLogs))
	mux.HandleFunc("POST /api/system/update/action", wrapPost(s.apiUpdateAction))
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		http.Error(w, `{"ok":false,"error":{"code":"bad_request","message":"expected application/json"}}`, http.StatusUnsupportedMediaType)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		http.Error(w, `{"ok":false,"error":{"code":"bad_request","message":"invalid JSON body"}}`, http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) failSvc(w http.ResponseWriter, e *svcErr) {
	status := e.Status
	if status == 0 {
		status = http.StatusBadRequest
	}
	s.writeJSON(w, status, apiEnvelope{OK: false, Error: &apiError{Code: e.Code, Message: e.Message, RetryIn: e.RetryIn}})
}

// apiPairNew issues a one-time browser pairing code. It is registered only on
// the local Unix socket (LocalHandler), so only the device user who can reach
// the 0600 socket or the TUI/CLI can create one.
func (s *Server) apiPairNew(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	code, exp, err := s.Pairs.Issue(s.nowTime(), 10*time.Minute)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "failed", err.Error(), 0)
		return
	}
	secs := int(time.Until(exp).Seconds())
	if secs < 0 {
		secs = 0
	}
	s.writeData(w, http.StatusOK, map[string]any{
		"code": code, "expires_at": exp.Unix(), "expires_in": secs,
		"login_url": s.pairBaseURL() + "/login?code=" + code,
		"message":   tr.T("配对码已生成，请在浏览器登录页输入。", "Pairing code created; enter it on the browser login page."),
	})
}

// pairBaseURL is a best-effort user-facing base URL for pairing links.
func (s *Server) pairBaseURL() string {
	cfg := s.Config()
	scheme := "http"
	if cfg.TLS.Enabled {
		scheme = "https"
	}
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		host, port = cfg.Listen, ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host, _ = os.Hostname()
	}
	if cfg.TLS.Enabled {
		if info, err := config.CertDetails(cfg.TLS.Cert); err == nil && len(info.DNSNames) > 0 {
			host = info.DNSNames[0]
		}
	}
	portSuffix := ""
	if port != "" && !((scheme == "https" && port == "443") || (scheme == "http" && port == "80")) {
		portSuffix = ":" + port
	}
	return scheme + "://" + host + portSuffix
}

func (s *Server) apiSystem(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	d := s.buildDashboard(*r)
	data := map[string]any{
		"hostname": s.hostname(), "version": s.Version, "root_mode": gh0st.IsRoot(),
		"overview": d.O, "update": d.Update, "update_text": d.UpdateText, "update_tone": d.UpdateTone,
		"progress": d.Progress, "ctl_available": d.Ctl, "ctl_path": gh0st.ShellCtlSocket(),
		"admin_enabled": s.adminHash() != "", "admin_source": s.adminSourceNow(),
		"listen": s.Config().Listen, "tls": s.Config().TLS.Enabled,
		"tls_tailscale": s.Config().TLS.Tailscale, "tls_cert": s.certStatus(),
		"sessions": s.Sessions.Count(s.nowTime()),
		"gh0st_os": s.P.IsGh0stOS(), "device_user": s.Config().Auth.DeviceUser,
		"web":  s.WebStatus(),
		"lang": string(tr.Lang),
	}
	s.writeData(w, http.StatusOK, data)
}

// adminSourceNow reports where the admin password hash comes from:
// "web" (/var/lib/wisputer/admin.json override), "config" or "none".
func (s *Server) adminSourceNow() string {
	if _, err := os.Stat(s.adminHashPath()); err == nil {
		return "web"
	}
	if s.adminHash() != "" {
		return "config"
	}
	return "none"
}

// certStatus returns read-only certificate details for the TUI About page.
func (s *Server) certStatus() any {
	cfg := s.Config()
	if !cfg.TLS.Enabled || cfg.TLS.Cert == "" {
		return nil
	}
	info, err := config.CertDetails(cfg.TLS.Cert)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{
		"fingerprint": info.Fingerprint,
		"not_after":   info.NotAfter.Unix(),
		"dns_names":   info.DNSNames,
		"subject":     info.Subject,
	}
}

// apiAdminPassword sets, changes or clears the standalone admin password.
// It verifies the device password with unix_chkpwd and revokes all browser
// sessions after a change. The local TUI calls it over the Unix socket.
func (s *Server) apiAdminPassword(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body struct {
		Password    string `json:"password"`
		NewPassword string `json:"new_password"`
		Clear       bool   `json:"clear"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if _, serr := s.verifyDevicePasswordForWeb(r, tr, body.Password); serr != nil {
		s.failSvc(w, serr)
		return
	}
	if body.Clear {
		if err := s.setAdminHash(""); err != nil {
			s.writeError(w, r, http.StatusInternalServerError, "failed", tr.T("清除管理员密码失败: ", "Failed to clear the admin password: ")+err.Error(), 0)
			return
		}
		s.Sessions.RevokeAll("")
		s.log.Info("admin password cleared via local API")
		s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("独立管理员密码已清除；全部浏览器会话已吊销。", "Standalone admin password cleared; all browser sessions were revoked.")})
		return
	}
	np := body.NewPassword
	if len(np) < 8 {
		s.writeError(w, r, http.StatusBadRequest, "bad_request", tr.T("管理员密码至少需要 8 个字符", "The admin password needs at least 8 characters"), 0)
		return
	}
	if len(np) > 128 {
		s.writeError(w, r, http.StatusBadRequest, "bad_request", tr.T("管理员密码过长", "The admin password is too long"), 0)
		return
	}
	hash, err := config.HashPassword([]byte(np))
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "failed", tr.T("生成密码哈希失败", "Failed to hash the password"), 0)
		return
	}
	if err := s.setAdminHash(hash); err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "failed", tr.T("保存管理员密码失败: ", "Failed to save the admin password: ")+err.Error(), 0)
		return
	}
	s.Sessions.RevokeAll("")
	s.log.Info("admin password updated via local API")
	s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("独立管理员密码已更新；全部浏览器会话已吊销。", "Standalone admin password updated; all browser sessions were revoked.")})
}

// apiCertRefresh forces a Tailscale certificate renewal. The daemon reloads
// the certificate on the next TLS handshake.
func (s *Server) apiCertRefresh(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	cfg := s.Config()
	if !cfg.TLS.Enabled || !cfg.TLS.Tailscale {
		s.writeError(w, r, http.StatusBadRequest, "bad_request",
			tr.T("仅启用 Tailscale 证书时可以续期。", "Renewal is available only when the Tailscale certificate is enabled."), 0)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()
	res, err := config.EnsureTailscaleCert(ctx, cfg.TLS.Cert, cfg.TLS.Key, "", cfg.TLS.MinValidity(), true, time.Now())
	if err != nil {
		s.writeError(w, r, http.StatusBadGateway, "cert_failed", tr.T("续期证书失败: ", "Certificate renewal failed: ")+err.Error(), 0)
		return
	}
	msg := tr.T("TLS 证书已续期。", "TLS certificate renewed.")
	if !res.Changed {
		msg = tr.T("TLS 证书有效，无需续期。", "The TLS certificate is still valid; no renewal was needed.")
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg, "domain": res.Domain, "not_after": res.NotAfter.Unix(), "fingerprint": res.Fingerprint})
}

type apiSession struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent,omitempty"`
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"last_seen"`
}

func (s *Server) apiSessions(w http.ResponseWriter, r *http.Request) {
	list := s.Sessions.List(s.nowTime())
	out := make([]apiSession, 0, len(list))
	for _, sn := range list {
		out = append(out, apiSession{ID: sn.ID, Kind: sn.Kind, IP: sn.IP, UserAgent: sn.UserAgent, Created: sn.Created, LastSeen: sn.LastSeen})
	}
	s.writeData(w, http.StatusOK, map[string]any{"sessions": out, "count": len(out)})
}

func (s *Server) apiRevokeSession(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	id := r.PathValue("id")
	if id == "" || len(id) > 64 {
		s.writeError(w, r, http.StatusBadRequest, "bad_request", tr.T("无效的会话 ID", "Invalid session ID"), 0)
		return
	}
	if !s.Sessions.RevokeID(id) {
		s.writeError(w, r, http.StatusNotFound, "not_found", tr.T("会话不存在或已过期。", "Session not found or already expired."), 0)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("会话已吊销。", "Session revoked.")})
}

func (s *Server) apiApps(w http.ResponseWriter, r *http.Request) {
	snap := gh0st.LoadSnapshot(s.P)
	// NoDisplay non-ours apps are hidden from the list just like the web UI.
	apps := make([]gh0st.App, 0, len(snap.Apps))
	for _, a := range snap.Apps {
		if a.NoDisplay && !a.Ours {
			continue
		}
		apps = append(apps, a)
	}
	snap.Apps = apps
	data := map[string]any{
		"snapshot": snap, "ctl_available": s.ctlAvailable(), "ctl_path": gh0st.ShellCtlSocket(),
		"gh0st_os": snap.Gh0stOS,
	}
	s.writeData(w, http.StatusOK, data)
}

func (s *Server) apiAppAction(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	stem := r.PathValue("stem")
	if !gh0st.ValidStem(stem) {
		s.failSvc(w, &svcErr{Status: http.StatusBadRequest, Code: "bad_request", Message: tr.T("无效的应用名", "Invalid app name")})
		return
	}
	var body struct {
		Action   string `json:"action"`
		Value    string `json:"value"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.appAction(r.Context(), r, tr, stem, body.Action, body.Value, body.Password)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg})
}

func (s *Server) apiReloadShell(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	if err := s.reloadShellE(r.Context()); err != nil {
		s.failSvc(w, errFail(tr.T("重载 Gh0st shell 失败: ", "Failed to reload the Gh0st shell: ")+err.Error()))
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("已通知 Gh0st shell 重新加载", "Asked the Gh0st shell to reload")})
}

func (s *Server) apiStore(w http.ResponseWriter, r *http.Request) {
	view := gh0st.LoadStoreView(s.P)
	mirror := storeMirrorFromSettings(s.P)
	snap := gh0st.LoadSnapshot(s.P)
	s.writeData(w, http.StatusOK, map[string]any{
		"view": view, "mirror": mirror, "outcome_text": gh0st.StoreOutcomeText(view.State.Outcome),
		"snapshot": snap, "gh0st_os": snap.Gh0stOS,
	})
}

func (s *Server) apiStoreAction(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body struct {
		Action   string `json:"action"`
		Package  string `json:"package"`
		Mirror   string `json:"mirror"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.storeAction(r.Context(), r, tr, body.Action, body.Package, body.Mirror, body.Password)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg})
}

type apiPackage struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	Summary       string `json:"summary"`
	Protected     bool   `json:"protected"`
	Reason        string `json:"reason,omitempty"`
	Removable     bool   `json:"removable"`
	InstalledSize int64  `json:"installed_size_kb"`
}

func (s *Server) apiPackages(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	rows, err := s.listPackages()
	if err != nil {
		s.failSvc(w, errFail(tr.T("读取 dpkg 状态失败: ", "Failed to read dpkg status: ")+err.Error()))
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := make([]apiPackage, 0, len(rows))
	for _, p := range rows {
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Version+" "+p.Summary), q) {
			continue
		}
		out = append(out, apiPackage{Name: p.Name, Version: p.Version, Summary: p.Summary,
			Protected: p.Protected, Reason: p.Reason, Removable: p.Removable, InstalledSize: p.InstalledSize})
	}
	upd := gh0st.LoadUpdateState(s.P)
	s.writeData(w, http.StatusOK, map[string]any{
		"packages": out, "total_installed": len(rows), "update": upd,
		"update_text": gh0st.UpdateOutcomeText(upd.Outcome, upd.Why),
		"progress":    gh0st.UpdateProgress(s.P), "jobs": s.Jobs.Recent(5),
		"gh0st_os": s.P.IsGh0stOS(),
	})
}

func (s *Server) apiRemovePackage(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	job, serr := s.removePackage(r, tr, body.Name, body.Password)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusAccepted, map[string]any{"job": job, "message": tr.T("已开始移除", "Started removing")})
}

func (s *Server) apiUpdateAction(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body struct {
		Action   string `json:"action"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.updateAction(r.Context(), r, tr, body.Action, body.Password)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg})
}

func (s *Server) apiJob(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	id := r.PathValue("id")
	if !safeJobID(id) {
		s.failSvc(w, &svcErr{Status: http.StatusBadRequest, Code: "bad_request", Message: tr.T("无效的任务编号", "Invalid job id")})
		return
	}
	j, ok := s.Jobs.Get(id)
	if !ok {
		s.failSvc(w, &svcErr{Status: http.StatusNotFound, Code: "not_found", Message: tr.T("任务不存在", "Job not found")})
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"job": j})
}

func (s *Server) apiLogs(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("source")
	if src != "system" {
		src = "user"
	}
	unit := r.URL.Query().Get("unit")
	if src == "user" {
		if unit == "" {
			unit = s.P.UserJournalUnit()
		}
	}
	lines := parseIntDefault(r.URL.Query().Get("lines"), 200, 20, 2000)
	s.writeData(w, http.StatusOK, gh0st.ReadLogs(r.Context(), s.Runner, s.P, src, unit, lines))
}
