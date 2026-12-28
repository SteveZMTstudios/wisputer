package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"
)

const findSoundDuration = 8 * time.Second

type findController struct {
	mu    sync.Mutex
	start sync.Mutex
	state *findSoundState
}

func (f *findController) active() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state != nil
}

type findSoundState struct {
	token  *findToken
	cancel context.CancelFunc
	done   chan struct{}
	volume string
	mute   string
}

type findToken struct{}

// stopFindAndWait cancels any running locating alarm and waits for its
// playback goroutine to restore the sink state before a new alarm starts.
func (s *Server) stopFindAndWait(timeout time.Duration) {
	s.find.mu.Lock()
	st := s.find.state
	if st != nil && st.cancel != nil {
		st.cancel()
	}
	s.find.mu.Unlock()
	if st != nil && st.done != nil {
		select {
		case <-st.done:
		case <-time.After(timeout):
		}
	}
}

// startFindSound streams the embedded alarm as raw PCM through one player
// process for findSoundDuration. The original Ogg Vorbis audio is decoded once
// into embedded PCM; looping happens in the writer, so there are no process
// restarts or gaps between repetitions. The default sink is temporarily raised
// to 100% and unmuted, then restored exactly when playback ends or is stopped.
func (s *Server) startFindSound() (time.Duration, error) {
	backend, ok := pickSoundBackend()
	if !ok {
		return 0, errNoSoundPlayer
	}
	if len(findAlarmPCM) < 2 || len(findAlarmPCM)%2 != 0 {
		return 0, errors.New("embedded alarm audio is invalid")
	}

	s.find.start.Lock()
	defer s.find.start.Unlock()
	s.stopFindAndWait(4 * time.Second)

	prepCtx, prepCancel := context.WithTimeout(context.Background(), 3*time.Second)
	volume, mute := readSinkState(prepCtx)
	if err := boostSink(prepCtx, volume, mute); err != nil && s.log != nil {
		s.log.Warn("find alarm: boost sink", "err", err)
	}
	prepCancel()

	playCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(playCtx, backend.path, backend.args...)
	cmd.Env = os.Environ()
	cmd.Stdout = io.Discard
	var stderr limitedCapture
	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		restoreSinkState(volume, mute)
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cancel()
		restoreSinkState(volume, mute)
		return 0, err
	}

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	go streamAlarmPCM(playCtx, stdin, findAlarmPCM)

	timer := time.AfterFunc(findSoundDuration, cancel)
	token := &findToken{}
	state := &findSoundState{
		token: token, cancel: cancel, done: make(chan struct{}),
		volume: volume, mute: mute,
	}
	s.find.mu.Lock()
	s.find.state = state
	s.find.mu.Unlock()

	// Verify the player stayed alive past startup before reporting success.
	select {
	case werr := <-waitCh:
		timer.Stop()
		cancel()
		restoreSinkState(volume, mute)
		s.clearFind(token)
		close(state.done)
		if msg := stderr.tail(); msg != "" {
			return 0, errors.New(msg)
		}
		if werr == nil {
			werr = errors.New("audio player exited immediately")
		}
		return 0, werr
	case <-playCtx.Done():
		timer.Stop()
		cancel()
		restoreSinkState(volume, mute)
		s.clearFind(token)
		close(state.done)
		return 0, errors.New("alarm playback was canceled")
	case <-time.After(350 * time.Millisecond):
	}

	go func() {
		select {
		case <-playCtx.Done():
			cancel()
			select {
			case <-waitCh:
			case <-time.After(time.Second):
			}
		case <-waitCh:
			cancel()
		}
		timer.Stop()
		restoreSinkState(volume, mute)
		s.clearFind(token)
		close(state.done)
	}()
	return findSoundDuration, nil
}

func (s *Server) clearFind(token *findToken) {
	s.find.mu.Lock()
	if s.find.state != nil && s.find.state.token == token {
		s.find.state = nil
	}
	s.find.mu.Unlock()
}

func (s *Server) stopFindSound() {
	s.find.mu.Lock()
	if s.find.state != nil && s.find.state.cancel != nil {
		s.find.state.cancel()
	}
	s.find.mu.Unlock()
}

func (s *Server) handleFindSound(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	back := safeNext(formField(r, "back"))
	if _, err := s.startFindSound(); err != nil {
		s.redirectFlash(w, r, back, "warning", tr.T("无法播放查找提示音：", "Cannot play the locating alarm: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, back, "success", tr.Tf("设备正在以 100%% 音量播放查找提示音 %d 秒。", "The device is playing the locating alarm at 100%% volume for %d seconds.", int(findSoundDuration.Seconds())))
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
		"message":  tr.Tf("设备正在以 100%% 音量播放查找提示音 %d 秒。", "The device is playing the locating alarm at 100%% volume for %d seconds.", int(secs.Seconds())),
		"duration": int(secs.Seconds()),
	})
}

func (s *Server) apiFindStop(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	s.stopFindSound()
	s.writeData(w, http.StatusOK, map[string]any{"message": tr.T("已停止查找提示音。", "Stopped the locating alarm.")})
}
