// Package scheduler selects cooperative work; callers serialize policy access.
package scheduler

import (
	"errors"
	"time"
)

// Work is an immutable view of queued work; slice order breaks ties.
type Work struct {
	ID, Agent string
	Priority  int
	Tokens    int64
	ReadyAt   time.Time
}

// Policy selects and accounts for one dispatch, or returns -1 if nothing fits.
// The owner must serialize calls and dispatch the selected work atomically.
type Policy interface {
	Select([]Work, time.Time, int64) int
}
type policy struct {
	name  string
	aging time.Duration
	turns map[string]uint64
	turn  uint64
}

func New(name string, aging time.Duration) (Policy, error) {
	if name == "" {
		name = "fcfs"
	}
	switch name {
	case "fcfs", "rr", "priority", "token":
	default:
		return nil, errors.New("policy must be fcfs, rr, priority, or token")
	}
	if aging <= 0 {
		return nil, errors.New("aging interval must be positive")
	}
	return &policy{name: name, aging: aging, turns: make(map[string]uint64)}, nil
}

func (p *policy) Select(queue []Work, now time.Time, capacity int64) int {
	best := -1
	for i, w := range queue {
		if w.Tokens < 0 || w.Tokens > capacity {
			continue
		}
		// FCFS is defined by queue order. Later candidates cannot improve the
		// first eligible choice; avoid scanning or computing aging for them.
		if p.name == "fcfs" {
			return i
		}
		if best < 0 {
			best = i
			continue
		}
		b := queue[best]
		aged, old := now.Sub(w.ReadyAt) >= p.aging, now.Sub(b.ReadyAt) >= p.aging
		if p.name == "priority" || p.name == "token" {
			if aged || old {
				if aged && (!old || w.ReadyAt.Before(b.ReadyAt)) {
					best = i
				}
				continue
			}
		}
		switch p.name {
		case "rr":
			if p.turns[w.Agent] < p.turns[b.Agent] {
				best = i
			}
		case "priority":
			if w.Priority > b.Priority {
				best = i
			}
		case "token":
			if w.Tokens < b.Tokens {
				best = i
			}
		}
	}
	if best >= 0 && p.name == "rr" {
		p.turn++
		p.turns[queue[best].Agent] = p.turn
	}
	return best
}
