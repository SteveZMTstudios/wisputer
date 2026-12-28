package server

import (
	"context"
	"net/http"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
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
		s.redirectFlash(w, r, back, "danger", tr.T("重载 Gh0st shell 失败：", "Failed to reload the Gh0st shell: ")+err.Error())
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
			tr.T("此操作需要设备密码。", "This action requires the device password."))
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
			tr.T("安装系统更新需要设备密码。", "Installing system updates requires the device password."))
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
		if isHTMX(r) {
			s.handleActionSvcErr(w, r, serr, "/packages/install",
				map[string]string{"upload_id": uploadID, "expected_sha256": sha}, "sudo",
				tr.T("安装 .deb 软件包需要设备密码。", "Installing a .deb package requires the device password."))
			return
		}
		view := &uploadView{Error: serr.Message}
		if up, ok := s.Uploads.Get(uploadID); ok {
			view.Upload = up
			view.PlanOK = up.PlanError == ""
		}
		d := s.buildPackagesData(r, tr, view)
		s.renderPage(w, r, svcErrStatus(serr), "packages.html", tr.T("软件包与更新", "Packages & Updates"), "packages", d)
		return
	}
	if isHTMX(r) {
		s.renderPartial(w, "packages.html", "package_job_modal", packageJobView{
			Translator: tr, Job: job, JobURL: "/packages/jobs/" + job.ID + "/fragment",
		})
		return
	}
	s.redirectFlash(w, r, "/packages", "success", tr.T("已开始安装软件包，正在实时显示进度。", "Package installation started; progress is shown live."))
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
			tr.Tf("移除 %s 需要设备密码。", "Removing %s requires the device password.", name))
		return
	}
	if isHTMX(r) {
		s.renderPartial(w, "packages.html", "package_job_modal", packageJobView{
			Translator: tr, Job: job, JobURL: "/packages/jobs/" + job.ID + "/fragment",
		})
		return
	}
	s.redirectFlash(w, r, "/packages", "success", tr.Tf("已开始移除 %s，正在实时显示进度。", "Started removing %s; progress is shown live.", name))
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

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	sess := sessionFrom(r)
	id := r.PathValue("id")
	if sess != nil && id == sess.ID {
		s.redirectFlash(w, r, "/settings", "warning", tr.T("当前会话无法在此吊销，使用“退出登录”。", "Use Sign out to end the current session."))
		return
	}
	revoked, err := s.Sessions.RevokeID(id)
	if err != nil {
		s.log.Error("persist session revoke", "err", err)
		s.redirectFlash(w, r, "/settings", "danger", tr.T("无法保存会话状态", "Could not persist session state"))
		return
	}
	if !revoked {
		s.redirectFlash(w, r, "/settings", "warning", tr.T("会话不存在或已过期。", "Session not found or already expired."))
		return
	}
	s.redirectFlash(w, r, "/settings", "success", tr.T("会话已吊销。", "Session revoked."))
}

func (s *Server) handleRevokeOthers(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	n, err := s.Sessions.RevokeAll(sessionToken(r))
	if err != nil {
		s.log.Error("persist session revoke", "err", err)
		s.redirectFlash(w, r, "/settings", "danger", tr.T("无法保存会话状态", "Could not persist session state"))
		return
	}
	s.redirectFlash(w, r, "/settings", "success", tr.Tf("已吊销 %d 个其他会话。", "Revoked %d other sessions.", n))
}

func (s *Server) handleCertRefreshForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	cfg := s.Config()
	if !cfg.TLS.Enabled || !cfg.TLS.Tailscale {
		s.redirectFlash(w, r, "/settings", "warning", tr.T("仅 Tailscale 证书支持续期。", "Renewal requires a Tailscale certificate."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()
	res, err := config.EnsureTailscaleCert(ctx, cfg.TLS.Cert, cfg.TLS.Key, "", cfg.TLS.MinValidity(), true, time.Now())
	if err != nil {
		s.redirectFlash(w, r, "/settings", "danger", tr.T("续期证书失败：", "Certificate renewal failed: ")+err.Error())
		return
	}
	if !res.Changed {
		s.redirectFlash(w, r, "/settings", "info", tr.T("TLS 证书有效，无需续期。", "The TLS certificate is still valid; no renewal was needed."))
		return
	}
	s.redirectFlash(w, r, "/settings", "success", tr.T("TLS 证书已续期。", "TLS certificate renewed."))
}
