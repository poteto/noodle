package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/lockfile"
	"github.com/poteto/noodle/loop"
)

func TestPostControlDuringDrain(t *testing.T) {
	s, dir := testServer(t)
	// Simulate the loop after reading the queue, but before truncating it.
	lock, err := lockfile.TryLock(filepath.Join(dir, "control.lock"))
	if err != nil {
		t.Fatal(err)
	}
	queue := filepath.Join(dir, "control.ndjson")
	started := make(chan struct{})
	done := make(chan struct{})
	w := httptest.NewRecorder()
	go func() {
		defer close(done)
		req := httptest.NewRequest("POST", "/api/control", strings.NewReader(`{"id":"next","action":"pause"}`))
		close(started)
		s.httpServer.Handler.ServeHTTP(w, req)
	}()

	<-started
	select {
	case <-done:
		t.Error("control request returned while the queue was locked")
	case <-time.After(100 * time.Millisecond):
	}
	err = os.WriteFile(queue, nil, 0o644)
	if closeErr := lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("control request did not finish after drain")
	}
	if w.Code != http.StatusOK {
		t.Fatalf("control response = %d: %s", w.Code, w.Body)
	}
	data, err := os.ReadFile(queue)
	if err != nil {
		t.Fatal(err)
	}
	var cmd loop.ControlCommand
	if err := json.Unmarshal(data, &cmd); err != nil || cmd.ID != "next" {
		t.Fatalf("accepted command missing after concurrent drain: queue=%q", data)
	}
}

func TestPostControlLockError(t *testing.T) {
	s, dir := testServer(t)
	if err := os.Mkdir(filepath.Join(dir, "control.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/control", strings.NewReader(`{"action":"pause"}`))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code == http.StatusOK {
		t.Fatal("accepted command without opening control.lock")
	}
	if _, err := os.Stat(filepath.Join(dir, "control.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("unexpected queue after lock error: %v", err)
	}
}
