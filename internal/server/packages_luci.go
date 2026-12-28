package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/runner"
)

type pkgDepView struct {
	Name      string
	Installed bool
}

type pkgDetailModalView struct {
	i18n.Translator
	CSRF          string
	Name          string
	Version       string
	InstalledSize int64 // KB
	Description   string
	Depends       []pkgDepView
	Upgrade       bool
	Protected     bool
	Reason        string
	Action        string // install | remove
	DeviceUser    string
	Plan          gh0st.AptPlan
	PlanOK        bool
	PlanError     string
}

type pkgConfigModalView struct {
	i18n.Translator
	CSRF    string
	Sources []sourceFileView
}

type pkgUploadModalView struct {
	i18n.Translator
	CSRF        string
	MaxUploadMB int
}

func (s *Server) handlePackageInfoModal(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	action := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("action")))
	if !gh0st.ValidPackage(name) {
		http.Error(w, "invalid package name", http.StatusBadRequest)
		return
	}
	csrf := ""
	if sess := sessionFrom(r); sess != nil {
		csrf = sess.CSRF
	}
	installed, _ := gh0st.LoadDpkgStatus(s.P.DpkgStatus)
	v := pkgDetailModalView{
		Translator: tr,
		CSRF:       csrf,
		Name:       name,
		Action:     action,
		Upgrade:    r.URL.Query().Get("upgrade") == "1",
		DeviceUser: s.Config().Auth.DeviceUser,
	}
	if why := gh0st.ProtectionReason(name); why != "" {
		v.Protected = true
		v.Reason = why
	}
	if action == "remove" {
		if p, ok := installed[name]; ok {
			v.Version = p.Version
			v.InstalledSize = p.InstalledSize
			v.Description = p.Summary
		}
		s.renderPartial(w, "packages.html", "package_remove_modal", v)
		return
	}
	// Install / Upgrade detail modal: read metadata via `apt-cache show`.
	res := s.Runner.Run(r.Context(), runner.Request{
		Path: "/usr/bin/apt-cache", Args: []string{"show", name},
		Env: runner.CleanEnv(""), Timeout: 8 * time.Second,
	})
	if res.ExitCode == 0 && len(res.Stdout) > 0 {
		parseAptShow(&v, string(res.Stdout), installed)
	}
	if v.Description == "" {
		if p, ok := installed[name]; ok {
			if v.Version == "" {
				v.Version = p.Version
			}
			v.Description = p.Summary
		}
	}
	if !v.Protected {
		plan, err := s.Sudoer.SimulateInstall(r.Context(), name)
		if err != nil {
			v.PlanError = err.Error()
		} else if perr := gh0st.CheckInstallPlan(plan); perr != nil {
			v.Plan = plan
			v.PlanError = perr.Error()
		} else {
			v.Plan = plan
			v.PlanOK = true
		}
	}
	s.renderPartial(w, "packages.html", "package_install_modal", v)
}

func parseAptShow(v *pkgDetailModalView, out string, installed map[string]gh0st.DpkgPackage) {
	// Parse only the first stanza (candidate version).
	var descLines []string
	inDesc := false
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			if v.Version != "" || len(descLines) > 0 {
				break
			}
			continue
		}
		if inDesc && strings.HasPrefix(line, " ") {
			t := strings.TrimSpace(line)
			if t == "." {
				descLines = append(descLines, "")
			} else {
				descLines = append(descLines, t)
			}
			continue
		}
		inDesc = false
		k, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		val = strings.TrimSpace(val)
		switch k {
		case "Version":
			v.Version = val
		case "Installed-Size":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil {
				v.InstalledSize = n
			}
		case "Depends":
			v.Depends = parseDependsList(val, installed)
		case "Description", "Description-en", "Description-zh_CN":
			if len(descLines) == 0 {
				descLines = append(descLines, val)
			}
			inDesc = true
		}
	}
	v.Description = strings.TrimSpace(strings.Join(descLines, "\n"))
}

func parseDependsList(raw string, installed map[string]gh0st.DpkgPackage) []pkgDepView {
	var out []pkgDepView
	seen := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		// Pick first alternative when `a | b`.
		alt := strings.TrimSpace(strings.SplitN(item, "|", 2)[0])
		fields := strings.Fields(alt)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if i := strings.IndexAny(name, "(:"); i > 0 {
			name = name[:i]
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		_, isInst := installed[name]
		if isInst && !installed[name].Installed {
			isInst = false
		}
		out = append(out, pkgDepView{Name: name, Installed: isInst})
		if len(out) >= 24 {
			break
		}
	}
	return out
}

func (s *Server) handlePackageUploadModal(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	csrf := ""
	if sess := sessionFrom(r); sess != nil {
		csrf = sess.CSRF
	}
	s.renderPartial(w, "packages.html", "package_upload_modal", pkgUploadModalView{
		Translator: tr, CSRF: csrf, MaxUploadMB: s.Config().Limits.MaxUploadMB,
	})
}

func (s *Server) handlePackageConfigModal(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	csrf := ""
	if sess := sessionFrom(r); sess != nil {
		csrf = sess.CSRF
	}
	s.renderPartial(w, "packages.html", "package_config_modal", pkgConfigModalView{
		Translator: tr, CSRF: csrf, Sources: s.readSourceFiles(),
	})
}
