// Package tools enforces host-owned authority around untrusted tool requests.
// Sessions are capabilities issued by trusted host code, not authenticated RPCs.
package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
	"regexp"
	"sync"
	"time"
)

var (
	ErrDenied    = errors.New("tool access denied")
	ErrArguments = errors.New("invalid tool arguments")
	ErrApproval  = errors.New("exact operation approval required")
	ErrReplay    = errors.New("operation already dispatched")
	ErrQuota     = errors.New("tool quota or capacity exhausted")
	ErrOutput    = errors.New("invalid or oversized tool output")
	ErrExecution = errors.New("tool execution failed; reconcile before retry")
)

type Handler func(context.Context, json.RawMessage) (json.RawMessage, error)

// Definition is immutable after New. Validate is a trusted, strict schema validator.
// Resource identifies a host-configured root or MCP server, never a caller URL.
type Definition struct {
	Name, Version, Description, Resource, Effects string
	InputSchema, OutputSchema                     json.RawMessage
	Restricted, ReadOnly                          bool
	Timeout                                       time.Duration
	MaxInput, MaxOutput, Calls, Concurrency       int
	Validate                                      func(json.RawMessage) error
	ValidateOutput                                func(json.RawMessage) error
	Execute                                       Handler
}

type Request struct {
	OperationID, Tool string
	Arguments         json.RawMessage
}

type Event struct {
	Sequence                                              uint64
	At                                                    time.Time
	Principal, RunID, OperationID, Tool, Version, Outcome string
}

type account struct {
	version       uint64
	grants        map[string]bool
	calls, active map[string]int
}
type operationKey struct{ principal, run, operation string }
type operation struct {
	digest     string
	policy     uint64
	expires    time.Time
	dispatched bool
}

type Executor struct {
	mu                            sync.Mutex
	definitions                   map[string]Definition
	accounts                      map[string]*account
	operations                    map[operationKey]operation
	events                        []Event
	sequence                      uint64
	active, concurrency, capacity int
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)

// New bounds retained principals, operations and audit events independently by capacity.
// Reaching the operation cap fails closed; records are never evicted to enable replay.
func New(definitions []Definition, concurrency, capacity int) (*Executor, error) {
	if concurrency < 1 || capacity < 1 {
		return nil, ErrArguments
	}
	e := &Executor{definitions: map[string]Definition{}, accounts: map[string]*account{}, operations: map[operationKey]operation{}, concurrency: concurrency, capacity: capacity}
	for _, d := range definitions {
		if !d.ReadOnly && !d.Restricted {
			return nil, ErrArguments
		}
		if !identifier.MatchString(d.Name) || !identifier.MatchString(d.Version) || d.Resource == "" || d.Effects == "" || d.Description == "" || d.Timeout <= 0 || d.MaxInput < 1 || d.MaxOutput < 1 || d.Calls < 1 || d.Concurrency < 1 || d.Validate == nil || d.ValidateOutput == nil || d.Execute == nil || !json.Valid(d.InputSchema) || !json.Valid(d.OutputSchema) {
			return nil, ErrArguments
		}
		if _, exists := e.definitions[d.Name]; exists {
			return nil, ErrArguments
		}
		d.InputSchema = append(json.RawMessage(nil), d.InputSchema...)
		d.OutputSchema = append(json.RawMessage(nil), d.OutputSchema...)
		e.definitions[d.Name] = d
	}
	return e, nil
}

// SetGrants replaces host policy, invalidates pending approvals, and never refills quota.
// A grant covers precisely the resource pinned in the named definition.
func (e *Executor) SetGrants(principal string, names []string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !identifier.MatchString(principal) {
		return ErrArguments
	}
	g := make(map[string]bool, len(names))
	for _, name := range names {
		if _, ok := e.definitions[name]; !ok {
			return ErrDenied
		}
		g[name] = true
	}
	a := e.accounts[principal]
	if a == nil {
		if len(e.accounts) >= e.capacity {
			return ErrQuota
		}
		a = &account{calls: map[string]int{}, active: map[string]int{}}
		e.accounts[principal] = a
	}
	a.version++
	a.grants = g
	return nil
}

type Session struct {
	executor       *Executor
	principal, run string
}

// ForPrincipal must only be called using a trusted runtime assignment.
func (e *Executor) ForPrincipal(principal, run string) (*Session, error) {
	if !identifier.MatchString(principal) || !identifier.MatchString(run) {
		return nil, ErrArguments
	}
	return &Session{e, principal, run}, nil
}

func (e *Executor) validate(r Request) (Definition, Request, error) {
	d, ok := e.definitions[r.Tool]
	if !ok {
		return d, r, ErrDenied
	}
	if !identifier.MatchString(r.OperationID) || len(r.Arguments) > d.MaxInput || !json.Valid(r.Arguments) {
		return d, r, ErrArguments
	}
	// Own bytes before validation, hashing and dispatch. Callers must not mutate during entry.
	r.Arguments = append(json.RawMessage(nil), r.Arguments...)
	if d.Validate(r.Arguments) != nil {
		return d, r, ErrArguments
	}
	return d, r, nil
}

