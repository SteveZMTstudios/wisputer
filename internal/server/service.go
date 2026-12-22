package server

import (
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/runner"
)

// svcErr is a domain error with an HTTP classification shared by the JSON API
// and the HTML handlers. Messages are already localized by the service call.
type svcErr struct {
	Status  int
	Code    string
	Message string
	RetryIn int
}

func (e *svcErr) Error() string { return e.Message }

func errReauth(tr i18n.Translator) *svcErr {
	return &svcErr{Status: http.StatusUnauthorized, Code: "reauth_required",
		Message: tr.T("需要设备密码", "Device password required")}
}
func errWrong(msg string) *svcErr {
	return &svcErr{Status: http.StatusUnauthorized, Code: "wrong_password", Message: msg}
}
func errLocked(msg string, retry int) *svcErr {
	return &svcErr{Status: http.StatusTooManyRequests, Code: "locked", Message: msg, RetryIn: retry}
}
func errBad(msg string) *svcErr {
	return &svcErr{Status: http.StatusBadRequest, Code: "bad_request", Message: msg}
}
func errConflict(msg string) *svcErr {
	return &svcErr{Status: http.StatusConflict, Code: "conflict", Message: msg}
}
func errFail(msg string) *svcErr {
	return &svcErr{Status: http.StatusInternalServerError, Code: "failed", Message: msg}
}
func errNotFound(tr i18n.Translator) *svcErr {
	return &svcErr{Status: http.StatusNotFound, Code: "not_found",
		Message: tr.T("没有找到", "Not found")}
}

func privToErr(res privResult, tr i18n.Translator) *svcErr {
	switch res.Outcome {
	case privNeedPassword:
		return errReauth(tr)
	case privWrongPassword:
		return errWrong(tr.T("设备密码错误", "Wrong device password"))
	case privLocked:
		return errLocked(tr.Tf("操作过于频繁，%d 秒后重试", "Too many attempts; retry in %d s", res.RetryIn), res.RetryIn)
	default:
		return errFail(res.Message)
	}
}

func (s *Server) privKey(r *http.Request) string {
	ip := "unknown"
	if pip := clientIP(r); pip != nil {
		ip = pip.String()
	}
	return "priv:" + ip
}

