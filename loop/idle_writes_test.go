package loop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	loopruntime "github.com/poteto/noodle/runtime"
)

type fileStamp struct {
	exists bool
	mtime  time.Time
	data   []byte
}

func stampFiles(t *testing.T, dir string, names []string) map[string]fileStamp {
	t.Helper()
	out := make(map[string]fileStamp, len(names))
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			out[name] = fileStamp{}
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		out[name] = fileStamp{exists: true, mtime: info.ModTime(), data: data}
	}
	return out
}

func newIdleTestLoop(t *testing.T) (*Loop, string) {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "control.ndjson"), nil, 0o644); err != nil {
		t.Fatalf("seed control: %v", err)
	}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	return l, runtimeDir
}

var idleWatchedFiles = []string{"state.json", "orders.json", "pending-review.json", "tickets.json", "control.ndjson"}

func TestIdleCyclesDoNotRewriteStateFiles(t *testing.T) {
	l, runtimeDir := newIdleTestLoop(t)
	seed := OrdersFile{Orders: []Order{{
		ID: "idle-1", Title: "idle", Status: OrderStatusFailed,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "claude-opus-4-6", Status: StageStatusFailed}},
	}}}
	if err := writeOrdersAtomic(filepath.Join(runtimeDir, "orders.json"), seed); err != nil {
		t.Fatalf("seed orders: %v", err)
	}
	if err := l.loadOrdersState(); err != nil {
		t.Fatalf("load orders: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := l.Cycle(context.Background()); err != nil {
			t.Fatalf("warmup cycle: %v", err)
		}
		if err := l.flushState(); err != nil {
			t.Fatalf("warmup flush: %v", err)
		}
	}
	time.Sleep(20 * time.Millisecond)
	before := stampFiles(t, runtimeDir, idleWatchedFiles)
	if !before["state.json"].exists {
		t.Fatalf("state.json was never written; test does not exercise the state marker")
	}
	for i := 0; i < 5; i++ {
		if err := l.Cycle(context.Background()); err != nil {
			t.Fatalf("idle cycle: %v", err)
		}
		if err := l.flushState(); err != nil {
			t.Fatalf("idle flush: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	after := stampFiles(t, runtimeDir, idleWatchedFiles)
	for _, name := range idleWatchedFiles {
		if before[name].exists != after[name].exists || !before[name].mtime.Equal(after[name].mtime) || !bytes.Equal(before[name].data, after[name].data) {
			t.Errorf("%s was rewritten during idle cycles (mtime %v -> %v)", name, before[name].mtime, after[name].mtime)
		}
	}
}

func TestRealChangeStillWritesStateFiles(t *testing.T) {
	l, runtimeDir := newIdleTestLoop(t)
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle: %v", err)
	}
	before := stampFiles(t, runtimeDir, []string{"pending-review.json"})
	l.cooks.pendingReview["42"] = &pendingReviewCook{
		cookIdentity: cookIdentity{orderID: "42", stage: Stage{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "claude-opus-4-6"}},
		worktreeName: "42-0-execute",
		sessionID:    "sess-42",
	}
	time.Sleep(20 * time.Millisecond)
	if err := l.writePendingReview(); err != nil {
		t.Fatalf("write pending review: %v", err)
	}
	after := stampFiles(t, runtimeDir, []string{"pending-review.json"})
	if bytes.Equal(before["pending-review.json"].data, after["pending-review.json"].data) || !after["pending-review.json"].mtime.After(before["pending-review.json"].mtime) {
		t.Fatalf("pending-review.json was not rewritten after a real change")
	}
}

func TestEmptyControlFileIsNotAckedOrTruncated(t *testing.T) {
	l, runtimeDir := newIdleTestLoop(t)
	controlPath := filepath.Join(runtimeDir, "control.ndjson")
	ackPath := filepath.Join(runtimeDir, "control-ack.ndjson")
	before := stampFiles(t, runtimeDir, []string{"control.ndjson"})
	time.Sleep(20 * time.Millisecond)
	if err := l.processControlCommands(); err != nil {
		t.Fatalf("process empty control: %v", err)
	}
	after := stampFiles(t, runtimeDir, []string{"control.ndjson"})
	if !before["control.ndjson"].mtime.Equal(after["control.ndjson"].mtime) {
		t.Fatalf("empty control file was truncated/rewritten")
	}
	if _, err := os.Stat(ackPath); !os.IsNotExist(err) {
		t.Fatalf("empty control file produced an ack file (err=%v)", err)
	}

	if err := os.WriteFile(controlPath, []byte(`{"id":"t-pause-1","action":"pause"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write control command: %v", err)
	}
	if err := l.processControlCommands(); err != nil {
		t.Fatalf("process control: %v", err)
	}
	ack, err := os.ReadFile(ackPath)
	if err != nil || !bytes.Contains(ack, []byte("t-pause-1")) {
		t.Fatalf("nonempty control command was not acked: %q err=%v", ack, err)
	}
	if info, err := os.Stat(controlPath); err != nil || info.Size() != 0 {
		t.Fatalf("control file not truncated after processing (err=%v)", err)
	}
}
