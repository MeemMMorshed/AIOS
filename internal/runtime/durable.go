package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
)

// DurableProgram is trusted versioned host code. Prepare and ValidateCheckpoint
// must have no side effects. Execute performs exactly the one journaled operation
// and returns a complete checkpoint. Pure intents may never call external services.
type DurableProgram struct {
	Name, Version        string
	RequiredCapabilities []string
	PrepareContext       func(context.Context, recovery.Run) (recovery.Intent, error)
	ValidateCheckpoint   func(json.RawMessage) error
	Prepare              func(recovery.Run) (recovery.Intent, error)
	Execute              func(context.Context, recovery.Run, recovery.Operation) (recovery.Outcome, error)
}

type DurableConfig struct {
	Telemetry                                      *telemetry.Hub
	Owner                                          string
	Workers                                        int
	PollInterval, LeaseTTL, StepTimeout, DBTimeout time.Duration
}

type DurableStats struct {
	Active    int
	Closing   bool
	LastError string
}

var errDurableStorage = errors.New("durable storage operation failed")

func durableStoreError(err error) error {
	if err == nil || durablePermanent(err) {
		return err
	}
	return errors.Join(errDurableStorage, err)
}

func durablePermanent(err error) bool {
	return errors.Is(err, recovery.ErrBudget) || errors.Is(err, recovery.ErrInvalid) || errors.Is(err, recovery.ErrDenied) || errors.Is(err, recovery.ErrDelegation) || errors.Is(err, recovery.ErrMailbox)
}

// DurableRuntime is an opt-in PostgreSQL-backed worker pool. Its run namespace and
// versioned programs are separate from in-memory Runtime/Stepper and the mock RPC.
// PostgreSQL is the queue: no goroutine or in-memory queue entry is held per run.
type DurableRuntime struct {
	store      *recovery.Store
	config     DurableConfig
	programs   []DurableProgram
	mu         sync.Mutex
	closing    bool
	active     map[recovery.Lease]context.CancelFunc
	lastError  string
	stop, done chan struct{}
}

func NewDurable(store *recovery.Store, cfg DurableConfig, programs []DurableProgram) (*DurableRuntime, error) {
	if store == nil || cfg.Owner == "" || len(cfg.Owner) > 128 || cfg.Workers < 1 || cfg.Workers > 64 || cfg.PollInterval < 10*time.Millisecond || cfg.DBTimeout <= 0 || cfg.DBTimeout > cfg.LeaseTTL/3 || cfg.LeaseTTL < 100*time.Millisecond || cfg.LeaseTTL > time.Hour || cfg.StepTimeout <= 0 || len(programs) == 0 || len(programs) > 32 {
		return nil, recovery.ErrInvalid
	}
	seen := map[string]bool{}
	validName := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)
	if !validName.MatchString(cfg.Owner) {
		return nil, recovery.ErrInvalid
	}
	for _, p := range programs {
		key := p.Name + "/" + p.Version
		if !validName.MatchString(p.Name) || !validName.MatchString(p.Version) || seen[key] || (p.Prepare == nil && p.PrepareContext == nil) || p.Execute == nil || p.ValidateCheckpoint == nil {
			return nil, recovery.ErrInvalid
		}
		seen[key] = true
		if len(p.RequiredCapabilities) > 32 {
			return nil, recovery.ErrInvalid
		}
		for _, capability := range p.RequiredCapabilities {
			if !validName.MatchString(capability) {
				return nil, recovery.ErrInvalid
			}
		}
	}
	r := &DurableRuntime{store: store, config: cfg, programs: append([]DurableProgram(nil), programs...), active: map[recovery.Lease]context.CancelFunc{}, stop: make(chan struct{}), done: make(chan struct{})}
	for i := range r.programs {
		r.programs[i].RequiredCapabilities = append([]string(nil), r.programs[i].RequiredCapabilities...)
	}
	var wg sync.WaitGroup
	for i := 0; i < cfg.Workers; i++ {
		wg.Add(1)
		go func(offset int) { defer wg.Done(); r.durableWorker(offset) }(i)
	}
	go func() { wg.Wait(); close(r.done) }()
	return r, nil
}

