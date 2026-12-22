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
	"strings"
	"sync"
	"time"

	"wisputer/internal/i18n"
)

var (
	errNoCamera   = errors.New("no camera was found")
	errCameraBusy = errors.New("the camera is already in use")
)

type webcamManager struct {
	mu   sync.Mutex
	busy bool
}

type webcamData struct {
	i18n.Translator
	Available bool
	Backend   string
}

func cameraBackend() (snapshotPath string, snapshotArgs []string, streamPath string, streamArgs []string, name string, ok bool) {
	if p, err := exec.LookPath("rpicam-vid"); err == nil {
		still, serr := exec.LookPath("rpicam-still")
		if serr == nil {
			snapshotPath = still
			snapshotArgs = []string{"-n", "-t", "1", "--width", "640", "--height", "480", "--quality", "80", "-o", "-"}
		}
		return snapshotPath, snapshotArgs, p,
			[]string{"-n", "-t", "0", "--codec", "mjpeg", "--inline", "--width", "640", "--height", "480", "--framerate", "10", "-o", "-"},
			"rpicam-vid", true
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		if fi, serr := os.Stat("/dev/video0"); serr == nil && !fi.IsDir() {
			return p, []string{"-hide_banner", "-loglevel", "error", "-f", "v4l2", "-video_size", "640x480", "-framerate", "10", "-i", "/dev/video0", "-frames:v", "1", "-c:v", "mjpeg", "-q:v", "4", "-f", "image2", "-"},
				p, []string{"-hide_banner", "-loglevel", "error", "-f", "v4l2", "-video_size", "640x480", "-framerate", "10", "-i", "/dev/video0", "-c:v", "mjpeg", "-q:v", "5", "-f", "mjpeg", "-"},
				"ffmpeg", true
		}
	}
	return "", nil, "", nil, "", false
}

func (s *Server) handleWebcamPage(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	_, _, _, _, name, ok := cameraBackend()
	d := webcamData{Translator: tr, Available: ok, Backend: name}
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
	var stdout, stderr limitedCapture
	cmd := exec.CommandContext(ctx, still, stillArgs...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		http.Error(w, "camera capture failed: "+stderr.tail(), http.StatusServiceUnavailable)
		return
	}
	if !bytes.HasPrefix(stdout.b, []byte{0xFF, 0xD8}) {
		http.Error(w, "camera returned no JPEG frame", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=\"webcam-%s.jpg\"", time.Now().Format("20060102-150405")))
	_, _ = w.Write(stdout.b)
}

func (s *Server) handleWebcamStream(w http.ResponseWriter, r *http.Request) {
	_, _, stream, streamArgs, _, ok := cameraBackend()
	if !ok {
		http.Error(w, "no camera available", http.StatusServiceUnavailable)
		return
	}
	if !s.cam.begin() {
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
	first, err := js.Next()
	if err != nil {
		cancel()
		<-done
		http.Error(w, "camera returned no frames: "+stderr.tail(), http.StatusServiceUnavailable)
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
		frame, err := js.Next()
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

// limitedCapture keeps the first 32 KiB and the last 4 KiB of command stderr
// without growing unbounded while a long camera stream runs.
type limitedCapture struct {
	b         []byte
	tailBytes []byte
}

func (l *limitedCapture) Write(p []byte) (int, error) {
	n := len(p)
	if len(l.b) < 32*1024 {
		room := 32*1024 - len(l.b)
		if len(p) < room {
			room = len(p)
		}
		l.b = append(l.b, p[:room]...)
	}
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
