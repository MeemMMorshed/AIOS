package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
)

type stepFunc func(context.Context, process.ACB) (process.Result, error)

func (f stepFunc) Step(ctx context.Context, a process.ACB) (process.Result, error) { return f(ctx, a) }

func newRuntime(t *testing.T, cfg config.Config, stepper Stepper) *Runtime {
	t.Helper()
	r, err := New(cfg, stepper)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := r.Shutdown(ctx); err != nil {
			t.Errorf("cleanup shutdown: %v", err)
		}
		select {
		case <-r.Done():
		case <-ctx.Done():
			t.Error("workers did not exit")
		}
	})
	return r
}

func registerRun(t *testing.T, r *Runtime, kind string) process.ACB {
	t.Helper()
	a, err := r.Register(process.Spec{Name: "test", Type: kind})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func startRun(t *testing.T, r *Runtime, id string) {
	t.Helper()
	if _, err := r.Start(id); err != nil {
		t.Fatal(err)
	}
}

func waitRun(t *testing.T, r *Runtime, id string) process.ACB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a, err := r.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Observe the same broadcast used by Wait: no timing sleeps or busy polling.
func awaitState(t *testing.T, r *Runtime, id string, want process.State) process.ACB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		r.mu.Lock()
		a, err := r.processes.Get(id)
		changed := r.changed
		r.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if a.State == want {
			return a
		}
		if a.State.Terminal() {
			t.Fatalf("run terminated as %s, wanted %s", a.State, want)
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("waiting for %s; last state %s", want, a.State)
		}
	}
}

func receive(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not reach barrier")
		return ""
	}
}

func TestWorkersBackpressureAndQueuedCancellation(t *testing.T) {
	t.Parallel()
	cfg := config.Defaults()
	cfg.Workers = 2
	cfg.QueueCapacity = 1
	entered := make(chan string, 8)
	release := make(chan struct{})
	var current, peak atomic.Int32
	r := newRuntime(t, cfg, stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		n := current.Add(1)
		defer current.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		entered <- a.RunID
		select {
		case <-release:
			return process.Result{Next: process.Completed}, nil
		case <-ctx.Done():
			return process.Result{}, ctx.Err()
		}
	}))
	defer close(release)
	a, b, queued, rejected := registerRun(t, r, "mock"), registerRun(t, r, "mock"), registerRun(t, r, "mock"), registerRun(t, r, "mock")
	startRun(t, r, a.RunID)
	receive(t, entered)
	startRun(t, r, b.RunID)
	receive(t, entered)
	startRun(t, r, queued.RunID)
	if _, err := r.Start(rejected.RunID); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("want overload, got %v", err)
	}
	status, _ := r.Status(rejected.RunID)
	if status.State != process.Created {
		t.Fatal("rejected admission changed state")
	}
	if stats := r.Stats(); stats.Active != 2 || stats.Queued != 1 {
		t.Fatalf("unexpected capacity: %+v", stats)
	}
	if _, err := r.Cancel(queued.RunID); err != nil {
		t.Fatal(err)
	}
	startRun(t, r, rejected.RunID) // cancelled queue entry immediately freed its slot
	if _, err := r.Cancel(a.RunID); err != nil {
		t.Fatal(err)
	}
	if receive(t, entered) != rejected.RunID {
		t.Fatal("cancelled queue entry executed")
	}
	if got := waitRun(t, r, a.RunID); got.State != process.Cancelled {
		t.Fatal(got.State)
	}
	if peak.Load() != 2 {
		t.Fatal("worker concurrency limit not respected", peak.Load())
	}
}

