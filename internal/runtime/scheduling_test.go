package runtime

import (
	"context"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
)

func TestContinuationsYieldWithFullQueue(t *testing.T) {
	for _, name := range []string{"fcfs", "rr", "priority", "token"} {
		t.Run(name, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.Workers = 1
			cfg.QueueCapacity = 1
			cfg.SchedulingPolicy = name
			entered := make(chan string, 8)
			release := make(chan struct{})
			r := newRuntime(t, cfg, stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
				entered <- a.RunID
				if a.Step == 0 {
					select {
					case <-release:
					case <-ctx.Done():
						return process.Result{}, ctx.Err()
					}
					return process.Result{Next: process.Ready}, nil
				}
				return process.Result{Next: process.Completed}, nil
			}))
			a := registerRun(t, r, "mock")
			startRun(t, r, a.RunID)
			receive(t, entered)
			b := registerRun(t, r, "mock")
			startRun(t, r, b.RunID)
			close(release)
			if receive(t, entered) != b.RunID {
				t.Fatal("continuation bypassed queued peer")
			}
			if waitRun(t, r, a.RunID).Step != 2 || waitRun(t, r, b.RunID).Step != 2 {
				t.Fatal("lost continuation")
			}
		})
	}
}

func TestTokenCapacityAcrossWorkers(t *testing.T) {
	cfg := config.Defaults()
	cfg.Workers = 2
	cfg.SimulatedTokenCapacity = 10
	cfg.SchedulingPolicy = "token"
	entered := make(chan string, 2)
	r := newRuntime(t, cfg, stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		entered <- a.RunID
		<-ctx.Done()
		return process.Result{}, ctx.Err()
	}))
	a, err := r.Register(process.Spec{Name: "a", Type: "mock", EstimatedTokens: 8})
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Register(process.Spec{Name: "b", Type: "mock", EstimatedTokens: 8})
	if err != nil {
		t.Fatal(err)
	}
	startRun(t, r, a.RunID)
	receive(t, entered)
	startRun(t, r, b.RunID)
	c, err := r.Register(process.Spec{Name: "c", Type: "mock", EstimatedTokens: 2})
	if err != nil {
		t.Fatal(err)
	}
	startRun(t, r, c.RunID)
	if receive(t, entered) != c.RunID {
		t.Fatal("ineligible request bypassed capacity")
	}
	if stats := r.Stats(); stats.Active != 2 {
		t.Fatal("overcommitted tokens")
	}
	if _, err := r.Cancel(a.RunID); err != nil {
		t.Fatal(err)
	}
	if receive(t, entered) != b.RunID {
		t.Fatal("token capacity not released")
	}
	if _, err := r.Cancel(b.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Cancel(c.RunID); err != nil {
		t.Fatal(err)
	}
}
