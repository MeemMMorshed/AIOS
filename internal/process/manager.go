package process

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound      = errors.New("run not found")
	ErrTransition    = errors.New("invalid lifecycle transition")
	ErrStale         = errors.New("stale step result")
	ErrCapacity      = errors.New("run record capacity reached")
	ErrUnsafeRestart = errors.New("run cannot be safely restarted")
	ErrInvalidResult = errors.New("invalid step result")
)

type record struct {
	acb     ACB
	history []Event
}

// Manager serializes record updates. No lock is held while agent code executes.
// Records, including terminal attempts, count toward maxRuns. No silent eviction.
type Manager struct {
	mu           sync.Mutex
	runs         map[string]*record
	latest       map[string]string
	maxRuns      int
	historyLimit int
}

func New(maxRuns, historyLimit int) (*Manager, error) {
	if maxRuns <= 0 || historyLimit <= 0 {
		return nil, errors.New("run and history capacities must be positive")
	}
	return &Manager{runs: make(map[string]*record), latest: make(map[string]string), maxRuns: maxRuns, historyLimit: historyLimit}, nil
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("generate identity: %w", err)
	}
	return hex.EncodeToString(bytes[:]), nil
}

func clone(a ACB) ACB {
	a.Tools = slices.Clone(a.Tools)
	a.Permissions = slices.Clone(a.Permissions)
	if a.Failure != nil {
		failure := *a.Failure
		a.Failure = &failure
	}
	return a
}

func (m *Manager) Register(spec Spec) (ACB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Type) == "" || spec.TokenBudget < 0 || spec.FinancialBudgetMicros < 0 {
		return ACB{}, errors.New("name and type are required; budgets must be nonnegative")
	}
	if spec.FinancialBudgetMicros > 0 && strings.TrimSpace(spec.Currency) == "" {
		return ACB{}, errors.New("financial budget requires currency")
	}
	if spec.ParentAgentID != "" {
		if _, ok := m.latest[spec.ParentAgentID]; !ok {
			return ACB{}, errors.New("parent agent not found")
		}
	}
	if len(m.runs) >= m.maxRuns {
		return ACB{}, ErrCapacity
	}
	agentID, err := newID()
	if err != nil {
		return ACB{}, err
	}
	runID, err := newID()
	if err != nil {
		return ACB{}, err
	}
	r := &record{acb: clone(ACB{Spec: spec, AgentID: agentID, RunID: runID, Attempt: 1, State: Created, CreatedAt: time.Now().UTC()})}
	m.event(r, "", "registered")
	m.runs[runID], m.latest[agentID] = r, runID
	return clone(r.acb), nil
}

func (m *Manager) Get(id string) (ACB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return ACB{}, ErrNotFound
	}
	return clone(r.acb), nil
}

// SetPriority affects subsequent dispatches; it never preempts an active step.
func (m *Manager) SetPriority(id string, priority int) (ACB, error) {
	if priority < 0 || priority > 9 {
		return ACB{}, errors.New("priority must be 0..9")
	}
	return m.update(id, func(r *record) error {
		if r.acb.State.Terminal() {
			return ErrTransition
		}
		r.acb.Priority = priority
		m.event(r, r.acb.State, "priority_changed")
		return nil
	})
}

func (m *Manager) List(activeOnly bool) []ACB {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]ACB, 0, len(m.runs))
	for _, r := range m.runs {
		if !activeOnly || !r.acb.State.Terminal() {
			result = append(result, clone(r.acb))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].RunID < result[j].RunID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

func (m *Manager) event(r *record, from State, action string) {
	r.acb.Version++
	r.acb.UpdatedAt = time.Now().UTC()
	e := Event{r.acb.Version, r.acb.UpdatedAt, from, r.acb.State, action, r.acb.Step}
	if len(r.history) == m.historyLimit {
		copy(r.history, r.history[1:])
		r.history[len(r.history)-1] = e
	} else {
		r.history = append(r.history, e)
	}
}

func (m *Manager) transition(r *record, to State, action string) error {
	from := r.acb.State
	if !CanTransition(from, to) {
		return fmt.Errorf("%w: %s -> %s", ErrTransition, from, to)
	}
	r.acb.State = to
	if to != Waiting {
		r.acb.WaitingReason = ""
	}
	if to.Terminal() {
		r.acb.FinishedAt = time.Now().UTC()
		r.acb.PauseRequested = false
	}
	m.event(r, from, action)
	return nil
}

func (m *Manager) update(id string, fn func(*record) error) (ACB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return ACB{}, ErrNotFound
	}
	if err := fn(r); err != nil {
		return ACB{}, err
	}
	return clone(r.acb), nil
}

func (m *Manager) Start(id string) (ACB, error) {
	return m.update(id, func(r *record) error {
		if r.acb.State != Created {
			return ErrTransition
		}
		return m.transition(r, Ready, "started")
	})
}

