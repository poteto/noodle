package worktree

import (
	"path/filepath"
	"testing"
)

func TestCreatePreservesExistingWorktreeIgnore(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	writeFile(t, filepath.Join(dir, ".gitignore"), ".worktrees/\n")
	runGitIn(t, dir, "add", ".gitignore")
	runGitIn(t, dir, "commit", "-m", "Ignore worktree directory")

	app := &App{Root: dir}
	if err := app.Create("test-ignored"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if status := gitOutputIn(t, dir, "status", "--porcelain"); status != "" {
		t.Fatalf("root checkout changed after Create: %s", status)
	}
}
