package dispatcher

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestSpritesDispatchRejectsAntigravityBeforeSideEffects(t *testing.T) {
	spriteCreated := false
	d := &SpritesDispatcher{
		runtimeDir: t.TempDir(),
		spriteName: "test-sprite",
		newSprite: func(name string) spriteHandle {
			spriteCreated = true
			return nil
		},
	}

	req := DispatchRequest{
		Name:         "test",
		Prompt:       "do it",
		Provider:     "antigravity",
		Model:        "gemini-4-carbon-high",
		WorktreePath: "/worktree",
		Runtime:      "sprites",
	}
	if _, err := d.Dispatch(context.Background(), req); err == nil {
		t.Fatal("expected antigravity sprites dispatch to be rejected")
	} else if !strings.Contains(err.Error(), "not available on sprites runtime") {
		t.Fatalf("dispatch error = %q, want sprites runtime rejection", err)
	}

	if spriteCreated {
		t.Fatal("sprite created for a dispatch that must be rejected before remote side effects")
	}
	entries, err := os.ReadDir(d.runtimeDir)
	if err != nil {
		t.Fatalf("read runtime dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("runtime dir not empty after rejected dispatch: %v", entries)
	}
}
