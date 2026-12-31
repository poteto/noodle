package loop

import (
	"context"
	"testing"

	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/state"
)

func TestRestartRespectsMoreRestrictiveMode(t *testing.T) {
	for _, tc := range []struct {
		saved, configured, want string
	}{
		{"auto", "supervised", "supervised"},
		{"auto", "manual", "manual"},
		{"supervised", "manual", "manual"},
		{"manual", "supervised", "manual"},
		{"supervised", "auto", "supervised"},
		{"auto", "auto", "auto"},
	} {
		t.Run(tc.saved+"-to-"+tc.configured, func(t *testing.T) {
			logger, _ := newTestLogger()
			l := newTestLoop(t, logger, func(o *testLoopOpts) { o.mode = tc.saved }).loop
			t.Cleanup(l.Shutdown)
			if err := l.loadOrBootstrapCanonical(); err != nil {
				t.Fatal(err)
			}
			l.config.Mode = tc.configured
			if err := l.loadOrBootstrapCanonical(); err != nil {
				t.Fatal(err)
			}
			if got := string(l.canonical.Mode); got != tc.want {
				t.Fatalf("restored mode = %q, want %q", got, tc.want)
			}
			epoch := l.canonical.ModeEpoch
			if err := l.loadOrBootstrapCanonical(); err != nil {
				t.Fatal(err)
			}
			if l.canonical.ModeEpoch != epoch || string(l.canonical.Mode) != tc.want {
				t.Fatal("restoring the updated checkpoint changed mode again")
			}
		})
	}
}

func TestRecoveredMergeRespectsMode(t *testing.T) {
	for _, mode := range []string{"supervised", "manual", "auto"} {
		t.Run(mode, func(t *testing.T) {
			logger, _ := newTestLogger()
			tc := newTestLoop(t, logger, func(o *testLoopOpts) { o.mode = mode })
			l := tc.loop
			t.Cleanup(l.Shutdown)
			order := testOrder("task", "execute", "execute", "codex", "test")
			if err := writeOrdersAtomic(tc.ordersPath, OrdersFile{Orders: []Order{order}}); err != nil {
				t.Fatal(err)
			}
			if err := l.loadOrdersState(); err != nil {
				t.Fatal(err)
			}
			if err := l.loadOrBootstrapCanonical(); err != nil {
				t.Fatal(err)
			}
			cook := &cookHandle{
				cookIdentity: cookIdentity{orderID: order.ID},
				worktreeName: "task-0-execute",
				session:      &adoptedSession{id: "example", status: "completed"},
			}
			if err := l.emitEventChecked(ingest.EventStageCompleted, l.mergeLifecyclePayload(cook, true)); err != nil {
				t.Fatal(err)
			}
			stages, err := l.collectMergingStages()
			if err != nil || len(stages) != 1 {
				t.Fatalf("expected one interrupted merge, got %v, %v", stages, err)
			}
			stages[0].stage.Attempts = []state.AttemptNode{{SessionID: cook.session.ID()}}
			if err := l.requeueStaleMerge(stages[0]); err != nil {
				t.Fatal(err)
			}
			if err := l.drainMergeResults(context.Background()); err != nil {
				t.Fatal(err)
			}
			if mode != "auto" {
				review := l.cooks.pendingReview[order.ID]
				if review == nil || len(tc.worktree.merged) != 0 {
					t.Fatal("recovered merge bypassed review")
				}
				if review.worktreeName != cook.worktreeName || review.stage.Provider != "codex" || review.sessionID != cook.session.ID() {
					t.Fatal("lost session, worktree or stage details during recovery")
				}
				if l.canonical.Orders[order.ID].Stages[0].Status != state.StageReview {
					t.Fatal("recovered stage is still eligible for merge recovery")
				}
				if err := l.controlMerge(order.ID); err != nil {
					t.Fatal(err)
				}
			}
			if len(tc.worktree.merged) != 1 || tc.worktree.merged[0] != cook.worktreeName {
				t.Fatalf("expected one merge, got %v", tc.worktree.merged)
			}
		})
	}
}
