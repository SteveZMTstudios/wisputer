package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"wisputer/internal/i18n"
)

var (
	errNoCamera           = errors.New("no camera was found")
	errCameraBusy         = errors.New("the camera is already in use")
	errCameraFrameTimeout = errors.New("camera frame timed out")
)

type webcamManager struct {
	mu    sync.Mutex
	busy  bool
	token string
}

type webcamData struct {
	i18n.Translator
	Available   bool
	Snapshot    bool
	Backend     string
	StreamToken string
	BaseURL     string
}

func cameraBackend() (snapshotPath string, snapshotArgs []string, streamPath string, streamArgs []string, name string, ok bool) {
	if p, err := exec.LookPath("rpicam-vid"); err == nil {
		still, serr := exec.LookPath("rpicam-still")
		if serr == nil {
			snapshotPath = still
			snapshotArgs = []string{"-n", "-t", "1", "--rotation", "180", "--width", "640", "--height", "480", "--quality", "80", "-o", "-"}
		}
		return snapshotPath, snapshotArgs, p,
			[]string{"-n", "-t", "0", "--rotation", "180", "--codec", "mjpeg", "--inline", "--width", "640", "--height", "480", "--framerate", "10", "-o", "-"},
			"rpicam-vid", true
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		if fi, serr := os.Stat("/dev/video0"); serr == nil && !fi.IsDir() {
			return p, []string{"-hide_banner", "-loglevel", "error", "-f", "v4l2", "-video_size", "640x480", "-framerate", "10", "-i", "/dev/video0", "-vf", "hflip,vflip", "-frames:v", "1", "-c:v", "mjpeg", "-q:v", "4", "-f", "image2", "-"},
				p, []string{"-hide_banner", "-loglevel", "error", "-f", "v4l2", "-video_size", "640x480", "-framerate", "10", "-i", "/dev/video0", "-vf", "hflip,vflip", "-c:v", "mjpeg", "-q:v", "5", "-f", "mjpeg", "-"},
				"ffmpeg", true
		}
	}
	return "", nil, "", nil, "", false
}

func (s *Server) handleWebcamPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	still, _, _, _, name, ok := cameraBackend()
	token, err := s.webcamStreamToken()
	if err != nil {
		http.Error(w, "could not create webcam stream token", http.StatusInternalServerError)
		return
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	baseURL := scheme + "://" + r.Host
	d := webcamData{
		Translator: tr, Available: ok, Snapshot: still != "", Backend: name,
		StreamToken: token, BaseURL: baseURL,
	}
	s.renderPage(w, r, http.StatusOK, "webcam.html", tr.T("摄像头", "Webcam"), "webcam", d)
}

func (m *webcamManager) begin() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		return false
	}
	m.busy = true
	return true
}

// beginWait acquires the camera, waiting briefly for a just-aborted MJPEG
// request to release it (browsers commonly stop then immediately restart).
func (m *webcamManager) beginWait(ctx context.Context, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if m.begin() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (m *webcamManager) end() {
	m.mu.Lock()
	m.busy = false
	m.mu.Unlock()
}

func (s *Server) handleWebcamSnapshot(w http.ResponseWriter, r *http.Request) {
	still, stillArgs, _, _, _, ok := cameraBackend()
	if !ok || still == "" {
		http.Error(w, "no camera available", http.StatusServiceUnavailable)
		return
	}
	if !s.cam.begin() {
		http.Error(w, "camera is already in use", http.StatusConflict)
		return
	}
	defer s.cam.end()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var stdout bytes.Buffer
	var stderr limitedCapture
	cmd := exec.CommandContext(ctx, still, stillArgs...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		http.Error(w, "camera capture failed: "+stderr.tail(), http.StatusServiceUnavailable)
		return
	}
	if !bytes.HasPrefix(stdout.Bytes(), []byte{0xFF, 0xD8}) {
		http.Error(w, "camera returned no JPEG frame", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=\"webcam-%s.jpg\"", time.Now().Format("20060102-150405")))
	_, _ = w.Write(stdout.Bytes())
}

func withCameraQuality(args []string, width, height, fps int) []string {
	out := append([]string(nil), args...)
	ws, hs := fmt.Sprintf("%dx%d", width, height), fmt.Sprint(height)
	for i := 0; i < len(out)-1; i++ {
		switch out[i] {
		case "--width":
			out[i+1] = fmt.Sprint(width)
		case "--height":
			out[i+1] = hs
		case "--framerate", "-framerate":
			out[i+1] = fmt.Sprint(fps)
		case "-video_size":
			out[i+1] = ws
		}
	}
	return out
}

func parseCameraQuery(r *http.Request) (width, height, fps int) {
	width, height, fps = 640, 480, 10
	parts := strings.Split(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("size"))), "x")
	if len(parts) == 2 {
		w, e1 := strconv.Atoi(parts[0])
		h, e2 := strconv.Atoi(parts[1])
		if e1 == nil && e2 == nil && w >= 160 && w <= 1280 && h >= 120 && h <= 960 && w%2 == 0 && h%2 == 0 {
			width, height = w, h
		}
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("fps")); err == nil && n >= 1 && n <= 30 {
		fps = n
	}
	return
}