// appAction performs one application action. It is shared by the HTML form
// handler and the JSON API (TUI).
func (s *Server) appAction(ctx context.Context, r *http.Request, tr i18n.Translator, stem, action, value, password string) (string, *svcErr) {
	apps, err := gh0st.ScanApps(s.P)
	if err != nil {
		return "", errFail(tr.T("读取应用列表失败: ", "Failed to read app list: ") + err.Error())
	}
	app, ok := gh0st.FindStem(apps, stem)
	if !ok {
		return "", errNotFound(tr)
	}
	if action == "open" || action == "stop" {
		if !s.P.IsGh0stOS() {
			return "", &svcErr{Status: http.StatusConflict, Code: "requires_gh0st_os",
				Message: tr.T("原厂 Cardputer Zero 系统不提供在此打开或停止应用的接口；请使用设备上的 APPLaunch。",
					"Opening or stopping apps from wisputer requires Gh0st OS; use APPLaunch on the stock Cardputer Zero system.")}
		}
		return "", &svcErr{Status: http.StatusConflict, Code: "app_control_unavailable",
			Message: tr.T("Gh0st shell 没有公开的外部启停接口；请在设备主屏幕或多任务切换器中操作应用。置顶、文件夹、后台运行和权限设置可在此修改。",
				"The Gh0st shell exposes no external app start/stop interface; use the device home screen or app switcher. Pinning, folders, background and permission settings can be changed here.")}
	}
	if !s.P.IsGh0stOS() {
		return "", errBad(tr.T("此设置仅适用于 Gh0st OS", "This setting is available only on Gh0st OS"))
	}
	limKey := s.privKey(r)
	switch action {
	case "pin", "unpin":
		var msg string
		err := gh0st.ModifyPins(s.P, func(pins []string) ([]string, error) {
			idx := -1
			for i, p := range pins {
				if p == app.File {
					idx = i
					break
				}
			}
			if action == "pin" && idx < 0 {
				pins = append(pins, app.File)
				msg = tr.Tf("已置顶 %s", "Pinned %s", app.Name)
			} else if action == "unpin" && idx >= 0 {
				pins = append(pins[:idx], pins[idx+1:]...)
				msg = tr.Tf("已取消置顶 %s", "Unpinned %s", app.Name)
			} else if action == "pin" {
				msg = tr.Tf("%s 已经置顶", "%s is already pinned", app.Name)
			} else {
				msg = tr.Tf("%s 未置顶", "%s was not pinned", app.Name)
			}
			return pins, nil
		})
		if err != nil {
			return "", errFail(tr.T("保存置顶失败: ", "Failed to save pins: ") + err.Error())
		}
		s.reloadShell(ctx)
		return msg, nil

	case "reload_shell":
		if err := s.reloadShellE(ctx); err != nil {
			return "", errFail(tr.T("重载 Gh0st shell 失败: ", "Failed to reload the Gh0st shell: ") + err.Error())
		}
		return tr.T("已通知 Gh0st shell 重新加载配置与应用列表", "Asked the Gh0st shell to reload its configuration and app list"), nil

	case "folder":
		folder, ok := gh0st.ValidFolder(value)
		if !ok {
			return "", errBad(tr.T("文件夹名无效（最长 32 字符，不能包含 / 或控制字符）", "Invalid folder name (max 32 characters, no slashes or control characters)"))
		}
		key := gh0st.AppKey(app.File, "folder")
		err := gh0st.UpdateUserFile(s.P, gh0st.FileConfig, func(d gh0st.Dotted) error {
			if folder == "" {
				delete(d, key)
			} else {
				d[key] = folder
			}
			return nil
		})
		if err != nil {
			return "", errFail(tr.T("保存文件夹失败: ", "Failed to save folder: ") + err.Error())
		}
		s.reloadShell(ctx)
		if folder == "" {
			return tr.Tf("%s 已移出文件夹", "%s removed from its folder", app.Name), nil
		}
		return tr.Tf("%s 已放入文件夹 %s", "%s placed in folder %s", app.Name, folder), nil

	case "background":
		on, err := parseOnOff(value)
		if err != nil {
			return "", errBad(tr.T("需要 on 或 off", "Expected on or off"))
		}
		key := gh0st.AppKey(app.File, "background")
		err = gh0st.UpdateUserFile(s.P, gh0st.FileConfig, func(d gh0st.Dotted) error {
			d[key] = on
			return nil
		})
		if err != nil {
			return "", errFail(tr.T("保存后台运行设置失败: ", "Failed to save background setting: ") + err.Error())
		}
		s.reloadShell(ctx)
		if on {
			return tr.Tf("%s：允许后台运行（下次启动生效）", "%s: may run in the background (takes effect on next start)", app.Name), nil
		}
		return tr.Tf("%s：不允许后台运行（下次启动生效）", "%s: may not run in the background (takes effect on next start)", app.Name), nil

	case "network", "camera", "mic", "input", "keyboard":
		on, err := parseOnOff(value)
		if err != nil {
			return "", errBad(tr.T("需要 on 或 off", "Expected on or off"))
		}
		if app.Ours && (action == "input" || action == "keyboard") {
			return "", errBad(tr.T("Gh0st 自家应用没有这个开关", "Built-in Gh0st apps do not have this switch"))
		}
		key := gh0st.AppKey(app.File, action)
		err = gh0st.UpdateUserFile(s.P, gh0st.FileSettings, func(d gh0st.Dotted) error {
			d[key] = on
			return nil
		})
		if err != nil {
			return "", errFail(tr.T("保存权限设置失败: ", "Failed to save permission setting: ") + err.Error())
		}
		s.reloadShell(ctx)
		labels := map[string][2]string{
			"network": {"网络", "Network"}, "camera": {"相机", "Camera"}, "mic": {"麦克风", "Microphone"},
			"input": {"输入法", "Input methods"}, "keyboard": {"直接键盘", "Direct keyboard"},
		}
		state := tr.T("关闭", "off")
		if on {
			state = tr.T("开启", "on")
		}
		return tr.Tf("%s：%s 已%s（下次启动生效）", "%s: %s %s (takes effect on next start)",
			app.Name, tr.T(labels[action][0], labels[action][1]), state), nil

	case "isolation":
		on, err := parseOnOff(value)
		if err != nil {
			return "", errBad(tr.T("需要 on 或 off", "Expected on or off"))
		}
		if app.BuiltIn() {
			return "", errBad(tr.T("内置应用始终在沙箱外运行，不能修改隔离", "Built-in apps always run outside the sandbox; isolation cannot be changed"))
		}
		state := "on"
		if !on {
			state = "off"
		}
		res := s.runHelperAction(r, tr, []string{"isolation", app.Stem, state}, password, limKey)
		if res.Outcome != privOK {
			return "", privToErr(res, tr)
		}
		if on {
			return tr.Tf("%s：已重新开启沙箱（下次启动生效）", "%s: sandbox re-enabled (takes effect on next start)", app.Name), nil
		}
		return tr.Tf("%s：已退出沙箱（下次启动生效）", "%s: removed from the sandbox (takes effect on next start)", app.Name), nil

	case "nettools":
		on, err := parseOnOff(value)
		if err != nil {
			return "", errBad(tr.T("需要 on 或 off", "Expected on or off"))
		}
		if !app.Asks("nettools") {
			return "", errBad(tr.T("该应用没有声明 Network tools 权限", "This app does not declare Network tools"))
		}
		state := "on"
		if !on {
			state = "off"
		}
		res := s.runHelperAction(r, tr, []string{"nettools", app.Stem, state}, password, limKey)
		if res.Outcome != privOK {
			return "", privToErr(res, tr)
		}
		if on {
			return tr.Tf("%s：已授予 Network tools（下次启动生效）", "%s: Network tools granted (takes effect on next start)", app.Name), nil
		}
		return tr.Tf("%s：已撤销 Network tools", "%s: Network tools revoked", app.Name), nil

	case "root":
		mode := strings.TrimSpace(value)
		if mode != "never" && mode != "ask" && mode != "always" {
			return "", errBad(tr.T("无效的 Root access 模式", "Invalid Root access mode"))
		}
		if app.Ours {
			return "", errBad(tr.T("Gh0st 自家应用没有 Root access 选项", "Built-in Gh0st apps have no Root access option"))
		}
		res := s.runHelperAction(r, tr, []string{"root", app.Stem, mode}, password, limKey)
		if res.Outcome != privOK {
			return "", privToErr(res, tr)
		}
		return tr.Tf("%s：Root access 已设为 %s", "%s: Root access set to %s", app.Name, mode), nil

	default:
		return "", errBad(tr.T("未知操作", "Unknown action"))
	}
}

