//go:build windows

package monitor

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/poteto/noodle/internal/procx"
)

func terminateSessionByPID(runtimeDir, sessionID string) {
	pid, ok := sessionPID(runtimeDir, sessionID)
	if !ok {
		return
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if err := process.Signal(os.Interrupt); err != nil && !errors.Is(err, os.ErrProcessDone) {
		_ = process.Kill()
	}
}

func forceKillSessionByPID(runtimeDir, sessionID string) {
	pid, ok := sessionPID(runtimeDir, sessionID)
	if !ok {
		return
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = process.Kill()
}

func sessionPID(runtimeDir, sessionID string) (int, bool) {
	pidPath := filepath.Join(runtimeDir, "sessions", sessionID, "process.json")
	meta, err := procx.ReadProcessMeta(pidPath)
	if err != nil || !procx.IsSessionProcessAlive(meta) {
		return 0, false
	}
	return meta.PID, true
}
