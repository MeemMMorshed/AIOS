package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
)

// The child exits without defers or Shutdown. This covers a real process-loss
// boundary, including external success in a separate committed transaction.
func TestDurableCrashChild(t *testing.T) {
	stage := os.Getenv("AIOS_RECOVERY_CRASH_CHILD")
	if stage == "" {
		t.Skip("subprocess helper")
	}
	name := os.Getenv("AIOS_RECOVERY_CRASH_PROGRAM")
	id := os.Getenv("AIOS_RECOVERY_CRASH_RUN")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := recovery.Open(ctx, os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := counterProgram(name)
	if stage == "before_dispatch" || stage == "after_dispatch" {
		r, err := s.Claim(ctx, name, "1", "crashed-worker", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		i := recovery.Intent{Name: "operation", Input: json.RawMessage(`0`), Pure: stage == "before_dispatch"}
		if !i.Pure {
			i.TokenBound = 4
			i.CostBound = 2
		}
		if _, err = s.Plan(ctx, r.Lease(), i); err != nil {
			t.Fatal(err)
		}
		if stage == "after_dispatch" {
			if _, err = s.Dispatch(ctx, r.Lease()); err != nil {
				t.Fatal(err)
			}
		}
		os.Exit(73)
	}
	if stage == "before_intent" {
		p.Prepare = func(recovery.Run) (recovery.Intent, error) { os.Exit(73); return recovery.Intent{}, nil }
	}
	if stage == "after_external" {
		p.Prepare = func(r recovery.Run) (recovery.Intent, error) {
			return recovery.Intent{Name: "external", Input: r.Checkpoint, TokenBound: 4, CostBound: 2}, nil
		}
		p.Execute = func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
			db, err := sql.Open("pgx", os.Getenv("AIOS_TEST_POSTGRES_DSN"))
			if err != nil {
				t.Fatal(err)
			}
			// This table is a stand-in for a remote service: it commits independently
			// of the journal, and deliberately has no deduplication constraint.
			if _, err = db.ExecContext(ctx, "INSERT INTO aios_recovery_test_effects(run_id) VALUES($1)", r.ID); err != nil {
				t.Fatal(err)
			}
			os.Exit(73)
			return recovery.Outcome{}, nil
		}
	}
	if stage == "before_commit" {
		execute := p.Execute
		p.Execute = func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
			out, err := execute(ctx, r, op)
			if err != nil {
				return out, err
			}
			os.Exit(73)
			return out, nil
		}
	}
	r, err := NewDurable(s, durableConfig("crashed-worker"), []DurableProgram{p})
	if err != nil {
		t.Fatal(err)
	}
	finished, err := r.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if stage != "after_commit" || finished.State != process.Completed {
		t.Fatal("unexpected normal completion")
	}
	os.Exit(73)
}

func TestDurableProcessCrashRecovery(t *testing.T) {
	for _, stage := range []string{"before_intent", "before_dispatch", "after_dispatch", "after_external", "before_commit", "after_commit"} {
		t.Run(stage, func(t *testing.T) {
			s, name := durableDB(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			db, err := sql.Open("pgx", os.Getenv("AIOS_TEST_POSTGRES_DSN"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS aios_recovery_test_effects(run_id text NOT NULL)"); err != nil {
				t.Fatal(err)
			}
			a, err := s.Create(ctx, recovery.Spec{Name: "crash-test", Program: name, CodeVersion: "1", Checkpoint: json.RawMessage(`0`), TokenBudget: 10, CostBudget: 10, CallBudget: 10})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Exec("DELETE FROM aios_recovery_test_effects WHERE run_id=$1", a.ID)
			if err = s.Control(ctx, a.ID, "start"); err != nil {
				t.Fatal(err)
			}
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			child := exec.CommandContext(ctx, binary, "-test.run=^TestDurableCrashChild$")
			child.Env = append(os.Environ(), "AIOS_RECOVERY_CRASH_CHILD="+stage, "AIOS_RECOVERY_CRASH_PROGRAM="+name, "AIOS_RECOVERY_CRASH_RUN="+a.ID)
			output, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("crash helper: %v\n%s", err, output)
			}
			p := counterProgram(name)
			var retries atomic.Int32
			external := stage == "after_dispatch" || stage == "after_external"
			if external {
				p.Execute = func(context.Context, recovery.Run, recovery.Operation) (recovery.Outcome, error) {
					retries.Add(1)
					return recovery.Outcome{}, errors.New("must not replay an external operation")
				}
			}
			recoveryStarted := time.Now()
			r := durablePool(t, s, durableConfig("replacement"), p)
			finished, err := r.Wait(ctx, a.ID)
			recoveryElapsed := time.Since(recoveryStarted)
			if external {
				if !errors.Is(err, recovery.ErrUncertain) || finished.State != process.Suspended || finished.Calls != 1 || finished.TokensCharged != 4 || retries.Load() != 0 {
					t.Fatal(finished, err, retries.Load())
				}
				var effects int
				if err = db.QueryRowContext(ctx, "SELECT count(*) FROM aios_recovery_test_effects WHERE run_id=$1", a.ID).Scan(&effects); err != nil {
					t.Fatal(err)
				}
				expected := 0
				if stage == "after_external" {
					expected = 1
				}
				if effects != expected {
					t.Fatalf("effects %d, expected %d", effects, expected)
				}
				op, err := s.Operation(ctx, a.ID, 0)
				if err != nil {
					t.Fatal(err)
				}
				next := process.Completed
				if stage == "after_dispatch" {
					next = process.Failed
				}
				out := recovery.Outcome{Checkpoint: json.RawMessage(`3`), Result: json.RawMessage(`{"verified":true}`), Next: next}
				if err = s.Resolve(ctx, a.ID, finished.Version, op.ID, "external-status-verified", out); err != nil {
					t.Fatal(err)
				}
				settled, err := r.Wait(ctx, a.ID)
				if err != nil || settled.State != next || settled.Calls != 1 || settled.TokensCharged != 4 {
					t.Fatal(settled, err)
				}
				t.Logf("boundary=%s effects=%d duplicate_effects=0 unknown_outcomes=1 lost_runs=0 recovery_elapsed_ms=%d", stage, effects, recoveryElapsed.Milliseconds())
			} else {
				expected := int64(3)
				if stage == "before_commit" {
					expected = 4
				}
				if err != nil || finished.State != process.Completed || finished.Step != 3 || finished.Calls != expected || string(finished.Checkpoint) != "3" || finished.AgentID != a.AgentID {
					t.Fatal(finished, err)
				}
				t.Logf("boundary=%s committed_steps=3 dispatch_attempts=%d lost_runs=0 recovery_elapsed_ms=%d", stage, finished.Calls, recoveryElapsed.Milliseconds())
			}
			if err = r.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}