func parseOnOff(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "true", "1", "yes":
		return true, nil
	case "off", "false", "0", "no":
		return false, nil
	}
	return false, errors.New("on/off")
}

func (s *Server) reloadShellE(ctx context.Context) error {
	if !s.P.IsGh0stOS() {
		return errors.New("the Gh0st shell is available only on Gh0st OS")
	}
	_, err := gh0st.ReloadShell(ctx, s.Runner, s.P)
	return err
}

func (s *Server) reloadShell(ctx context.Context) {
	if _, err := gh0st.ReloadShell(ctx, s.Runner, s.P); err != nil {
		s.log.Warn("reload gh0st shell failed", "err", err)
	}
}

func validMirror(m string) bool {
	return m == "" || m == "auto" || m == "github" || m == "china"
}

// storeAction performs one M5 Store action through gh0st-helper.
func (s *Server) storeAction(ctx context.Context, r *http.Request, tr i18n.Translator, action, pkg, mirror, password string) (string, *svcErr) {
	if !s.P.IsGh0stOS() {
		return "", errBad(tr.T("M5 Store 管理仅适用于 Gh0st OS；原厂 Cardputer Zero 系统使用设备上的 App Store。",
			"M5 Store management is available only on Gh0st OS; on the stock Cardputer Zero system, use the App Store on the device."))
	}
	if !validMirror(mirror) {
		return "", errBad(tr.T("无效的镜像选项", "Invalid mirror choice"))
	}
	limKey := s.privKey(r)
	var verb []string
	switch action {
	case "refresh":
		verb = []string{"store-refresh"}
		if mirror == "github" || mirror == "china" {
			verb = append(verb, "--mirror", mirror)
		}
	case "install":
		if !gh0st.ValidPackage(pkg) {
			return "", errBad(tr.T("无效的包名", "Invalid package name"))
		}
		view := gh0st.LoadStoreView(s.P)
		if view.Catalog == nil {
			return "", errConflict(tr.T("还没有 M5 应用列表，先刷新", "No M5 app list yet; refresh it first"))
		}
		app, ok := view.Catalog.Find(pkg)
		if !ok {
			return "", errBad(tr.T("该应用不在 M5 应用列表中", "That app is not in the M5 app list"))
		}
		verb = []string{"store-install"}
		if mirror == "github" || mirror == "china" || mirror == "auto" {
			verb = append(verb, "--mirror", mirror)
		}
		verb = append(verb, app.Package)
	case "remove":
		if !gh0st.ValidPackage(pkg) {
			return "", errBad(tr.T("无效的包名", "Invalid package name"))
		}
		view := gh0st.LoadStoreView(s.P)
		if view.Catalog == nil {
			return "", errConflict(tr.T("还没有 M5 应用列表，先刷新", "No M5 app list yet; refresh it first"))
		}
		if _, ok := view.Catalog.Find(pkg); !ok {
			return "", errBad(tr.T("该应用不在 M5 应用列表中", "That app is not in the M5 app list"))
		}
		verb = []string{"store-remove", pkg}
	case "upgrade":
		verb = []string{"store-upgrade"}
		if mirror == "github" || mirror == "china" || mirror == "auto" {
			verb = append(verb, "--mirror", mirror)
		}
	default:
		return "", errBad(tr.T("未知的 Store 操作", "Unknown Store action"))
	}
	res := s.runHelperAction(r, tr, verb, password, limKey)
	if res.Outcome != privOK {
		return "", privToErr(res, tr)
	}
	switch action {
	case "refresh":
		return tr.T("已请求刷新 M5 应用列表", "Asked the engine to refresh the M5 app list"), nil
	case "install":
		return tr.Tf("已请求安装 %s", "Asked the engine to install %s", pkg), nil
	case "remove":
		return tr.Tf("已请求卸载 %s", "Asked the engine to remove %s", pkg), nil
	default:
		return tr.T("已请求更新全部 Store 应用", "Asked the engine to update all Store apps"), nil
	}
}

