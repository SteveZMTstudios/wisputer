package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

const findSoundDuration = 8 * time.Second

type findSoundState struct {
	token  *findToken
	cancel context.CancelFunc
}

type findToken struct{}

var errNoSoundPlayer = errors.New("neither paplay nor pw-play is installed")

func pulseEnv() []string {
	return os.Environ()
}

func pulseCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = pulseEnv()
	return cmd
}

var volumePercentRe = regexp.MustCompile(`(\d+)%`)

func readPulseState(ctx context.Context) (volume, mute string) {
	volume, mute = "100%", "0"
	if out, err := pulseCommand(ctx, "pactl", "get-sink-volume", "@DEFAULT_SINK@").Output(); err == nil {
		if m := volumePercentRe.FindSubmatch(out); len(m) == 2 {
			volume = string(m[1]) + "%"
		}
	}
	if out, err := pulseCommand(ctx, "pactl", "get-sink-mute", "@DEFAULT_SINK@").Output(); err == nil {
		if regexp.MustCompile(`Mute:\s*yes`).Match(out) {
			mute = "1"
		}
	}
	return
}

func setPulseState(volume, mute string) {
	// Restore best effort with a short deadline.
	rctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = pulseCommand(rctx, "pactl", "set-sink-volume", "@DEFAULT_SINK@", volume).Run()
	_ = pulseCommand(rctx, "pactl", "set-sink-mute", "@DEFAULT_SINK@", mute).Run()
}

func findPlayer() (string, bool) {
	for _, name := range []string{"paplay", "pw-play"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, true
		}
	}
	return "", false
}

// startFindSound plays the embedded alarm at above-normal sink volume for
// findSoundDuration, restoring the previous sink volume/mute when done or
// stopped. It verifies the first playback process instead of reporting success
// for a player that fails immediately.
func (s *Server) startFindSound() (time.Duration, error) {
	player, ok := findPlayer()
	if !ok {
		return 0, errNoSoundPlayer
	}
	dir := filepath.Join(s.P.StateDir, "run")
	_ = os.MkdirAll(dir, 0o700)
	tmp, err := os.CreateTemp(dir, "find-alarm-*.ogg")
	if err != nil {
		return 0, err
	}
	alarmPath := tmp.Name()
	if _, err := tmp.Write(findAlarmAudio); err != nil {
		_ = tmp.Close()
		_ = os.Remove(alarmPath)
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(alarmPath)
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), findSoundDuration)
	volume, mute := readPulseState(ctx)
	// Above 100% raises the playback above the normal system slider ceiling;
	// the original sink state is restored afterwards.
	_ = pulseCommand(ctx, "pactl", "set-sink-volume", "@DEFAULT_SINK@", "150%").Run()
	_ = pulseCommand(ctx, "pactl", "set-sink-mute", "@DEFAULT_SINK@", "0").Run()

	token := &findToken{}
	s.findMu.Lock()
	if s.find != nil && s.find.cancel != nil {
		s.find.cancel()
	}
	s.find = &findSoundState{token: token, cancel: cancel}
	s.findMu.Unlock()

	first := pulseCommand(ctx, player, alarmPath)
	var stderr limitedCapture
	first.Stdout = io.Discard
	first.Stderr = &stderr
	if err := first.Start(); err != nil {
		cancel()
		_ = os.Remove(alarmPath)
		setPulseState(volume, mute)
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
			_ = os.Remove(alarmPath)
			setPulseState(volume, mute)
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
		_ = os.Remove(alarmPath)
		setPulseState(volume, mute)
		s.clearFind(token)
		return 0, errors.New("alarm playback could not start")
	}
	go func() {
		defer cancel()
		defer setPulseState(volume, mute)
		defer os.Remove(alarmPath)
		defer s.clearFind(token)
		if !firstDone {
			select {
			case <-waitCh:
			case <-ctx.Done():
				return
			}
		}
		for ctx.Err() == nil {
			cmd := pulseCommand(ctx, player, alarmPath)
			cmd.Stdout = io.Discard
			cmd.Stderr = io.Discard
			if err := cmd.Run(); err != nil && ctx.Err() == nil {
				time.Sleep(150 * time.Millisecond)
			}
		}
	}()
	return findSoundDuration, nil
}

func (s *Server) clearFind(token *findToken) {
	s.findMu.Lock()
	if s.find != nil && s.find.token == token {
		s.find = nil
	}
	s.findMu.Unlock()
}

func (s *Server) stopFindSound() {
	s.findMu.Lock()
	if s.find != nil && s.find.cancel != nil {
		s.find.cancel()
	}
	s.findMu.Unlock()
}

func (s *Server) handleFindSound(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	back := safeNext(formField(r, "back"))
	if _, err := s.startFindSound(); err != nil {
		s.redirectFlash(w, r, back, "warning", tr.T("无法播放提示音：", "Cannot play the locating alarm: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, back, "success", tr.Tf("设备正在以最大音量播放查找提示音 %d 秒。", "The device is playing the locating alarm at maximum volume for %d seconds.", int(findSoundDuration.Seconds())))
}

func (s *Server) handleFindStop(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	back := safeNext(formField(r, "back"))
	s.stopFindSound()
	s.redirectFlash(w, r, back, "success", tr.T("已停止查找提示音。", "Stopped the locating alarm."))
}

func (s *Server) apiFindSound(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	secs, err := s.startFindSound()
	if err != nil {
		s.failSvc(w, &svcErr{Status: http.StatusServiceUnavailable, Code: "sound_unavailable", Message: tr.T("无法播放查找提示音：", "Cannot play the locating alarm: ") + err.Error()})
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{
		"message":  tr.Tf("设备正在以最大音量播放查找提示音 %d 秒。", "The device is playing the locating alarm at maximum volume for %d seconds.", int(secs.Seconds())),
		"duration": int(secs.Seconds()),
	})
}

func (s *Server) apiFindStop(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	s.stopFindSound()
	s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("已停止查找提示音。", "Stopped the locating alarm.")})
}
