package filex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicCreatesParentAndFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "a", "b", "payload.json")
	if err := WriteFileAtomic(path, []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("write atomic file: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != `{"ok":true}` {
		t.Fatalf("file contents mismatch: got %q", string(got))
	}
}

func TestWriteFileAtomicReplacesExistingContents(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "orders.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	if err := WriteFileAtomic(path, []byte("new")); err != nil {
		t.Fatalf("rewrite file: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read rewritten file: %v", err)
	}
	if string(got) != "new" {
		t.Fatalf("file contents mismatch: got %q", string(got))
	}
}

func TestWriteFileAtomicSkipsRewriteWhenContentsUnchanged(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	if err := WriteFileAtomic(path, []byte("same")); err != nil {
		t.Fatalf("first write: %v", err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat first write: %v", err)
	}
	if err := WriteFileAtomic(path, []byte("same")); err != nil {
		t.Fatalf("second write: %v", err)
	}
	second, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat second write: %v", err)
	}
	if !os.SameFile(first, second) || !first.ModTime().Equal(second.ModTime()) {
		t.Fatalf("identical content was rewritten")
	}
	if err := WriteFileAtomic(path, []byte("different")); err != nil {
		t.Fatalf("changed write: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "different" {
		t.Fatalf("changed content not written: %q err=%v", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temp files left behind: %v err=%v", entries, err)
	}
}