func TestPauseAtBoundaryAndResume(t *testing.T) {
	t.Parallel()
	entered := make(chan string, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	r := newRuntime(t, config.Defaults(), stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		calls.Add(1)
		if a.Step == 0 {
			entered <- a.RunID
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
	paused, err := r.Pause(a.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.State != process.Running || !paused.PauseRequested {
		t.Fatal("pause interrupted an active step")
	}
	close(release)
	paused = awaitState(t, r, a.RunID, process.Suspended)
	if paused.Step != 1 || calls.Load() != 1 {
		t.Fatal("unexpected progress past pause")
	}
	if _, err := r.Resume(a.RunID); err != nil {
		t.Fatal(err)
	}
	if final := waitRun(t, r, a.RunID); final.State != process.Completed || final.Step != 2 {
		t.Fatalf("resume failed: %+v", final)
	}
}

func TestWaitingReleasesWorkerAndPauseWaitsForWake(t *testing.T) {
	t.Parallel()
	cfg := config.Defaults()
	cfg.Workers = 1
	r := newRuntime(t, cfg, stepFunc(func(_ context.Context, a process.ACB) (process.Result, error) {
		if a.Type == "waiting" && a.Step == 0 {
			return process.Result{Next: process.Waiting, WaitingReason: "explicit test event"}, nil
		}
		return process.Result{Next: process.Completed}, nil
	}))
	a := registerRun(t, r, "waiting")
	startRun(t, r, a.RunID)
	awaitState(t, r, a.RunID, process.Waiting)
	b := registerRun(t, r, "other")
	startRun(t, r, b.RunID)
	if waitRun(t, r, b.RunID).State != process.Completed {
		t.Fatal("waiting held the only worker")
	}
	if _, err := r.Pause(a.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Resume(a.RunID); !errors.Is(err, process.ErrTransition) {
		t.Fatal("resumed before wait settled")
	}
	if a, err := r.Wake(a.RunID); err != nil || a.State != process.Suspended {
		t.Fatal(a.State, err)
	}
	if _, err := r.Resume(a.RunID); err != nil {
		t.Fatal(err)
	}
	if waitRun(t, r, a.RunID).Step != 2 {
		t.Fatal("wake/resume lost progress")
	}
}

func TestResumeAndWakeBackpressurePreserveState(t *testing.T) {
	t.Parallel()
	cfg := config.Defaults()
	cfg.Workers = 1
	cfg.QueueCapacity = 1
	entered := make(chan string, 1)
	r := newRuntime(t, cfg, stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		if a.Type == "wait" {
			return process.Result{Next: process.Waiting, WaitingReason: "event"}, nil
		}
		entered <- a.RunID
		<-ctx.Done()
		return process.Result{}, ctx.Err()
	}))
	waiting := registerRun(t, r, "wait")
	startRun(t, r, waiting.RunID)
	awaitState(t, r, waiting.RunID, process.Waiting)
	busy := registerRun(t, r, "busy")
	startRun(t, r, busy.RunID)
	receive(t, entered)
	paused := registerRun(t, r, "busy")
	startRun(t, r, paused.RunID)
	if _, err := r.Pause(paused.RunID); err != nil {
		t.Fatal(err)
	}
	queued := registerRun(t, r, "busy")
	startRun(t, r, queued.RunID)
	if _, err := r.Resume(paused.RunID); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	if _, err := r.Wake(waiting.RunID); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	if a, _ := r.Status(paused.RunID); a.State != process.Suspended {
		t.Fatal(a.State)
	}
	if a, _ := r.Status(waiting.RunID); a.State != process.Waiting {
		t.Fatal(a.State)
	}
	// A pending pause can consume Wake without requiring a queue slot.
	if _, err := r.Pause(waiting.RunID); err != nil {
		t.Fatal(err)
	}
	if a, err := r.Wake(waiting.RunID); err != nil || a.State != process.Suspended {
		t.Fatal(a.State, err)
	}
	if _, err := r.Cancel(busy.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Cancel(queued.RunID); err != nil {
		t.Fatal(err)
	}
}

func TestFailuresTimeoutPanicAndSafeRestart(t *testing.T) {
	t.Parallel()
	cfg := config.Defaults()
	cfg.StepTimeout = 20 * time.Millisecond
	r := newRuntime(t, cfg, stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		switch a.Type {
		case "panic":
			panic("private panic content")
		case "invalid":
			return process.Result{Next: process.Running}, nil
		case "timeout":
			<-ctx.Done()
			return process.Result{Next: process.Completed}, nil // expired result must not commit
		case "retry":
			if a.Attempt == 1 {
				return process.Result{}, &process.Failure{Code: "mock_failure", Message: "safe mock failure", RetrySafe: true}
			}
		case "error":
			return process.Result{}, errors.New("private error content")
		}
		return process.Result{Next: process.Completed}, nil
	}))
	for _, kind := range []string{"panic", "invalid", "timeout", "retry", "error"} {
		a := registerRun(t, r, kind)
		startRun(t, r, a.RunID)
		failed := waitRun(t, r, a.RunID)
		if failed.State != process.Failed || failed.Step != 0 || failed.Failure == nil {
			t.Fatalf("invalid failure: %+v", failed)
		}
		if failed.Failure.Message == "private panic content" || failed.Failure.Message == "private error content" {
			t.Fatal("failure leaked raw executor data")
		}
		if kind == "retry" {
			next, err := r.Restart(a.RunID)
			if err != nil {
				t.Fatal(err)
			}
			startRun(t, r, next.RunID)
			if waitRun(t, r, next.RunID).State != process.Completed {
				t.Fatal("retry failed")
			}
		} else if _, err := r.Restart(a.RunID); !errors.Is(err, process.ErrUnsafeRestart) {
			t.Fatal("unsafe restart", err)
		}
	}
	// Worker remains usable after a panic and malformed result.
	a := registerRun(t, r, "ok")
	startRun(t, r, a.RunID)
	if waitRun(t, r, a.RunID).State != process.Completed {
		t.Fatal("worker lost after failure")
	}
}

func TestShutdownDrainsOnlyCurrentStepAndRejectsAdmission(t *testing.T) {
	t.Parallel()
	cfg := config.Defaults()
	cfg.Workers = 1
	entered := make(chan string, 1)
	release := make(chan struct{})
	r := newRuntime(t, cfg, stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		entered <- a.RunID
		select {
		case <-release:
			return process.Result{Next: process.Ready}, nil
		case <-ctx.Done():
			return process.Result{}, ctx.Err()
		}
	}))
	a := registerRun(t, r, "mock")
	startRun(t, r, a.RunID)
	receive(t, entered)
	queued := registerRun(t, r, "mock")
	startRun(t, r, queued.RunID)
	created := registerRun(t, r, "mock")
	finished := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() { finished <- r.Shutdown(ctx) }()
	awaitState(t, r, queued.RunID, process.Cancelled)
	if _, err := r.Register(process.Spec{Name: "late", Type: "mock"}); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if _, err := r.Start(created.RunID); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("shutdown blocked")
	}
	if waitRun(t, r, a.RunID).State != process.Cancelled {
		t.Fatal("shutdown allowed continuation")
	}
	if len(entered) != 0 {
		t.Fatal("shutdown dispatched queued or next step")
	}
	if err := r.Shutdown(ctx); err != nil {
		t.Fatal("shutdown not idempotent", err)
	}
}

