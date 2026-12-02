package loop

import (
	"slices"
	"strings"
	"testing"

	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/internal/statusfile"
)

func TestRunModeControlsAutomaticScheduleCreation(t *testing.T) {
	for _, mode := range []state.RunMode{state.RunModeAuto, state.RunModeSupervised, state.RunModeManual} {
		t.Run(string(mode), func(t *testing.T) {
			for _, trigger := range []string{"startup", "backlog", "changed-brief"} {
				t.Run(trigger, func(t *testing.T) {
					var orders OrdersFile
					var wantSkills []string
					if trigger == "changed-brief" {
						orders.Orders = []Order{testOrder("1", "execute", "execute", "claude", "test-model")}
						wantSkills = append(wantSkills, "execute")
					}
					if mode != state.RunModeManual {
						wantSkills = append(wantSkills, "schedule")
					}
					env := newIntegrationEnv(t, orders, func(options *integrationCfg) {
						options.cfg.Mode = string(mode)
					})
					brief := env.loop.deps.Mise.(*fakeMise)
					brief.changed = trigger == "changed-brief"
					if trigger == "startup" {
						brief.brief.Backlog = nil
						if err := env.loop.reconcile(t.Context()); err != nil {
							t.Fatal(err)
						}
					}
					if err := env.loop.Cycle(t.Context()); err != nil {
						t.Fatal(err)
					}
					var skills []string
					for _, call := range env.rt.calls {
						skills = append(skills, call.Skill)
					}
					if !slices.Equal(skills, wantSkills) {
						t.Errorf("dispatched skills = %v, want %v", skills, wantSkills)
					}
					if got := hasScheduleOrder(env.readOrders(t)); got != (mode != state.RunModeManual) {
						t.Errorf("persisted schedule order = %t in %s mode", got, mode)
					}
				})
			}
		})
	}
}

func TestManualModeReportsIdleUntilExplicitSchedulerSteer(t *testing.T) {
	env := newIntegrationEnv(t, OrdersFile{}, func(options *integrationCfg) {
		options.cfg.Mode = string(state.RunModeManual)
	})
	brief := env.loop.deps.Mise.(*fakeMise)
	brief.brief.Backlog = nil
	brief.changed = true
	if err := env.loop.Cycle(t.Context()); err != nil {
		t.Fatal(err)
	}
	status, err := statusfile.Read(env.loop.deps.StatusFile)
	if err != nil {
		t.Fatal(err)
	}
	if env.loop.state != StateIdle || status.LoopState != string(StateIdle) {
		t.Errorf("loop state = %q, persisted status = %q, want idle", env.loop.state, status.LoopState)
	}
	if len(env.rt.calls) != 0 || hasScheduleOrder(env.readOrders(t)) {
		t.Fatal("empty manual cycle created scheduler work")
	}

	brief.changed = false
	ack := env.loop.applyControlCommand(ControlCommand{
		Action: "steer", Target: "schedule", Prompt: "Prioritize the migration",
	})
	if ack.Status != "ok" {
		t.Fatalf("steer acknowledgement = %+v", ack)
	}
	if err := env.loop.Cycle(t.Context()); err != nil {
		t.Fatal(err)
	}
	status, err = statusfile.Read(env.loop.deps.StatusFile)
	if err != nil {
		t.Fatal(err)
	}
	if env.loop.state != StateRunning || status.LoopState != string(StateRunning) {
		t.Errorf("loop state after steer = %q, persisted status = %q, want running", env.loop.state, status.LoopState)
	}
	calls := env.rt.calls
	if len(calls) != 1 || calls[0].Skill != "schedule" {
		t.Fatalf("dispatch calls = %+v, want one scheduler", calls)
	}
	if !strings.Contains(calls[0].Prompt, "Prioritize the migration") {
		t.Fatal("scheduler prompt lost the explicit instruction")
	}
}
