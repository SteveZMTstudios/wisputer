package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"wisputer/internal/config"
	"wisputer/internal/i18n"
)

// uiPrefsFile is the daemon-persisted UI preference shared by the Web panel
// and the TUI. It lives beside web.json/admin.json with 0600 permissions.
type uiPrefsFile struct {
	Lang string `json:"lang,omitempty"`
}

func (s *Server) prefsPath() string { return filepath.Join(s.P.StateDir, "ui.json") }

func (s *Server) loadPrefs() string {
	data, err := os.ReadFile(s.prefsPath())
	if err != nil {
		return ""
	}
	var f uiPrefsFile
	if json.Unmarshal(data, &f) != nil {
		return ""
	}
	if l := i18n.Normalize(f.Lang); l != "" {
		return string(l)
	}
	return ""
}

func (s *Server) preferredLang() i18n.Lang {
	s.prefsMu.RLock()
	v := s.prefLang
	s.prefsMu.RUnlock()
	return i18n.Normalize(v)
}

func (s *Server) setPreferredLang(lang i18n.Lang) error {
	if lang != i18n.ZH && lang != i18n.EN {
		return os.ErrInvalid
	}
	data, err := json.MarshalIndent(uiPrefsFile{Lang: string(lang)}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := config.WriteAtomic(s.prefsPath(), data, 0o600); err != nil {
		return err
	}
	s.prefsMu.Lock()
	s.prefLang = string(lang)
	s.prefsMu.Unlock()
	return nil
}

func (s *Server) apiPrefs(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	lang := s.preferredLang()
	s.writeData(w, http.StatusOK, map[string]any{
		"lang": string(lang), "effective": string(tr.Lang),
	})
}

func (s *Server) apiSetPrefs(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body struct {
		Lang string `json:"lang"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	lang := i18n.Normalize(body.Lang)
	if lang == "" {
		s.writeError(w, r, http.StatusBadRequest, "bad_request",
			tr.T("语言必须是 zh 或 en", "Language must be zh or en"), 0)
		return
	}
	if err := s.setPreferredLang(lang); err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "failed",
			tr.T("保存语言设置失败: ", "Failed to save the language preference: ")+err.Error(), 0)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{
		"lang": string(lang), "message": tr.T("语言设置已保存", "Language preference saved"),
	})
}
