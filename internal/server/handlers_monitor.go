package server

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"wisputer/internal/i18n"
	"wisputer/internal/system"
)

// --- processes page ----------------------------------------------------------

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
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch key {
		case "mem":
			if a.RSSKB != b.RSSKB {
				return a.RSSKB > b.RSSKB
			}
		case "pid":
			return a.PID < b.PID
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
		default: // cpu
			if a.CPUPercent != b.CPUPercent {
				return a.CPUPercent > b.CPUPercent
			}
		}
		if a.RSSKB != b.RSSKB {
			return a.RSSKB > b.RSSKB
		}
		return a.PID < b.PID
	})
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
		if q != "" && !matchesProcessQuery(p, q) {
			continue
		}
		d.Rows = append(d.Rows, p)
	}
	sortProcessRows(d.Rows, d.Sort)
	return d
}

func matchesProcessQuery(p system.ProcessInfo, q string) bool {
	return strings.Contains(strings.ToLower(p.Name), q) ||
		strings.Contains(strings.ToLower(p.Command), q) ||
		strings.Contains(strings.ToLower(p.User), q) ||
		strings.Contains(strconv.Itoa(p.PID), q)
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
	password := formField(r, "password")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/processes"
	}
	pid, err := strconv.Atoi(strings.TrimSpace(pidStr))
	if err != nil || pid <= 0 {
		s.redirectFlash(w, r, back, "danger", tr.T("无效的 PID", "Invalid PID"))
		return
	}
	msg, serr := s.processSignal(r.Context(), r, tr, pid, signal, password)
	if serr != nil {
		fields := map[string]string{"pid": pidStr, "signal": signal, "back": back}
		s.handleActionSvcErr(w, r, serr, "/processes/signal", fields, "sudo",
			tr.T("结束或控制其他用户的进程需要设备密码（sudo 校验）；操作结束后立即清除 sudo 时间戳。",
				"Signalling another user's process requires the device password (checked by sudo); the sudo timestamp is cleared afterwards."))
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
}

// --- services page -----------------------------------------------------------

type servicesData struct {
	i18n.Translator
	CSRF     string
	Snapshot system.UnitSnapshot
	Rows     []system.UnitInfo
	Scope    string
	Query    string
}

func validServiceScope(s string) string {
	switch s {
	case "system", "user":
		return s
	default:
		return "all"
	}
}

func (s *Server) buildServicesData(r *http.Request) servicesData {
	tr := s.langForReq(r)
	csrf := ""
	if sess := sessionFrom(r); sess != nil {
		csrf = sess.CSRF
	}
	snap := s.Sys.CollectUnits(r.Context())
	d := servicesData{
		Translator: tr, CSRF: csrf, Snapshot: snap,
		Scope: validServiceScope(r.URL.Query().Get("scope")), Query: strings.TrimSpace(r.URL.Query().Get("q")),
	}
	q := strings.ToLower(d.Query)
	for _, u := range snap.Units {
		if d.Scope != "all" && u.Scope != d.Scope {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(u.Name+" "+u.Description+" "+u.Active+" "+u.UnitFileState), q) {
			continue
		}
		d.Rows = append(d.Rows, u)
	}
	return d
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	d := s.buildServicesData(r)
	s.renderPage(w, r, http.StatusOK, "services.html", tr.T("系统服务", "System services"), "services", d)
}

func (s *Server) handleServicesFragment(w http.ResponseWriter, r *http.Request) {
	s.renderPartial(w, "services.html", "services_body", s.buildServicesData(r))
}

func (s *Server) handleServiceActionForm(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	scope := formField(r, "scope")
	unit := formField(r, "unit")
	action := formField(r, "action")
	password := formField(r, "password")
	back := safeNext(formField(r, "back"))
	if back == "/" {
		back = "/services"
	}
	msg, serr := s.serviceAction(r.Context(), r, tr, scope, unit, action, password)
	if serr != nil {
		fields := map[string]string{"scope": scope, "unit": unit, "action": action, "back": back}
		s.handleActionSvcErr(w, r, serr, "/services/action", fields, "sudo",
			tr.T("启动、停止、重启或启用系统服务需要设备密码（sudo 校验）；操作结束后立即清除 sudo 时间戳。",
				"Starting, stopping, restarting or enabling a system service requires the device password (checked by sudo); the sudo timestamp is cleared afterwards."))
		return
	}
	s.redirectFlash(w, r, back, "success", msg)
}