func TestShutdownDeadlineDoesNotPretendToKillUncooperativeStep(t *testing.T) {
	t.Parallel()
	entered := make(chan string, 1)
	release := make(chan struct{})
	r := newRuntime(t, config.Defaults(), stepFunc(func(_ context.Context, a process.ACB) (process.Result, error) {
		entered <- a.RunID
		<-release
		return process.Result{Next: process.Completed}, nil
	}))
	a := registerRun(t, r, "mock")
	startRun(t, r, a.RunID)
	receive(t, entered)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	status, _ := r.Status(a.RunID)
	if status.State != process.Running || !status.CancelRequested {
		t.Fatal("claimed termination before step stopped")
	}
	select {
	case <-r.Done():
		t.Fatal("Done closed with live worker")
	default:
	}
	close(release)
	if waitRun(t, r, a.RunID).State != process.Cancelled {
		t.Fatal("late result revived cancelled run")
	}
}

func TestConcurrentControlsAndReads(t *testing.T) {
	t.Parallel()
	mock, err := NewMock(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newRuntime(t, config.Defaults(), mock)
	var wg sync.WaitGroup
	for range 40 {
		a := registerRun(t, r, "mock")
		startRun(t, r, a.RunID)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.Pause(a.RunID)
			_, _ = r.Resume(a.RunID)
			_, err := r.Cancel(a.RunID)
			if err != nil && !errors.Is(err, process.ErrTransition) {
				t.Errorf("cancel: %v", err)
			}
			_, _ = r.Status(a.RunID)
			_ = r.List(true)
			_ = r.Stats()
			if _, err := r.History(a.RunID, 0, 16); err != nil {
				t.Errorf("history: %v", err)
			}
		}()
	}
	wg.Wait()
	for _, a := range r.List(false) {
		final := waitRun(t, r, a.RunID)
		if final.State != process.Completed && final.State != process.Cancelled {
			t.Fatal(final.State)
		}
	}
}

