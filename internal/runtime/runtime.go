// Package runtime coordinates in-memory execution of trusted, cooperative steps.
package runtime

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/scheduler"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
)

var (
	ErrQueueFull = errors.New("ready queue is full")
	ErrClosed    = errors.New("runtime is shutting down")
)

// Stepper must honor context cancellation. It runs concurrently across different
// runs, never concurrently within one run. There is no goroutine-based hard timeout.
type Stepper interface {
	Step(context.Context, process.ACB) (process.Result, error)
}

type Stats struct {
	Workers       int  `json:"workers"`
	QueueCapacity int  `json:"queue_capacity"`
	Queued        int  `json:"queued"`
	Active        int  `json:"active"`
	Closing       bool `json:"closing"`
}

// Runtime owns admission and workers; Manager exclusively owns lifecycle writes.
// Lock order is Runtime.mu then Manager.mu. Agent code runs without either lock.
type Runtime struct {
	telemetry *telemetry.Hub
	mu        sync.Mutex
	cfg       config.Config
	processes *process.Manager
	stepper   Stepper
	queue     []string
	policy    scheduler.Policy
	readyAt   map[string]time.Time
	active    map[string]context.CancelFunc
	closing   bool
	wake      chan struct{}
	stop      chan struct{}
	changed   chan struct{}
	done      chan struct{}
}

func New(cfg config.Config, stepper Stepper) (*Runtime, error) {
	return NewObserved(cfg, stepper, nil)
}

func NewObserved(cfg config.Config, stepper Stepper, observer *telemetry.Hub) (*Runtime, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if stepper == nil {
		return nil, errors.New("stepper is required")
	}
	manager, err := process.New(cfg.MaxRuns, cfg.HistoryLimit)
	if err != nil {
		return nil, err
	}
	r := &Runtime{cfg: cfg, processes: manager, stepper: stepper, active: make(map[string]context.CancelFunc), wake: make(chan struct{}, 1), stop: make(chan struct{}), changed: make(chan struct{}), done: make(chan struct{})}
	r.policy, err = scheduler.New(cfg.SchedulingPolicy, time.Second)
	if err != nil {
		return nil, err
	}
	r.readyAt = make(map[string]time.Time)
	r.telemetry = observer
	if observer != nil {
		observer.Gauge("aios_active_steps", "Currently occupied worker slots.", func() float64 { return float64(r.Stats().Active) })
		observer.Gauge("aios_queued_runs", "Ready runs waiting for a worker.", func() float64 { return float64(r.Stats().Queued) })
		observer.Gauge("aios_workers", "Configured worker slots.", func() float64 { return float64(cfg.Workers) })
		observer.Gauge("aios_live_runs", "Retained nonterminal agents.", func() float64 { return float64(len(r.List(true))) })
		for _, state := range []process.State{process.Completed, process.Failed, process.Waiting, process.Suspended} {
			name := map[process.State]string{process.Completed: "completed", process.Failed: "failed", process.Waiting: "waiting", process.Suspended: "suspended"}[state]
			observer.Gauge("aios_"+name+"_runs", "Retained runs in this state.", func() float64 {
				var n float64
				for _, a := range r.List(false) {
					if a.State == state {
						n++
					}
				}
				return n
			})
		}
	}
	var workers sync.WaitGroup
	workers.Add(cfg.Workers)
	for range cfg.Workers {
		go func() { defer workers.Done(); r.worker() }()
	}
	go func() { workers.Wait(); close(r.done) }()
	return r, nil
}

// signal requires mu. Broadcast changes to readers and wake a queue consumer.
func (r *Runtime) signal() {
	close(r.changed)
	r.changed = make(chan struct{})
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Runtime) Register(spec process.Spec) (process.ACB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return process.ACB{}, ErrClosed
	}
	if spec.EstimatedTokens < 0 || (r.cfg.SchedulingPolicy == "token" && spec.EstimatedTokens > r.cfg.SimulatedTokenCapacity) {
		return process.ACB{}, errors.New("simulated token demand exceeds capacity or is negative")
	}
	a, err := r.processes.Register(spec)
	if err == nil {
		r.telemetry.Event("registered")
		r.signal()
	}
	return a, err
}

// enqueue applies admission and lifecycle changes under the same lock. A failed
// admission leaves the prior state intact, so Start/Resume/Wake can be retried.
func (r *Runtime) enqueue(id string, from process.State, change func(string) (process.ACB, error)) (process.ACB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return process.ACB{}, ErrClosed
	}
	a, err := r.processes.Get(id)
	if err != nil {
		return process.ACB{}, err
	}
	if a.State != from {
		return process.ACB{}, process.ErrTransition
	}
	// A pending pause consumes a Wake without adding runnable work.
	willQueue := !(from == process.Waiting && a.PauseRequested)
	if willQueue && (len(r.queue) >= r.cfg.QueueCapacity || len(r.queue)+len(r.active) >= r.cfg.QueueCapacity+r.cfg.Workers) {
		return process.ACB{}, ErrQueueFull
	}
	a, err = change(id)
	if err != nil {
		return process.ACB{}, err
	}
	if a.State == process.Ready {
		r.queue = append(r.queue, id)
		r.readyAt[id] = time.Now()
	}
	r.signal()
	return a, nil
}

