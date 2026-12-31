package loop

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/poteto/noodle/mise"
)

func TestOrderRepositoryPromotion(t *testing.T) {
	const origin = "https://example.invalid/team/alpha.git"
	for _, tc := range []struct {
		name, remote, id string
		accept           bool
	}{
		{"different project", origin, "team/beta#55", false},
		{"different owner", "git@example.invalid:team/alpha.git", "other/alpha#55", false},
		{"matching SCP", "git@example.invalid:team/alpha.git", "TEAM/Alpha#55", true},
		{"matching SSH", "ssh://git@example.invalid:22/team/alpha.git", "team/alpha#55", true},
		{"matching HTTPS", origin, "team/alpha#55", true},
		{"no origin", "", "team/alpha#55", false},
		{"ambiguous origin", origin, "team/alpha#55", false},
		{"unknown origin format", "/tmp/team/alpha.git", "team/alpha#55", false},
		{"bare number", "", "55", true},
		{"local label", "", "local-build", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger, _ := newTestLogger()
			tcLoop := newTestLoop(t, logger)
			l := tcLoop.loop
			t.Cleanup(l.Shutdown)
			if tc.remote != "" {
				runGitInRepo(t, l.projectDir, "init", "-q")
				runGitInRepo(t, l.projectDir, "remote", "add", "origin", tc.remote)
				if tc.name == "ambiguous origin" {
					runGitInRepo(t, l.projectDir, "config", "--add", "remote.origin.url", "https://example.invalid/team/beta")
				}
			}
			existing := testOrder("existing", "execute", "execute", "codex", "test")
			if err := writeOrdersAtomic(tcLoop.ordersPath, OrdersFile{Orders: []Order{existing}}); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(tcLoop.ordersPath)
			if err != nil {
				t.Fatal(err)
			}
			proposal := fmt.Sprintf(`{"orders":[
				{"id":"local","stages":[{"do":"execute"}]},
				{"id":%q,"stages":[{"do":"execute"}]}
			]}`, tc.id)
			path := l.deps.OrdersNextFile
			if err := os.WriteFile(path, []byte(proposal), 0o600); err != nil {
				t.Fatal(err)
			}
			result, err := l.mergeOrdersNext()
			if tc.accept {
				if err != nil || !result.Promoted || len(result.Orders.Orders) != 3 || result.Orders.Orders[2].ID != tc.id {
					t.Fatalf("expected both new orders to be promoted, got %+v, %v", result, err)
				}
				return
			}
			if result.Promoted || !isOrdersNextRejectedError(err) {
				t.Fatalf("expected rejection before promotion, got promoted=%v, err=%v", result.Promoted, err)
			}
			if strings.Contains(err.Error(), "example.invalid") {
				t.Fatal("remote URL leaked into rejection")
			}
			if err := l.handlePromotionResult(result, err); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("rejected proposal still present")
			}
			if bad, err := os.ReadFile(path + ".bad"); err != nil || string(bad) != proposal {
				t.Fatalf("original handoff was not preserved: %v", err)
			}
			if after, err := os.ReadFile(tcLoop.ordersPath); err != nil || !bytes.Equal(before, after) {
				t.Fatalf("existing orders changed after rejection: %v", err)
			}
		})
	}
}

func TestForeignOrderCannotDisplaceLocalWork(t *testing.T) {
	logger, _ := newTestLogger()
	tc := newTestLoop(t, logger)
	l := tc.loop
	t.Cleanup(l.Shutdown)
	runGitInRepo(t, l.projectDir, "init", "-q")
	runGitInRepo(t, l.projectDir, "remote", "add", "origin", "https://example.invalid/team/alpha.git")
	foreign := testOrder("team/beta#55", "execute", "execute", "codex", "test")
	local := testOrder("local", "execute", "execute", "codex", "test")
	orders := OrdersFile{Orders: []Order{foreign, local}}
	if err := writeOrdersAtomic(tc.ordersPath, orders); err != nil {
		t.Fatal(err)
	}
	plan, err := l.planCycleSpawns(orders, mise.Brief{}, 1)
	if err != nil || len(plan) != 1 || plan[0].OrderID != local.ID {
		t.Fatalf("expected only local work, got %v, %v", plan, err)
	}
	if err := l.controlEnqueue(ControlCommand{OrderID: "other/alpha#42"}); err == nil {
		t.Fatal("foreign enqueue accepted")
	}
	candidate := dispatchCandidate{OrderID: foreign.ID, Stage: foreign.Stages[0]}
	if err := l.spawnCook(context.Background(), candidate, foreign, spawnOptions{}); err == nil {
		t.Fatal("foreign worker accepted")
	}
	if len(tc.worktree.created) > 0 || len(tc.runtime.sessions) > 0 {
		t.Fatal("foreign order created a worktree or session")
	}
	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: foreign.ID},
		session:      &adoptedSession{id: "test", status: "completed"},
		worktreeName: "foreign",
	}
	if err := l.mergeCookWorktree(context.Background(), cook); err == nil || len(tc.worktree.merged) > 0 {
		t.Fatal("foreign worktree merged")
	}
}
