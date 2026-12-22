package server

import _ "embed"

// findAlarmAIFF is the build-time embedded locating alarm played for 8 seconds.
//
//go:embed findme_alarm_4.aiff
var findAlarmAIFF []byte