func (r *Runtime) Start(id string) (process.ACB, error) {
	return r.enqueue(id, process.Created, r.processes.Start)
}
func (r *Runtime) Resume(id string) (process.ACB, error) {
	return r.enqueue(id, process.Suspended, r.processes.Resume)
}
func (r *Runtime) Wake(id string) (process.ACB, error) {
	return r.enqueue(id, process.Waiting, r.processes.Wake)
}

func (r *Runtime) removeQueued(id string) {
	for i, queued := range r.queue {
		if queued == id {
			delete(r.readyAt, id)
			copy(r.queue[i:], r.queue[i+1:])
			r.queue[len(r.queue)-1] = ""
			r.queue = r.queue[:len(r.queue)-1]
			return
		}
	}
}

func (r *Runtime) Pause(id string) (process.ACB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return process.ACB{}, ErrClosed
	}
	a, err := r.processes.Pause(id)
	if err == nil {
		if a.State == process.Suspended {
			r.removeQueued(id)
		}
		r.signal()
	}
	return a, err
}

func (r *Runtime) Cancel(id string) (process.ACB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.processes.Cancel(id)
	if err == nil {
		r.removeQueued(id)
		if cancel, ok := r.active[id]; ok {
			cancel()
		}
		r.signal()
	}
	return a, err
}

func (r *Runtime) Restart(id string) (process.ACB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return process.ACB{}, ErrClosed
	}
	a, err := r.processes.Restart(id)
	if err == nil {
		r.signal()
	}
	return a, err
}

func (r *Runtime) Status(id string) (process.ACB, error) { return r.processes.Get(id) }
func (r *Runtime) List(activeOnly bool) []process.ACB    { return r.processes.List(activeOnly) }
func (r *Runtime) History(id string, after uint64, limit int) (process.HistoryPage, error) {
	return r.processes.History(id, after, limit)
}

func (r *Runtime) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return Stats{r.cfg.Workers, r.cfg.QueueCapacity, len(r.queue), len(r.active), r.closing}
}

func (r *Runtime) Policy() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cfg.SchedulingPolicy == "" {
		return "fcfs"
	}
	return r.cfg.SchedulingPolicy
}

// SetPolicy requires an idle dispatch queue. Suspended/waiting runs are allowed;
// token demands must fit before changing policies. RR accounting starts afresh.
func (r *Runtime) SetPolicy(name string) error {
	p, err := scheduler.New(name, time.Second)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return ErrClosed
	}
	if len(r.active) != 0 || len(r.queue) != 0 {
		return process.ErrTransition
	}
	if name == "token" {
		for _, a := range r.processes.List(true) {
			if a.EstimatedTokens > r.cfg.SimulatedTokenCapacity {
				return process.ErrTransition
			}
		}
	}
	r.policy, r.cfg.SchedulingPolicy = p, name
	r.signal()
	return nil
}

func (r *Runtime) SetPriority(id string, priority int) (process.ACB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return process.ACB{}, ErrClosed
	}
	a, err := r.processes.SetPriority(id, priority)
	if err == nil {
		r.signal()
	}
	return a, err
}

// Wait observes a terminal outcome; its context only cancels the wait, not the run.
func (r *Runtime) Wait(ctx context.Context, id string) (process.ACB, error) {
	for {
		r.mu.Lock()
		a, err := r.processes.Get(id)
		changed := r.changed
		r.mu.Unlock()
		if err != nil || a.State.Terminal() {
			return a, err
		}
		select {
		case <-ctx.Done():
			return process.ACB{}, ctx.Err()
		case <-changed:
		}
	}
}

// Done closes only when all workers have actually exited.
func (r *Runtime) Done() <-chan struct{} { return r.done }

// Shutdown stops admission/dispatch immediately and cancels unstarted/parked runs.
// Active steps may finish during the grace period, but no following step starts.
// At ctx expiry active steps receive cancellation. An uncooperative Stepper may
// outlive this call; returning ctx.Err does not claim the worker has stopped.
func (r *Runtime) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	if !r.closing {
		r.closing = true
		close(r.stop)
		for _, a := range r.processes.List(true) {
			if a.State != process.Running {
				_, _ = r.processes.Cancel(a.RunID)
			}
		}
		r.queue = nil
		clear(r.readyAt)
		r.signal()
	}
	r.mu.Unlock()
	select {
	case <-r.done:
		return nil
	default:
	}
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		r.mu.Lock()
		for id, cancel := range r.active {
			_, _ = r.processes.Cancel(id)
			cancel()
		}
		r.signal()
		r.mu.Unlock()
		return ctx.Err()
	}
}

