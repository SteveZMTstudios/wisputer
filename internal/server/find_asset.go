package server

import _ "embed"

// findAlarmAudio is the locating alarm (8 s, transcoded to low-bitrate Ogg
// Vorbis 22.05 kHz mono).
//
//go:embed findme_alarm_4.ogg
var findAlarmAudio []byte
