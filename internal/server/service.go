package server

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
)

// svcErr is a domain error shared by the JSON API and HTML handlers. Messages
// are already localized by the service call.
type svcErr struct {
	Status  int
	Code    string
	Message string
}

func (e *svcErr) Error() string { return e.Message }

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

func parseOnOff(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "true", "1", "yes":
		return true, nil
	case "off", "false", "0", "no":
		return false, nil
	}
	return false, errors.New("on/off")
}

// appAction performs the user-level application settings. It only writes the
// user's own configuration files and reloads the user's Gh0st shell; every
// privileged action is intentionally absent.
func (s *Server) appAction(ctx context.Context, r *http.Request, tr i18n.Translator, stem, action, value string) (string, *svcErr) {
	apps, err := gh0st.ScanApps(s.P)
	if err != nil {
		return "", errFail(tr.T("读取应用列表失败: ", "Failed to read app list: ") + err.Error())
	}
	app, ok := gh0st.FindStem(apps, stem)
	if !ok {
		return "", errNotFound(tr)
	}
	if !s.P.IsGh0stOS() {
		return "", errBad(tr.T("该设置仅适用于 Gh0st OS；原厂 Cardputer Zero 系统使用设备上的 APPLaunch。",
			"This setting is available only on Gh0st OS; on the stock Cardputer Zero system use APPLaunch on the device."))
	}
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

	default:
		return "", &svcErr{Status: http.StatusForbidden, Code: "system_auth_required",
			Message: tr.T("该操作需要系统权限；wisputer 不在应用内请求或转发设备密码，也不使用提权命令。在设备上通过 Gh0st OS 的对应界面或系统认证完成。",
				"This action requires system privileges; wisputer does not request or forward the device password and uses no privilege-escalation command. Use the matching Gh0st OS app or system authorization on the device.")}
	}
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

// --- read-only package and Store views --------------------------------------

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

func validMirror(m string) bool {
	return m == "" || m == "auto" || m == "github" || m == "china"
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
		d.UpdatedText = time.Unix(view.State.Refreshed, 0).Format("2006-01-02 15:04:05")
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
