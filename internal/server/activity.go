package server

import (
	"fmt"
	"net/http"
)

type activityItem struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Href  string `json:"href,omitempty"`
}

func (m *webcamManager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busy
}

func (m *vdeskManager) Clients() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.clients
}

func (s *Server) apiActivity(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	items := make([]activityItem, 0, 6)
	if j := s.Jobs.Running(); j != nil {
		href := "/packages"
		if j.Kind == "install" || j.Kind == "remove" {
			href = "/packages/jobs/" + j.ID + "/modal"
		}
		items = append(items, activityItem{ID: "job-" + j.ID, Kind: "package", Label: j.Title, Href: href})
	}
	if n := s.termActive.Load(); n > 0 {
		items = append(items, activityItem{ID: "terminals", Kind: "terminal",
			Label: fmt.Sprintf(tr.T("%d 个终端会话运行中", "%d terminal session(s) running"), n), Href: "/terminal"})
	}
	if n := s.vdesk.Clients(); n > 0 {
		items = append(items, activityItem{ID: "vdesk", Kind: "vdesk",
			Label: tr.T("虚拟桌面连接中", "Virtual desktop connected"), Href: "/virtual-desktop"})
	}
	if s.cam.Active() {
		items = append(items, activityItem{ID: "webcam", Kind: "webcam",
			Label: tr.T("摄像头推流中", "Camera stream active"), Href: "/webcam"})
	}
	s.findMu.Lock()
	findActive := s.find != nil
	s.findMu.Unlock()
	if findActive {
		items = append(items, activityItem{ID: "find", Kind: "find",
			Label: tr.T("查找设备提示音播放中", "Locating alarm playing"), Href: "/"})
	}
	s.writeData(w, http.StatusOK, map[string]any{"items": items})
}
