package server

import (
	"html/template"
	"net/http"
	"strings"
)

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\r\n") {
		return "/"
	}
	return next
}

func alertFragment(tone, msg string) string {
	if !validTones[tone] {
		tone = "info"
	}
	return `<div class="alert alert-` + tone + `" role="alert">` + template.HTMLEscapeString(msg) + `</div>`
}

func handleActionSvcErr(w http.ResponseWriter, r *http.Request, serr *svcErr) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	status := httpStatusForSvcErr(serr)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(alertFragment("danger", serr.Message)))
}

func httpStatusForSvcErr(e *svcErr) int {
	if e == nil {
		return http.StatusOK
	}
	if e.Status == 0 {
		return http.StatusBadRequest
	}
	return e.Status
}
