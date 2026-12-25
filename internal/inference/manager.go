// Package inference owns shared admission and conservative usage accounting.
package inference

import (
	"context"
	"errors"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
	"sync"
	"time"
)

var ErrBudget = errors.New("inference allowance exhausted")
var ErrBusy = errors.New("inference capacity unavailable")

type Request struct {
	AgentID       string
	Model, Prompt string
	MaxTokens     int64
}
type Response struct {
	Text         string
	Tokens, Cost int64
	UsageKnown   bool
}
type Provider interface {
	Complete(context.Context, Request) (Response, error)
}

// Rejected means the provider definitively did not execute or bill the request.
type Rejected struct{ Retry bool }

func (e *Rejected) Error() string { return "provider rejected request" }

type Config struct {
	Tokens, Cost          int64
	Concurrency, Attempts int
	Timeout, MinInterval  time.Duration
}
type Manager struct {
	mu           sync.Mutex
	cfg          Config
	provider     Provider
	tokens, cost int64
	active       int
	next         time.Time
	blocked      bool
	accounts     map[string]*Snapshot
}
type Snapshot struct {
	RemainingTokens, RemainingCost int64
	Active                         int
}

func New(c Config, p Provider) (*Manager, error) {
	if p == nil || c.Tokens < 0 || c.Cost < 0 || c.Concurrency < 1 || c.Attempts < 1 || c.Attempts > 10 || c.Timeout <= 0 || c.MinInterval < 0 {
		return nil, errors.New("invalid inference configuration")
	}
	return &Manager{cfg: c, provider: p, tokens: c.Tokens, cost: c.Cost, accounts: make(map[string]*Snapshot)}, nil
}

// RegisterAccount is idempotent and never replenishes an existing identity.
// Owners retain the same identity across attempts. Accounts live with the manager.
func (m *Manager) RegisterAccount(id string, tokens, cost int64) error {
	if id == "" || tokens < 0 || cost < 0 {
		return errors.New("invalid account")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[id]; !ok {
		m.accounts[id] = &Snapshot{RemainingTokens: tokens, RemainingCost: cost}
	}
	return nil
}
func (m *Manager) Account(id string) (Snapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[id]
	if !ok {
		return Snapshot{}, false
	}
	return *a, true
}
func (m *Manager) Stats() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Snapshot{m.tokens, m.cost, m.active}
}

// Complete requires trusted upper bounds, including prompt tokens and maximum output.
// Cost uses caller-defined integer currency units. Unknown usage retains the reserve.
func (m *Manager) Complete(ctx context.Context, r Request, tokenBound, costBound int64) (response Response, resultErr error) {
	ctx, end := telemetry.Begin(ctx, "inference")
	defer func() {
		if resultErr != nil {
			end("failed")
		} else {
			end("ok")
		}
	}()
	if r.Model == "" || r.MaxTokens <= 0 || tokenBound < r.MaxTokens || costBound < 0 {
		return Response{}, errors.New("invalid inference request bounds")
	}
	for attempt := 0; attempt < m.cfg.Attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		m.mu.Lock()
		var account *Snapshot
		if r.AgentID != "" {
			account = m.accounts[r.AgentID]
			if account == nil || tokenBound > account.RemainingTokens || costBound > account.RemainingCost {
				m.mu.Unlock()
				return Response{}, ErrBudget
			}
		}
		if m.blocked || tokenBound > m.tokens || costBound > m.cost {
			m.mu.Unlock()
			return Response{}, ErrBudget
		}
		if m.active >= m.cfg.Concurrency || time.Now().Before(m.next) {
			m.mu.Unlock()
			return Response{}, ErrBusy
		}
		m.tokens -= tokenBound
		m.cost -= costBound
		m.active++
		if account != nil {
			account.RemainingTokens -= tokenBound
			account.RemainingCost -= costBound
			account.Active++
		}
		m.next = time.Now().Add(m.cfg.MinInterval)
		m.mu.Unlock()
		callCtx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
		out, err := m.invoke(callCtx, r)
		if callCtx.Err() != nil {
			err = callCtx.Err()
		}
		if h := telemetry.From(ctx); h != nil {
			var rejected *Rejected
			if !errors.As(err, &rejected) {
				h.Usage(out.Tokens, out.Cost, out.UsageKnown && out.Tokens <= tokenBound && out.Cost <= costBound)
			}
		}
		cancel()
		var rejected *Rejected
		safe := errors.As(err, &rejected) && rejected != nil
		m.mu.Lock()
		m.active--
		if account != nil {
			account.Active--
		}
		if safe {
			m.tokens += tokenBound
			m.cost += costBound
			if account != nil {
				account.RemainingTokens += tokenBound
				account.RemainingCost += costBound
			}
		} else if out.UsageKnown && out.Tokens >= 0 && out.Cost >= 0 && out.Tokens <= tokenBound && out.Cost <= costBound {
			m.tokens += tokenBound - out.Tokens
			m.cost += costBound - out.Cost
			if account != nil {
				account.RemainingTokens += tokenBound - out.Tokens
				account.RemainingCost += costBound - out.Cost
			}
		} else if out.UsageKnown {
			m.blocked = true
			m.tokens = 0
			m.cost = 0
			err = errors.New("provider usage violated reservation; admission disabled")
		}
		m.mu.Unlock()
		if !safe || !rejected.Retry || attempt+1 == m.cfg.Attempts {
			return out, err
		}
		delay := time.Duration(attempt+1) * 100 * time.Millisecond
		if m.cfg.MinInterval > delay {
			delay = m.cfg.MinInterval
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Response{}, ctx.Err()
		case <-timer.C:
		}
	}
	panic("unreachable")
}
func (m *Manager) invoke(ctx context.Context, r Request) (out Response, err error) {
	ctx, end := telemetry.Begin(ctx, "provider")
	defer func() {
		if err != nil {
			end("failed")
		} else {
			end("ok")
		}
	}()
	defer func() {
		if recover() != nil {
			err = errors.New("provider panicked; usage unknown")
		}
	}()
	return m.provider.Complete(ctx, r)
}
