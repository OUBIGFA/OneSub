package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// startupSentinel records an in-progress app boot so an unexpected crash
// during startup surfaces a recovery prompt on the next launch.
type startupSentinel struct {
	PID       int    `json:"pid"`
	StartedAt int64  `json:"startedAt"`
	SafeMode  bool   `json:"safeMode"`
}

type startupRecoveryState struct {
	previousCrash bool
	safeMode      bool
	dialogOpen    bool
	logDir        string
	sentinelPath  string
	markedHealthy bool
}

func startupSentinelPath(dataRoot string) string {
	return filepath.Join(dataRoot, "runtime", "startup.lock")
}

func startupLogDir(dataRoot string) string {
	return filepath.Join(dataRoot, "logs")
}

// initStartupGuard inspects whether the previous launch exited before reaching
// a healthy first frame, then arms a new startup sentinel for the current PID.
func initStartupGuard(dataRoot string, forceSafeMode bool) startupRecoveryState {
	sentinel := startupSentinelPath(dataRoot)
	logDir := startupLogDir(dataRoot)
	_ = os.MkdirAll(filepath.Dir(sentinel), 0700)
	_ = os.MkdirAll(logDir, 0700)

	st := startupRecoveryState{
		safeMode:     forceSafeMode,
		logDir:       logDir,
		sentinelPath: sentinel,
	}
	if raw, err := os.ReadFile(sentinel); err == nil && len(raw) > 0 {
		var prev startupSentinel
		if json.Unmarshal(raw, &prev) == nil && prev.PID != os.Getpid() {
			st.previousCrash = true
			st.dialogOpen = true
		}
	}
	cur := startupSentinel{PID: os.Getpid(), StartedAt: time.Now().UTC().Unix(), SafeMode: forceSafeMode}
	if encoded, err := json.Marshal(cur); err == nil {
		_ = os.WriteFile(sentinel, encoded, 0600)
	}
	return st
}

// markHealthy clears the startup sentinel once the main window finishes its
// initial frame so normal exits never trigger recovery next time.
func (s *startupRecoveryState) markHealthy() {
	if s == nil || s.markedHealthy || s.sentinelPath == "" {
		return
	}
	s.markedHealthy = true
	_ = os.Remove(s.sentinelPath)
}