// updateAction starts Gh0st's update engine via gh0st-helper.
func (s *Server) updateAction(ctx context.Context, r *http.Request, tr i18n.Translator, action, password string) (string, *svcErr) {
	if !s.P.IsGh0stOS() {
		return "", errBad(tr.T("系统更新引擎仅适用于 Gh0st OS；原厂 Cardputer Zero 系统使用设备上的软件更新功能。",
			"The Gh0st update engine is available only on Gh0st OS; on the stock Cardputer Zero system, use the device's own update feature."))
	}
	limKey := s.privKey(r)
	var verb []string
	switch action {
	case "check":
		verb = []string{"update-check"}
	case "install":
		verb = []string{"update-install"}
	case "stop":
		verb = []string{"update-stop"}
	default:
		return "", errBad(tr.T("未知的更新操作", "Unknown update action"))
	}
	res := s.runHelperAction(r, tr, verb, password, limKey)
	if res.Outcome != privOK {
		return "", privToErr(res, tr)
	}
	switch action {
	case "check":
		return tr.T("已开始检查系统更新", "Started checking for system updates"), nil
	case "install":
		return tr.T("已开始安装系统更新（在独立系统单元中运行）", "Started installing system updates (runs in its own system unit)"), nil
	default:
		return tr.T("已请求停止更新检查或下载", "Asked the engine to stop checking or downloading"), nil
	}
}

// --- package removal and upload install -------------------------------------

