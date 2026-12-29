package procx

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseLinuxProcessStartTime(t *testing.T) {
	procStat := "cpu  100 0 100 1000 0 0 0 0 0 0\nbtime 1700000000\nprocesses 500\n"
	// Field 1=pid, 2=(comm), 3=state('S'), ..., 22=starttime(250 ticks = 2.5s).
	pidStat := "1234 (claude) S 1000 1234 1234 0 -1 4194304 100 0 0 0 10 5 0 0 20 0 1 0 250 1048576 256 18446744073709551615 0 0 0 0 0 0 0 0 0 0 0 0 17 0 0 0 0 0 0\n"

	got, err := parseLinuxProcessStartTime(procStat, pidStat)
	if err != nil {
		t.Fatalf("parseLinuxProcessStartTime: %v", err)
	}
	want := time.Unix(1700000002, 500_000_000).UTC()
	if !got.Equal(want) {
		t.Fatalf("start time = %v, want %v", got, want)
	}
}

func TestParseLinuxProcessStartTimeWithParensAndNewlineInComm(t *testing.T) {
	procStat := "btime 1700000000\n"
	pidStat := "42 (node (worker)\nthread ) S 1 42 42 0 -1 4194304 10 0 0 0 5 2 0 0 20 0 4 0 12345 1000 100 0\n"

	got, err := parseLinuxProcessStartTime(procStat, pidStat)
	if err != nil {
		t.Fatalf("parseLinuxProcessStartTime: %v", err)
	}
	want := time.Unix(1700000123, 450_000_000).UTC()
	if !got.Equal(want) {
		t.Fatalf("start time = %v, want %v", got, want)
	}
}

func TestParseLinuxProcessStartTimeErrors(t *testing.T) {
	if _, err := parseLinuxProcessStartTime("cpu 1 2 3\n", "1 (init) S 0 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 10 0"); err == nil {
		t.Fatal("expected error when btime is missing")
	}
	if _, err := parseLinuxProcessStartTime("btime 1700000000\n", "1 init S 0 1 1"); err == nil {
		t.Fatal("expected error when comm parens are missing")
	}
	if _, err := parseLinuxProcessStartTime("btime 1700000000\n", "1 (init) S 0 1 1"); err == nil {
		t.Fatal("expected error when stat has too few fields")
	}
}

func TestReadProcessMeta(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process.json")
	payload := `{"pid":4321,"session_id":"sess-1","started_at":"2026-12-10T08:30:00Z"}`
	if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
		t.Fatalf("write process.json: %v", err)
	}

	meta, err := ReadProcessMeta(path)
	if err != nil {
		t.Fatalf("ReadProcessMeta: %v", err)
	}
	if meta.PID != 4321 {
		t.Fatalf("PID = %d, want 4321", meta.PID)
	}
	if meta.SessionID != "sess-1" {
		t.Fatalf("SessionID = %q, want %q", meta.SessionID, "sess-1")
	}
	wantStart := time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC)
	if !meta.StartedAt.Equal(wantStart) {
		t.Fatalf("StartedAt = %v, want %v", meta.StartedAt, wantStart)
	}
}
