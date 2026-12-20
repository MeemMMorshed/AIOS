package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
)

func durableDB(t *testing.T) (*recovery.Store, string) {
	t.Helper()
	dsn := os.Getenv("AIOS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AIOS_TEST_POSTGRES_DSN required")
	}
	s, err := recovery.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("runtime-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		defer s.Close()
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer db.Close()
		for _, table := range []string{"aios_durable_events", "aios_operations"} {
			if _, err = db.Exec("DELETE FROM "+table+" WHERE run_id IN (SELECT id FROM aios_durable_runs WHERE program=$1)", name); err != nil {
				t.Error(err)
			}
		}
		if _, err = db.Exec("DELETE FROM aios_durable_runs WHERE program=$1", name); err != nil {
			t.Error(err)
		}
	})
	return s, name
}
func durableConfig(owner string) DurableConfig {
	return DurableConfig{Owner: owner, Workers: 2, PollInterval: 10 * time.Millisecond, LeaseTTL: time.Second, StepTimeout: 3 * time.Second, DBTimeout: 250 * time.Millisecond}
}
func counterProgram(name string) DurableProgram {
	return DurableProgram{Name: name, Version: "1", ValidateCheckpoint: func(raw json.RawMessage) error {
		var n int
		if json.Unmarshal(raw, &n) != nil || n < 0 || n > 3 {
			return recovery.ErrInvalid
		}
		return nil
	}, Prepare: func(r recovery.Run) (recovery.Intent, error) {
		return recovery.Intent{Name: "increment", Input: r.Checkpoint, Pure: true}, nil
	}, Execute: func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
		var n int
		if err := json.Unmarshal(op.Input, &n); err != nil {
			return recovery.Outcome{}, err
		}
		n++
		next := process.Ready
		if n == 3 {
			next = process.Completed
		}
		raw, _ := json.Marshal(n)
		return recovery.Outcome{Checkpoint: raw, Result: raw, Next: next, UsageKnown: true}, nil
	}}
}
func durablePool(t *testing.T, s *recovery.Store, cfg DurableConfig, p DurableProgram) *DurableRuntime {
	t.Helper()
	r, err := NewDurable(s, cfg, []DurableProgram{p})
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
func durableRegister(t *testing.T, r *DurableRuntime, name string) recovery.Run {
	t.Helper()
	a, err := r.Register(context.Background(), recovery.Spec{Name: "test", Program: name, CodeVersion: "1", Checkpoint: json.RawMessage(`0`), TokenBudget: 10, CostBudget: 10, CallBudget: 10})
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func durableWait(t *testing.T, r *DurableRuntime, id string) (recovery.Run, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return r.Wait(ctx, id)
}

func TestDurablePoolRestoresIdentityAndCheckpoint(t *testing.T) {
	s, name := durableDB(t)
	p := counterProgram(name)
	entered := make(chan struct{})
	release := make(chan struct{})
	execute := p.Execute
	p.Execute = func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
		if r.Step == 0 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return recovery.Outcome{}, ctx.Err()
			}
		}
		return execute(ctx, r, op)
	}
	r := durablePool(t, s, durableConfig("first"), p)
	a := durableRegister(t, r, name)
	if err := r.Control(context.Background(), a.ID, "start"); err != nil {
		t.Fatal(err)
	}
	<-entered
	if err := r.Control(context.Background(), a.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		current, err := r.Status(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.State == process.Suspended {
			if current.Step != 1 || string(current.Checkpoint) != "1" {
				t.Fatal(current)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	if err := r.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	fresh, err := recovery.Open(ctx, os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	r2 := durablePool(t, fresh, durableConfig("second"), counterProgram(name))
	if err = r2.Control(ctx, a.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	finished, err := durableWait(t, r2, a.ID)
	if err != nil || finished.State != process.Completed || finished.AgentID != a.AgentID || finished.ID != a.ID || finished.Step != 3 || finished.Calls != 3 || string(finished.Checkpoint) != "3" {
		t.Fatal(finished, err)
	}
	if err = r2.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDurableExternalFailureRequiresResolution(t *testing.T) {
	s, name := durableDB(t)
	p := counterProgram(name)
	var calls atomic.Int32
	p.Prepare = func(r recovery.Run) (recovery.Intent, error) {
		return recovery.Intent{Name: "external", Input: r.Checkpoint, TokenBound: 4, CostBound: 2}, nil
	}
	p.Execute = func(context.Context, recovery.Run, recovery.Operation) (recovery.Outcome, error) {
		calls.Add(1)
		return recovery.Outcome{}, errors.New("ambiguous provider response with private data")
	}
	r := durablePool(t, s, durableConfig("host"), p)
	a := durableRegister(t, r, name)
	if err := r.Control(context.Background(), a.ID, "start"); err != nil {
		t.Fatal(err)
	}
	current, err := durableWait(t, r, a.ID)
	if !errors.Is(err, recovery.ErrUncertain) || current.State != process.Suspended || current.TokensCharged != 4 || calls.Load() != 1 {
		t.Fatal(current, err, calls.Load())
	}
	if err = r.Control(context.Background(), a.ID, "resume"); !errors.Is(err, recovery.ErrUncertain) {
		t.Fatal(err)
	}
	op, err := s.Operation(context.Background(), a.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := recovery.Outcome{Checkpoint: json.RawMessage(`3`), Result: json.RawMessage(`{"receipt":"ok"}`), Next: process.Completed, UsageKnown: true, Tokens: 2, Cost: 1}
	if err = s.Resolve(context.Background(), a.ID, current.Version, op.ID, "operator-verified-receipt", out); err != nil {
		t.Fatal(err)
	}
	current, err = durableWait(t, r, a.ID)
	if err != nil || current.State != process.Completed || current.TokensCharged != 2 || calls.Load() != 1 {
		t.Fatal(current, err)
	}
}

func TestDurableShutdownAndLeaseRenewal(t *testing.T) {
	s, name := durableDB(t)
	p := counterProgram(name)
	entered := make(chan struct{})
	var executions atomic.Int32
	p.Execute = func(ctx context.Context, _ recovery.Run, _ recovery.Operation) (recovery.Outcome, error) {
		if executions.Add(1) == 1 {
			close(entered)
		}
		<-ctx.Done()
		return recovery.Outcome{}, ctx.Err()
	}
	cfg := durableConfig("owner")
	cfg.LeaseTTL = time.Second
	cfg.DBTimeout = 250 * time.Millisecond
	r := durablePool(t, s, cfg, p)
	a := durableRegister(t, r, name)
	if err := r.Control(context.Background(), a.ID, "start"); err != nil {
		t.Fatal(err)
	}
	<-entered
	initial, err := s.Get(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		now, err := s.Get(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if now.LeaseUntil.After(initial.LeaseUntil.Add(150 * time.Millisecond)) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	if _, err = s.Claim(ctx, name, "1", "competitor", time.Second); !errors.Is(err, recovery.ErrNoWork) {
		t.Fatal(err)
	}
	stopctx, stop := context.WithCancel(context.Background())
	stop()
	if err = r.Shutdown(stopctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	current, err := s.Get(ctx, a.ID)
	if err != nil || current.State != process.Ready || current.Calls != 1 {
		t.Fatal(current, err)
	}
	r2 := durablePool(t, s, durableConfig("replacement"), counterProgram(name))
	finished, err := durableWait(t, r2, a.ID)
	if err != nil || finished.State != process.Completed || finished.Calls != 4 {
		t.Fatal(finished, err)
	}
}

func TestDurableRejectsMismatchedVersionAndOutage(t *testing.T) {
	s, name := durableDB(t)
	p := counterProgram(name)
	r := durablePool(t, s, durableConfig("host"), p)
	_, err := r.Register(context.Background(), recovery.Spec{Name: "bad", Program: name, CodeVersion: "2", Checkpoint: json.RawMessage(`0`), CallBudget: 1})
	if !errors.Is(err, recovery.ErrInvalid) {
		t.Fatal(err)
	}
	isolated, err := recovery.Open(context.Background(), os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	if err = isolated.Close(); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	p.Execute = func(context.Context, recovery.Run, recovery.Operation) (recovery.Outcome, error) {
		calls.Add(1)
		return recovery.Outcome{}, nil
	}
	broken := durablePool(t, isolated, durableConfig("offline"), p)
	_, err = broken.Register(context.Background(), recovery.Spec{Name: "offline", Program: name, CodeVersion: "1", Checkpoint: json.RawMessage(`0`), CallBudget: 1})
	if err == nil || calls.Load() != 0 {
		t.Fatal(err, calls.Load())
	}
}

func TestDurableDatabaseLossAfterExternalSuccess(t *testing.T) {
	s, name := durableDB(t)
	p := counterProgram(name)
	var effects atomic.Int32
	executed := make(chan struct{})
	p.Prepare = func(r recovery.Run) (recovery.Intent, error) {
		return recovery.Intent{Name: "external", Input: r.Checkpoint, TokenBound: 4}, nil
	}
	p.Execute = func(context.Context, recovery.Run, recovery.Operation) (recovery.Outcome, error) {
		effects.Add(1)
		err := s.Close()
		close(executed)
		return recovery.Outcome{Checkpoint: json.RawMessage(`3`), Result: json.RawMessage(`true`), Next: process.Completed, UsageKnown: true, Tokens: 2}, err
	}
	r := durablePool(t, s, durableConfig("owner"), p)
	a := durableRegister(t, r, name)
	if err := r.Control(context.Background(), a.ID, "start"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	select {
	case <-executed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := r.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	fresh, err := recovery.Open(ctx, os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	p.Execute = func(context.Context, recovery.Run, recovery.Operation) (recovery.Outcome, error) {
		effects.Add(1)
		return recovery.Outcome{}, errors.New("unexpected replay")
	}
	replacement := durablePool(t, fresh, durableConfig("replacement"), p)
	current, err := replacement.Wait(ctx, a.ID)
	if !errors.Is(err, recovery.ErrUncertain) || current.TokensCharged != 4 || effects.Load() != 1 {
		t.Fatal(current, err, effects.Load())
	}
	if r.Stats().LastError == "" {
		t.Fatal("missing storage error observation")
	}
	if err = replacement.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}
