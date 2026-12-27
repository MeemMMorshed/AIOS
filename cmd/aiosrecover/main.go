// aiosrecover runs a deterministic counter through the durable worker pool.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
)

type checkpoint struct {
	Value  int `json:"value"`
	Target int `json:"target"`
}

func program(delay time.Duration) runtime.DurableProgram {
	validate := func(b json.RawMessage) error {
		var c checkpoint
		if json.Unmarshal(b, &c) != nil || c.Target < 1 || c.Target > 1000 || c.Value < 0 || c.Value > c.Target {
			return recovery.ErrInvalid
		}
		return nil
	}
	return runtime.DurableProgram{Name: "durable-counter", Version: "1", ValidateCheckpoint: validate,
		Prepare: func(r recovery.Run) (recovery.Intent, error) {
			return recovery.Intent{Name: "increment", Input: r.Checkpoint, Pure: true}, nil
		},
		Execute: func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return recovery.Outcome{}, ctx.Err()
			case <-timer.C:
			}
			var c checkpoint
			if err := json.Unmarshal(op.Input, &c); err != nil {
				return recovery.Outcome{}, err
			}
			c.Value++
			next := process.Ready
			if c.Value == c.Target {
				next = process.Completed
			}
			b, _ := json.Marshal(c)
			return recovery.Outcome{Checkpoint: b, Result: b, Next: next, UsageKnown: true}, nil
		},
	}
}

func main() {
	create := flag.Int("create-steps", 0, "create and start a durable counter with 1..1000 steps; prints its run ID")
	status := flag.String("status", "", "print a durable run snapshot")
	work := flag.Bool("work", false, "process durable counter runs until interrupted")
	until := flag.String("until", "", "with --work, exit when this run finishes or needs reconciliation")
	delay := flag.Duration("step-delay", 20*time.Millisecond, "counter delay for observing restart and recovery")
	flag.Parse()
	modes := 0
	if *create != 0 {
		modes++
	}
	if *status != "" {
		modes++
	}
	if *work {
		modes++
	}
	if modes == 0 {
		flag.Usage()
		return
	}
	if modes != 1 || (*until != "" && !*work) || *delay < 0 || *delay > 10*time.Second {
		fmt.Fprintln(os.Stderr, "choose one mode and a step delay between 0 and 10s")
		os.Exit(2)
	}
	if dsn, err := config.Secret("AIOS_RECOVERY_DSN"); err != nil || dsn == "" {
		fmt.Fprintln(os.Stderr, "set AIOS_RECOVERY_DSN or AIOS_RECOVERY_DSN_FILE to the PostgreSQL connection string")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *create, *status, *work, *until, *delay); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "durable operation failed; inspect database configuration and run journal")
		os.Exit(1)
	}
}

func run(ctx context.Context, steps int, status string, work bool, until string, delay time.Duration) error {
	dsn, err := config.Secret("AIOS_RECOVERY_DSN")
	if err != nil || dsn == "" {
		return errors.New("AIOS_RECOVERY_DSN required")
	}
	dbctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	store, err := recovery.Open(dbctx, dsn)
	cancel()
	if err != nil {
		return err
	}
	defer store.Close()
	dbctx, cancel = context.WithTimeout(ctx, 5*time.Second)
	err = store.Migrate(dbctx)
	cancel()
	if err != nil {
		return err
	}
	if steps != 0 {
		if steps < 1 || steps > 1000 {
			return recovery.ErrInvalid
		}
		initial, _ := json.Marshal(checkpoint{Target: steps})
		dbctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		r, err := store.Create(dbctx, recovery.Spec{Name: "counter", Program: "durable-counter", CodeVersion: "1", Checkpoint: initial, CallBudget: int64(steps) * 2})
		if err != nil {
			return err
		}
		if err = store.Control(dbctx, r.ID, "start"); err != nil {
			return err
		}
		fmt.Println(r.ID)
		return nil
	}
	if status != "" {
		dbctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		r, err := store.Get(dbctx, status)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(r)
	}
	if !work {
		return recovery.ErrInvalid
	}
	cfg := runtime.DurableConfig{Owner: fmt.Sprintf("counter-%d-%d", os.Getpid(), time.Now().UnixNano()), Workers: 2, PollInterval: 50 * time.Millisecond, LeaseTTL: 3 * time.Second, StepTimeout: 15 * time.Second, DBTimeout: time.Second}
	r, err := runtime.NewDurable(store, cfg, []runtime.DurableProgram{program(delay)})
	if err != nil {
		return err
	}
	if until != "" {
		var result recovery.Run
		result, err = r.Wait(ctx, until)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(result)
		}
	} else {
		<-ctx.Done()
	}
	shutdown, finish := context.WithTimeout(context.Background(), 5*time.Second)
	defer finish()
	shutdownErr := r.Shutdown(shutdown)
	if err != nil {
		return err
	}
	return shutdownErr
}
