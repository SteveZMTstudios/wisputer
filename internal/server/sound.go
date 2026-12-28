package server

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

const (
	alarmSampleRate = 48000
	alarmChannels   = 1
	// alarmChunk is 50 ms of 16-bit mono PCM at alarmSampleRate.
	alarmChunk = alarmSampleRate * 2 / 20
)

var errNoSoundPlayer = errors.New("no audio player found (need paplay, pw-cat or aplay)")

// soundBackend describes one raw-PCM-capable player. All backends receive the
// same 22.05 kHz mono s16le stream on stdin, so playback never depends on
// codec decoding in the player and loops without restarting it.
type soundBackend struct {
	path string
	args []string
}

func soundBackendFor(player string) soundBackend {
	switch filepath.Base(player) {
	case "paplay":
		return soundBackend{path: player, args: []string{
			"--raw", "--format=s16le", "--rate=48000", "--channels=1",
			"--latency-msec=200", "--volume=65536",
		}}
	case "pw-cat":
		return soundBackend{path: player, args: []string{
			"--playback", "--raw", "--format=s16", "--rate=48000",
			"--channels=1", "--latency=200ms", "--volume=1.0",
		}}
	case "aplay":
		return soundBackend{path: player, args: []string{
			"-q", "-t", "raw", "-f", "S16_LE", "-r", "48000", "-c", "1",
		}}
	default:
		return soundBackend{path: player}
	}
}

func pickSoundBackend() (soundBackend, bool) {
	for _, name := range []string{"paplay", "pw-cat", "aplay"} {
		if p, err := exec.LookPath(name); err == nil {
			return soundBackendFor(p), true
		}
	}
	return soundBackend{}, false
}

// streamAlarmPCM writes pcm repeatedly to dst until dst fails or ctx is
// canceled. The same process keeps reading across loop boundaries, so there is
// no per-loop process spawn, decoder reset, or stream gap.
func streamAlarmPCM(ctx context.Context, dst io.WriteCloser, pcm []byte) {
	defer dst.Close()
	if len(pcm) < 2 || len(pcm)%2 != 0 {
		return
	}
	pos := 0
	for ctx.Err() == nil {
		n := len(pcm) - pos
		if n > alarmChunk {
			n = alarmChunk
		}
		if n%2 != 0 {
			n--
		}
		if n <= 0 {
			pos = 0
			continue
		}
		if _, err := dst.Write(pcm[pos : pos+n]); err != nil {
			return
		}
		pos += n
		if pos >= len(pcm) {
			pos = 0
		}
	}
}

var volumePercentRe = regexp.MustCompile(`(\d+)%`)
var muteYesRe = regexp.MustCompile(`Mute:\s*yes`)
var muteNoRe = regexp.MustCompile(`Mute:\s*no`)

// readSinkState reads the default sink volume and mute state. Empty values
// mean "unknown" and are left untouched on restore.
func readSinkState(ctx context.Context) (volume, mute string) {
	if out, err := exec.CommandContext(ctx, "pactl", "get-sink-volume", "@DEFAULT_SINK@").Output(); err == nil {
		if m := volumePercentRe.FindSubmatch(out); len(m) == 2 {
			volume = string(m[1]) + "%"
		}
	}
	if out, err := exec.CommandContext(ctx, "pactl", "get-sink-mute", "@DEFAULT_SINK@").Output(); err == nil {
		switch {
		case muteYesRe.Match(out):
			mute = "1"
		case muteNoRe.Match(out):
			mute = "0"
		}
	}
	return volume, mute
}

func boostSink(ctx context.Context, volume, mute string) error {
	if volume != "" {
		if err := exec.CommandContext(ctx, "pactl", "set-sink-volume", "@DEFAULT_SINK@", "100%").Run(); err != nil {
			return err
		}
	}
	if mute != "" {
		if err := exec.CommandContext(ctx, "pactl", "set-sink-mute", "@DEFAULT_SINK@", "0").Run(); err != nil {
			return err
		}
	}
	return nil
}

func restoreSinkState(volume, mute string) {
	if volume == "" && mute == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if volume != "" {
		_ = exec.CommandContext(ctx, "pactl", "set-sink-volume", "@DEFAULT_SINK@", volume).Run()
	}
	if mute != "" {
		_ = exec.CommandContext(ctx, "pactl", "set-sink-mute", "@DEFAULT_SINK@", mute).Run()
	}
}
