package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
)

// apiRoutes registers the JSON API used by the TUI (over the Unix socket) and
// by signed-in browser sessions. When protected is true routes go through the
// browser session and CSRF middleware; the local Unix socket skips those.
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
	mux.HandleFunc("GET /api/web", wrapGet(s.apiWeb))
	mux.HandleFunc("POST /api/web/toggle", wrapPost(s.apiWebToggle))
	mux.HandleFunc("POST /api/cert/refresh", wrapPost(s.apiCertRefresh))
	mux.HandleFunc("GET /api/apps", wrapGet(s.apiApps))
	mux.HandleFunc("POST /api/apps/{stem}/action", wrapPost(s.apiAppAction))
	mux.HandleFunc("POST /api/apps/reload", wrapPost(s.apiReloadShell))
	mux.HandleFunc("GET /api/store", wrapGet(s.apiStore))
	mux.HandleFunc("GET /api/packages", wrapGet(s.apiPackages))
	mux.HandleFunc("GET /api/logs", wrapGet(s.apiLogs))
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
	s.writeJSON(w, status, apiEnvelope{OK: false, Error: &apiError{Code: e.Code, Message: e.Message}})
}

func (s *Server) apiSystem(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	d := s.buildDashboard(*r)
	data := map[string]any{
		"hostname": s.hostname(), "version": s.Version,
		"overview": d.O, "update": d.Update, "update_text": d.UpdateText, "update_tone": d.UpdateTone,
		"progress": d.Progress,
		"listen":   s.Config().Listen, "tls": s.Config().TLS.Enabled,
		"tls_tailscale": s.Config().TLS.Tailscale, "tls_cert": s.certStatus(),
		"gh0st_os": s.P.IsGh0stOS(),
		"web":      s.WebStatus(),
		"lang":     string(tr.Lang),
	}
	s.writeData(w, http.StatusOK, data)
}

// certStatus returns read-only certificate details for status pages.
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

// apiCertRefresh forces a Tailscale certificate renewal as the current user.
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

func (s *Server) apiApps(w http.ResponseWriter, r *http.Request) {
	snap := gh0st.LoadSnapshot(s.P)
	apps := make([]gh0st.App, 0, len(snap.Apps))
	for _, a := range snap.Apps {
		if a.NoDisplay && !a.Ours {
			continue
		}
		apps = append(apps, a)
	}
	snap.Apps = apps
	s.writeData(w, http.StatusOK, map[string]any{
		"snapshot": snap, "gh0st_os": snap.Gh0stOS,
	})
}

func (s *Server) apiAppAction(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	stem := r.PathValue("stem")
	if !gh0st.ValidStem(stem) {
		s.failSvc(w, errBad(tr.T("无效的应用名", "Invalid app name")))
		return
	}
	var body struct {
		Action string `json:"action"`
		Value  string `json:"value"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.appAction(r.Context(), r, tr, stem, body.Action, body.Value)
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
	rows, err := s.listPackages()
	if err != nil {
		tr := s.apiLang(r)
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
		"progress":    gh0st.UpdateProgress(s.P),
		"gh0st_os":    s.P.IsGh0stOS(),
	})
}

func (s *Server) apiLogs(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("source")
	if src != "system" {
		src = "user"
	}
	unit := r.URL.Query().Get("unit")
	if src == "user" && unit == "" {
		unit = s.P.UserJournalUnit()
	}
	lines := parseIntDefault(r.URL.Query().Get("lines"), 200, 20, 2000)
	s.writeData(w, http.StatusOK, gh0st.ReadLogs(r.Context(), s.Runner, s.P, src, unit, lines))
}
