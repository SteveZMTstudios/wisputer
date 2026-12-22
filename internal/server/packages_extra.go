package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/runner"
)

type aptSearchRow struct {
	Name, Version, Summary string
	Installed, Protected   bool
	Reason                 string
}

type aptUpgradeRow struct {
	Name, From, To string
}

type sourceFileView struct {
	Path, Key, Name, Content string
	Editable                 bool
}

type aptStorage struct {
	Total, Free, Avail uint64
	UsedPercent        float64
	Path               string
}

var searchQueryRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,63}$`)

func (s *Server) aptSearch(ctx context.Context, q string) []aptSearchRow {
	q = strings.TrimSpace(q)
	if !searchQueryRe.MatchString(q) {
		return nil
	}
	res := s.Runner.Run(ctx, runner.Request{
		Path: "/usr/bin/apt-cache", Args: []string{"search", "--names-only", q},
		Env: runner.CleanEnv(""), Timeout: 12 * time.Second,
	})
	if res.ExitCode != 0 || len(res.Stdout) == 0 {
		return nil
	}
	installed, _ := gh0st.LoadDpkgStatus(s.P.DpkgStatus)
	rows := []aptSearchRow{}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		name, summary, ok := strings.Cut(strings.TrimSpace(line), " - ")
		if !ok || !gh0st.ValidPackage(name) {
			continue
		}
		row := aptSearchRow{Name: name, Summary: summary}
		if why := gh0st.ProtectionReason(name); why != "" {
			row.Protected = true
			row.Reason = why
		}
		if p, ok := installed[name]; ok && p.Installed {
			row.Installed = true
			row.Version = p.Version
		}
		rows = append(rows, row)
		if len(rows) >= 60 {
			break
		}
	}
	return rows
}

func parseUpgradable(out string) []aptUpgradeRow {
	var rows []aptUpgradeRow
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "Inst" || seen[f[1]] {
			continue
		}
		from, to := "", ""
		if i := strings.Index(line, "["); i >= 0 {
			if j := strings.Index(line[i:], "]"); j > 0 {
				from = line[i+1 : i+j]
			}
		}
		if i := strings.Index(line, "("); i >= 0 {
			rest := line[i+1:]
			if j := strings.Index(rest, " "); j > 0 {
				to = rest[:j]
			} else if j := strings.Index(rest, ")"); j > 0 {
				to = rest[:j]
			}
		}
		seen[f[1]] = true
		rows = append(rows, aptUpgradeRow{Name: f[1], From: from, To: to})
		if len(rows) >= 200 {
			break
		}
	}
	return rows
}

// parseUpgradableList parses `apt list --upgradable` lines:
//
//	zerodesk/trixie-updates 0.10.1 arm64 [upgradable from: 0.9.0]
func parseUpgradableList(out string) []aptUpgradeRow {
	var rows []aptUpgradeRow
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "[upgradable from:") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		name := f[0]
		if i := strings.Index(name, "/"); i > 0 {
			name = name[:i]
		}
		if !gh0st.ValidPackage(name) || seen[name] {
			continue
		}
		from := ""
		if i := strings.Index(line, "[upgradable from:"); i >= 0 {
			rest := line[i+len("[upgradable from:"):]
			if j := strings.Index(rest, "]"); j >= 0 {
				from = strings.TrimSpace(rest[:j])
			}
		}
		seen[name] = true
		rows = append(rows, aptUpgradeRow{Name: name, From: from, To: f[1]})
		if len(rows) >= 200 {
			break
		}
	}
	return rows
}

func (s *Server) invalidateAptCache() {
	s.aptMu.Lock()
	s.aptCache = nil
	s.aptCacheAt = time.Time{}
	s.aptMu.Unlock()
}

func (s *Server) aptUpgradable(ctx context.Context) []aptUpgradeRow {
	// `apt list --upgradable` takes ~3 s on the Cardputer Zero while the apt-get
	// simulation takes ~8 s, so use the list command and cache the result for
	// a couple of minutes (invalidated after package jobs and index refresh).
	s.aptMu.Lock()
	if !s.aptCacheAt.IsZero() && time.Since(s.aptCacheAt) < 2*time.Minute {
		rows := append([]aptUpgradeRow(nil), s.aptCache...)
		s.aptMu.Unlock()
		return rows
	}
	old := append([]aptUpgradeRow(nil), s.aptCache...)
	s.aptMu.Unlock()
	res := s.Runner.Run(ctx, runner.Request{
		Path: "/usr/bin/apt",
		Args: []string{"list", "--upgradable"},
		Env:  runner.CleanEnv(""), Timeout: 15 * time.Second,
	})
	if res.ExitCode != 0 && len(res.Stdout) == 0 {
		return old
	}
	rows := parseUpgradableList(string(res.Stdout))
	// Protected OS packages are not offered as one-click upgrades here; they
	// are managed by the OS update mechanism and the named-install handler
	// rejects them anyway.
	filtered := rows[:0]
	for _, r := range rows {
		if gh0st.ProtectionReason(r.Name) == "" {
			filtered = append(filtered, r)
		}
	}
	rows = filtered
	s.aptMu.Lock()
	s.aptCache = rows
	s.aptCacheAt = time.Now()
	s.aptMu.Unlock()
	return rows
}

func (s *Server) aptStorage() aptStorage {
	path := s.P.StateDir
	if path == "" {
		path = s.P.Home
	}
	total, free, avail, err := diskSpace(path)
	if err != nil || total == 0 {
		return aptStorage{Path: path}
	}
	used := total - free
	denom := used + avail
	pct := 0.0
	if denom > 0 {
		pct = float64(used) / float64(denom) * 100
	}
	return aptStorage{Total: total, Free: free, Avail: avail, UsedPercent: pct, Path: path}
}

func (s *Server) readSourceFiles() []sourceFileView {
	var out []sourceFileView
	add := func(path, key string, editable bool) {
		if b, err := os.ReadFile(path); err == nil {
			out = append(out, sourceFileView{Path: path, Key: key, Name: filepath.Base(path), Content: string(b), Editable: editable})
		}
	}
	add(s.P.SourcesTxt, "sources.list", true)
	if ents, err := os.ReadDir(s.P.SourcesDir); err == nil {
		for _, e := range ents {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if strings.HasSuffix(e.Name(), ".list") || strings.HasSuffix(e.Name(), ".sources") {
				add(filepath.Join(s.P.SourcesDir, e.Name()), "sources.list.d/"+e.Name(), true)
			}
		}
	}
	if s.P.DpkgStatus != "" {
		add("/etc/dpkg/dpkg.cfg", "dpkg.cfg", true)
	}
	return out
}

// installPackageByName installs a repository package through the live job modal.
func (s *Server) installPackageByName(r *http.Request, tr i18n.Translator, name, password string, upgrade bool) (*Job, *svcErr) {
	name = strings.TrimSpace(name)
	if !gh0st.ValidPackage(name) {
		return nil, errBad(tr.T("无效的包名", "Invalid package name"))
	}
	// The .deb and remove paths enforce this policy; named installs and
	// upgrades must do the same or a web button could change/update protected
	// system packages (including the shell, sudo and kernels).
	if why := gh0st.ProtectionReason(name); why != "" {
		return nil, errBad(tr.Tf("%s 受保护：%s", "%s is protected: %s", name, why))
	}
	plan, err := s.Sudoer.SimulateInstall(r.Context(), name)
	if err != nil {
		return nil, errFail(err.Error())
	}
	if perr := gh0st.CheckInstallPlan(plan); perr != nil {
		return nil, errConflict(perr.Error())
	}
	argv := s.Sudoer.AptInstallNameArgv(name)
	title := tr.Tf("安装软件包 %s", "Install package %s", name)
	if upgrade {
		argv = s.Sudoer.AptUpgradeArgv(name)
		title = tr.Tf("升级软件包 %s", "Upgrade package %s", name)
	}
	limKey := s.privKey(r)
	if e := s.verifySudoPassword(r, tr, password, limKey); e != nil {
		return nil, e
	}
	s.PrivLim.Success(limKey)
	s.invalidateAptCache()
	sudoPath, args := s.Sudoer.SudoArgv(argv)
	stdin := s.Sudoer.PasswordStdin([]byte(password))
	job, err := s.Jobs.StartPackageJob("install", title, "/", append([]string{sudoPath}, args...), stdin, func() {
		s.Sudoer.Clear(context.Background())
		s.invalidateAptCache()
	})
	for i := range stdin {
		stdin[i] = 0
	}
	if err != nil {
		s.Sudoer.Clear(context.Background())
		return nil, errFail(err.Error())
	}
	return job, nil
}

func (s *Server) startAptUpdate(r *http.Request, tr i18n.Translator, password string) (*Job, *svcErr) {
	limKey := s.privKey(r)
	if e := s.verifySudoPassword(r, tr, password, limKey); e != nil {
		return nil, e
	}
	s.PrivLim.Success(limKey)
	s.invalidateAptCache()
	sudoPath, args := s.Sudoer.SudoArgv(s.Sudoer.AptUpdateArgv())
	stdin := s.Sudoer.PasswordStdin([]byte(password))
	job, err := s.Jobs.StartPackageJob("refresh", tr.T("刷新 APT 软件源索引", "Refresh APT package index"), "/", append([]string{sudoPath}, args...), stdin, func() {
		s.Sudoer.Clear(context.Background())
		s.invalidateAptCache()
	})
	for i := range stdin {
		stdin[i] = 0
	}
	if err != nil {
		return nil, errFail(err.Error())
	}
	return job, nil
}

func (s *Server) renderPackageJob(w http.ResponseWriter, r *http.Request, job *Job) {
	tr := s.langForReq(r)
	s.renderPartial(w, "packages.html", "package_job_modal", packageJobView{
		Translator: tr, Job: job, JobURL: "/packages/jobs/" + job.ID + "/fragment",
	})
}

func (s *Server) handlePackageInstallName(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	name := formField(r, "name")
	upgrade := formField(r, "upgrade") == "1"
	password := formField(r, "password")
	job, serr := s.installPackageByName(r, tr, name, password, upgrade)
	if serr != nil {
		s.handleActionSvcErr(w, r, serr, "/packages/install-name",
			map[string]string{"name": name, "upgrade": map[bool]string{true: "1", false: "0"}[upgrade]}, "sudo",
			tr.T("安装/升级软件包需要设备用户密码（由 sudo 校验）。", "Installing/upgrading a package requires the device user's password (checked by sudo)."))
		return
	}
	s.renderPackageJob(w, r, job)
}

func (s *Server) handlePackageAptUpdate(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	job, serr := s.startAptUpdate(r, tr, formField(r, "password"))
	if serr != nil {
		s.handleActionSvcErr(w, r, serr, "/packages/apt-update", nil, "sudo",
			tr.T("刷新 APT 索引需要设备用户密码（由 sudo 校验）。", "Refreshing the APT index requires the device user's password (checked by sudo)."))
		return
	}
	s.renderPackageJob(w, r, job)
}

func (s *Server) handlePackageSourceSave(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	which := formField(r, "file")
	content := formField(r, "content")
	password := formField(r, "password")
	var path string
	switch {
	case which == "sources.list":
		path = s.P.SourcesTxt
	case strings.HasPrefix(which, "dpkg.cfg"):
		path = "/etc/dpkg/dpkg.cfg"
	case strings.HasPrefix(which, "sources.list.d/") && validSourceName(strings.TrimPrefix(which, "sources.list.d/")):
		path = filepath.Join(s.P.SourcesDir, strings.TrimPrefix(which, "sources.list.d/"))
	default:
		s.redirectFlash(w, r, "/packages", "danger", tr.T("无效的 apt/dpkg 配置文件", "Invalid apt/dpkg configuration file"))
		return
	}
	if len(content) > 64*1024 || strings.ContainsRune(content, 0) {
		s.redirectFlash(w, r, "/packages", "danger", tr.T("配置文件内容无效或超过 64 KB", "Configuration content is invalid or exceeds 64 KB"))
		return
	}
	limKey := s.privKey(r)
	if e := s.verifySudoPassword(r, tr, password, limKey); e != nil {
		s.handleActionSvcErr(w, r, e, "/packages/source-save",
			map[string]string{"file": which, "content": content}, "sudo",
			tr.T("修改 apt/dpkg 源配置需要设备用户密码（由 sudo 校验）。", "Saving apt/dpkg source configuration requires the device user's password (checked by sudo)."))
		return
	}
	s.PrivLim.Success(limKey)
	var argv []string
	if gh0st.IsRoot() {
		argv = []string{"/usr/bin/tee", path}
	} else {
		sudoPath, args := s.Sudoer.SudoArgv([]string{"/usr/bin/tee", path})
		argv = append([]string{sudoPath}, args...)
	}
	stdin := append(s.Sudoer.PasswordStdin([]byte(password)), []byte(content)...)
	res := s.Runner.Run(r.Context(), runner.Request{Path: argv[0], Args: argv[1:], Stdin: stdin, Env: runner.CleanEnv(s.P.Home), Timeout: 8 * time.Second})
	for i := range stdin {
		stdin[i] = 0
	}
	s.Sudoer.Clear(context.Background())
	if res.ExitCode != 0 {
		s.redirectFlash(w, r, "/packages", "danger", tr.T("保存源配置失败：", "Failed to save source configuration: ")+runner.Sanitize(string(res.Stderr), 160))
		return
	}
	s.redirectFlash(w, r, "/packages", "success", tr.Tf("已保存 %s", "Saved %s", which))
}

var sourceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,59}\.(list|sources)$`)

func validSourceName(name string) bool {
	return sourceNameRe.MatchString(name) && !strings.Contains(name, "..")
}
