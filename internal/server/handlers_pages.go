package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"wisputer/internal/auth"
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
	CSRF       string
}

func (s *Server) buildDashboard(ctx http.Request) dashboardData {
	_ = ctx
	d := dashboardData{
		Translator: s.langForReq(&ctx),
		O:          s.Sys.Collect(ctx.Context()),
		Update:     gh0st.LoadUpdateState(s.P),
		Progress:   gh0st.UpdateProgress(s.P),
	}
	if sess := sessionFrom(&ctx); sess != nil {
		d.CSRF = sess.CSRF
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
	Icon bool // PNG icon available at /apps/{stem}/icon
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
	sess := sessionFrom(r)
	_ = sess
	tr := s.langForReq(r)
	snap := gh0st.LoadSnapshot(s.P)
	d := appsData{Translator: tr, Gh0stOS: snap.Gh0stOS, Pins: snap.Pins, InputMethods: snap.InputMethods}
	for _, a := range snap.Apps {
		st := snap.States[a.Stem]
		// Hide NoDisplay apps from the list unless they are ours (system entries stay visible).
		if a.NoDisplay && !a.Ours {
			continue
		}
		d.Rows = append(d.Rows, appRow{App: a, St: st, Icon: a.IconKind == "png"})
	}
	if snap.Gh0stOS && snap.SettingsBroken {
		d.Warnings = append(d.Warnings, tr.T("settings.json 无法解析，已按默认权限显示；为避免覆盖损坏文件，相关写入会被拒绝。", "settings.json could not be parsed; default permissions are shown and writes that would overwrite the broken file are refused."))
	}
	if snap.Gh0stOS && snap.ConfigBroken {
		d.Warnings = append(d.Warnings, tr.T("config.json 无法解析，已按默认值显示。", "config.json could not be parsed; defaults are shown."))
	}
	if snap.Gh0stOS && snap.RootListsBad {
		d.Warnings = append(d.Warnings, tr.T("有 root 名单文件（/etc/gh0st/*）不受 root 保护或不可读，已按空名单处理。", "A root-owned list under /etc/gh0st is missing root-only protection or unreadable and is treated as empty."))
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
	Action       string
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
	d := appDetailData{Translator: tr, Gh0stOS: snap.Gh0stOS, App: app, St: snap.States[app.Stem], Icon: app.IconKind == "png",
		InputMethods: snap.InputMethods, Pins: snap.Pins, Action: "/apps/" + app.Stem + "/action"}
	if snap.Gh0stOS && (snap.SettingsBroken || snap.ConfigBroken) {
		d.Warnings = append(d.Warnings, tr.T("用户配置文件无法解析，写入会被拒绝以免覆盖损坏内容。", "A user config file could not be parsed; writes are refused so the broken file is not overwritten."))
	}
	if snap.Gh0stOS && snap.RootListsBad {
		d.Warnings = append(d.Warnings, tr.T("部分 root 名单不受保护或不可读，已按空名单处理。", "Some root-owned lists are not protected or unreadable and are treated as empty."))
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
	UploadsDisabled bool
}

func (s *Server) handleStore(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildStoreData(r)
	s.renderPage(w, r, http.StatusOK, "store.html", tr.T("M5 Store", "M5 Store"), "store", storePageData{Translator: tr, storeData: d})
}

func (s *Server) handleStoreStatusFragment(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildStoreData(r)
	data := struct {
		i18n.Translator
		storeData
	}{tr, d}
	s.renderPartial(w, "store.html", "store_status", data)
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
	Gh0stApp     *gh0st.App // installed app that matches this Store entry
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
		http.Redirect(w, r, "/store?msg="+tr.T("还没有 M5 应用列表，先刷新", "No M5 app list yet; refresh it first"), http.StatusSeeOther)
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

// --- packages & updates ------------------------------------------------------

type uploadView struct {
	Upload *Upload
	PlanOK bool
	Error  string
}

type packagesData struct {
	i18n.Translator
	Pkgs           []pkgRow
	TotalInstalled int
	Filtered       int
	Query          string
	Filter         string
	Page           int
	Pages          int
	PerPage        int
	CSRF           string
	MaxUploadMB    int
	DeviceUser     string
	Upload         *uploadView
	ActiveJob      *Job
	SearchResults  []aptSearchRow
	Upgradable     []aptUpgradeRow
	Storage        aptStorage
	Sources        []sourceFileView
}

func (s *Server) handlePackages(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildPackagesData(r, tr, nil)
	s.renderPage(w, r, http.StatusOK, "packages.html", tr.T("软件包", "Packages"), "packages", d)
}

func (s *Server) buildPackagesData(r *http.Request, tr i18n.Translator, up *uploadView) packagesData {
	cfg := s.Config()
	q := r.URL.Query()
	filter := strings.ToLower(strings.TrimSpace(q.Get("filter")))
	if filter != "removable" && filter != "protected" {
		filter = "all"
	}
	page := parseIntDefault(q.Get("page"), 1, 1, 1_000_000)
	d := packagesData{
		Translator: tr, Query: strings.TrimSpace(q.Get("q")), Filter: filter,
		Page: page, PerPage: 100, MaxUploadMB: cfg.Limits.MaxUploadMB,
		DeviceUser: cfg.Auth.DeviceUser, Upload: up, ActiveJob: s.Jobs.Running(),
	}
	if sess := sessionFrom(r); sess != nil {
		d.CSRF = sess.CSRF
	}
	rows, err := s.listPackages()
	if err != nil {
		d.Pkgs = nil
		return d
	}
	d.TotalInstalled = len(rows)
	needle := strings.ToLower(d.Query)
	filtered := make([]pkgRow, 0, len(rows))
	for _, p := range rows {
		if d.Filter == "removable" && !p.Removable {
			continue
		}
		if d.Filter == "protected" && !p.Protected {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Version+" "+p.Summary), needle) {
			continue
		}
		filtered = append(filtered, p)
	}
	d.Filtered = len(filtered)
	d.Pages = (len(filtered) + d.PerPage - 1) / d.PerPage
	if d.Pages < 1 {
		d.Pages = 1
	}
	if d.Page > d.Pages {
		d.Page = d.Pages
	}
	start := (d.Page - 1) * d.PerPage
	end := start + d.PerPage
	if start > len(filtered) {
		start = len(filtered)
	}
	if end > len(filtered) {
		end = len(filtered)
	}
	d.Pkgs = filtered[start:end]
	// An upload preview renders the packages template for its own result; do
	// not run apt simulations just to decorate that response.
	if up == nil {
		if r.URL.Query().Get("refresh") == "updates" {
			s.invalidateAptCache()
		}
		d.SearchResults = s.aptSearch(r.Context(), d.Query)
		d.Upgradable = s.aptUpgradable(r.Context())
		d.Storage = s.aptStorage()
		d.Sources = s.readSourceFiles()
	}
	return d
}

type packageJobView struct {
	i18n.Translator
	Job    *Job
	JobURL string
}

func (s *Server) packageJobViewFor(r *http.Request, tr i18n.Translator, id string) packageJobView {
	v := packageJobView{Translator: tr, JobURL: "/packages/jobs/" + id + "/fragment"}
	if j, ok := s.Jobs.Get(id); ok {
		v.Job = j
		return v
	}
	// The daemon may have restarted while apt/dpkg survived (KillMode=process).
	// Return the retained on-disk log as a terminal history record instead of
	// leaving the HTMX poll stuck on a 404.
	lines := []string{}
	if data, err := os.ReadFile(filepath.Join(s.P.StateDir, "jobs", id+".log")); err == nil {
		raw := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(raw) > 300 {
			raw = raw[len(raw)-300:]
		}
		lines = raw
	}
	v.Job = &Job{
		ID: id, Kind: "history", State: "history",
		Title: tr.T("服务重启前的软件包任务记录", "Package job record from before the service restart"),
		Lines: lines,
		Error: tr.T("服务重启后无法继续实时跟踪此任务；apt/dpkg 事务可能已完成或仍在后台运行，请刷新软件包列表确认。",
			"This job can no longer be followed live after the service restart; the apt/dpkg transaction may have finished or still be running. Refresh the package list to confirm."),
	}
	return v
}

func (s *Server) handlePackageJobModal(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	id := r.PathValue("id")
	if !safeJobID(id) {
		http.NotFound(w, r)
		return
	}
	s.renderPartial(w, "packages.html", "package_job_modal", s.packageJobViewFor(r, tr, id))
}

func (s *Server) handlePackageJobFragment(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	id := r.PathValue("id")
	if !safeJobID(id) {
		http.NotFound(w, r)
		return
	}
	v := s.packageJobViewFor(r, tr, id)
	if v.Job.State == "done" {
		w.Header().Set("HX-Refresh", "true")
	}
	s.renderPartial(w, "packages.html", "package_job_live", v)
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
	Poll     bool
}

func (s *Server) buildLogs(r *http.Request) logsData {
	tr := s.langForReq(r)
	q := r.URL.Query()
	src := "user"
	switch strings.ToLower(strings.TrimSpace(q.Get("source"))) {
	case "system":
		src = "system"
	case "dmesg", "kernel":
		src = "dmesg"
	default:
		src = "user"
	}
	unit := r.URL.Query().Get("unit")
	userUnit := s.P.UserJournalUnit()
	if src == "user" {
		if unit != "gh0st.service" && unit != "APPLaunch.service" {
			unit = userUnit
		}
	} else if src == "system" && unit != "" {
		// keep only allowlisted units
		ok := false
		for _, u := range gh0st.SystemLogUnits {
			if u == unit {
				ok = true
			}
		}
		if !ok {
			unit = ""
		}
	} else {
		unit = ""
	}
	lines := parseIntDefault(q.Get("lines"), 200, 20, 2000)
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
		Listen         string
		LanOnly        bool
		AllowedCount   int
		TLSEnabled     bool
		CertPath       string
		CertFP         string
		DeviceUser     string
		DeviceAuthOn   bool
		RememberDays   int
		TemporaryHours int
		MaxUploadMB    int
		MaxTerminal    int
		SessionCount   int
		RootMode       bool
	}
	Sessions   []sessionView
	Passkeys   []auth.PasskeyCredential
	CurrentID  string
	StateDir   string
	ConfigFile string
	ConfigPath string
	Web        WebStatus
}

type sessionView struct {
	ID         string
	Kind       string
	Persistent bool
	IP         string
	UserAgent  string
	Created    time.Time
	LastSeen   time.Time
	Current    bool
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	cfg := s.Config()
	sess := sessionFrom(r)
	d := settingsData{Translator: tr, CurrentID: sess.ID,
		StateDir: s.P.StateDir, ConfigFile: s.cfgPath, ConfigPath: s.P.ConfigFile,
		Passkeys: s.Passkeys.List(), Web: s.WebStatus()}
	certFP := ""
	if cfg.TLS.Enabled {
		if fp, err := certFingerprint(cfg.TLS.Cert); err == nil {
			certFP = fp
		}
	}
	now := s.nowTime()
	for _, sn := range s.Sessions.List(now) {
		d.Sessions = append(d.Sessions, sessionView{ID: sn.ID, Kind: sn.Kind, Persistent: sn.Persistent, IP: sn.IP, UserAgent: sn.UserAgent,
			Created: sn.Created, LastSeen: sn.LastSeen, Current: sn.ID == sess.ID})
	}
	// Keep listing stable: current session first, then newest.
	for i := 1; i < len(d.Sessions); i++ {
		for j := i; j > 0; j-- {
			a, b := d.Sessions[j-1], d.Sessions[j]
			if (b.Current && !a.Current) || (a.Current == b.Current && b.LastSeen.After(a.LastSeen)) {
				d.Sessions[j-1], d.Sessions[j] = b, a
			} else {
				break
			}
		}
	}
	d.Config = &struct {
		Listen         string
		LanOnly        bool
		AllowedCount   int
		TLSEnabled     bool
		CertPath       string
		CertFP         string
		DeviceUser     string
		DeviceAuthOn   bool
		RememberDays   int
		TemporaryHours int
		MaxUploadMB    int
		MaxTerminal    int
		SessionCount   int
		RootMode       bool
	}{
		Listen: cfg.Listen, LanOnly: cfg.LanOnly, AllowedCount: len(cfg.AllowedCIDRs), TLSEnabled: cfg.TLS.Enabled,
		CertPath: cfg.TLS.Cert, CertFP: certFP, DeviceUser: cfg.Auth.DeviceUser, DeviceAuthOn: cfg.Auth.AllowDevicePassword,
		RememberDays: cfg.Session.RememberDays, TemporaryHours: cfg.Session.TemporaryHours, MaxUploadMB: cfg.Limits.MaxUploadMB,
		MaxTerminal: cfg.Limits.MaxTerminalSessions, SessionCount: len(d.Sessions), RootMode: gh0st.IsRoot(),
	}
	s.renderPage(w, r, http.StatusOK, "settings.html", tr.T("设置与关于", "Settings & About"), "settings", d)
}

// certFingerprint delegates to the config helper.
func certFingerprint(path string) (string, error) {
	if path == "" {
		return "", os.ErrNotExist
	}
	return config.CertFingerprint(path)
}

// --- jobs --------------------------------------------------------------------

func safeJobID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