func (m *Manager) Dispatch(id string) (ACB, error) {
	return m.update(id, func(r *record) error {
		if r.acb.State != Ready {
			return ErrTransition
		}
		r.acb.Generation++
		if r.acb.StartedAt.IsZero() {
			r.acb.StartedAt = time.Now().UTC()
		}
		return m.transition(r, Running, "dispatched")
	})
}

func (m *Manager) Pause(id string) (ACB, error) {
	return m.update(id, func(r *record) error {
		switch r.acb.State {
		case Ready:
			return m.transition(r, Suspended, "paused")
		case Running, Waiting:
			if !r.acb.PauseRequested && !r.acb.CancelRequested {
				r.acb.PauseRequested = true
				m.event(r, r.acb.State, "pause_requested")
			}
			return nil
		case Suspended:
			return nil
		default:
			return ErrTransition
		}
	})
}

func (m *Manager) Resume(id string) (ACB, error) {
	return m.update(id, func(r *record) error {
		if r.acb.State != Suspended {
			return ErrTransition
		}
		r.acb.PauseRequested = false
		return m.transition(r, Ready, "resumed")
	})
}

func (m *Manager) Cancel(id string) (ACB, error) {
	return m.update(id, func(r *record) error {
		if r.acb.State == Cancelled {
			return nil
		}
		if r.acb.State.Terminal() {
			return ErrTransition
		}
		if r.acb.State == Running {
			if !r.acb.CancelRequested {
				r.acb.CancelRequested = true
				m.event(r, Running, "cancel_requested")
			}
			return nil
		}
		r.acb.CancelRequested = true
		return m.transition(r, Cancelled, "cancelled")
	})
}

// Finish rejects stale generations. An accepted cancellation wins over success or
// failure. Otherwise failure/completion wins over a pending pause. Only successful
// step results increment Step; cancelled and failed attempts do not commit progress.
func (m *Manager) Finish(id string, generation uint64, result Result, failure *Failure) (ACB, error) {
	return m.update(id, func(r *record) error {
		if r.acb.State != Running || r.acb.Generation != generation {
			return ErrStale
		}
		if r.acb.CancelRequested {
			return m.transition(r, Cancelled, "cancelled")
		}
		if failure != nil {
			f := *failure
			r.acb.Failure = &f
			return m.transition(r, Failed, "failed")
		}
		if result.Next != Ready && result.Next != Waiting && result.Next != Completed {
			return ErrInvalidResult
		}
		if result.Next == Waiting && strings.TrimSpace(result.WaitingReason) == "" {
			return ErrInvalidResult
		}
		r.acb.Step++
		next := result.Next
		if next == Ready && r.acb.PauseRequested {
			next = Suspended
			r.acb.PauseRequested = false
		}
		if next == Waiting {
			r.acb.WaitingReason = result.WaitingReason
		}
		return m.transition(r, next, "step_finished")
	})
}

// Wake represents a settled mock event, not a remote operation integration.
func (m *Manager) Wake(id string) (ACB, error) {
	return m.update(id, func(r *record) error {
		if r.acb.State != Waiting {
			return ErrTransition
		}
		next := Ready
		if r.acb.PauseRequested {
			next = Suspended
			r.acb.PauseRequested = false
		}
		return m.transition(r, next, "woken")
	})
}

func (m *Manager) Restart(id string) (ACB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, ok := m.runs[id]
	if !ok {
		return ACB{}, ErrNotFound
	}
	a := previous.acb
	if a.State != Failed || a.Failure == nil || !a.Failure.RetrySafe || m.latest[a.AgentID] != id {
		return ACB{}, ErrUnsafeRestart
	}
	if len(m.runs) >= m.maxRuns {
		return ACB{}, ErrCapacity
	}
	runID, err := newID()
	if err != nil {
		return ACB{}, err
	}
	next := ACB{Spec: a.Spec, AgentID: a.AgentID, RunID: runID, PreviousRunID: id, Attempt: a.Attempt + 1, State: Created, CreatedAt: time.Now().UTC(), TokensConsumed: a.TokensConsumed, CostMicros: a.CostMicros}
	r := &record{acb: clone(next)}
	m.event(r, "", "restarted")
	m.runs[runID], m.latest[a.AgentID] = r, runID
	return clone(r.acb), nil
}

func (m *Manager) History(id string, after uint64, limit int) (HistoryPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return HistoryPage{}, ErrNotFound
	}
	if limit <= 0 || limit > m.historyLimit {
		return HistoryPage{}, errors.New("history page size outside configured limit")
	}
	page := HistoryPage{OldestSequence: r.history[0].Sequence, LatestSequence: r.acb.Version, NextAfter: after}
	page.Truncated = after < page.OldestSequence-1
	for _, event := range r.history {
		if event.Sequence > after {
			page.Events = append(page.Events, event)
			page.NextAfter = event.Sequence
			if len(page.Events) == limit {
				break
			}
		}
	}
	return page, nil
}
