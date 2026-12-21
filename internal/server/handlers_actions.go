package server

import (
	"net/http"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
)

func formField(r *http.Request, name string) string {
	if r.PostForm != nil {
		return r.PostForm.Get(name)
	}
	return r.FormValue(name)
}

// handleAppActionForm handles the HTML form posts from the Apps pages.
func (s *Server) handleAppActionForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	stem := r.PathValue("stem")
	if !gh0st.ValidStem(stem) {
		http.NotFound(w, r)
		return
	}
	action := formField(r, "action")
	value := formField(r, "value")
	password := formField(r, "password")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/apps/" + stem
	}
	msg, serr := s.appAction(r.Context(), r, tr, stem, action, value, password)
	if serr != nil {
		s.handleActionSvcErr(w, r, serr, "/apps/"+stem+"/action",
			map[string]string{"action": action, "value": value, "back": back}, "helper",
			tr.T("此操作需要设备用户密码。", "This action requires the device user's password."))
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
}

// handleActionSvcErr renders a reauth modal for 401/429-class errors or a
// plain alert fragment for everything else.
func (s *Server) handleActionSvcErr(w http.ResponseWriter, r *http.Request, serr *svcErr, actionPath string, fields map[string]string, tool, reason string) {
	switch serr.Code {
	case "reauth_required":
		s.renderReauth(w, r, actionPath, fields, tool, reason, "")
	case "wrong_password", "locked":
		s.renderReauth(w, r, actionPath, fields, tool, reason, serr.Message)
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		tr := s.langForReq(r)
		_, _ = w.Write([]byte(alertFragment("danger", tr.T("操作失败：", "Action failed: ")+serr.Message)))
	}
}

// svcErrStatus returns the HTTP status for non-HTMX contexts.
func svcErrStatus(e *svcErr) int {
	if e == nil {
		return http.StatusOK
	}
	if e.Status == 0 {
		return http.StatusBadRequest
	}
	return e.Status
}

func (s *Server) handleShellReloadForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	back := safeNext(formField(r, "back"))
	if err := s.reloadShellE(r.Context()); err != nil {
		s.redirectFlash(w, r, back, "danger", tr.T("重载 Gh0st shell 失败: ", "Failed to reload the Gh0st shell: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, back, "success", tr.T("已通知 Gh0st shell 重新加载配置与应用列表", "Asked the Gh0st shell to reload its configuration and app list"))
}

func (s *Server) handleStoreActionForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	action := formField(r, "action")
	pkg := formField(r, "package")
	mirror := formField(r, "mirror")
	password := formField(r, "password")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/store"
	}
	msg, serr := s.storeAction(r.Context(), r, tr, action, pkg, mirror, password)
	if serr != nil {
		s.handleActionSvcErr(w, r, serr, "/store/action",
			map[string]string{"action": action, "package": pkg, "mirror": mirror, "back": back}, "helper",
			tr.T("此 Store 操作需要设备密码（gh0st-helper 校验）。", "This Store action requires the device password (checked by gh0st-helper)."))
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
}

func (s *Server) handleUpdateActionForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	action := formField(r, "action")
	password := formField(r, "password")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/packages"
	}
	msg, serr := s.updateAction(r.Context(), r, tr, action, password)
	if serr != nil {
		s.handleActionSvcErr(w, r, serr, "/system/update/action",
			map[string]string{"action": action, "back": back}, "helper",
			tr.T("安装系统更新需要设备密码（由 Gh0st 更新引擎执行）。", "Installing system updates requires the device password (run by the Gh0st update engine)."))
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
}

// handleUpload stages, inspects and simulates a .deb upload. It renders the
// packages page again with an upload preview block.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, hdr, err := r.FormFile("deb")
	if err != nil {
		s.redirectFlash(w, r, "/packages", "danger", tr.T("上传失败：缺少文件或超过大小限制", "Upload failed: missing file or size limit exceeded"))
		return
	}
	defer f.Close()
	up, err := s.Uploads.Create(f, hdr.Filename)
	if err != nil {
		msg := tr.T("上传失败：", "Upload failed: ") + err.Error()
		s.redirectFlash(w, r, "/packages", "danger", msg)
		return
	}
	msg, ierr := s.inspectUpload(r.Context(), tr, up)
	view := &uploadView{Upload: up, PlanOK: msg == "", Error: msg}
	if ierr != nil {
		view.Error = tr.T("检查上传文件失败：", "Inspecting the upload failed: ") + ierr.Error()
	}
	// Re-read the upload so the preview shows the inspection results.
	if fresh, ok := s.Uploads.Get(up.ID); ok {
		view.Upload = fresh
	}
	d := s.buildPackagesData(r, tr, view)
	s.renderPage(w, r, http.StatusOK, "packages.html", tr.T("软件包与更新", "Packages & Updates"), "packages", d)
}

func (s *Server) handleInstallUpload(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	uploadID := formField(r, "upload_id")
	sha := formField(r, "expected_sha256")
	password := formField(r, "password")
	job, serr := s.installUpload(r, tr, uploadID, sha, password)
	if serr != nil {
		view := &uploadView{Error: serr.Message}
		if up, ok := s.Uploads.Get(uploadID); ok {
			view.Upload = up
			view.PlanOK = up.PlanError == ""
		}
		d := s.buildPackagesData(r, tr, view)
		s.renderPage(w, r, svcErrStatus(serr), "packages.html", tr.T("软件包与更新", "Packages & Updates"), "packages", d)
		return
	}
	s.redirectFlash(w, r, "/jobs/"+job.ID, "success", tr.T("已开始安装软件包。", "Package installation started."))
}

