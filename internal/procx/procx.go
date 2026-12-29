// Package procx provides cross-platform process utilities.
package procx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// maxProcessStartSkew bounds timestamp quantization (RFC3339 seconds and Linux
// /proc/stat integer btime) plus the brief window between spawning a child
// process and recording started_at in process.json.
const maxProcessStartSkew = 10 * time.Second

var errStartTimeUnsupported = errors.New("process start time lookup unsupported")

// ProcessMeta holds the process identity persisted in a session's process.json.
type ProcessMeta struct {
	PID       int       `json:"pid"`
	SessionID string    `json:"session_id"`
	StartedAt time.Time `json:"started_at"`
}

// ReadProcessMeta reads and validates a session's process.json file.
func ReadProcessMeta(path string) (ProcessMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ProcessMeta{}, err
	}
	var meta ProcessMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return ProcessMeta{}, fmt.Errorf("parse process.json: %w", err)
	}
	if meta.PID <= 0 {
		return ProcessMeta{}, fmt.Errorf("invalid PID %d", meta.PID)
	}
	return meta, nil
}

// ReadPIDFile reads a JSON file containing a {"pid": N} field and returns the PID.
// Returns an error if the file cannot be read, parsed, or contains an invalid PID.
func ReadPIDFile(path string) (int, error) {
	meta, err := ReadProcessMeta(path)
	if err != nil {
		return 0, err
	}
	return meta.PID, nil
}

// IsSessionProcessAlive reports whether the session process described by meta
// is still alive and matches the OS process identity (process-group leader on
// Unix and matching OS process creation time when started_at is recorded).
func IsSessionProcessAlive(meta ProcessMeta) bool {
	if meta.PID <= 0 || !IsPIDAlive(meta.PID) {
		return false
	}
	if !isSessionProcessLeader(meta.PID) {
		return false
	}
	if meta.StartedAt.IsZero() {
		return true
	}
	startedAt, err := processStartTime(meta.PID)
	if err != nil {
		return errors.Is(err, errStartTimeUnsupported)
	}
	skew := startedAt.Sub(meta.StartedAt)
	if skew < 0 {
		skew = -skew
	}
	return skew <= maxProcessStartSkew
}
