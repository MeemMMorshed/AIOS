package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
	agentruntime "github.com/MeemMMorshed/AIOS/internal/runtime"
)

type demoRun struct {
	AgentID       string        `json:"agent_id"`
	RunID         string        `json:"run_id"`
	State         process.State `json:"state"`
	Steps         uint64        `json:"steps"`
	HistoryEvents uint64        `json:"history_events"`
}

type demoReport struct {
	Mode    string    `json:"mode"`
	Workers int       `json:"workers"`
	Runs    []demoRun `json:"runs"`
}

func demo(ctx context.Context, cfg config.Config, count int, steps uint64, delay time.Duration) (report demoReport, err error) {
	mock, err := agentruntime.NewMock(steps, delay)
	if err != nil {
		return report, err
	}
	r, err := agentruntime.New(cfg, mock)
	if err != nil {
		return report, err
	}
	defer func() {
		// Shutdown gets its own grace period even after Ctrl-C cancels the demo.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		err = errors.Join(err, r.Shutdown(shutdownCtx))
	}()
	report.Mode, report.Workers = "mock", cfg.Workers
	ids := make([]string, 0, count)
	waitIndex := 0
	for i := range count {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		a, err := r.Register(process.Spec{Name: fmt.Sprintf("mock-%d", i+1), Type: "mock", TokenBudget: cfg.TokenBudget})
		if err != nil {
			return report, err
		}
		for {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			_, err = r.Start(a.RunID)
			if !errors.Is(err, agentruntime.ErrQueueFull) {
				break
			}
			// Exercise explicit backpressure without spinning or adding submitter
			// goroutines. Previously accepted work must complete before retrying.
			if _, err := r.Wait(ctx, ids[waitIndex]); err != nil {
				return report, err
			}
			waitIndex++
		}
		if err != nil {
			return report, err
		}
		ids = append(ids, a.RunID)
	}
	for _, id := range ids {
		a, err := r.Wait(ctx, id)
		if err != nil {
			return report, err
		}
		if a.State != process.Completed {
			return report, fmt.Errorf("mock run %s ended as %s", id, a.State)
		}
		report.Runs = append(report.Runs, demoRun{a.AgentID, a.RunID, a.State, a.Step, a.Version})
	}
	return report, nil
}