func (s *Server) handleRemovePackage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	name := formField(r, "name")
	password := formField(r, "password")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/packages"
	}
	job, serr := s.removePackage(r, tr, name, password)
	if serr != nil {
		s.handleActionSvcErr(w, r, serr, "/packages/remove", map[string]string{"name": name, "back": back}, "sudo",
			tr.Tf("移除 %s 需要设备密码（由 sudo 校验）。", "Removing %s requires the device password (checked by sudo).", name))
		return
	}
	s.redirectFlash(w, r, "/jobs/"+job.ID, "success", tr.Tf("已开始移除 %s。", "Started removing %s.", name))
}

func (s *Server) handleDiscardUpload(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	id := r.PathValue("id")
	if !validUploadID(id) {
		s.redirectFlash(w, r, "/packages", "warning", tr.T("上传编号无效", "Invalid upload id"))
		return
	}
	s.Uploads.Discard(id)
	s.redirectFlash(w, r, "/packages", "success", tr.T("已丢弃上传文件", "Discarded the upload"))
}

// --- settings actions ---------------------------------------------------------

func (s *Server) verifyDevicePasswordForWeb(r *http.Request, tr i18n.Translator, passwordens ...string) (string, *svcErr) {
	pw := ""
	if len(passwordens) > 0 {
		pw = passwordens[0]
	}
	ip := "unknown"
	if pip := clientIP(r); pip != nil {
		ip = pip.String()
	}
	key := "settings:" + ip
	now := s.nowTime()
	if wait, ok := s.PrivLim.Check(key, now); !ok {
		secs := int(wait.Seconds()) + 1
		return "", errLocked(tr.Tf("尝试过于频繁，%d 秒后重试", "Too many attempts; retry in %d s", secs), secs)
	}
	if pw == "" {
		return "", errReauth(tr)
	}
	cfg := s.Config()
	ok, err := gh0st.VerifyDevicePassword(r.Context(), s.Runner, s.P.Chkpwd, cfg.Auth.DeviceUser, []byte(pw))
	if err != nil {
		s.log.Error("verify device password", "err", err)
	}
	if !ok {
		s.PrivLim.Fail(key, now)
		return "", errWrong(tr.T("设备密码错误", "Wrong device password"))
	}
	s.PrivLim.Success(key)
	return ip, nil
}

func (s *Server) handleAdminPasswordForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	pw := formField(r, "password")
	np := formField(r, "new_password")
	np2 := formField(r, "new_password2")
	if _, serr := s.verifyDevicePasswordForWeb(r, tr, pw); serr != nil {
		if serr.Code == "reauth_required" || serr.Code == "wrong_password" || serr.Code == "locked" {
			s.redirectFlash(w, r, "/settings", "danger", serr.Message)
			return
		}
		s.redirectFlash(w, r, "/settings", "danger", serr.Message)
		return
	}
	if len(np) < 8 {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("管理员密码至少需要 8 个字符", "The admin password needs at least 8 characters"))
		return
	}
	if len(np) > 128 {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("管理员密码过长", "The admin password is too long"))
		return
	}
	if np != np2 {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("两次输入的新密码不一致", "The two new passwords do not match"))
		return
	}
	hash, err := config.HashPassword([]byte(np))
	if err != nil {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("生成密码哈希失败", "Failed to hash the password"))
		return
	}
	if err := s.setAdminHash(hash); err != nil {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("保存管理员密码失败: ", "Failed to save the admin password: ")+err.Error())
		return
	}
	if tok := sessionToken(r); tok != "" {
		s.Sessions.RevokeAll(tok)
	}
	s.log.Info("admin password updated from web settings")
	s.redirectFlash(w, r, "/settings", "success", tr.T("独立管理员密码已更新；其他浏览器会话已退出。", "The standalone admin password was updated; other browser sessions were signed out."))
}

func (s *Server) handleAdminPasswordClear(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	pw := formField(r, "password")
	if _, serr := s.verifyDevicePasswordForWeb(r, tr, pw); serr != nil {
		s.redirectFlash(w, r, "/settings", "danger", serr.Message)
		return
	}
	if err := s.setAdminHash(""); err != nil {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("清除管理员密码失败: ", "Failed to clear the admin password: ")+err.Error())
		return
	}
	if tok := sessionToken(r); tok != "" {
		s.Sessions.RevokeAll(tok)
	}
	s.redirectFlash(w, r, "/settings", "success", tr.T("独立管理员密码已清除；其他浏览器会话已退出。", "The standalone admin password was cleared; other browser sessions were signed out."))
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	sess := sessionFrom(r)
	id := r.PathValue("id")
	if sess != nil && id == sess.ID {
		s.redirectFlash(w, r, "/settings", "warning", tr.T("设置页不能吊销本次会话，使用退出登录。", "The current session cannot be revoked here; use Sign out."))
		return
	}
	if !s.Sessions.RevokeID(id) {
		s.redirectFlash(w, r, "/settings", "warning", tr.T("会话不存在或已过期。", "Session not found or already expired."))
		return
	}
	s.redirectFlash(w, r, "/settings", "success", tr.T("会话已吊销。", "Session revoked."))
}

func (s *Server) handleRevokeOthers(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	n := s.Sessions.RevokeAll(sessionToken(r))
	s.redirectFlash(w, r, "/settings", "success", tr.Tf("已吊销 %d 个其他会话。", "Revoked %d other sessions.", n))
}