func (s *Server) handleWebcamStream(w http.ResponseWriter, r *http.Request) {
	_, _, stream, streamArgs, _, ok := cameraBackend()
	if !ok {
		http.Error(w, "no camera available", http.StatusServiceUnavailable)
		return
	}
	width, height, fps := parseCameraQuery(r)
	streamArgs = withCameraQuality(streamArgs, width, height, fps)
	if !s.cam.beginWait(r.Context(), 4*time.Second) {
		http.Error(w, "camera is already in use", http.StatusConflict)
		return
	}
	// The manager owns busy until the camera process exits; start a watcher
	// that clears it on Wait so request cancellation or camera failure frees it.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var stderr limitedCapture
	cmd := exec.CommandContext(ctx, stream, streamArgs...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.cam.end()
		http.Error(w, "camera pipe failed", http.StatusInternalServerError)
		return
	}
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		s.cam.end()
		http.Error(w, "camera failed to start: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		s.cam.end()
		close(done)
	}()
	js := newJPEGStream(stdout)
	first, err := readCameraFrame(ctx, js, 10*time.Second)
	if err != nil {
		cancel()
		<-done
		status := http.StatusServiceUnavailable
		if errors.Is(err, errCameraFrameTimeout) {
			status = http.StatusGatewayTimeout
		}
		http.Error(w, "camera returned no frames: "+stderr.tail(), status)
		return
	}
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	flusher, _ := w.(http.Flusher)
	writeFrame := func(frame []byte) bool {
		if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame)); err != nil {
			return false
		}
		if _, err := w.Write(frame); err != nil {
			return false
		}
		if _, err := io.WriteString(w, "\r\n"); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}
	if !writeFrame(first) {
		cancel()
		return
	}
	for {
		frame, err := readCameraFrame(ctx, js, 10*time.Second)
		if err != nil {
			cancel()
			return
		}
		if !writeFrame(frame) {
			cancel()
			return
		}
	}
}

// readCameraFrame waits for one JPEG frame with a deadline. A stalled sensor
// must not hold webcamManager.busy forever; the caller cancels the process on
// timeout, which closes the pipe and lets the reader goroutine exit.
func readCameraFrame(ctx context.Context, js *jpegStream, timeout time.Duration) ([]byte, error) {
	type result struct {
		frame []byte
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		f, err := js.Next()
		ch <- result{frame: f, err: err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.frame, r.err
	case <-timer.C:
		return nil, errCameraFrameTimeout
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// handleWebcamAudio streams raw mono s16le 16 kHz PCM from the device
// microphone (PulseAudio/PipeWire via parecord) for the live webcam page.
func (s *Server) handleWebcamAudio(w http.ResponseWriter, r *http.Request) {
	path, err := exec.LookPath("parecord")
	if err != nil {
		if p, e := exec.LookPath("pw-record"); e == nil {
			path = p
		} else {
			http.Error(w, "no audio recorder available", http.StatusServiceUnavailable)
			return
		}
	}
	args := []string{"--format=s16le", "--rate=16000", "--channels=1", "--latency-msec=80"}
	if strings.HasSuffix(path, "pw-record") {
		args = []string{"--format=s16", "--rate=16000", "--channels=1", "--latency=80ms"}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = os.Environ()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "audio pipe failed", http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, "audio recorder failed to start", http.StatusServiceUnavailable)
		return
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, stdout)
}

// jpegStream extracts concatenated JPEG frames from a raw MJPEG byte stream.
type jpegStream struct {
	r       io.Reader
	pending []byte
	buf     []byte
}

func newJPEGStream(r io.Reader) *jpegStream {
	return &jpegStream{r: r, buf: make([]byte, 32*1024)}
}

func (j *jpegStream) Next() ([]byte, error) {
	for {
		start := bytes.Index(j.pending, []byte{0xFF, 0xD8})
		if start >= 0 {
			j.pending = j.pending[start:]
			end := bytes.Index(j.pending[2:], []byte{0xFF, 0xD9})
			if end >= 0 {
				frameEnd := 2 + end + 2
				frame := append([]byte(nil), j.pending[:frameEnd]...)
				j.pending = j.pending[frameEnd:]
				return frame, nil
			}
			if len(j.pending) > 8<<20 {
				j.pending = j.pending[:0]
			}
		} else if len(j.pending) > 2 {
			// Keep only a possible trailing 0xFF from the start marker.
			j.pending = j.pending[len(j.pending)-1:]
		}
		n, err := j.r.Read(j.buf)
		if n > 0 {
			j.pending = append(j.pending, j.buf[:n]...)
			if len(j.pending) > 12<<20 {
				j.pending = nil
			}
			continue
		}
		if err != nil {
			return nil, err
		}
	}
}

// limitedCapture keeps the last 4 KiB of command stderr without growing
// unbounded while a long camera stream runs.
type limitedCapture struct {
	tailBytes []byte
}

func (l *limitedCapture) Write(p []byte) (int, error) {
	n := len(p)
	l.tailBytes = append(l.tailBytes, p...)
	if len(l.tailBytes) > 4096 {
		l.tailBytes = l.tailBytes[len(l.tailBytes)-4096:]
	}
	return n, nil
}

func (l *limitedCapture) tail() string {
	s := strings.TrimSpace(string(l.tailBytes))

	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	if len(s) > 240 {
		s = s[len(s)-240:]
	}
	return s
}
