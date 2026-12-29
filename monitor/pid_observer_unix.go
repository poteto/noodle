//go:build !windows

package monitor

import (
	"path/filepath"
	"syscall"

	"github.com/poteto/noodle/internal/procx"
)

func terminateSessionByPID(runtimeDir, sessionID string) {
	signalSessionByPID(runtimeDir, sessionID, syscall.SIGTERM)
}

func forceKillSessionByPID(runtimeDir, sessionID string) {
	signalSessionByPID(runtimeDir, sessionID, syscall.SIGKILL)
}

func signalSessionByPID(runtimeDir, sessionID string, signal syscall.Signal) {
	pidPath := filepath.Join(runtimeDir, "sessions", sessionID, "process.json")
	meta, err := procx.ReadProcessMeta(pidPath)
	if err != nil || !procx.IsSessionProcessAlive(meta) {
		return
	}
	pgid, err := syscall.Getpgid(meta.PID)
	if err != nil || pgid != meta.PID {
		return
	}
	_ = syscall.Kill(-pgid, signal)
}
