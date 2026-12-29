//go:build !windows

package procx

import (
	"bufio"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestIsSessionProcessAliveUnixIdentity(t *testing.T) {
	leader := exec.Command("sleep", "60")
	leader.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := leader.Start(); err != nil {
		t.Fatalf("start leader: %v", err)
	}
	now := time.Now().UTC()
	leaderPID := leader.Process.Pid
	t.Cleanup(func() {
		_ = syscall.Kill(-leaderPID, syscall.SIGKILL)
		_ = leader.Wait()
	})

	if !IsSessionProcessAlive(ProcessMeta{PID: leaderPID, StartedAt: now}) {
		t.Fatal("expected alive for matching group-leader PID and start time")
	}
	if IsSessionProcessAlive(ProcessMeta{PID: leaderPID, StartedAt: now.Add(-2 * time.Hour)}) {
		t.Fatal("expected false for stale started_at on reused group-leader PID")
	}
	if IsSessionProcessAlive(ProcessMeta{PID: leaderPID, StartedAt: now.Add(2 * time.Hour)}) {
		t.Fatal("expected false for mismatched future started_at")
	}
}

func TestIsSessionProcessAliveRejectsNonLeaderChildPID(t *testing.T) {
	group := exec.Command("sh", "-c", "sleep 60 & echo $!; wait")
	group.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := group.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := group.Start(); err != nil {
		t.Fatalf("start group: %v", err)
	}
	now := time.Now().UTC()
	leaderPID := group.Process.Pid
	t.Cleanup(func() {
		_ = syscall.Kill(-leaderPID, syscall.SIGKILL)
		_ = group.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("read child PID: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("parse child PID %q: %v", line, err)
	}

	if pgid, err := syscall.Getpgid(childPID); err != nil || pgid != leaderPID {
		t.Fatalf("child pgid = %d (err=%v), want leader %d", pgid, err, leaderPID)
	}
	if IsSessionProcessAlive(ProcessMeta{PID: childPID, StartedAt: now}) {
		t.Fatal("expected false for non-leader child PID even with matching start time")
	}
	if IsSessionProcessAlive(ProcessMeta{PID: childPID}) {
		t.Fatal("expected false for non-leader child PID even without started_at")
	}
}
