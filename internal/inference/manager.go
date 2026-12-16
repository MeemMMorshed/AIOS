// Package inference owns shared admission and conservative usage accounting.
package inference

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrBudget = errors.New("inference allowance exhausted")
var ErrBusy = errors.New("inference capacity unavailable")

type Request struct {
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
}
type Snapshot struct {
	RemainingTokens, RemainingCost int64
	Active                         int
}

func New(c Config, p Provider) (*Manager, error) {
	if p == nil || c.Tokens < 0 || c.Cost < 0 || c.Concurrency < 1 || c.Attempts < 1 || c.Attempts > 10 || c.Timeout <= 0 || c.MinInterval < 0 {
		return nil, errors.New("invalid inference configuration")
	}
	return &Manager{cfg: c, provider: p, tokens: c.Tokens, cost: c.Cost}, nil
}
func (m *Manager) Stats() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Snapshot{m.tokens, m.cost, m.active}
}

// Complete requires trusted upper bounds, including prompt tokens and maximum output.
// Cost uses caller-defined integer currency units. Unknown usage retains the reserve.
func (m *Manager) Complete(ctx context.Context, r Request, tokenBound, costBound int64) (Response, error) {
	if r.Model == "" || r.MaxTokens <= 0 || tokenBound < r.MaxTokens || costBound < 0 {
		return Response{}, errors.New("invalid inference request bounds")
	}
	for attempt := 0; attempt < m.cfg.Attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		m.mu.Lock()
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
		m.next = time.Now().Add(m.cfg.MinInterval)
		m.mu.Unlock()
		callCtx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
		out, err := m.invoke(callCtx, r)
		cancel()
		var rejected *Rejected
		safe := errors.As(err, &rejected) && rejected != nil
		m.mu.Lock()
		m.active--
		if safe {
			m.tokens += tokenBound
			m.cost += costBound
		} else if out.UsageKnown && out.Tokens >= 0 && out.Cost >= 0 && out.Tokens <= tokenBound && out.Cost <= costBound {
			m.tokens += tokenBound - out.Tokens
			m.cost += costBound - out.Cost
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
	defer func() {
		if recover() != nil {
			err = errors.New("provider panicked; usage unknown")
		}
	}()
	return m.provider.Complete(ctx, r)
}
