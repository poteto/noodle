package loop

import (
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/dispatcher"
	loopruntime "github.com/poteto/noodle/runtime"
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

func TestRefreshAdoptedTargetsPrunesDeadPIDs(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")

	// Create three adopted sessions: one alive, one dead, one live PID with stale started_at.
	aliveSessionID := "cook-alive"
	deadSessionID := "cook-dead"
	staleSessionID := "cook-stale"
	for _, sid := range []string{aliveSessionID, deadSessionID, staleSessionID} {
		sessionDir := filepath.Join(runtimeDir, "sessions", sid)
		if err := os.MkdirAll(sessionDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sessionDir, err)
		}

		// Write meta.json with "running" status.
		metaJSON, _ := json.Marshal(map[string]any{
			"session_id": sid,
			"status":     "running",
		})
		if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), metaJSON, 0o644); err != nil {
			t.Fatalf("write meta.json for %s: %v", sid, err)
		}
	}

	alivePID, aliveStartedAt := startTestSessionLeader(t)
	reusedPID, reusedStartedAt := startTestSessionLeader(t)
	writeProcessJSONAt(t, filepath.Join(runtimeDir, "sessions", aliveSessionID), alivePID, aliveStartedAt)
	writeProcessJSONAt(t, filepath.Join(runtimeDir, "sessions", deadSessionID), 2147483647, time.Now().UTC())
	writeProcessJSONAt(t, filepath.Join(runtimeDir, "sessions", staleSessionID), reusedPID, reusedStartedAt.Add(-48*time.Hour))

	l := &Loop{
		projectDir: projectDir,
		runtimeDir: runtimeDir,
		config:     config.DefaultConfig(),
		logger:     slog.New(slog.NewTextHandler(os.Stderr, nil)),
		deps: Dependencies{
			Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
			Now:      time.Now,
		},
		cooks: cookTracker{
			activeCooksByOrder: map[string]*cookHandle{},
			adoptedTargets: map[string]string{
				"order-a": aliveSessionID,
				"order-b": deadSessionID,
				"order-c": staleSessionID,
			},
			adoptedSessions: []string{aliveSessionID, deadSessionID, staleSessionID},
			pendingReview:   map[string]*pendingReviewCook{},
		},
	}

	l.refreshAdoptedTargets()

	// Alive session should be retained.
	if _, ok := l.cooks.adoptedTargets["order-a"]; !ok {
		t.Fatal("expected alive session to be retained in adoptedTargets")
	}

	// Dead session should be pruned.
	if _, ok := l.cooks.adoptedTargets["order-b"]; ok {
		t.Fatal("expected dead session to be pruned from adoptedTargets")
	}

	// Reused PID with stale started_at should be pruned.
	if _, ok := l.cooks.adoptedTargets["order-c"]; ok {
		t.Fatal("expected reused PID session with stale started_at to be pruned from adoptedTargets")
	}

	if len(l.cooks.adoptedSessions) != 1 {
		t.Fatalf("adoptedSessions = %d, want 1", len(l.cooks.adoptedSessions))
	}
	if l.cooks.adoptedSessions[0] != aliveSessionID {
		t.Fatalf("adoptedSessions[0] = %q, want %q", l.cooks.adoptedSessions[0], aliveSessionID)
	}
}

func TestRefreshAdoptedTargetsNoOpWhenEmpty(t *testing.T) {
	l := &Loop{
		runtimeDir: t.TempDir(),
		logger:     slog.New(slog.NewTextHandler(os.Stderr, nil)),
		cooks: cookTracker{
			adoptedTargets:  map[string]string{},
			adoptedSessions: []string{},
		},
	}

	l.refreshAdoptedTargets()

	if len(l.cooks.adoptedTargets) != 0 {
		t.Fatalf("adoptedTargets = %d, want 0", len(l.cooks.adoptedTargets))
	}
}

func TestRefreshAdoptedTargetsMissingProcessJSONPrunes(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "cook-no-process"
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

	l := &Loop{
		projectDir: projectDir,
		runtimeDir: runtimeDir,
		logger:     slog.New(slog.NewTextHandler(os.Stderr, nil)),
		cooks: cookTracker{
			adoptedTargets:  map[string]string{"order-x": sessionID},
			adoptedSessions: []string{sessionID},
		},
	}

	l.refreshAdoptedTargets()

	// Missing process.json means SessionPIDAlive returns false — session is pruned.
	if len(l.cooks.adoptedTargets) != 0 {
		t.Fatalf("adoptedTargets = %d, want 0 (missing process.json)", len(l.cooks.adoptedTargets))
	}
}

func writeProcessJSONAt(t *testing.T, sessionDir string, pid int, startedAt time.Time) {
	t.Helper()
	meta, _ := json.Marshal(map[string]any{
		"pid":        pid,
		"session_id": filepath.Base(sessionDir),
		"started_at": startedAt.UTC().Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), meta, 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}
}
