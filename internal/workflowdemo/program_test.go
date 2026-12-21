package workflowdemo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
)

func fixture(t *testing.T) (*recovery.Store, string, recovery.Run) {
	t.Helper()
	dsn := os.Getenv("AIOS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AIOS_TEST_POSTGRES_DSN required")
	}
	ctx := context.Background()
	s, err := recovery.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	prefix := fmt.Sprintf("wf-%d", time.Now().UnixNano())
	spec, policy, err := Spec(prefix, []int{2, 3, 4})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureWorkflow(ctx, r.ID, policy); err != nil {
		t.Fatal(err)
	}
	if err = s.Control(ctx, r.ID, "start"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer s.Close()
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer db.Close()
		for _, table := range []string{"aios_durable_events", "aios_operations"} {
			if _, err = db.Exec("DELETE FROM "+table+" WHERE run_id IN (SELECT id FROM aios_durable_runs WHERE id=$1 OR document->>'RootID'=$1)", r.ID); err != nil {
				t.Error(err)
			}
		}
		if _, err = db.Exec("DELETE FROM aios_durable_runs WHERE id=$1 OR document->>'RootID'=$1", r.ID); err != nil {
			t.Error(err)
		}
	})
	return s, prefix, r
}
func config() runtime.DurableConfig {
	return runtime.DurableConfig{Owner: "workflow-worker", Workers: 1, PollInterval: 10 * time.Millisecond, LeaseTTL: time.Second, StepTimeout: 5 * time.Second, DBTimeout: 250 * time.Millisecond}
}
func pool(t *testing.T, s *recovery.Store, prefix string) *runtime.DurableRuntime {
	t.Helper()
	r, err := runtime.NewDurable(s, config(), Programs(s, prefix))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return r
}
func verify(t *testing.T, s *recovery.Store, r *runtime.DurableRuntime, root recovery.Run) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	finished, err := r.Wait(ctx, root.ID)
	if err != nil || finished.State != process.Completed {
		t.Fatal(finished, err, r.Stats())
	}
	var c checkpoint
	if json.Unmarshal(finished.Checkpoint, &c) != nil || c.Sum != 29 || len(c.Seen) != 3 {
		t.Fatal(string(finished.Checkpoint))
	}
	report, err := s.WorkflowStatus(ctx, root.ID)
	if err != nil || report.Descendants != 3 || report.Outstanding != 0 || report.Messages != 3 || len(report.Members) != 4 || report.Root.ReservedCalls != 0 {
		t.Fatal(report, err)
	}
	for _, m := range report.Members {
		if m.State != process.Completed {
			t.Fatal(m)
		}
	}
	db, err := sql.Open("pgx", os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var acked int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM aios_messages WHERE recipient=$1 AND state='acknowledged'`, root.ID).Scan(&acked); err != nil || acked != 3 {
		t.Fatal(acked, err)
	}
	if err = r.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSingleWorkerCollaboration(t *testing.T) {
	s, prefix, root := fixture(t)
	r := pool(t, s, prefix)
	verify(t, s, r, root)
}

func TestProgramCapabilityBoundary(t *testing.T) {
	s, prefix, _ := fixture(t)
	programs := Programs(s, prefix)
	r, err := runtime.NewDurable(s, config(), programs)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Shutdown(context.Background())
	programs[1].RequiredCapabilities[0] = "changed-after-registration"
	_, err = r.Register(context.Background(), recovery.Spec{Name: "forged", Program: prefix + "-square", CodeVersion: "1", Checkpoint: json.RawMessage(`{"value":2}`), CallBudget: 1})
	if !errors.Is(err, recovery.ErrDenied) {
		t.Fatal(err)
	}
}

func manual(ctx context.Context, s *recovery.Store, p runtime.DurableProgram, crash bool) error {
	r, err := s.Claim(ctx, p.Name, p.Version, "crash-worker", time.Second)
	if err != nil {
		return err
	}
	var in recovery.Intent
	if p.PrepareContext != nil {
		in, err = p.PrepareContext(ctx, r)
	} else {
		in, err = p.Prepare(r)
	}
	if err != nil {
		return err
	}
	if _, err = s.Plan(ctx, r.Lease(), in); err != nil {
		return err
	}
	op, err := s.Dispatch(ctx, r.Lease())
	if err != nil {
		return err
	}
	out, err := p.Execute(ctx, r, op)
	if err != nil {
		return err
	}
	if crash {
		os.Exit(73)
	}
	return s.Complete(ctx, r.Lease(), out)
}

func TestWorkflowCrashChild(t *testing.T) {
	stage := os.Getenv("AIOS_WORKFLOW_CRASH_CHILD")
	if stage == "" {
		t.Skip("subprocess helper")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := recovery.Open(ctx, os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	prefix := os.Getenv("AIOS_WORKFLOW_PREFIX")
	programs := Programs(s, prefix)
	if err = manual(ctx, s, programs[0], stage == "before_spawn_commit"); err != nil {
		t.Fatal(err)
	}
	if stage == "after_spawn_commit" {
		os.Exit(73)
	}
	for i := 0; i < 3; i++ {
		if err = manual(ctx, s, programs[1], false); err != nil {
			t.Fatal(err)
		}
	}
	if stage == "before_delivery" {
		os.Exit(73)
	}
	if _, err = s.DeliverFor(ctx, prefix+"-sum", "1", 10); err != nil {
		t.Fatal(err)
	}
	if stage == "after_delivery" {
		os.Exit(73)
	}
	if err = manual(ctx, s, programs[0], stage == "before_ack_commit"); err != nil {
		t.Fatal(err)
	}
	os.Exit(73)
}

func TestWorkflowCrashTransactions(t *testing.T) {
	for _, stage := range []string{"before_spawn_commit", "after_spawn_commit", "before_delivery", "after_delivery", "before_ack_commit", "after_ack_commit"} {
		t.Run(stage, func(t *testing.T) {
			s, prefix, root := fixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			child := exec.CommandContext(ctx, binary, "-test.run=^TestWorkflowCrashChild$")
			child.Env = append(os.Environ(), "AIOS_WORKFLOW_CRASH_CHILD="+stage, "AIOS_WORKFLOW_PREFIX="+prefix)
			out, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("crash helper: %v\n%s", err, out)
			}
			started := time.Now()
			r := pool(t, s, prefix)
			verify(t, s, r, root)
			report, err := s.WorkflowStatus(ctx, root.ID)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("boundary=%s descendants=%d messages=%d outstanding=%d sum=29 recovery_ms=%d", stage, report.Descendants, report.Messages, report.Outstanding, time.Since(started).Milliseconds())
		})
	}
}

func TestDemoValidation(t *testing.T) {
	for _, values := range [][]int{nil, {1001}, {1, 2, 3, 4, 5, 6, 7, 8, 9}} {
		if _, _, err := Spec("demo", values); err == nil {
			t.Fatal(values)
		}
	}
	if validate(json.RawMessage(`{"stage":"collect","values":[2],"seen":["part-0"],"sum":5}`)) == nil {
		t.Fatal("accepted inconsistent checkpoint")
	}
}