func digest(d Definition, r Request) string {
	// Exact bytes intentionally bind approval, including whitespace and numeric spelling.
	b, _ := json.Marshal([]string{d.Name, d.Version, d.Resource, string(r.Arguments)})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Approve is a host/operator API. Never expose it to an agent Session.
func (e *Executor) Approve(principal, run string, request Request, expires time.Time) error {
	if !identifier.MatchString(principal) || !identifier.MatchString(run) {
		return ErrArguments
	}
	d, r, err := e.validate(request)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.accounts[principal]
	if a == nil || !a.grants[d.Name] {
		return ErrDenied
	}
	if !expires.After(time.Now()) || expires.After(time.Now().Add(24*time.Hour)) {
		return ErrArguments
	}
	k := operationKey{principal, run, r.OperationID}
	if old, ok := e.operations[k]; ok {
		if old.dispatched {
			return ErrReplay
		}
	} else if len(e.operations) >= e.capacity {
		return ErrQuota
	}
	e.operations[k] = operation{digest: digest(d, r), policy: a.version, expires: expires}
	e.record(principal, run, r, d, "approved")
	return nil
}

func (s *Session) Execute(ctx context.Context, request Request) (out json.RawMessage, err error) {
	ctx, end := telemetry.Begin(ctx, "tool")
	defer func() {
		result := "failed"
		switch {
		case err == nil:
			result = "ok"
		case errors.Is(err, ErrDenied):
			result = "denied"
			telemetry.From(ctx).Event("permission_denied")
		case errors.Is(err, ErrApproval):
			result = "approval_required"
		case errors.Is(err, ErrQuota):
			result = "quota"
		}
		end(result)
	}()
	e := s.executor
	d, r, err := e.validate(request)
	e.mu.Lock()
	deny := func(reason error) (json.RawMessage, error) {
		e.record(s.principal, s.run, r, d, code(reason))
		e.mu.Unlock()
		return nil, reason
	}
	if err != nil {
		return deny(err)
	}
	if err = ctx.Err(); err != nil {
		return deny(err)
	}
	a := e.accounts[s.principal]
	if a == nil || !a.grants[d.Name] {
		return deny(ErrDenied)
	}
	k := operationKey{s.principal, s.run, r.OperationID}
	op, exists := e.operations[k]
	if op.dispatched {
		return deny(ErrReplay)
	}
	if d.Restricted && (!exists || op.digest != digest(d, r) || op.policy != a.version || !time.Now().Before(op.expires)) {
		return deny(ErrApproval)
	}
	if a.calls[d.Name] >= d.Calls || a.active[d.Name] >= d.Concurrency || e.active >= e.concurrency || (!exists && len(e.operations) >= e.capacity) {
		return deny(ErrQuota)
	}
	// Dispatch is the authorization linearization point. Revocation cannot undo effects already admitted.
	e.operations[k] = operation{dispatched: true}
	a.calls[d.Name]++
	a.active[d.Name]++
	e.active++
	e.record(s.principal, s.run, r, d, "dispatched")
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			out = nil
			err = ErrExecution
		}
		if ctx.Err() != nil {
			out = nil
			err = ctx.Err()
		}
		e.mu.Lock()
		a.active[d.Name]--
		e.active--
		e.record(s.principal, s.run, r, d, code(err))
		e.mu.Unlock()
	}()
	out, err = d.Execute(ctx, r.Arguments)
	if err != nil {
		return nil, ErrExecution
	}
	if len(out) > d.MaxOutput || !json.Valid(out) || d.ValidateOutput(out) != nil {
		return nil, ErrOutput
	}
	return append(json.RawMessage(nil), out...), nil
}

func code(err error) string {
	switch {
	case err == nil:
		return "succeeded"
	case errors.Is(err, ErrDenied):
		return "denied"
	case errors.Is(err, ErrArguments):
		return "invalid_arguments"
	case errors.Is(err, ErrApproval):
		return "approval_required"
	case errors.Is(err, ErrReplay):
		return "replay"
	case errors.Is(err, ErrQuota):
		return "quota"
	case errors.Is(err, ErrOutput):
		return "invalid_output"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	default:
		return "failed"
	}
}

func safeID(s string) string {
	if identifier.MatchString(s) {
		return s
	}
	return "invalid"
}
func (e *Executor) record(principal, run string, r Request, d Definition, outcome string) {
	e.sequence++
	ev := Event{e.sequence, time.Now().UTC(), principal, run, safeID(r.OperationID), safeID(r.Tool), d.Version, outcome}
	if len(e.events) == e.capacity {
		copy(e.events, e.events[1:])
		e.events[len(e.events)-1] = ev
	} else {
		e.events = append(e.events, ev)
	}
}

// Audit returns a host-only snapshot. Sequence gaps reveal ring truncation.
func (e *Executor) Audit() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Event(nil), e.events...)
}

func (e *Executor) Usage(principal, tool string) (calls, active int, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.accounts[principal]
	if a == nil {
		return 0, 0, fmt.Errorf("unknown account")
	}
	return a.calls[tool], a.active[tool], nil
}