func (r *DurableRuntime) Register(ctx context.Context, spec recovery.Spec) (recovery.Run, error) {
	matched := false
	for _, p := range r.programs {
		if p.Name == spec.Program && p.Version == spec.CodeVersion {
			if !recovery.HasCapabilities(spec.Capabilities, p.RequiredCapabilities) {
				return recovery.Run{}, recovery.ErrDenied
			}
			if err := p.ValidateCheckpoint(spec.Checkpoint); err != nil {
				return recovery.Run{}, recovery.ErrInvalid
			}
			matched = true
		}
	}
	if !matched {
		return recovery.Run{}, recovery.ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return recovery.Run{}, ErrClosed
	}
	ctx, cancel := context.WithTimeout(ctx, r.config.DBTimeout)
	defer cancel()
	return r.store.Create(ctx, spec)
}

func (r *DurableRuntime) Control(ctx context.Context, id, action string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing && action != "cancel" {
		return ErrClosed
	}
	ctx, cancel := context.WithTimeout(ctx, r.config.DBTimeout)
	defer cancel()
	err := r.store.Control(ctx, id, action)
	if err == nil && action == "cancel" {
		for lease, stop := range r.active {
			if lease.RunID == id {
				stop()
			}
		}
	}
	return err
}

func (r *DurableRuntime) Status(ctx context.Context, id string) (recovery.Run, error) {
	ctx, cancel := context.WithTimeout(ctx, r.config.DBTimeout)
	defer cancel()
	return r.store.Get(ctx, id)
}
func (r *DurableRuntime) Wait(ctx context.Context, id string) (recovery.Run, error) {
	ticker := time.NewTicker(r.config.PollInterval)
	defer ticker.Stop()
	for {
		run, err := r.Status(ctx, id)
		if err != nil || run.State.Terminal() {
			return run, err
		}
		if run.State == process.Suspended {
			dbctx, cancel := context.WithTimeout(ctx, r.config.DBTimeout)
			op, e := r.store.Operation(dbctx, id, run.Step)
			cancel()
			if e == nil && op.State == "unknown" {
				return run, recovery.ErrUncertain
			}
			if e != nil && !errors.Is(e, recovery.ErrNotFound) {
				return run, e
			}
		}
		select {
		case <-ctx.Done():
			return recovery.Run{}, ctx.Err()
		case <-ticker.C:
		}
	}
}
func (r *DurableRuntime) Stats() DurableStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return DurableStats{len(r.active), r.closing, r.lastError}
}
func (r *DurableRuntime) Done() <-chan struct{} { return r.done }
func (r *DurableRuntime) storageError() {
	r.mu.Lock()
	r.lastError = "durable storage or record validation failed; inspect journal before retry"
	r.mu.Unlock()
}

// Shutdown stops claiming immediately and leaves queued/parked work durable. Active
// work gets the grace period; on expiry it receives cancellation. Done closes only
// after handlers exit and outcome recording has been attempted.
func (r *DurableRuntime) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	if !r.closing {
		r.closing = true
		close(r.stop)
	}
	r.mu.Unlock()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		r.mu.Lock()
		for _, cancel := range r.active {
			cancel()
		}
		r.mu.Unlock()
		return ctx.Err()
	}
}