// verifySudoPassword wraps Sudoer.VerifyPassword with web backoff.
func (s *Server) verifySudoPassword(r *http.Request, tr i18n.Translator, password, limKey string) *svcErr {
	now := s.nowTime()
	if wait, ok := s.PrivLim.Check(limKey, now); !ok {
		secs := int(math.Ceil(wait.Seconds()))
		return errLocked(tr.Tf("特权操作尝试过于频繁，%d 秒后重试", "Too many privileged attempts; retry in %d s", secs), secs)
	}
	if password == "" {
		return errReauth(tr)
	}
	ok, msg := s.Sudoer.VerifyPassword(r.Context(), []byte(password))
	if !ok {
		s.PrivLim.Fail(limKey, now)
		if msg == "" || strings.Contains(strings.ToLower(msg), "password") || strings.Contains(strings.ToLower(msg), "sorry") {
			return errWrong(tr.T("设备密码错误", "Wrong device password"))
		}
		return errFail(tr.T("无法通过校验: ", "Password check failed: ") + msg)
	}
	return nil
}

// prepareSudo performs the shared privileged-command preamble exactly once:
// rate-limit check, sudo password verification, limiter success, sudo argv and
// password stdin. Callers must zero/clear the returned stdin/credentials after
// handing them to runner.Run or JobManager.StartPackageJob.
func (s *Server) prepareSudo(r *http.Request, tr i18n.Translator, password string, argv []string) (string, []string, []byte, *svcErr) {
	limKey := s.privKey(r)
	if e := s.verifySudoPassword(r, tr, password, limKey); e != nil {
		return "", nil, nil, e
	}
	s.PrivLim.Success(limKey)
	path, args := s.Sudoer.SudoArgv(argv)
	return path, args, s.Sudoer.PasswordStdin([]byte(password)), nil
}

func zeroStdin(stdin []byte) {
	for i := range stdin {
		stdin[i] = 0
	}
}

// runSudo is the single synchronous privileged-command path used by services
// and process signals. The sudo timestamp and password buffer are always
// cleared, including on timeout or error.
func (s *Server) runSudo(ctx context.Context, r *http.Request, tr i18n.Translator, argv []string, password string, timeout time.Duration) (runner.Result, *svcErr) {
	path, args, stdin, serr := s.prepareSudo(r, tr, password, argv)
	if serr != nil {
		return runner.Result{}, serr
	}
	res := s.Runner.Run(ctx, runner.Request{Path: path, Args: args, Stdin: stdin, Timeout: timeout, Env: runner.CleanEnv("")})
	zeroStdin(stdin)
	s.Sudoer.Clear(context.Background())
	return res, nil
}

// startSudoJob starts an exclusive package job after the shared privileged
// verification. onDone runs after the job, before the package lock is released.
func (s *Server) startSudoJob(kind, title, dir string, r *http.Request, tr i18n.Translator, password string, argv []string, onDone func()) (*Job, *svcErr) {
	path, args, stdin, serr := s.prepareSudo(r, tr, password, argv)
	if serr != nil {
		return nil, serr
	}
	job, err := s.Jobs.StartPackageJob(kind, title, dir, append([]string{path}, args...), stdin, func() {
		s.Sudoer.Clear(context.Background())
		if onDone != nil {
			onDone()
		}
	})
	zeroStdin(stdin)
	if err != nil {
		s.Sudoer.Clear(context.Background())
		if errors.Is(err, ErrBusy) {
			return nil, errConflict(tr.T("另一个软件包操作仍在运行", "Another package operation is already running"))
		}
		return nil, errFail(err.Error())
	}
	return job, nil
}

