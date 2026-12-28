package server

import (
	"bytes"
	"context"
	"testing"
)

func TestSoundBackendArgs(t *testing.T) {
	cases := []struct {
		player string
		args   []string
	}{
		{"/usr/bin/paplay", []string{"--raw", "--format=s16le", "--rate=48000", "--channels=1", "--latency-msec=200", "--volume=65536"}},
		{"/usr/bin/pw-cat", []string{"--playback", "--raw", "--format=s16", "--rate=48000", "--channels=1", "--latency=200ms", "--volume=1.0"}},
		{"/usr/bin/aplay", []string{"-q", "-t", "raw", "-f", "S16_LE", "-r", "48000", "-c", "1"}},
	}
	for _, tc := range cases {
		got := soundBackendFor(tc.player)
		if got.path != tc.player || len(got.args) != len(tc.args) {
			t.Fatalf("%s backend = %+v", tc.player, got)
		}
		for i := range tc.args {
			if got.args[i] != tc.args[i] {
				t.Fatalf("%s arg[%d] = %q, want %q", tc.player, i, got.args[i], tc.args[i])
			}
		}
	}
}

func TestFindAlarmAssets(t *testing.T) {
	if len(findAlarmSource) < 4 || string(findAlarmSource[:4]) != "OggS" {
		t.Fatalf("original alarm source is not an Ogg stream (%d bytes)", len(findAlarmSource))
	}
	if len(findAlarmPCM) < alarmChunk || len(findAlarmPCM)%2 != 0 {
		t.Fatalf("alarm PCM is invalid (%d bytes)", len(findAlarmPCM))
	}
}

type captureWriter struct {
	buf    bytes.Buffer
	limit  int
	cancel context.CancelFunc
	closed bool
}

func (w *captureWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	if w.buf.Len() >= w.limit && w.cancel != nil {
		w.cancel()
	}
	return len(p), nil
}

func (w *captureWriter) Close() error {
	w.closed = true
	return nil
}

func TestStreamAlarmPCMLoopsWithoutGap(t *testing.T) {
	pcm := []byte{1, 2, 3, 4, 5, 6}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &captureWriter{limit: len(pcm)*2 + 1, cancel: cancel}
	streamAlarmPCM(ctx, w, pcm)
	if !w.closed {
		t.Error("streamAlarmPCM did not close the writer")
	}
	got := w.buf.Bytes()
	if len(got) < len(pcm)*2 {
		t.Fatalf("streamed %d bytes, want at least %d", len(got), len(pcm)*2)
	}
	for i := 0; i < len(pcm)*2; i++ {
		if got[i] != pcm[i%len(pcm)] {
			t.Fatalf("byte %d = %d, want %d (loop is not contiguous)", i, got[i], pcm[i%len(pcm)])
		}
	}
}
