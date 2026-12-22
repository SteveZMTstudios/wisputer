package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/system"
)

// --- dashboard ---------------------------------------------------------------

type dashboardData struct {
	i18n.Translator
	O          system.Overview
	Update     gh0st.UpdateState
	UpdateText string
	UpdateTone string
	Progress   *gh0st.Progress
}

func (s *Server) buildDashboard(ctx http.Request) dashboardData {
	_ = ctx
	d := dashboardData{
		Translator: s.langForReq(&ctx),
		O:          s.Sys.Collect(ctx.Context()),
		Update:     gh0st.LoadUpdateState(s.P),
		Progress:   gh0st.UpdateProgress(s.P),
	}
	d.UpdateText = gh0st.UpdateOutcomeText(d.Update.Outcome, d.Update.Why)
	switch d.Update.Outcome {
	case "ok":
		d.UpdateTone = "green"
	case "", "none":
		d.UpdateTone = "secondary"
	case "offline", "clock", "space", "battery", "battery-kernel", "locked":
		d.UpdateTone = "orange"
	default:
		d.UpdateTone = "red"
	}
	return d
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	d := s.buildDashboard(*r)
	s.renderPage(w, r, http.StatusOK, "dashboard.html", d.T("仪表盘", "Dashboard"), "dashboard", d)
}

func (s *Server) handleDashboardFragment(w http.ResponseWriter, r *http.Request) {
	s.renderPartial(w, "dashboard.html", "dashboard_body", s.buildDashboard(*r))
}

// --- apps --------------------------------------------------------------------

type appRow struct {
	App  gh0st.App
	St   gh0st.AppState
	Icon bool
}

type appsData struct {
	i18n.Translator
	Gh0stOS      bool
	Rows         []appRow
	Warnings     []string
	Pins         []string
	InputMethods bool
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	snap := gh0st.LoadSnapshot(s.P)
	d := appsData{Translator: tr, Gh0stOS: snap.Gh0stOS, Pins: snap.Pins, InputMethods: snap.InputMethods}
	for _, a := range snap.Apps {
		if a.NoDisplay && !a.Ours {
			continue
		}
		d.Rows = append(d.Rows, appRow{App: a, St: snap.States[a.Stem], Icon: a.IconKind == "png"})
	}
	if snap.Gh0stOS && snap.SettingsBroken {
		d.Warnings = append(d.Warnings, tr.T("settings.json 无法解析，已按默认权限显示；相关写入会被拒绝。",
			"settings.json could not be parsed; default permissions are shown and writes are refused."))
	}
	if snap.Gh0stOS && snap.ConfigBroken {
		d.Warnings = append(d.Warnings, tr.T("config.json 无法解析，已按默认值显示。", "config.json could not be parsed; defaults are shown."))
	}
	s.renderPage(w, r, http.StatusOK, "apps.html", tr.T("应用", "Apps"), "apps", d)
}

type appDetailData struct {
	i18n.Translator
	Gh0stOS      bool
	App          gh0st.App
	St           gh0st.AppState
	Icon         bool
	InputMethods bool
	Warnings     []string
	Pins         []string
}

func (s *Server) handleAppDetail(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	stem := r.PathValue("stem")
	if !gh0st.ValidStem(stem) {
		http.NotFound(w, r)
		return
	}
	snap := gh0st.LoadSnapshot(s.P)
	app, ok := gh0st.FindStem(snap.Apps, stem)
	if !ok {
		http.NotFound(w, r)
		return
	}
	d := appDetailData{Translator: tr, Gh0stOS: snap.Gh0stOS, App: app, St: snap.States[app.Stem],
		Icon: app.IconKind == "png", InputMethods: snap.InputMethods, Pins: snap.Pins}
	if snap.Gh0stOS && (snap.SettingsBroken || snap.ConfigBroken) {
		d.Warnings = append(d.Warnings, tr.T("用户配置文件无法解析，写入会被拒绝以免覆盖损坏内容。",
			"A user config file could not be parsed; writes are refused so the broken file is not overwritten."))
	}
	s.renderPage(w, r, http.StatusOK, "app_detail.html", tr.T("应用详情", "App details")+" · "+app.Name, "apps", d)
}

func (s *Server) handleAppIcon(w http.ResponseWriter, r *http.Request) {
	stem := r.PathValue("stem")
	if !gh0st.ValidStem(stem) {
		http.NotFound(w, r)
		return
	}
	apps, err := gh0st.ScanApps(s.P)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	app, ok := gh0st.FindStem(apps, stem)
	if !ok || app.IconKind != "png" || app.IconPath == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(app.IconPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, filepath.Base(app.IconPath), time.Time{}, f)
}

// --- store -------------------------------------------------------------------

