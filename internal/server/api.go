package server

import (
	"encoding/json"
	"net/http"
	"strings"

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
	mux.HandleFunc("GET /api/web", wrapGet(s.apiWeb))
	mux.HandleFunc("POST /api/web/toggle", wrapPost(s.apiWebToggle))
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

func (s *Server) apiSystem(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	d := s.buildDashboard(*r)
	data := map[string]any{
		"hostname": s.hostname(), "version": s.Version, "root_mode": gh0st.IsRoot(),
		"overview": d.O, "update": d.Update, "update_text": d.UpdateText, "update_tone": d.UpdateTone,
		"progress": d.Progress, "ctl_available": d.Ctl, "ctl_path": gh0st.ShellCtlSocket(),
		"admin_enabled": s.adminHash() != "", "listen": s.Config().Listen, "tls": s.Config().TLS.Enabled,
		"gh0st_os": s.P.IsGh0stOS(), "device_user": s.Config().Auth.DeviceUser,
		"web":  s.WebStatus(),
		"lang": string(tr.Lang),
	}
	s.writeData(w, http.StatusOK, data)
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
