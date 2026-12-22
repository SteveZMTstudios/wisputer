package server

import (
	"net/http"
	"strconv"
	"strings"

	"wisputer/internal/i18n"
	"wisputer/internal/system"
)

type processesData struct {
	i18n.Translator
	CSRF     string
	Snapshot system.ProcessSnapshot
	Rows     []system.ProcessInfo
	Sort     string
	Query    string
}

func validProcessSort(s string) string {
	switch s {
	case "mem", "pid", "name", "user", "state":
		return s
	default:
		return "cpu"
	}
}

func sortProcessRows(rows []system.ProcessInfo, key string) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			if !procLess(rows[j], rows[j-1], key) {
				break
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

func procLess(a, b system.ProcessInfo, key string) bool {
	switch key {
	case "mem":
		if a.RSSKB != b.RSSKB {
			return a.RSSKB > b.RSSKB
		}
	case "pid":
		if a.PID != b.PID {
			return a.PID < b.PID
		}
	case "name":
		if !strings.EqualFold(a.Name, b.Name) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	case "user":
		if a.User != b.User {
			return a.User < b.User
		}
	case "state":
		if a.State != b.State {
			return a.State < b.State
		}
	default:
		if a.CPUPercent != b.CPUPercent {
			return a.CPUPercent > b.CPUPercent
		}
	}
	if a.RSSKB != b.RSSKB {
		return a.RSSKB > b.RSSKB
	}
	return a.PID < b.PID
}

func (s *Server) buildProcessesData(r *http.Request) processesData {
	tr := s.langForReq(r)
	csrf := ""
	if sess := sessionFrom(r); sess != nil {
		csrf = sess.CSRF
	}
	snap := s.Sys.Processes()
	d := processesData{
		Translator: tr, CSRF: csrf, Snapshot: snap,
		Sort: validProcessSort(r.URL.Query().Get("sort")), Query: strings.TrimSpace(r.URL.Query().Get("q")),
	}
	q := strings.ToLower(d.Query)
	for _, p := range snap.Processes {
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Command+" "+p.User), q) &&
			!strings.Contains(strconv.Itoa(p.PID), q) {
			continue
		}
		d.Rows = append(d.Rows, p)
	}
	sortProcessRows(d.Rows, d.Sort)
	return d
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildProcessesData(r)
	s.renderPage(w, r, http.StatusOK, "processes.html", tr.T("进程与任务管理器", "Processes & Task Manager"), "processes", d)
}

func (s *Server) handleProcessesFragment(w http.ResponseWriter, r *http.Request) {
	s.renderPartial(w, "processes.html", "processes_body", s.buildProcessesData(r))
}

func (s *Server) handleProcessSignalForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	pidStr := formField(r, "pid")
	signal := formField(r, "signal")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/processes"
	}
	pid, err := strconv.Atoi(strings.TrimSpace(pidStr))
	if err != nil || pid <= 0 {
		s.redirectFlash(w, r, back, "danger", tr.T("无效的 PID", "Invalid PID"))
		return
	}
	msg, serr := s.processSignal(r.Context(), tr, pid, signal)
	if serr != nil {
		s.redirectFlash(w, r, back, "danger", serr.Message)
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
}
