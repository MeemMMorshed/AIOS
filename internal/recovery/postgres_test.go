package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

func database(t *testing.T) (*Store, string) {
	t.Helper()
	dsn := os.Getenv("AIOS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AIOS_TEST_POSTGRES_DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	program := fmt.Sprintf("test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer s.Close()
		for _, table := range []string{"aios_durable_events", "aios_operations"} {
			if _, err := s.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE run_id IN (SELECT id FROM aios_durable_runs WHERE program=$1)", program); err != nil {
				t.Error(err)
			}
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM aios_durable_runs WHERE program=$1", program); err != nil {
			t.Error(err)
		}
	})
	return s, program
}
func createRun(t *testing.T, s *Store, program string) Run {
	t.Helper()
	r, err := s.Create(context.Background(), Spec{Name: "counter", Program: program, CodeVersion: "1", Checkpoint: json.RawMessage(`{"count":0}`), TokenBudget: 10, CostBudget: 10, CallBudget: 10})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Control(context.Background(), r.ID, "start"); err != nil {
		t.Fatal(err)
	}
	return r
}
func claim(t *testing.T, s *Store, program, owner string) Run {
	t.Helper()
	r, err := s.Claim(context.Background(), program, "1", owner, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRecoveryClaimMetadata(t *testing.T) {
	s, program := database(t)
	created := createRun(t, s, program)
	run := claim(t, s, program, "first")
	if run.Recovered {
		t.Fatal("new work classified as recovery")
	}
	ctx := context.Background()
	if _, err := s.Plan(ctx, run.Lease(), intent(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(ctx, run.Lease()); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(ctx, run.Lease(), Outcome{Checkpoint: json.RawMessage(`{"count":1}`), Result: json.RawMessage(`1`), Next: process.Ready, UsageKnown: true}); err != nil {
		t.Fatal(err)
	}
	run = claim(t, s, program, "second")
	if run.Recovered {
		t.Fatal("continuation classified as recovery")
	}
	expire(t, s, created.ID)
	run = claim(t, s, program, "third")
	if !run.Recovered {
		t.Fatal("expired lease recovery unmarked")
	}
	stored, err := s.Get(ctx, run.ID)
	if err != nil || stored.Recovered {
		t.Fatal("claim metadata persisted", err)
	}
}
func intent(pure bool) Intent {
	i := Intent{Name: "count", Input: json.RawMessage(`{"value":1}`), Pure: pure}
	if !pure {
		i.TokenBound = 4
		i.CostBound = 3
	}
	return i
}
func outcome(next process.State) Outcome {
	return Outcome{Checkpoint: json.RawMessage(`{"count":1}`), Result: json.RawMessage(`{"ok":true}`), Next: next, UsageKnown: true, Tokens: 2, Cost: 1}
}
func checkErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
func expire(t *testing.T, s *Store, id string) {
	t.Helper()
	r, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	r.LeaseUntil = time.Unix(1, 0).UTC()
	b, _ := json.Marshal(r)
	if _, err = s.db.Exec(`UPDATE aios_durable_runs SET document=$2,lease_until=$3 WHERE id=$1`, id, b, r.LeaseUntil); err != nil {
		t.Fatal(err)
	}
}

func TestDurableTransactionAndAccounting(t *testing.T) {
	s, p := database(t)
	ctx := context.Background()
	r := createRun(t, s, p)
	r = claim(t, s, p, "worker")
	op, err := s.Plan(ctx, r.Lease(), intent(false))
	if err != nil {
		t.Fatal(err)
	}
	if op.ID != r.ID+":0" || op.State != "pending" {
		t.Fatal(op)
	}
	if _, err = s.Dispatch(ctx, r.Lease()); err != nil {
		t.Fatal(err)
	}
	before, err := s.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Calls != 1 || before.TokensCharged != 4 || before.CostCharged != 3 || before.Step != 0 || string(before.Checkpoint) != `{"count": 0}` {
		t.Fatal(before)
	}
	wrong := r.Lease()
	wrong.Owner = "other"
	checkErr(t, s.Complete(ctx, wrong, outcome(process.Completed)), ErrFence)
	invalid := outcome(process.Completed)
	invalid.Tokens = 5
	checkErr(t, s.Complete(ctx, r.Lease(), invalid), ErrInvalid)
	if err = s.Complete(ctx, r.Lease(), outcome(process.Completed)); err != nil {
		t.Fatal(err)
	}
	after, err := s.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != process.Completed || after.Step != 1 || after.TokensCharged != 2 || after.CostCharged != 1 || after.Calls != 1 {
		t.Fatal(after)
	}
	checkErr(t, s.Complete(ctx, r.Lease(), outcome(process.Completed)), ErrFence)
	op, err = s.Operation(ctx, r.ID, 0)
	if err != nil || op.State != "succeeded" || op.Outcome == nil {
		t.Fatal(op, err)
	}
	events, err := s.History(ctx, r.ID, 0, 100)
	if err != nil || len(events) != 6 {
		t.Fatal(events, err)
	}
	for i, e := range events {
		if e.Version != int64(i+1) {
			t.Fatal(events)
		}
	}
	page, err := s.History(ctx, r.ID, events[2].Version, 2)
	if err != nil || len(page) != 2 || page[0].Version != 4 {
		t.Fatal(page, err)
	}
	// A fresh connection sees exactly the committed snapshot, not process memory.
	fresh, err := Open(ctx, os.Getenv("AIOS_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	restored, err := fresh.Get(ctx, r.ID)
	if err != nil || restored.Version != after.Version || restored.AgentID != r.AgentID {
		t.Fatal(restored, err)
	}
}

func TestConcurrentClaimsAndDispatch(t *testing.T) {
	s, p := database(t)
	createRun(t, s, p)
	var wins atomic.Int32
	var mu sync.Mutex
	var assignment Run
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := s.Claim(context.Background(), p, "1", fmt.Sprint("worker-", i), time.Minute)
			if err == nil {
				wins.Add(1)
				mu.Lock()
				assignment = r
				mu.Unlock()
			} else if !errors.Is(err, ErrNoWork) {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal(wins.Load())
	}
	if _, err := s.Plan(context.Background(), assignment.Lease(), intent(false)); err != nil {
		t.Fatal(err)
	}
	wins.Store(0)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Dispatch(context.Background(), assignment.Lease())
			if err == nil {
				wins.Add(1)
			} else if !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal(wins.Load())
	}
	r, err := s.Get(context.Background(), assignment.ID)
	if err != nil || r.Calls != 1 || r.TokensCharged != 4 {
		t.Fatal(r, err)
	}
}

func TestCrashBoundaries(t *testing.T) {
	for _, boundary := range []string{"before_intent", "before_dispatch", "pure_in_flight", "external_in_flight", "after_commit"} {
		t.Run(boundary, func(t *testing.T) {
			s, p := database(t)
			ctx := context.Background()
			createRun(t, s, p)
			r := claim(t, s, p, "old")
			if boundary != "before_intent" {
				if _, err := s.Plan(ctx, r.Lease(), intent(boundary == "pure_in_flight")); err != nil {
					t.Fatal(err)
				}
			}
			if boundary == "pure_in_flight" || boundary == "external_in_flight" || boundary == "after_commit" {
				if _, err := s.Dispatch(ctx, r.Lease()); err != nil {
					t.Fatal(err)
				}
			}
			if boundary == "after_commit" {
				if err := s.Complete(ctx, r.Lease(), outcome(process.Completed)); err != nil {
					t.Fatal(err)
				}
			} else {
				expire(t, s, r.ID)
			}
			recovered, err := s.Claim(ctx, p, "1", "new", time.Minute)
			switch boundary {
			case "external_in_flight":
				checkErr(t, err, ErrUncertain)
				if recovered.State != process.Suspended || recovered.TokensCharged != 4 || recovered.Calls != 1 {
					t.Fatal(recovered)
				}
				checkErr(t, s.Control(ctx, r.ID, "resume"), ErrUncertain)
				op, err := s.Operation(ctx, r.ID, 0)
				if err != nil || op.State != "unknown" {
					t.Fatal(op, err)
				}
				checkErr(t, s.Resolve(ctx, r.ID, recovered.Version-1, op.ID, "receipt-1", outcome(process.Completed)), ErrConflict)
				if err = s.Resolve(ctx, r.ID, recovered.Version, op.ID, "receipt-1", outcome(process.Completed)); err != nil {
					t.Fatal(err)
				}
				checkErr(t, s.Resolve(ctx, r.ID, recovered.Version, op.ID, "receipt-1", outcome(process.Completed)), ErrConflict)
				settled, err := s.Get(ctx, r.ID)
				if err != nil || settled.Calls != 1 || settled.TokensCharged != 2 || settled.State != process.Completed {
					t.Fatal(settled, err)
				}
			case "after_commit":
				checkErr(t, err, ErrNoWork)
			default:
				if err != nil || recovered.Generation <= r.Generation || recovered.AgentID != r.AgentID {
					t.Fatal(recovered, err)
				}
				checkErr(t, s.Complete(ctx, r.Lease(), outcome(process.Completed)), ErrFence)
				if boundary != "before_intent" {
					op, err := s.Operation(ctx, r.ID, 0)
					if err != nil || op.State != "pending" {
						t.Fatal(op, err)
					}
					if _, err = s.Dispatch(ctx, recovered.Lease()); err != nil {
						t.Fatal(err)
					}
					after, _ := s.Get(ctx, r.ID)
					expected := int64(1)
					if boundary == "pure_in_flight" {
						expected = 2
					}
					if after.Calls != expected {
						t.Fatal(after)
					}
				}
			}
		})
	}
}

func TestBudgetsControlAndUnknownUsage(t *testing.T) {
	s, p := database(t)
	ctx := context.Background()
	r := createRun(t, s, p)
	if err := s.Control(ctx, r.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Claim(ctx, p, "1", "w", time.Minute)
	checkErr(t, err, ErrNoWork)
	if err = s.Control(ctx, r.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	r = claim(t, s, p, "w")
	i := intent(false)
	i.TokenBound = 11
	if _, err = s.Plan(ctx, r.Lease(), i); err != nil {
		t.Fatal(err)
	}
	_, err = s.Dispatch(ctx, r.Lease())
	checkErr(t, err, ErrBudget)
	current, _ := s.Get(ctx, r.ID)
	if current.Calls != 0 {
		t.Fatal(current)
	}
	if err = s.Abandon(ctx, r.Lease(), false); err != nil {
		t.Fatal(err)
	}
	r = createRun(t, s, p)
	r = claim(t, s, p, "w")
	if _, err = s.Plan(ctx, r.Lease(), intent(false)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Dispatch(ctx, r.Lease()); err != nil {
		t.Fatal(err)
	}
	o := outcome(process.Waiting)
	o.UsageKnown = false
	o.Tokens = 0
	o.Cost = 0
	if err = s.Complete(ctx, r.Lease(), o); err != nil {
		t.Fatal(err)
	}
	current, _ = s.Get(ctx, r.ID)
	if current.State != process.Waiting || current.TokensCharged != 4 || current.CostCharged != 3 {
		t.Fatal(current)
	}
	if err = s.Control(ctx, r.ID, "wake"); err != nil {
		t.Fatal(err)
	}
	r = claim(t, s, p, "w")
	if err = s.Control(ctx, r.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Plan(ctx, r.Lease(), intent(true))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Dispatch(ctx, r.Lease())
	checkErr(t, err, ErrConflict)
	if err = s.Abandon(ctx, r.Lease(), true); err != nil {
		t.Fatal(err)
	}
	current, _ = s.Get(ctx, r.ID)
	if current.State != process.Cancelled {
		t.Fatal(current)
	}
}

func TestLeaseRenewalAndVersionCompatibility(t *testing.T) {
	s, p := database(t)
	ctx := context.Background()
	r := createRun(t, s, p)
	_, err := s.Claim(ctx, p, "2", "w", time.Minute)
	checkErr(t, err, ErrNoWork)
	r = claim(t, s, p, "w")
	renewed, err := s.Renew(ctx, r.Lease(), 2*time.Minute)
	if err != nil || !renewed.LeaseUntil.After(r.LeaseUntil) {
		t.Fatal(renewed, err)
	}
	expire(t, s, r.ID)
	_, err = s.Renew(ctx, r.Lease(), time.Minute)
	checkErr(t, err, ErrFence)
	if _, err = s.db.ExecContext(ctx, `UPDATE aios_durable_runs SET document=jsonb_set(document,'{SchemaVersion}','2') WHERE id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Get(ctx, r.ID)
	checkErr(t, err, ErrInvalid)
	_, err = s.Claim(ctx, p, "1", "new", time.Minute)
	checkErr(t, err, ErrInvalid)
}

func TestIntentAndOutcomeValidation(t *testing.T) {
	if validIntent(Intent{Name: "x", Input: json.RawMessage(`{}`), Pure: true, TokenBound: 1}) {
		t.Fatal("paid pure operation")
	}
	if validIntent(Intent{Name: "x", Input: json.RawMessage(`invalid`)}) {
		t.Fatal("invalid JSON")
	}
	op := Operation{Intent: intent(false)}
	o := outcome(process.Completed)
	o.Next = process.Running
	if validOutcome(o, op) {
		t.Fatal("invalid next state")
	}
	o = outcome(process.Completed)
	o.UsageKnown = false
	if validOutcome(o, op) {
		t.Fatal("unknown usage supplied")
	}
}

func TestPauseBeforeDispatchPreservesPendingIntent(t *testing.T) {
	s, p := database(t)
	ctx := context.Background()
	createRun(t, s, p)
	r := claim(t, s, p, "worker")
	if _, err := s.Plan(ctx, r.Lease(), intent(false)); err != nil {
		t.Fatal(err)
	}
	if err := s.Control(ctx, r.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(ctx, r.Lease()); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := s.Abandon(ctx, r.Lease(), false); err != nil {
		t.Fatal(err)
	}
	op, err := s.Operation(ctx, r.ID, 0)
	if err != nil || op.State != "pending" {
		t.Fatal(op, err)
	}
	if err = s.Control(ctx, r.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	resumed := claim(t, s, p, "replacement")
	if _, err = s.Dispatch(ctx, resumed.Lease()); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsUnstorableAndExpandedJSON(t *testing.T) {
	s, p := database(t)
	ctx := context.Background()
	// JSONB cannot store U+0000. This must be a permanent input error, not an
	// endlessly retried database outage.
	bad := json.RawMessage(`{"text":"\u0000"}`)
	_, err := s.Create(ctx, Spec{Name: "bad", Program: p, CodeVersion: "1", Checkpoint: bad, CallBudget: 1})
	checkErr(t, err, ErrInvalid)
	createRun(t, s, p)
	r := claim(t, s, p, "worker")
	i := intent(true)
	i.Input = bad
	_, err = s.Plan(ctx, r.Lease(), i)
	checkErr(t, err, ErrInvalid)
	// JSONB adds spaces after commas. Reject a normalized payload that exceeds
	// the read limit inside the same transaction, so no unreadable record remains.
	expanded := json.RawMessage("[" + strings.Repeat("0,", MaxPayload/3+1) + "0]")
	if len(expanded) > MaxPayload {
		t.Fatal("invalid test fixture")
	}
	i.Input = expanded
	_, err = s.Plan(ctx, r.Lease(), i)
	checkErr(t, err, ErrInvalid)
	_, err = s.Operation(ctx, r.ID, 0)
	checkErr(t, err, ErrNotFound)
}
