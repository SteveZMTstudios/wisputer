package server

import (
	"net/http"

	"wisputer/internal/gh0st"
)

func formField(r *http.Request, name string) string {
	if r.PostForm != nil {
		return r.PostForm.Get(name)
	}
	return r.FormValue(name)
}

// handleAppActionForm handles the HTML form posts from the Apps pages. Only
// user-level settings are accepted; no password is requested.
func (s *Server) handleAppActionForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	stem := r.PathValue("stem")
	if !gh0st.ValidStem(stem) {
		http.NotFound(w, r)
		return
	}
	action := formField(r, "action")
	value := formField(r, "value")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/apps/" + stem
	}
	msg, serr := s.appAction(r.Context(), r, tr, stem, action, value)
	if serr != nil {
		s.redirectFlash(w, r, back, "danger", serr.Message)
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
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
