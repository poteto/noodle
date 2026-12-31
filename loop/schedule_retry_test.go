package loop

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/mise"
)

func TestScheduleWithoutProposalDefersChanges(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		t.Run(status, func(t *testing.T) {
			logger, _ := newTestLogger()
			tc := newTestLoop(t, logger)
			l := tc.loop
			t.Cleanup(l.Shutdown)
			now := time.Now()
			l.deps.Now = func() time.Time { return now }
			if err := writeOrdersAtomic(tc.ordersPath, bootstrapScheduleOrder(l.config)); err != nil {
				t.Fatal(err)
			}
			if err := l.Cycle(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(tc.runtime.sessions) != 1 {
				t.Fatal("scheduler did not start")
			}
			tc.runtime.sessions[0].complete(status)
			if err := l.Cycle(context.Background()); err != nil {
				t.Fatal(err)
			}

			orders := OrdersFile{Orders: []Order{testOrder("task", "execute", "execute", "codex", "test")}}
			now = now.Add(29 * time.Second)
			for i := 0; i < 2; i++ {
				if _, err := l.ensureScheduleIfNeeded(mise.Brief{}, &orders, true); err != nil {
					t.Fatal(err)
				}
				if hasScheduleOrder(orders) {
					t.Fatal("status change triggered an immediate retry")
				}
			}
			now = now.Add(time.Second)
			if _, err := l.ensureScheduleIfNeeded(mise.Brief{}, &orders, false); err != nil {
				t.Fatal(err)
			}
			if !hasScheduleOrder(orders) || len(orders.Orders) != 2 {
				t.Fatal("expected one deferred schedule order")
			}
		})
	}
}

func TestScheduleRetryDistinguishesMissingAndEmptyProposals(t *testing.T) {
	for _, result := range []string{"missing", "written", "promoted"} {
		t.Run(result, func(t *testing.T) {
			logger, _ := newTestLogger()
			l := newTestLoop(t, logger).loop
			t.Cleanup(l.Shutdown)
			order := scheduleOrder(l.config, "")
			if err := writeOrdersAtomic(l.deps.OrdersFile, OrdersFile{Orders: []Order{order}}); err != nil {
				t.Fatal(err)
			}
			if err := l.loadOrdersState(); err != nil {
				t.Fatal(err)
			}
			if result == "written" {
				if err := os.WriteFile(l.deps.OrdersNextFile, []byte("{\"orders\":[]}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			l.schedulePromoted = result == "promoted"
			cook := &cookHandle{
				cookIdentity: cookIdentity{orderID: order.ID},
				session:      &adoptedSession{id: "schedule", status: "completed"},
			}
			if err := l.handleScheduleCompletion(cook); err != nil {
				t.Fatal(err)
			}
			brief := mise.Brief{Backlog: []adapter.BacklogItem{{ID: "task", Status: "open"}}}
			var orders OrdersFile
			idle, err := l.bootstrapScheduleIfEmpty(brief, &orders)
			if err != nil {
				t.Fatal(err)
			}
			if idle != (result == "missing") {
				t.Fatalf("unexpected bootstrap delay for %s proposal", result)
			}
		})
	}
}