type storePageData struct {
	i18n.Translator
	storeData
}

func (s *Server) handleStore(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildStoreData(r)
	s.renderPage(w, r, http.StatusOK, "store.html", tr.T("M5 Store", "M5 Store"), "store", storePageData{Translator: tr, storeData: d})
}

type storeDetailData struct {
	i18n.Translator
	App          gh0st.StoreApp
	About        gh0st.AboutApp
	Installed    string
	HasUpdate    bool
	HasIcon      bool
	Flags        []string
	Mirror       string
	Gh0stOS      bool
	Gh0stApp     *gh0st.App
	Gh0stState   gh0st.AppState
	InputMethods bool
}

var storeFlagLabels = map[string][2]string{
	"service": {"后台服务", "background service"}, "network": {"网络", "network"},
	"camera": {"相机", "camera"}, "microphone": {"麦克风", "microphone"},
	"hardware": {"硬件", "hardware"}, "display": {"显示", "display"}, "imu": {"IMU", "IMU"},
}

func (s *Server) handleStoreDetail(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	pkg := r.PathValue("pkg")
	if !gh0st.ValidPackage(pkg) {
		http.NotFound(w, r)
		return
	}
	view := gh0st.LoadStoreView(s.P)
	if view.Catalog == nil {
		s.redirectFlash(w, r, "/store", "warning", tr.T("还没有 M5 应用列表；在设备上更新 Store 后重试。",
			"No M5 app list yet; refresh the Store on the device and try again."))
		return
	}
	app, ok := view.Catalog.Find(pkg)
	if !ok {
		http.NotFound(w, r)
		return
	}
	d := storeDetailData{Translator: tr, App: app, About: view.About[pkg], Installed: view.Installed[pkg],
		HasUpdate: gh0st.NewerDebVersion(app.Version, view.Installed[pkg]) && view.Installed[pkg] != "",
		Mirror:    storeMirrorFromSettings(s.P), Gh0stOS: s.P.IsGh0stOS()}
	if d.Gh0stOS && d.Installed != "" {
		snap := gh0st.LoadSnapshot(s.P)
		if ga, st, ok := gh0st.FindStoreApp(snap, app.Package, app.Desktop); ok {
			d.Gh0stApp = &ga
			d.Gh0stState = st
			d.InputMethods = snap.InputMethods
		}
	}
	for _, f := range strings.Split(app.Flags, ",") {
		f = strings.TrimSpace(f)
		if f != "" && f != "-" {
			d.Flags = append(d.Flags, f)
		}
	}
	_, d.HasIcon = s.storeIcon(pkg)
	s.renderPage(w, r, http.StatusOK, "store_detail.html", app.Title, "store", d)
}

var iconCache struct {
	sync.Mutex
	path  string
	mtime time.Time
	icons *gh0st.Icons
}

func (s *Server) storeIcon(pkg string) ([]byte, bool) {
	path := filepath.Join(s.P.StoreDir, "icons")
	fi, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	iconCache.Lock()
	defer iconCache.Unlock()
	if iconCache.icons == nil || iconCache.path != path || !iconCache.mtime.Equal(fi.ModTime()) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, false
		}
		ic, err := gh0st.ParseIcons(data)
		if err != nil {
			return nil, false
		}
		iconCache.icons, iconCache.path, iconCache.mtime = ic, path, fi.ModTime()
	}
	return iconCache.icons.PNG(pkg)
}

func (s *Server) handleStoreIcon(w http.ResponseWriter, r *http.Request) {
	pkg := r.PathValue("pkg")
	if !gh0st.ValidPackage(pkg) {
		http.NotFound(w, r)
		return
	}
	b, ok := s.storeIcon(pkg)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(b)
}

// --- packages ----------------------------------------------------------------

type packagesData struct {
	i18n.Translator
	Gh0stOS        bool
	Update         gh0st.UpdateState
	UpdateText     string
	UpdateTone     string
	Progress       *gh0st.Progress
	Pkgs           []pkgRow
	TotalInstalled int
	Query          string
}

func (s *Server) handlePackages(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildPackagesData(r, tr)
	s.renderPage(w, r, http.StatusOK, "packages.html", tr.T("软件包与更新", "Packages & Updates"), "packages", d)
}

