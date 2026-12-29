//go:build !windows

package monitor

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/procx"
)

// TestTerminateSessionByPIDSkipsBystanderProcessGroup reproduces issue #28:
// pointing a stale session's process.json at a non-leader member of an
// unrelated process group must never signal that bystander process group.
func TestTerminateSessionByPIDSkipsBystanderProcessGroup(t *testing.T) {
	bystander := exec.Command("sh", "-c", "sleep 60 & echo $!; wait")
	bystander.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := bystander.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := bystander.Start(); err != nil {
		t.Fatalf("start bystander group: %v", err)
	}
	now := time.Now().UTC()
	leaderPID := bystander.Process.Pid
	t.Cleanup(func() {
		_ = syscall.Kill(-leaderPID, syscall.SIGKILL)
		_ = bystander.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("read child PID: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("parse child PID %q: %v", line, err)
	}
	if childPID == leaderPID {
		t.Fatalf("expected non-leader child PID != leader PID %d", leaderPID)
	}

	runtimeDir := t.TempDir()
	sessionID := "stale-bystander-session"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	meta, _ := json.Marshal(map[string]any{
		"pid":        childPID,
		"session_id": sessionID,
		"started_at": now.Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	if SessionPIDAlive(runtimeDir, sessionID) {
		t.Fatal("expected SessionPIDAlive=false for non-leader bystander PID")
	}

	TerminateSessionByPID(runtimeDir, sessionID)
	ForceKillSessionByPID(runtimeDir, sessionID)

	time.Sleep(50 * time.Millisecond)
	if !procx.IsPIDAlive(leaderPID) {
		t.Fatalf("bystander group leader PID %d was killed", leaderPID)
	}
	if !procx.IsPIDAlive(childPID) {
		t.Fatalf("bystander child PID %d was killed", childPID)
	}
}

func TestTerminateSessionByPIDSkipsReusedLeaderPIDWithStaleStartTime(t *testing.T) {
	bystanderLeader := exec.Command("sleep", "60")
	bystanderLeader.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := bystanderLeader.Start(); err != nil {
		t.Fatalf("start bystander leader: %v", err)
	}
	leaderPID := bystanderLeader.Process.Pid
	t.Cleanup(func() {
		_ = syscall.Kill(-leaderPID, syscall.SIGKILL)
		_ = bystanderLeader.Wait()
	})

	runtimeDir := t.TempDir()
	sessionID := "stale-reused-leader"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	meta, _ := json.Marshal(map[string]any{
		"pid":        leaderPID,
		"session_id": sessionID,
		"started_at": time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	TerminateSessionByPID(runtimeDir, sessionID)
	ForceKillSessionByPID(runtimeDir, sessionID)

	time.Sleep(50 * time.Millisecond)
	if !procx.IsPIDAlive(leaderPID) {
		t.Fatalf("reused leader PID %d with stale started_at was killed", leaderPID)
	}
}

func TestTerminateSessionByPIDTerminatesMatchingSessionGroup(t *testing.T) {
	sessionCmd := exec.Command("sh", "-c", "sleep 60 & echo $!; wait")
	sessionCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := sessionCmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := sessionCmd.Start(); err != nil {
		t.Fatalf("start session group: %v", err)
	}
	startedAt := time.Now().UTC()
	leaderPID := sessionCmd.Process.Pid
	done := make(chan error, 1)
	go func() {
		done <- sessionCmd.Wait()
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-leaderPID, syscall.SIGKILL)
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("read child PID: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("parse child PID %q: %v", line, err)
	}

	runtimeDir := t.TempDir()
	sessionID := "valid-owned-session"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	meta, _ := json.Marshal(map[string]any{
		"pid":        leaderPID,
		"session_id": sessionID,
		"started_at": startedAt.Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	TerminateSessionByPID(runtimeDir, sessionID)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("owned session leader PID %d did not terminate", leaderPID)
	}

	deadline := time.Now().Add(5 * time.Second)
	for procx.IsPIDAlive(childPID) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if procx.IsPIDAlive(childPID) {
		t.Fatalf("owned session child PID %d did not terminate with group", childPID)
	}
}
