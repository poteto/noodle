package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/dispatcher"
)

func startTestSessionLeader(t *testing.T) (int, time.Time) {
	t.Helper()
	var cmd *exec.Cmd
	if stdruntime.GOOS == "windows" {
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

func TestProcessRuntimeRecoverLivePID(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-live"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	pid, startedAt := startTestSessionLeader(t)
	procMeta, _ := json.Marshal(map[string]any{
		"pid":        pid,
		"session_id": sessionID,
		"started_at": startedAt.Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), procMeta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	// Write meta.json with running status.
	metaJSON, _ := json.Marshal(map[string]any{
		"session_id": sessionID,
		"status":     "running",
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), metaJSON, 0o644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	// Write prompt.txt with order tag.
	if err := os.WriteFile(filepath.Join(sessionDir, "prompt.txt"), []byte("[order:fix-bug-42]\nFix the bug."), 0o644); err != nil {
		t.Fatalf("write prompt.txt: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovered) != 1 {
		t.Fatalf("recovered %d sessions, want 1", len(recovered))
	}
	rs := recovered[0]
	if rs.OrderID != "fix-bug-42" {
		t.Fatalf("order ID = %q, want %q", rs.OrderID, "fix-bug-42")
	}
	if rs.SessionHandle.ID() != sessionID {
		t.Fatalf("session ID = %q, want %q", rs.SessionHandle.ID(), sessionID)
	}
	if rs.Reason != "live PID found" {
		t.Fatalf("reason = %q, want %q", rs.Reason, "live PID found")
	}
}

func TestProcessRuntimeRecoverReusedPIDWithStaleStartTimeMarksExited(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-reused-stale"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	pid, startedAt := startTestSessionLeader(t)
	procMeta, _ := json.Marshal(map[string]any{
		"pid":        pid,
		"session_id": sessionID,
		"started_at": startedAt.Add(-48 * time.Hour).Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), procMeta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}
	metaJSON, _ := json.Marshal(map[string]any{
		"session_id": sessionID,
		"status":     "running",
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), metaJSON, 0o644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want 0 for stale reused PID", len(recovered))
	}

	data, err := os.ReadFile(filepath.Join(sessionDir, "meta.json"))
	if err != nil {
		t.Fatalf("read meta.json: %v", err)
	}
	if !strings.Contains(string(data), `"status":"exited"`) {
		t.Fatalf("meta.json not updated to exited: %s", string(data))
	}
}

func TestProcessRuntimeRecoverNonLeaderPIDMarksExited(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		t.Skip("process-group leader check is Unix-only")
	}

	h, err := dispatcher.StartProcess(exec.Command("sh", "-c", "sleep 60 & echo $!; wait"))
	if err != nil {
		t.Fatalf("StartProcess: %v", err)
	}
	now := time.Now().UTC()
	t.Cleanup(func() {
		_ = h.ForceKill()
		<-h.Done()
	})

	line, err := bufio.NewReader(h.Stdout()).ReadString('\n')
	if err != nil {
		t.Fatalf("read child PID: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("parse child PID %q: %v", line, err)
	}

	runtimeDir := t.TempDir()
	sessionID := "cook-non-leader"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	procMeta, _ := json.Marshal(map[string]any{
		"pid":        childPID,
		"session_id": sessionID,
		"started_at": now.Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), procMeta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}
	metaJSON, _ := json.Marshal(map[string]any{
		"session_id": sessionID,
		"status":     "running",
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), metaJSON, 0o644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want 0 for non-leader child PID", len(recovered))
	}

	data, err := os.ReadFile(filepath.Join(sessionDir, "meta.json"))
	if err != nil {
		t.Fatalf("read meta.json: %v", err)
	}
	if !strings.Contains(string(data), `"status":"exited"`) {
		t.Fatalf("meta.json not updated to exited: %s", string(data))
	}
}

func TestProcessRuntimeRecoverDeadPIDUpdatesMetaToExited(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-dead"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Write process.json with a bogus PID.
	procMeta, _ := json.Marshal(map[string]any{
		"pid":        2147483647,
		"session_id": sessionID,
		"started_at": time.Now().UTC().Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), procMeta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	// Write meta.json with running status.
	metaJSON, _ := json.Marshal(map[string]any{
		"session_id": sessionID,
		"status":     "running",
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), metaJSON, 0o644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want 0", len(recovered))
	}

	// Verify meta.json was updated to "exited".
	data, err := os.ReadFile(filepath.Join(sessionDir, "meta.json"))
	if err != nil {
		t.Fatalf("read meta.json: %v", err)
	}
	if !strings.Contains(string(data), `"status":"exited"`) {
		t.Fatalf("meta.json not updated to exited: %s", string(data))
	}
}

func TestProcessRuntimeRecoverSkipsNoProcessJSON(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-no-process-json"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// meta.json with running status but no process.json.
	metaJSON, _ := json.Marshal(map[string]any{
		"session_id": sessionID,
		"status":     "running",
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), metaJSON, 0o644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want 0 (no process.json)", len(recovered))
	}

	// meta.json should not have been modified.
	data, err := os.ReadFile(filepath.Join(sessionDir, "meta.json"))
	if err != nil {
		t.Fatalf("read meta.json: %v", err)
	}
	if !strings.Contains(string(data), `"status":"running"`) {
		t.Fatalf("meta.json should still be running: %s", string(data))
	}
}

func TestProcessRuntimeRecoverEmptySessionsDir(t *testing.T) {
	runtimeDir := t.TempDir()
	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want 0", len(recovered))
	}
}