func (s *Server) buildPackagesData(r *http.Request, tr i18n.Translator) packagesData {
	d := packagesData{
		Translator: tr, Gh0stOS: s.P.IsGh0stOS(), Update: gh0st.LoadUpdateState(s.P), Progress: gh0st.UpdateProgress(s.P),
		Query: strings.TrimSpace(r.URL.Query().Get("q")),
	}
	d.UpdateText = gh0st.UpdateOutcomeText(d.Update.Outcome, d.Update.Why)
	switch d.Update.Outcome {
	case "ok":
		d.UpdateTone = "green"
	case "", "none":
		d.UpdateTone = "secondary"
	case "offline", "clock", "space", "battery", "battery-kernel", "locked":
		d.UpdateTone = "orange"
	default:
		d.UpdateTone = "red"
	}
	rows, err := s.listPackages()
	if err == nil {
		d.TotalInstalled = len(rows)
		q := strings.ToLower(d.Query)
		for _, p := range rows {
			if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Version+" "+p.Summary), q) {
				continue
			}
			d.Pkgs = append(d.Pkgs, p)
			if len(d.Pkgs) >= 500 && q == "" {
				break
			}
		}
	}
	return d
}

func (s *Server) handlePackagesStatusFragment(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildPackagesData(r, tr)
	s.renderPartial(w, "packages.html", "packages_status", d)
}

// --- logs --------------------------------------------------------------------

type logsData struct {
	i18n.Translator
	Batch    gh0st.LogBatch
	Source   string
	Unit     string
	UserUnit string
	Lines    int
	Units    []string
}

func (s *Server) buildLogs(r *http.Request) logsData {
	tr := s.langForReq(r)
	src := r.URL.Query().Get("source")
	if src != "system" {
		src = "user"
	}
	unit := r.URL.Query().Get("unit")
	userUnit := s.P.UserJournalUnit()
	if src == "user" {
		if unit != "gh0st.service" && unit != "APPLaunch.service" {
			unit = userUnit
		}
	} else if unit != "" {
		ok := false
		for _, u := range gh0st.SystemLogUnits {
			if u == unit {
				ok = true
			}
		}
		if !ok {
			unit = ""
		}
	}
	lines := parseIntDefault(r.URL.Query().Get("lines"), 200, 20, 2000)
	return logsData{Translator: tr, Source: src, Unit: unit, UserUnit: userUnit, Lines: lines, Units: gh0st.SystemLogUnits,
		Batch: gh0st.ReadLogs(r.Context(), s.Runner, s.P, src, unit, lines)}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	d := s.buildLogs(r)
	s.renderPage(w, r, http.StatusOK, "logs.html", d.T("日志", "Logs"), "logs", d)
}

func (s *Server) handleLogsFragment(w http.ResponseWriter, r *http.Request) {
	d := s.buildLogs(r)
	s.renderPartial(w, "logs.html", "logs_body", d)
}

// --- terminal ----------------------------------------------------------------

type terminalData struct {
	i18n.Translator
	Max int
}

func (s *Server) handleTerminalPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	s.renderPage(w, r, http.StatusOK, "terminal.html", tr.T("终端", "Terminal"), "terminal",
		terminalData{Translator: tr, Max: s.Config().Limits.MaxTerminalSessions})
}

// --- settings ----------------------------------------------------------------

type settingsData struct {
	i18n.Translator
	Config *struct {
		Listen       string
		LanOnly      bool
		AllowedCount int
		TLSEnabled   bool
		CertPath     string
		CertFP       string
		IdleMinutes  int
		AbsHours     int
		MaxTerminal  int
		StateDir     string
		ConfigFile   string
	}
	Web        WebStatus
	StateDir   string
	ConfigFile string
	ConfigPath string
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	cfg := s.Config()
	d := settingsData{Translator: tr, StateDir: s.P.StateDir, ConfigFile: s.P.ConfigFile, ConfigPath: s.cfgPath, Web: s.WebStatus()}
	certFP := ""
	if cfg.TLS.Enabled {
		if fp, err := certFingerprint(cfg.TLS.Cert); err == nil {
			certFP = fp
		}
	}
	d.Config = &struct {
		Listen       string
		LanOnly      bool
		AllowedCount int
		TLSEnabled   bool
		CertPath     string
		CertFP       string
		IdleMinutes  int
		AbsHours     int
		MaxTerminal  int
		StateDir     string
		ConfigFile   string
	}{
		Listen: cfg.Listen, LanOnly: cfg.LanOnly, AllowedCount: len(cfg.AllowedCIDRs), TLSEnabled: cfg.TLS.Enabled,
		CertPath: cfg.TLS.Cert, CertFP: certFP, IdleMinutes: cfg.Session.IdleMinutes, AbsHours: cfg.Session.AbsoluteHours,
		MaxTerminal: cfg.Limits.MaxTerminalSessions, StateDir: s.P.StateDir, ConfigFile: s.P.ConfigFile,
	}
	s.renderPage(w, r, http.StatusOK, "settings.html", tr.T("设置与关于", "Settings & About"), "settings", d)
}

func certFingerprint(path string) (string, error) {
	if path == "" {
		return "", os.ErrNotExist
	}
	return config.CertFingerprint(path)
}