// removePackage validates and starts an apt remove job.
func (s *Server) removePackage(r *http.Request, tr i18n.Translator, name, password string) (*Job, *svcErr) {
	name = strings.TrimSpace(name)
	if !gh0st.ValidPackage(name) {
		return nil, errBad(tr.T("无效的包名", "Invalid package name"))
	}
	if why := gh0st.ProtectionReason(name); why != "" {
		return nil, errBad(tr.Tf("不能移除 %s：%s", "Cannot remove %s: %s", name, why))
	}
	pkgs, err := gh0st.LoadDpkgStatus(s.P.DpkgStatus)
	if err != nil {
		return nil, errFail(tr.T("读取 dpkg 状态失败: ", "Failed to read dpkg status: ") + err.Error())
	}
	p, ok := pkgs[name]
	if !ok || !p.Installed {
		return nil, errBad(tr.Tf("%s 未安装", "%s is not installed", name))
	}
	if p.Essential || p.Protected || p.Priority == "required" {
		return nil, errBad(tr.Tf("不能移除 %s：Essential/Protected/required 系统包", "Cannot remove %s: Essential/Protected/required system package", name))
	}
	plan, err := s.Sudoer.SimulateRemove(r.Context(), name)
	if err != nil {
		return nil, errFail(err.Error())
	}
	if err := gh0st.CheckRemovePlan(plan, name); err != nil {
		return nil, errConflict(err.Error())
	}
	s.invalidateAptCache()
	job, serr := s.startSudoJob("remove", tr.Tf("移除软件包 %s", "Remove package %s", name), "/", r, tr, password, s.Sudoer.AptRemoveArgv(name), func() {
		s.invalidateAptCache()
	})
	if serr != nil {
		return nil, serr
	}
	return job, nil
}

// installUpload validates an upload against the current package state and
// starts the apt install job.
func (s *Server) installUpload(r *http.Request, tr i18n.Translator, uploadID, expectedSHA, password string) (*Job, *svcErr) {
	up, ok := s.Uploads.Get(uploadID)
	if !ok {
		return nil, &svcErr{Status: http.StatusNotFound, Code: "not_found",
			Message: tr.T("上传已过期或不存在，重新上传", "The upload expired or does not exist; upload it again")}
	}
	if expectedSHA == "" || !strings.EqualFold(up.SHA256, expectedSHA) {
		return nil, errBad(tr.T("上传文件校验和不匹配，重新上传", "Upload checksum mismatch; upload it again"))
	}
	if err := gh0st.ValidateDebControl(up.Control); err != nil {
		return nil, errBad(err.Error())
	}
	if up.PlanError != "" {
		return nil, errConflict(tr.T("软件包依赖检查未通过：", "Package dependency check failed: ") + up.PlanError)
	}
	if err := gh0st.CheckInstallPlan(up.Plan); err != nil {
		return nil, errConflict(err.Error())
	}
	if _, err := os.Stat(up.Path); err != nil {
		return nil, &svcErr{Status: http.StatusNotFound, Code: "not_found",
			Message: tr.T("上传文件已不存在，重新上传", "The upload file is gone; upload it again")}
	}
	s.invalidateAptCache()
	job, serr := s.startSudoJob("install",
		tr.Tf("安装 %s %s", "Install %s %s", up.Control.Package, up.Control.Version), "/",
		r, tr, password, s.Sudoer.AptInstallArgv(up.Path),
		func() {
			s.invalidateAptCache()
			s.Uploads.Discard(uploadID)
		})
	if serr != nil {
		return nil, serr
	}
	return job, nil
}

// inspectUpload fills in control and simulation for a freshly staged file.
func (s *Server) inspectUpload(ctx context.Context, tr i18n.Translator, up *Upload) (string, error) {
	f, err := os.Open(up.Path)
	if err != nil {
		return "", err
	}
	magic := make([]byte, 8)
	n, _ := f.Read(magic)
	f.Close()
	if n != 8 || string(magic) != "!<arch>\n" {
		return tr.T("不是有效的 .deb 文件（缺少 ar 魔数）", "Not a valid .deb file (missing ar magic)"), nil
	}
	ctrl, err := s.Sudoer.InspectDeb(ctx, s.P, up.Path)
	if err != nil {
		return err.Error(), nil
	}
	if err := gh0st.ValidateDebControl(ctrl); err != nil {
		return err.Error(), nil
	}
	plan, simErr := s.Sudoer.SimulateInstall(ctx, up.Path)
	planErr := ""
	if simErr != nil {
		planErr = simErr.Error()
	} else if err := gh0st.CheckInstallPlan(plan); err != nil {
		planErr = err.Error()
	}
	s.Uploads.SetInspection(up.ID, ctrl, plan, planErr)
	return planErr, nil
}