func (r *DurableRuntime) durableWorker(offset int) {
	for {
		select {
		case <-r.stop:
			return
		default:
		}
		didWork := false
		for i := 0; i < len(r.programs); i++ {
			p := r.programs[(offset+i)%len(r.programs)]
			deliveryCtx, stopDelivery := context.WithTimeout(context.Background(), r.config.DBTimeout)
			_, deliveryErr := r.store.DeliverFor(deliveryCtx, p.Name, p.Version, 8)
			stopDelivery()
			if deliveryErr != nil {
				r.storageError()
			}
			ctx, cancel := context.WithTimeout(context.Background(), r.config.DBTimeout)
			run, err := r.store.Claim(ctx, p.Name, p.Version, r.config.Owner, r.config.LeaseTTL)
			cancel()
			if err != nil {
				if errors.Is(err, recovery.ErrUncertain) {
					r.config.Telemetry.Event("outcome_unknown")
				}
				if !errors.Is(err, recovery.ErrNoWork) && !errors.Is(err, recovery.ErrUncertain) {
					r.storageError()
				}
				continue
			}
			r.durableExecute(run, p)
			didWork = true
			offset = (offset + i + 1) % len(r.programs)
			break
		}
		if !didWork {
			timer := time.NewTimer(r.config.PollInterval)
			select {
			case <-r.stop:
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (r *DurableRuntime) durableExecute(run recovery.Run, p DurableProgram) {
	ctx, cancel := context.WithTimeout(context.Background(), r.config.StepTimeout)
	ctx, end := telemetry.Begin(r.config.Telemetry.Context(ctx, run.ID, run.RootID), "durable_step")
	outcome := "failed"
	defer func() { end(outcome) }()
	if run.Recovered {
		r.config.Telemetry.Event("recovery_claim")
	}
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		cancel()
		r.abandon(run.Lease(), true)
		return
	}
	r.active[run.Lease()] = cancel
	r.mu.Unlock()
	defer func() { cancel(); r.mu.Lock(); delete(r.active, run.Lease()); r.mu.Unlock() }()
	heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(r.config.LeaseTTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				c, stop := context.WithTimeout(heartbeatCtx, r.config.DBTimeout)
				current, err := r.store.Renew(c, run.Lease(), r.config.LeaseTTL)
				stop()
				if err != nil {
					cancel()
					r.storageError()
					return
				}
				if current.CancelRequested {
					cancel()
					return
				}
			}
		}
	}()
	out, err := r.invokeDurable(ctx, run, p)
	stopHeartbeat()
	<-heartbeatDone
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		if errors.Is(err, recovery.ErrDenied) {
			r.config.Telemetry.Event("permission_denied")
		}
		r.mu.Lock()
		interrupted := r.closing || errors.Is(err, errDurableStorage)
		r.mu.Unlock()
		if errors.Is(err, errDurableStorage) {
			r.storageError()
		}
		r.abandon(run.Lease(), interrupted)
		return
	}
	dbctx, stop := context.WithTimeout(context.WithoutCancel(ctx), r.config.DBTimeout)
	dbctx, checkpointEnd := telemetry.Begin(dbctx, "checkpoint")
	err = r.store.Complete(dbctx, run.Lease(), out)
	if err != nil {
		checkpointEnd("failed")
	} else {
		checkpointEnd("ok")
	}
	stop()
	if err != nil {
		outcome = "unknown"
		// Complete may have committed despite a lost response. Abandon is fenced and
		// can only alter a still-running assignment; it cannot undo a committed step.
		r.storageError()
		r.abandon(run.Lease(), !durablePermanent(err) && !errors.Is(err, recovery.ErrConflict))
	} else {
		outcome = "ok"
		r.config.Telemetry.Event("checkpoint_committed")
		if out.Actions != nil {
			for range out.Actions.Send {
				r.config.Telemetry.Event("message_send_action")
			}
			for range out.Actions.Acknowledge {
				r.config.Telemetry.Event("message_ack_action")
			}
			for range out.Actions.Delegate {
				r.config.Telemetry.Event("delegation_action")
			}
		}
	}
}

func (r *DurableRuntime) invokeDurable(ctx context.Context, run recovery.Run, p DurableProgram) (out recovery.Outcome, err error) {
	defer func() {
		if recover() != nil {
			out = recovery.Outcome{}
			err = errors.New("durable program panicked")
		}
	}()
	if !recovery.HasCapabilities(run.Capabilities, p.RequiredCapabilities) {
		return out, recovery.ErrDenied
	}
	if err = p.ValidateCheckpoint(run.Checkpoint); err != nil {
		return out, recovery.ErrInvalid
	}
	dbctx, stop := context.WithTimeout(ctx, r.config.DBTimeout)
	op, err := r.store.Operation(dbctx, run.ID, run.Step)
	stop()
	if errors.Is(err, recovery.ErrNotFound) {
		var intent recovery.Intent
		if p.PrepareContext != nil {
			intent, err = p.PrepareContext(ctx, run)
		} else {
			intent, err = p.Prepare(run)
		}
		if err != nil {
			return out, err
		}
		dbctx, stop = context.WithTimeout(ctx, r.config.DBTimeout)
		op, err = r.store.Plan(dbctx, run.Lease(), intent)
		stop()
	}
	if err != nil {
		return out, durableStoreError(err)
	}
	if op.State != "pending" {
		return out, recovery.ErrConflict
	}
	dbctx, stop = context.WithTimeout(ctx, r.config.DBTimeout)
	op, err = r.store.Dispatch(dbctx, run.Lease())
	stop()
	if err != nil {
		return out, durableStoreError(err)
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	out, err = p.Execute(ctx, run, op)
	if err != nil {
		return out, err
	}
	if p.ValidateCheckpoint(out.Checkpoint) != nil {
		return recovery.Outcome{}, recovery.ErrInvalid
	}
	return out, nil
}

func (r *DurableRuntime) abandon(l recovery.Lease, interrupted bool) {
	ctx, cancel := context.WithTimeout(context.Background(), r.config.DBTimeout)
	defer cancel()
	if err := r.store.Abandon(ctx, l, interrupted); err != nil && !errors.Is(err, recovery.ErrFence) {
		r.storageError()
	}
}