func TestWaitCancellationIsNotRunCancellation(t *testing.T) {
	t.Parallel()
	mock, _ := NewMock(1, 0)
	r := newRuntime(t, config.Defaults(), mock)
	a := registerRun(t, r, "mock")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Wait(ctx, a.RunID); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if got, _ := r.Status(a.RunID); got.State != process.Created {
		t.Fatal("wait cancelled the run")
	}
	startRun(t, r, a.RunID)
	if waitRun(t, r, a.RunID).State != process.Completed {
		t.Fatal("run failed after wait cancellation")
	}
}

func TestConcurrentStartOnlyDispatchesOnce(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	r := newRuntime(t, config.Defaults(), stepFunc(func(_ context.Context, _ process.ACB) (process.Result, error) {
		calls.Add(1)
		return process.Result{Next: process.Completed}, nil
	}))
	a := registerRun(t, r, "mock")
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Start(a.RunID)
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, process.ErrTransition) {
				t.Errorf("start: %v", err)
			}
		}()
	}
	wg.Wait()
	if waitRun(t, r, a.RunID).State != process.Completed || accepted.Load() != 1 || calls.Load() != 1 {
		t.Fatal("duplicate dispatch", accepted.Load(), calls.Load())
	}
}

func TestShutdownDeadlineCancelsCooperativeStep(t *testing.T) {
	t.Parallel()
	entered := make(chan string, 1)
	r := newRuntime(t, config.Defaults(), stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		entered <- a.RunID
		<-ctx.Done()
		return process.Result{}, ctx.Err()
	}))
	a := registerRun(t, r, "mock")
	startRun(t, r, a.RunID)
	receive(t, entered)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := r.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if waitRun(t, r, a.RunID).State != process.Cancelled {
		t.Fatal("deadline did not cancel active run")
	}
	select {
	case <-r.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("cooperative worker leaked")
	}
}

func TestWakeWithoutPauseAndShutdownGracefulCompletion(t *testing.T) {
	t.Parallel()
	entered := make(chan string, 1)
	release := make(chan struct{})
	r := newRuntime(t, config.Defaults(), stepFunc(func(ctx context.Context, a process.ACB) (process.Result, error) {
		if a.Step == 0 {
			return process.Result{Next: process.Waiting, WaitingReason: "event"}, nil
		}
		entered <- a.RunID
		select {
		case <-release:
			return process.Result{Next: process.Completed}, nil
		case <-ctx.Done():
			return process.Result{}, ctx.Err()
		}
	}))
	a := registerRun(t, r, "mock")
	startRun(t, r, a.RunID)
	awaitState(t, r, a.RunID, process.Waiting)
	if _, err := r.Wake(a.RunID); err != nil {
		t.Fatal(err)
	}
	receive(t, entered)
	parked := registerRun(t, r, "mock") // cancellation confirms shutdown has started
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- r.Shutdown(ctx) }()
	awaitState(t, r, parked.RunID, process.Cancelled)
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("shutdown blocked")
	}
	if final := waitRun(t, r, a.RunID); final.State != process.Completed || final.Step != 2 {
		t.Fatal("grace period lost completed work")
	}
}
