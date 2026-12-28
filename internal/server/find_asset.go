package server

import _ "embed"

// findAlarmSource is the original locating alarm supplied with the project.
//
//go:embed findme_alarm_4.ogg
var findAlarmSource []byte

// findAlarmPCM is findme_alarm_4.ogg decoded to 48 kHz mono 16-bit PCM (the
// sink's native rate, so playback needs no resampler). Playback streams this
// directly, so the alarm loops without restarting a player or decoding Vorbis
// while the sound plays.
//
//go:embed findme_alarm_4.pcm
var findAlarmPCM []byte
