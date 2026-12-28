package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"wisputer/internal/config"
)

type webcamTokenFile struct {
	Token string `json:"token"`
}

func (s *Server) webcamTokenPath() string {
	return filepath.Join(s.P.StateDir, "webcam.json")
}

func newRandomHexToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *Server) webcamStreamToken() (string, error) {
	s.cam.mu.Lock()
	defer s.cam.mu.Unlock()
	if s.cam.token != "" {
		return s.cam.token, nil
	}
	p := s.webcamTokenPath()
	if data, err := os.ReadFile(p); err == nil {
		var tf webcamTokenFile
		if json.Unmarshal(data, &tf) == nil && len(tf.Token) >= 32 {
			s.cam.token = tf.Token
			return s.cam.token, nil
		}
	}
	tok, err := newRandomHexToken()
	if err != nil {
		return "", err
	}
	if b, err := json.Marshal(webcamTokenFile{Token: tok}); err == nil {
		_ = config.WriteAtomic(p, b, 0o600)
	}
	s.cam.token = tok
	return tok, nil
}

func (s *Server) rotateWebcamStreamToken() (string, error) {
	tok, err := newRandomHexToken()
	if err != nil {
		return "", err
	}
	s.cam.mu.Lock()
	defer s.cam.mu.Unlock()
	s.cam.token = tok
	if b, err := json.Marshal(webcamTokenFile{Token: tok}); err == nil {
		_ = config.WriteAtomic(s.webcamTokenPath(), b, 0o600)
	}
	return tok, nil
}

func (s *Server) validWebcamToken(candidate string) bool {
	candidate = strings.TrimSpace(candidate)
	if len(candidate) < 32 {
		return false
	}
	want, err := s.webcamStreamToken()
	if err != nil {
		return false
	}
	return len(want) == len(candidate) && subtle.ConstantTimeCompare([]byte(want), []byte(candidate)) == 1
}

// requireAuthOrWebcamToken lets either a signed-in browser session or a valid
// revocable ?token= stream token access the webcam stream/snapshot/audio.
func (s *Server) requireAuthOrWebcamToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(cookieName); err == nil {
			if _, ok := s.Sessions.Lookup(c.Value, s.nowTime()); ok {
				next(w, r)
				return
			}
		}
		if s.validWebcamToken(r.URL.Query().Get("token")) {
			next(w, r)
			return
		}
		http.Error(w, "unauthorized: login cookie or valid stream token required", http.StatusUnauthorized)
	}
}

func (s *Server) handleWebcamRotateToken(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	if _, err := s.rotateWebcamStreamToken(); err != nil {
		s.redirectFlash(w, r, "/webcam", "danger", tr.T("重置推流令牌失败：", "Could not rotate stream token: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, "/webcam", "success", tr.T("已重置推流令牌，旧链接已失效。", "Stream token rotated; old URLs are now invalid."))
}
