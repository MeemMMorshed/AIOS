// Package recovery provides PostgreSQL-backed execution records and fenced commits.
// All APIs are trusted host APIs; callers must enforce any remote authorization.
package recovery

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

var (
	ErrInvalid   = errors.New("invalid durable record or incompatible version")
	ErrNotFound  = errors.New("durable record not found")
	ErrNoWork    = errors.New("no eligible durable work")
	ErrFence     = errors.New("expired or superseded durable assignment")
	ErrConflict  = errors.New("durable state conflict")
	ErrBudget    = errors.New("durable allowance exhausted")
	ErrUncertain = errors.New("external outcome requires reconciliation")
)

const MaxPayload = 1 << 20
const SchemaVersion = 1

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)

type Spec struct {
	Name, Program, CodeVersion          string
	Checkpoint                          json.RawMessage
	TokenBudget, CostBudget, CallBudget int64
}

// Run is a detached durable snapshot. One run owns one stable agent identity.
// Checkpoint is application state, not a Go/Python stack or an in-memory manager.
type Run struct {
	Spec
	ID, AgentID                       string
	SchemaVersion                     int
	State                             process.State
	Step, Version, Generation         int64
	LeaseOwner                        string
	LeaseUntil                        time.Time
	TokensCharged, CostCharged, Calls int64
	PauseRequested, CancelRequested   bool
	CreatedAt, UpdatedAt              time.Time
}

type Lease struct {
	RunID, Owner string
	Generation   int64
}

func (r Run) Lease() Lease { return Lease{r.ID, r.LeaseOwner, r.Generation} }

// Pure permits replay only for deterministic computation without external effects,
// model calls or resource consumption. The host classifies this, never an agent.
type Intent struct {
	Name                  string
	Input                 json.RawMessage
	Pure                  bool
	TokenBound, CostBound int64
}

type Operation struct {
	Intent
	ID, RunID         string
	Step, Attempts    int64
	State             string
	Outcome           *Outcome
	ReconciliationRef string
}

type Outcome struct {
	Checkpoint, Result json.RawMessage
	Next               process.State
	UsageKnown         bool
	Tokens, Cost       int64
}

type Event struct {
	Version    int64
	At         time.Time
	State      process.State
	Action     string
	Generation int64
}

func payload(b json.RawMessage) bool { return len(b) > 0 && len(b) <= MaxPayload && json.Valid(b) }
func validIntent(i Intent) bool {
	return identifier.MatchString(i.Name) && payload(i.Input) && i.TokenBound >= 0 && i.CostBound >= 0 && (!i.Pure || (i.TokenBound == 0 && i.CostBound == 0))
}
func validOutcome(o Outcome, op Operation) bool {
	return payload(o.Checkpoint) && payload(o.Result) && (o.Next == process.Ready || o.Next == process.Waiting || o.Next == process.Completed || o.Next == process.Failed) && o.Tokens >= 0 && o.Cost >= 0 && o.Tokens <= op.TokenBound && o.Cost <= op.CostBound && (o.UsageKnown || (o.Tokens == 0 && o.Cost == 0))
}
func validTTL(ttl time.Duration) bool { return ttl >= 100*time.Millisecond && ttl <= time.Hour }