// --- view models for pages ---------------------------------------------------

type pkgRow struct {
	gh0st.DpkgPackage
	Protected bool
	Reason    string
	Removable bool
}

func (s *Server) listPackages() ([]pkgRow, error) {
	pkgs, err := gh0st.LoadDpkgStatus(s.P.DpkgStatus)
	if err != nil {
		return nil, err
	}
	rows := make([]pkgRow, 0, len(pkgs))
	for _, p := range pkgs {
		if !p.Installed {
			continue
		}
		why := gh0st.ProtectionReason(p.Name)
		protected := why != "" || p.Essential || p.Protected || p.Priority == "required"
		if protected && why == "" {
			why = "Essential/Protected/required"
		}
		rows = append(rows, pkgRow{DpkgPackage: p, Protected: protected, Reason: why, Removable: !protected})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}

type storeRow struct {
	App       gh0st.StoreApp
	Installed string
	HasUpdate bool
}

type storeData struct {
	Gh0stOS     bool
	Rows        []storeRow
	Categories  []string
	Category    string
	Query       string
	Tab         string // all, installed, updates
	Mirror      string
	View        gh0st.StoreView
	UpdatedText string
	OutcomeText string
	OutcomeTone string
}

func storeMirrorFromSettings(p gh0st.Paths) string {
	settings, err := gh0st.ReadUserFile(p, gh0st.FileSettings)
	if err != nil {
		return "auto"
	}
	if v, ok := settings.GetString("gh0st.store.mirror"); ok && validMirror(v) {
		return v
	}
	return "auto"
}

func (s *Server) buildStoreData(r *http.Request) storeData {
	view := gh0st.LoadStoreView(s.P)
	updSet := map[string]bool{}
	for _, u := range view.Updates {
		updSet[u] = true
	}
	d := storeData{Gh0stOS: s.P.IsGh0stOS(), View: view, Query: strings.TrimSpace(r.URL.Query().Get("q")),
		Category: r.URL.Query().Get("cat"), Tab: r.URL.Query().Get("tab"),
		Mirror: storeMirrorFromSettings(s.P)}
	if d.Tab == "" {
		d.Tab = "all"
	}
	catSet := map[string]bool{}
	q := strings.ToLower(d.Query)
	if view.Catalog != nil {
		for _, a := range view.Catalog.Apps {
			catSet[a.Category] = true
			instVer := view.Installed[a.Package]
			hasUpd := updSet[a.Package]
			row := storeRow{App: a, Installed: instVer, HasUpdate: hasUpd}
			if d.Category != "" && a.Category != d.Category {
				continue
			}
			if q != "" {
				hay := strings.ToLower(a.Title + " " + a.Package + " " + a.Summary + " " + a.Author + " " + a.Share)
				if !strings.Contains(hay, q) {
					continue
				}
			}
			switch d.Tab {
			case "installed":
				if instVer == "" {
					continue
				}
			case "updates":
				if !hasUpd {
					continue
				}
			}
			d.Rows = append(d.Rows, row)
		}
	}
	for c := range catSet {
		d.Categories = append(d.Categories, c)
	}
	sort.Strings(d.Categories)
	if view.State.Refreshed > 0 {
		d.UpdatedText = unixTime(view.State.Refreshed).Format("2006-01-02 15:04:05")
	}
	d.OutcomeText = gh0st.StoreOutcomeText(view.State.Outcome)
	if view.State.Detail != "" {
		d.OutcomeText += ": " + view.State.Detail
	}
	if view.State.Failed != "" {
		d.OutcomeText += " (" + view.State.Failed + ")"
	}
	d.OutcomeTone = "secondary"
	switch view.State.Outcome {
	case "ok":
		d.OutcomeTone = "green"
	case "offline", "locked", "stale", "clock", "battery", "space":
		d.OutcomeTone = "orange"
	case "failed", "checksum", "depends", "changed", "bad_signature", "signature":
		d.OutcomeTone = "red"
	}
	return d
}
