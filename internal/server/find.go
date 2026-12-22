package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"
)

const findSoundDuration = 8 * time.Second

type findSoundState struct {
	token  *findToken
	cancel context.CancelFunc
}

type findToken struct{}

var errNoSoundCommand = errors.New("no sound player is installed")

func findSoundCommand() (path string, args []string, err error) {
	if p, err := exec.LookPath("speaker-test"); err == nil {
		return p, []string{"-D", "pulse", "-t", "sine", "-f", "880", "-l", "1"}, nil
	}
	if p, err := exec.LookPath("paplay"); err == nil {
		if _, serr := os.Stat("/usr/share/sounds/alsa/Front_Center.wav"); serr == nil {
			return p, []string{"/usr/share/sounds/alsa/Front_Center.wav"}, nil
		}
	}
	if p, err := exec.LookPath("pw-play"); err == nil {
		if _, serr := os.Stat("/usr/share/sounds/alsa/Front_Center.wav"); serr == nil {
			return p, []string{"/usr/share/sounds/alsa/Front_Center.wav"}, nil
		}
	}
	return "", nil, errNoSoundCommand
}

func (s *Server) clearFind(token *findToken) {
	s.findMu.Lock()
	if s.find != nil && s.find.token == token {
		s.find = nil
	}
	s.findMu.Unlock()
}

// startFindSound plays a repeating tone for findSoundDuration to help locate
// the device. It starts the first playback and reports an immediate audio
// failure instead of claiming success; a new request replaces any previous tone.
func (s *Server) startFindSound() (time.Duration, error) {
	path, args, err := findSoundCommand()
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), findSoundDuration)
	token := &findToken{}
	s.findMu.Lock()
	if s.find != nil && s.find.cancel != nil {
		s.find.cancel()
	}
	s.find = &findSoundState{token: token, cancel: cancel}
	s.findMu.Unlock()

	first := exec.CommandContext(ctx, path, args...)
	var stderr limitedCapture
	first.Stdout = io.Discard
	first.Stderr = &stderr
	if err := first.Start(); err != nil {
		cancel()
		s.clearFind(token)
		return 0, err
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- first.Wait() }()
	firstDone := false
	select {
	case err := <-waitCh:
		firstDone = true
		if err != nil && ctx.Err() == nil {
			cancel()
			s.clearFind(token)
			msg := stderr.tail()
			if msg == "" {
				msg = err.Error()
			}
			return 0, errors.New(msg)
		}
	case <-time.After(400 * time.Millisecond):
	case <-ctx.Done():
		cancel()
		s.clearFind(token)
		return 0, errors.New("sound playback could not start")
	}
	go func() {
		defer cancel()
		defer s.clearFind(token)
		if !firstDone {
			select {
			case <-waitCh:
			case <-ctx.Done():
				return
			}
		}
		for ctx.Err() == nil {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Stdout = io.Discard
			cmd.Stderr = io.Discard
			if err := cmd.Run(); err != nil && ctx.Err() == nil {
				time.Sleep(150 * time.Millisecond)
			}
		}
	}()
	return findSoundDuration, nil
}

func (s *Server) stopFindSound() {
	s.findMu.Lock()
	if s.find != nil && s.find.cancel != nil {
		s.find.cancel()
	}
	s.find = nil
	s.findMu.Unlock()
}

func (s *Server) handleFindSound(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	back := safeNext(formField(r, "back"))
	if _, err := s.startFindSound(); err != nil {
		s.redirectFlash(w, r, back, "warning", tr.T("无法播放提示音：", "Cannot play the locating sound: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, back, "success", tr.Tf("设备正在发声 %d 秒，用于查找设备。", "The device is sounding a locating tone for %d seconds.", int(findSoundDuration.Seconds())))
}

func (s *Server) handleFindStop(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	back := safeNext(formField(r, "back"))
	s.stopFindSound()
	s.redirectFlash(w, r, back, "success", tr.T("已停止查找提示音。", "Stopped the locating sound."))
}

func (s *Server) apiFindStop(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	s.stopFindSound()
	s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("已停止查找提示音。", "Stopped the locating sound.")})
}

func (s *Server) apiFindSound(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	secs, err := s.startFindSound()
	if err != nil {
		s.failSvc(w, &svcErr{Status: http.StatusServiceUnavailable, Code: "sound_unavailable", Message: tr.T("无法播放提示音：", "Cannot play the locating sound: ") + err.Error()})
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{
		"message":  tr.Tf("设备正在发声 %d 秒。", "The device is sounding a locating tone for %d seconds.", int(secs.Seconds())),
		"duration": int(secs.Seconds()),
	})
}