func (r *Runtime) take() (context.Context, context.CancelFunc, process.ACB, bool) {
	for {
		r.mu.Lock()
		if r.closing {
			r.mu.Unlock()
			return nil, nil, process.ACB{}, false
		}
		if len(r.queue) > 0 {
			work := make([]scheduler.Work, 0, len(r.queue))
			capacity := r.cfg.SimulatedTokenCapacity
			if r.cfg.SchedulingPolicy == "token" {
				for id := range r.active {
					a, _ := r.processes.Get(id)
					capacity -= a.EstimatedTokens
				}
			}
			for _, id := range r.queue {
				a, _ := r.processes.Get(id)
				tokens := int64(0)
				if r.cfg.SchedulingPolicy == "token" {
					tokens = a.EstimatedTokens
				}
				work = append(work, scheduler.Work{ID: id, Agent: a.AgentID, Priority: a.Priority, Tokens: tokens, ReadyAt: r.readyAt[id]})
			}
			selected := r.policy.Select(work, time.Now(), capacity)
			if selected < 0 {
				r.mu.Unlock()
				select {
				case <-r.stop:
					return nil, nil, process.ACB{}, false
				case <-r.wake:
				}
				continue
			}
			id := r.queue[selected]
			r.telemetry.Queue(time.Since(r.readyAt[id]))
			r.removeQueued(id)
			// Queue mutation and every lifecycle control share mu, so a queued
			// entry is necessarily Ready. A violation is an internal invariant bug.
			a, err := r.processes.Dispatch(id)
			if err != nil {
				r.mu.Unlock()
				panic("runtime queue/lifecycle invariant violated")
			}
			ctx, cancel := context.WithCancel(context.Background())
			r.active[id] = cancel
			r.signal()
			r.mu.Unlock()
			return ctx, cancel, a, true
		}
		r.mu.Unlock()
		select {
		case <-r.stop:
			return nil, nil, process.ACB{}, false
		case <-r.wake:
		}
	}
}

func (r *Runtime) worker() {
	for {
		ctx, cancel, a, ok := r.take()
		if !ok {
			return
		}
		r.execute(ctx, a)
		cancel()
	}
}

func (r *Runtime) invoke(ctx context.Context, a process.ACB) (result process.Result, err error) {
	defer func() {
		if recover() != nil {
			result = process.Result{}
			err = &process.Failure{Code: "panic", Message: "agent step panicked"}
		}
	}()
	return r.stepper.Step(ctx, a)
}

func (r *Runtime) execute(ctx context.Context, a process.ACB) {
	ctx, end := telemetry.Begin(r.telemetry.Context(ctx, a.RunID, a.RunID), "step")
	outcome := "failed"
	defer func() { end(outcome) }()
	for {
		stepCtx, cancelStep := context.WithTimeout(ctx, r.cfg.StepTimeout)
		var result process.Result
		err := stepCtx.Err()
		if err == nil {
			result, err = r.invoke(stepCtx, a)
		}
		if stepCtx.Err() != nil {
			err = stepCtx.Err()
		}
		cancelStep()
		var failure *process.Failure
		if err != nil {
			failure = &process.Failure{Code: "step_error", Message: "agent step failed"}
			var declared *process.Failure
			if errors.As(err, &declared) && declared != nil {
				copy := *declared
				failure = &copy
			}
			if errors.Is(err, context.DeadlineExceeded) {
				failure = &process.Failure{Code: "timeout", Message: "agent step deadline exceeded"}
			}
		}
		r.mu.Lock()
		next, finishErr := r.processes.Finish(a.RunID, a.Generation, result, failure)
		if errors.Is(finishErr, process.ErrInvalidResult) {
			next, finishErr = r.processes.Finish(a.RunID, a.Generation, process.Result{}, &process.Failure{Code: "invalid_result", Message: "agent returned an invalid step result"})
		}
		if finishErr != nil {
			r.mu.Unlock()
			panic("runtime step/lifecycle invariant violated")
		}
		if r.closing && !next.State.Terminal() {
			next, _ = r.processes.Cancel(a.RunID)
		}
		if next.State == process.Ready {
			// Each active run reserves one continuation slot. Returning it never
			// blocks on external admission, even when the waiting queue is full.
			r.queue = append(r.queue, a.RunID)
			r.readyAt[a.RunID] = time.Now()
		}
		delete(r.active, a.RunID)
		r.signal()
		r.mu.Unlock()
		if next.State == process.Cancelled {
			outcome = "cancelled"
		} else if next.State != process.Failed {
			outcome = "ok"
		}
		return
	}
}
