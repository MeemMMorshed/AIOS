package process

import (
	"errors"
	"sync"
	"testing"
)

func manager(t *testing.T, maxRuns, history int) *Manager {
	t.Helper()
	m, err := New(maxRuns, history)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func register(t *testing.T, m *Manager) ACB {
	t.Helper()
	a, err := m.Register(Spec{Name: "test", Type: "mock", TokenBudget: 100, Tools: []string{"read"}, Permissions: []string{"documents:read"}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func must(t *testing.T, a ACB, err error) ACB {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func startRunning(t *testing.T, m *Manager, id string) ACB {
	t.Helper()
	if _, err := m.Start(id); err != nil {
		t.Fatal(err)
	}
	a, err := m.Dispatch(id)
	return must(t, a, err)
}

func TestTransitionTable(t *testing.T) {
	t.Parallel()
	allowed := map[State][]State{
		Created: {Ready, Failed, Cancelled}, Ready: {Running, Suspended, Failed, Cancelled},
		Running: {Ready, Waiting, Suspended, Completed, Failed, Cancelled},
		Waiting: {Ready, Suspended, Failed, Cancelled}, Suspended: {Ready, Failed, Cancelled},
	}
	states := []State{Created, Ready, Running, Waiting, Suspended, Completed, Failed, Cancelled, "unknown"}
	for _, from := range states {
		for _, to := range states {
			want := false
			for _, valid := range allowed[from] {
				if to == valid {
					want = true
				}
			}
			if got := CanTransition(from, to); got != want {
				t.Errorf("%s -> %s: got %v, want %v", from, to, got, want)
			}
			m := manager(t, 1, 4)
			r := &record{acb: ACB{State: from}}
			err := m.transition(r, to, "test_transition")
			if want && (err != nil || r.acb.State != to || r.acb.Version != 1 || len(r.history) != 1) {
				t.Errorf("valid transition was not recorded: %s -> %s: %v", from, to, err)
			}
			if !want && (!errors.Is(err, ErrTransition) || r.acb.State != from || r.acb.Version != 0 || len(r.history) != 0) {
				t.Errorf("invalid transition mutated record: %s -> %s", from, to)
			}
		}
	}
}

func TestLifecycleAndHistory(t *testing.T) {
	t.Parallel()
	m := manager(t, 4, 32)
	created := register(t, m)
	a := startRunning(t, m, created.RunID)
	a, err := m.Finish(a.RunID, a.Generation, Result{Next: Waiting, WaitingReason: "mock event"}, nil)
	a = must(t, a, err)
	if a.State != Waiting || a.Step != 1 || a.WaitingReason == "" {
		t.Fatalf("unexpected waiting record: %+v", a)
	}
	a, err = m.Pause(a.RunID)
	a = must(t, a, err)
	if !a.PauseRequested || a.State != Waiting {
		t.Fatalf("pause must await event settlement: %+v", a)
	}
	a, err = m.Wake(a.RunID)
	a = must(t, a, err)
	if a.State != Suspended || a.WaitingReason != "" || a.PauseRequested {
		t.Fatalf("unexpected paused record: %+v", a)
	}
	if _, err = m.Resume(a.RunID); err != nil {
		t.Fatal(err)
	}
	a, err = m.Dispatch(a.RunID)
	a = must(t, a, err)
	a, err = m.Finish(a.RunID, a.Generation, Result{Next: Completed}, nil)
	a = must(t, a, err)
	if a.State != Completed || a.Step != 2 || a.Generation != 2 || a.StartedAt.IsZero() || a.FinishedAt.IsZero() {
		t.Fatalf("unexpected final record: %+v", a)
	}
	if a.CreatedAt.After(a.StartedAt) || a.StartedAt.After(a.FinishedAt) {
		t.Fatal("timestamps out of order")
	}
	if len(m.List(true)) != 0 || len(m.List(false)) != 1 {
		t.Fatal("active filter incorrect")
	}
	page, err := m.History(a.RunID, 0, 32)
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range page.Events {
		if event.Sequence != uint64(i+1) {
			t.Fatal("non-monotonic history")
		}
		if i > 0 && event.At.Before(page.Events[i-1].At) {
			t.Fatal("event time moved backwards")
		}
	}
	if page.LatestSequence != a.Version || len(page.Events) != int(a.Version) {
		t.Fatal("event/version mismatch")
	}
}

func TestInvalidControlsAndStaleResultsDoNotMutate(t *testing.T) {
	t.Parallel()
	m := manager(t, 2, 32)
	a := register(t, m)
	for _, command := range []func(string) (ACB, error){m.Resume, m.Dispatch, m.Wake, m.Pause} {
		if _, err := command(a.RunID); !errors.Is(err, ErrTransition) {
			t.Fatalf("expected invalid control, got %v", err)
		}
	}
	before, _ := m.Get(a.RunID)
	if before.Version != a.Version {
		t.Fatal("invalid control mutated record")
	}
	a = startRunning(t, m, a.RunID)
	if _, err := m.Start(a.RunID); !errors.Is(err, ErrTransition) {
		t.Fatal(err)
	}
	if _, err := m.Finish(a.RunID, a.Generation+1, Result{Next: Completed}, nil); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	for _, result := range []Result{{Next: Created}, {Next: Waiting}, {Next: Waiting, WaitingReason: " "}} {
		if _, err := m.Finish(a.RunID, a.Generation, result, nil); !errors.Is(err, ErrInvalidResult) {
			t.Fatal(err)
		}
	}
	before, _ = m.Get(a.RunID)
	if before.Version != a.Version || before.Step != 0 {
		t.Fatal("rejected result advanced run")
	}
	if _, err := m.Finish(a.RunID, a.Generation, Result{Next: Ready}, nil); err != nil {
		t.Fatal(err)
	}
	b, err := m.Dispatch(a.RunID)
	b = must(t, b, err)
	if _, err = m.Finish(a.RunID, a.Generation, Result{Next: Completed}, nil); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if _, err = m.Finish(b.RunID, b.Generation, Result{Next: Completed}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Cancel(b.RunID); !errors.Is(err, ErrTransition) {
		t.Fatal("terminal completion must be immutable")
	}
}

func TestCancelFromEveryNonterminalState(t *testing.T) {
	t.Parallel()
	for _, state := range []State{Created, Ready, Running, Waiting, Suspended} {
		t.Run(string(state), func(t *testing.T) {
			m := manager(t, 2, 16)
			a := register(t, m)
			if state != Created {
				if _, err := m.Start(a.RunID); err != nil {
					t.Fatal(err)
				}
			}
			if state == Suspended {
				if _, err := m.Pause(a.RunID); err != nil {
					t.Fatal(err)
				}
			}
			if state == Running || state == Waiting {
				var err error
				a, err = m.Dispatch(a.RunID)
				a = must(t, a, err)
				if state == Waiting {
					a, err = m.Finish(a.RunID, a.Generation, Result{Next: Waiting, WaitingReason: "event"}, nil)
					a = must(t, a, err)
				}
			}
			cancelled, err := m.Cancel(a.RunID)
			cancelled = must(t, cancelled, err)
			if state == Running {
				if cancelled.State != Running || !cancelled.CancelRequested {
					t.Fatal("running cancellation must await boundary")
				}
				cancelled, err = m.Finish(a.RunID, a.Generation, Result{Next: Completed}, nil)
				cancelled = must(t, cancelled, err)
			}
			if cancelled.State != Cancelled {
				t.Fatal(cancelled.State)
			}
			if _, err := m.Cancel(a.RunID); err != nil {
				t.Fatal("cancel must be idempotent", err)
			}
		})
	}
}

func TestCancelCompletionRace(t *testing.T) {
	t.Parallel()
	for range 100 {
		m := manager(t, 2, 16)
		a := register(t, m)
		a = startRunning(t, m, a.RunID)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		var cancelErr, finishErr error
		go func() { defer wg.Done(); <-start; _, cancelErr = m.Cancel(a.RunID) }()
		go func() {
			defer wg.Done()
			<-start
			_, finishErr = m.Finish(a.RunID, a.Generation, Result{Next: Completed}, nil)
		}()
		close(start)
		wg.Wait()
		if finishErr != nil {
			t.Fatal(finishErr)
		}
		got, _ := m.Get(a.RunID)
		if cancelErr == nil && got.State != Cancelled {
			t.Fatal("accepted cancellation lost")
		}
		if cancelErr != nil && (!errors.Is(cancelErr, ErrTransition) || got.State != Completed) {
			t.Fatal("unexpected race outcome", got.State, cancelErr)
		}
	}
}

func TestSnapshotsAndSafeRestart(t *testing.T) {
	t.Parallel()
	m := manager(t, 4, 32)
	spec := Spec{Name: "original", Type: "mock", Tools: []string{"read"}, Permissions: []string{"private"}}
	a, err := m.Register(spec)
	a = must(t, a, err)
	spec.Tools[0] = "write"
	a.Permissions[0] = "all"
	listed := m.List(false)
	listed[0].Tools[0] = "shell"
	a = startRunning(t, m, a.RunID)
	failure := &Failure{Code: "mock", Message: "safe failure", RetrySafe: true}
	a, err = m.Finish(a.RunID, a.Generation, Result{}, failure)
	a = must(t, a, err)
	failure.RetrySafe = false
	a.Failure.Message = "mutated"
	got, _ := m.Get(a.RunID)
	if got.Tools[0] != "read" || got.Permissions[0] != "private" || got.Failure.Message != "safe failure" || !got.Failure.RetrySafe {
		t.Fatalf("snapshot aliases internal state: %+v", got)
	}
	// Accounting is a stored view only in Phase 2. Restart must preserve it.
	m.runs[a.RunID].acb.TokensConsumed = 7
	m.runs[a.RunID].acb.CostMicros = 11
	next, err := m.Restart(a.RunID)
	next = must(t, next, err)
	if next.AgentID != a.AgentID || next.RunID == a.RunID || next.PreviousRunID != a.RunID || next.Attempt != 2 || next.State != Created || next.Step != 0 || next.Failure != nil || next.TokensConsumed != 7 || next.CostMicros != 11 {
		t.Fatalf("invalid new attempt: %+v", next)
	}
	if _, err := m.Restart(a.RunID); !errors.Is(err, ErrUnsafeRestart) {
		t.Fatal("same attempt restarted twice")
	}
	old, _ := m.Get(a.RunID)
	if old.State != Failed {
		t.Fatal("restart erased failed attempt")
	}
	next = startRunning(t, m, next.RunID)
	if _, err := m.Finish(next.RunID, next.Generation, Result{}, &Failure{Code: "uncertain", Message: "unsafe"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Restart(next.RunID); !errors.Is(err, ErrUnsafeRestart) {
		t.Fatal("unsafe restart accepted")
	}
}

func TestBoundedHistoryAndRecordCapacity(t *testing.T) {
	t.Parallel()
	m := manager(t, 1, 3)
	a := register(t, m)
	a = startRunning(t, m, a.RunID)
	for range 5 {
		if _, err := m.Finish(a.RunID, a.Generation, Result{Next: Ready}, nil); err != nil {
			t.Fatal(err)
		}
		var err error
		a, err = m.Dispatch(a.RunID)
		a = must(t, a, err)
	}
	page, err := m.History(a.RunID, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Truncated || len(page.Events) != 2 || page.OldestSequence != a.Version-2 {
		t.Fatalf("incorrect eviction metadata: %+v", page)
	}
	page.Events[0].Action = "corrupted"
	next, err := m.History(a.RunID, page.NextAfter, 2)
	if err != nil {
		t.Fatal(err)
	}
	if next.Truncated || len(next.Events) != 1 || next.NextAfter != a.Version {
		t.Fatalf("incorrect pagination: %+v", next)
	}
	full, _ := m.History(a.RunID, 0, 3)
	if full.Events[0].Action == "corrupted" {
		t.Fatal("history alias")
	}
	if _, err := m.History(a.RunID, 0, 4); err == nil {
		t.Fatal("unbounded page accepted")
	}
	if _, err := m.Register(Spec{Name: "second", Type: "mock"}); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	if _, err := m.Get("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := m.Start("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestRegistrationValidation(t *testing.T) {
	t.Parallel()
	if _, err := New(0, 1); err == nil {
		t.Fatal("invalid capacity accepted")
	}
	m := manager(t, 8, 16)
	for _, spec := range []Spec{{}, {Name: "n", Type: "t", TokenBudget: -1}, {Name: "n", Type: "t", FinancialBudgetMicros: 1}, {Name: "n", Type: "t", ParentAgentID: "missing"}} {
		if _, err := m.Register(spec); err == nil {
			t.Fatalf("invalid spec accepted: %+v", spec)
		}
	}
	parent := register(t, m)
	if _, err := m.Register(Spec{Name: "child", Type: "mock", ParentAgentID: parent.AgentID}); err != nil {
		t.Fatal(err)
	}
}

func TestPendingPauseResolution(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		result  Result
		failure *Failure
		want    State
	}{
		{"yield suspends", Result{Next: Ready}, nil, Suspended},
		{"completion wins", Result{Next: Completed}, nil, Completed},
		{"failure wins", Result{}, &Failure{Code: "mock", Message: "failed"}, Failed},
		{"wait retains request", Result{Next: Waiting, WaitingReason: "event"}, nil, Waiting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := manager(t, 2, 16)
			a := register(t, m)
			a = startRunning(t, m, a.RunID)
			if _, err := m.Pause(a.RunID); err != nil {
				t.Fatal(err)
			}
			got, err := m.Finish(a.RunID, a.Generation, tc.result, tc.failure)
			if err != nil || got.State != tc.want {
				t.Fatal(got.State, err)
			}
			if got.PauseRequested != (tc.want == Waiting) {
				t.Fatal("incorrect pending pause")
			}
		})
	}
}
