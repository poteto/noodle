package dispatcher

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestProcessHandleOutputAfterExit(t *testing.T) {
	const out, diag = "result\n", "diagnostic\n"
	if os.Getenv("NOODLE_TEST_SHORT_PROCESS") == "1" {
		_, _ = io.WriteString(os.Stdout, out)
		_, _ = io.WriteString(os.Stderr, diag)
		os.Exit(7)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessHandleOutputAfterExit$")
	cmd.Env = append(os.Environ(), "NOODLE_TEST_SHORT_PROCESS=1")
	h, err := StartProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stdout().Close()
	defer h.Stderr().Close()

	// Delay both readers deterministically. The writes fit in the OS pipes.
	select {
	case <-h.Done():
	case <-time.After(5 * time.Second):
		_ = h.ForceKill()
		t.Fatal("child did not exit before reads")
	}
	if code, exited := h.ExitCode(); !exited || code != 7 {
		t.Fatalf("ExitCode = (%d, %t), want (7, true)", code, exited)
	}
	if got, err := io.ReadAll(h.Stdout()); err != nil || string(got) != out {
		t.Errorf("stdout after exit = %q, %v, want %q", got, err, out)
	}
	if got, err := io.ReadAll(h.Stderr()); err != nil || string(got) != diag {
		t.Errorf("stderr after exit = %q, %v, want %q", got, err, diag)
	}
}

func TestProcessSessionDrainsAfterExit(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		// Model a descendant holding stdout open past the direct child's exit.
		r, w := io.Pipe()
		defer w.Close()
		h := &ProcessHandle{
			stdout: r, stderr: io.NopCloser(strings.NewReader("")), done: make(chan struct{}),
		}
		s := newProcessSession(processSessionConfig{
			id: "drain", process: h,
			canonicalPath: filepath.Join(dir, "canonical.ndjson"),
			stampedPath:   filepath.Join(dir, "raw.ndjson"),
		})
		s.start(context.Background())
		synctest.Wait()
		close(h.done)
		synctest.Wait()

		// A productive stream may outlive the idle timeout.
		for i := 0; i < 3; i++ {
			time.Sleep(3 * time.Second)
			if _, err := io.WriteString(w, "{}\n"); err != nil {
				t.Fatalf("stream closed while making progress: %v", err)
			}
			synctest.Wait()
		}
		select {
		case <-s.Done():
		case <-time.After(10 * time.Second):
			t.Fatal("open writer blocked session completion")
		}
		data, err := os.ReadFile(s.stampedPath)
		if err != nil || strings.Count(string(data), "\n") != 3 {
			t.Fatalf("stamped output = %q, %v, want three lines", data, err)
		}
	})
}

func TestProcessSessionCancelDuringDrain(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		out, outWriter := io.Pipe()
		defer outWriter.Close()
		diag, diagWriter := io.Pipe()
		defer diagWriter.Close()
		h := &ProcessHandle{stdout: out, stderr: diag, done: make(chan struct{})}
		s := newProcessSession(processSessionConfig{
			id: "cancel-drain", process: h,
			canonicalPath: filepath.Join(dir, "canonical.ndjson"),
			stampedPath:   filepath.Join(dir, "raw.ndjson"),
			stderrPath:    filepath.Join(dir, "stderr.log"),
		})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		s.start(ctx)
		close(h.done)
		synctest.Wait()
		cancel()
		synctest.Wait()

		// Inherited writers can keep both reads active without ever
		// finishing a line or reaching the idle timeout.
		for range 3 {
			time.Sleep(3 * time.Second)
			_, _ = io.WriteString(outWriter, "x")
			_, _ = io.WriteString(diagWriter, "y")
			synctest.Wait()
		}
		select {
		case <-s.Done():
			if s.Status() != "cancelled" {
				t.Errorf("status = %q, want cancelled", s.Status())
			}
		default:
			t.Error("cancelled session still waiting for stdout")
		}
		select {
		case _, ok := <-s.Events():
			if ok {
				t.Error("unexpected event after cancellation")
			}
		default:
			t.Error("cancelled session still draining output")
		}
	})
}
