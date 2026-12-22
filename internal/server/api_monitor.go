package server

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"

	"wisputer/internal/i18n"
	"wisputer/internal/system"
)

type signalSpec struct {
	name string
	num  int
}

var processSignals = map[string]signalSpec{
	"term": {"TERM", system.SignalTerm},
	"kill": {"KILL", system.SignalKill},
	"hup":  {"HUP", system.SignalHup},
	"int":  {"INT", system.SignalInt},
	"cont": {"CONT", system.SignalCont},
	"stop": {"STOP", system.SignalStop},
}

func (s *Server) apiProcesses(w http.ResponseWriter, r *http.Request) {
	s.writeData(w, http.StatusOK, s.Sys.Processes())
}

func (s *Server) apiProcessSignal(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	pid, err := strconv.Atoi(r.PathValue("pid"))
	if err != nil || pid <= 0 {
		s.failSvc(w, errBad(tr.T("无效的 PID", "Invalid PID")))
		return
	}
	var body struct {
		Signal string `json:"signal"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.processSignal(r.Context(), tr, pid, body.Signal)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg})
}

// processSignal sends a signal to a process owned by the same user. Signals
// that need another user's or root privileges are refused; wisputer never
// escalates or asks for a password.
func (s *Server) processSignal(ctx context.Context, tr i18n.Translator, pid int, signal string) (string, *svcErr) {
	_ = ctx
	spec, ok := processSignals[strings.ToLower(strings.TrimSpace(signal))]
	if !ok {
		return "", errBad(tr.T("无效的信号（可用 term、hup、int、stop、cont）",
			"Invalid signal (use term, hup, int, stop, cont)"))
	}
	if pid <= 1 || pid == os.Getpid() {
		return "", errBad(tr.T("不能向 PID 1 或 wisputer 守护进程发送信号",
			"Refusing to signal PID 1 or the wisputer daemon"))
	}
	snap := s.Sys.Processes()
	var proc *system.ProcessInfo
	for i := range snap.Processes {
		if snap.Processes[i].PID == pid {
			proc = &snap.Processes[i]
			break
		}
	}
	if proc == nil {
		return "", &svcErr{Status: http.StatusNotFound, Code: "not_found",
			Message: tr.Tf("进程 %d 不存在或已退出", "Process %d does not exist or has exited", pid)}
	}
	if proc.UID != system.CurrentUID() {
		return "", &svcErr{Status: http.StatusForbidden, Code: "permission_denied",
			Message: tr.T("只能结束运行用户自己的进程；其它用户的进程由系统认证管理。",
				"Only processes owned by the current user can be signalled; other users' processes belong to system authorization.")}
	}
	if err := system.SignalProcess(pid, spec.num); err != nil {
		return "", &svcErr{Status: http.StatusForbidden, Code: "permission_denied",
			Message: tr.T("发送信号失败: ", "Failed to send the signal: ") + err.Error()}
	}
	return tr.Tf("已向 PID %d（%s）发送 SIG%s", "Signalled PID %d (%s) with SIG%s",
		pid, proc.Name, spec.name), nil
}
