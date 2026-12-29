package monitor

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/poteto/noodle/dispatcher"
)

func startTestSessionLeader(t *testing.T) (int, time.Time) {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "ping -n 60 127.0.0.1 >nul")
	} else {
		cmd = exec.Command("sleep", "60")
	}
	h, err := dispatcher.StartProcess(cmd)
	if err != nil {
		t.Fatalf("StartProcess: %v", err)
	}
	startedAt := time.Now().UTC()
	t.Cleanup(func() {
		_ = h.ForceKill()
		<-h.Done()
	})
	return h.PID(), startedAt
}

func TestPidObserverAliveForCurrentProcess(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-pid-alive"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Write canonical log so observation has log stats.
	canonicalPath := filepath.Join(sessionDir, "canonical.ndjson")
	if err := os.WriteFile(canonicalPath, []byte("{\"type\":\"init\"}\n"), 0o644); err != nil {
		t.Fatalf("write canonical: %v", err)
	}

	pid, startedAt := startTestSessionLeader(t)
	meta, _ := json.Marshal(map[string]any{
		"pid":        pid,
		"session_id": sessionID,
		"started_at": startedAt.Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	observer := NewPidObserver(runtimeDir)
	obs, err := observer.Observe(sessionID)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if !obs.Alive {
		t.Fatal("expected alive for matching session leader PID")
	}
	if obs.LogSize == 0 {
		t.Fatal("expected non-zero log size")
	}
}

func TestPidObserverDeadForStaleStartTimeOnLivePID(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-pid-reused"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	pid, startedAt := startTestSessionLeader(t)
	meta, _ := json.Marshal(map[string]any{
		"pid":        pid,
		"session_id": sessionID,
		"started_at": startedAt.Add(-48 * time.Hour).Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	observer := NewPidObserver(runtimeDir)
	obs, err := observer.Observe(sessionID)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Alive {
		t.Fatal("expected not alive when live PID started long after process.json started_at")
	}
	if SessionPIDAlive(runtimeDir, sessionID) {
		t.Fatal("expected SessionPIDAlive=false for stale started_at")
	}
}

func TestPidObserverDeadForBogusProcess(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-pid-dead"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// PID 2147483647 is almost certainly not running.
	meta, _ := json.Marshal(map[string]any{
		"pid":        2147483647,
		"session_id": sessionID,
		"started_at": time.Now().UTC().Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	observer := NewPidObserver(runtimeDir)
	obs, err := observer.Observe(sessionID)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Alive {
		t.Fatal("expected dead for bogus PID")
	}
}

func TestPidObserverMissingProcessJsonFallsBack(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-no-process"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// No process.json — observer should return Alive=false without error.
	observer := NewPidObserver(runtimeDir)
	obs, err := observer.Observe(sessionID)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Alive {
		t.Fatal("expected not alive when process.json is missing")
	}
}

func TestSessionPIDAliveReturnsTrue(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-alive-check"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	pid, startedAt := startTestSessionLeader(t)
	meta, _ := json.Marshal(map[string]any{
		"pid":        pid,
		"session_id": sessionID,
		"started_at": startedAt.Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	if !SessionPIDAlive(runtimeDir, sessionID) {
		t.Fatal("expected alive for matching session leader process")
	}
}

func TestSessionPIDAliveReturnsFalseOnMissing(t *testing.T) {
	runtimeDir := t.TempDir()
	if SessionPIDAlive(runtimeDir, "nonexistent") {
		t.Fatal("expected false for missing session")
	}
}
