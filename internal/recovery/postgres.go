package recovery

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed schema.sql
var schema string

//go:embed workflow.sql
var workflowSchema string

type Store struct{ db *sql.DB }

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(16)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(62451968)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT max(version) FROM aios_recovery_schema").Scan(&version); err != nil {
		return err
	}
	if version > MigrationVersion {
		return ErrInvalid
	}
	if version < 2 {
		if _, err = tx.ExecContext(ctx, workflowSchema); err != nil {
			return err
		}
		version = 2
	}
	if version != MigrationVersion {
		return ErrInvalid
	}
	return tx.Commit()
}

func newID() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

func recordError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && len(pg.Code) >= 2 && pg.Code[:2] == "22" {
		return ErrInvalid
	}
	return err
}

func (s *Store) Create(ctx context.Context, spec Spec) (Run, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	r, err := create(ctx, tx, spec, "", "", 0)
	if err != nil {
		return Run{}, err
	}
	if err = tx.Commit(); err != nil {
		return Run{}, err
	}
	return r, nil
}

func create(ctx context.Context, tx *sql.Tx, spec Spec, root, parent string, depth int) (Run, error) {
	if !validCapabilities(spec.Capabilities) || !identifier.MatchString(spec.Program) || !identifier.MatchString(spec.CodeVersion) || len(spec.Name) == 0 || len(spec.Name) > 256 || !payload(spec.Checkpoint) || spec.TokenBudget < 0 || spec.CostBudget < 0 || spec.CallBudget < 1 {
		return Run{}, ErrInvalid
	}
	id, err := newID()
	if err != nil {
		return Run{}, err
	}
	agent, err := newID()
	if err != nil {
		return Run{}, err
	}
	if root == "" {
		root = id
	}
	r := Run{Spec: spec, ID: id, AgentID: agent, SchemaVersion: SchemaVersion, State: process.Created, RootID: root, ParentID: parent, Depth: depth}
	if err = tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&r.CreatedAt); err != nil {
		return Run{}, err
	}
	r.UpdatedAt = r.CreatedAt
	r.LeaseUntil = r.CreatedAt
	r.Version = 1
	b, _ := json.Marshal(r)
	if err = tx.QueryRowContext(ctx, `INSERT INTO aios_durable_runs(id,program,code_version,state,lease_until,document) VALUES($1,$2,$3,$4,$5,$6) RETURNING document`, id, r.Program, r.CodeVersion, r.State, r.LeaseUntil, b).Scan(&b); err != nil {
		return Run{}, recordError(err)
	}
	if r, err = decodeRun(b); err != nil {
		return Run{}, err
	}
	if err = event(ctx, tx, r, "registered"); err != nil {
		return Run{}, err
	}
	return detached(r), nil
}

func detached(r Run) Run { r.Checkpoint = append(json.RawMessage(nil), r.Checkpoint...); return r }

func decodeRun(b []byte) (Run, error) {
	var r Run
	if json.Unmarshal(b, &r) != nil || r.SchemaVersion != SchemaVersion || !payload(r.Checkpoint) {
		return Run{}, ErrInvalid
	}
	if r.RootID == "" {
		r.RootID = r.ID
	}
	return r, nil
}

func (s *Store) Get(ctx context.Context, id string) (Run, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, "SELECT document FROM aios_durable_runs WHERE id=$1", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	return decodeRun(b)
}

func load(ctx context.Context, tx *sql.Tx, id string) (Run, time.Time, error) {
	var b []byte
	var now time.Time
	if _, err := lockWorkflow(ctx, tx, id, false); err != nil {
		return Run{}, now, err
	}
	err := tx.QueryRowContext(ctx, "SELECT document FROM aios_durable_runs WHERE id=$1 FOR UPDATE", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, now, ErrNotFound
	}
	if err != nil {
		return Run{}, now, err
	}
	r, err := decodeRun(b)
	if err != nil {
		return r, now, err
	}
	// Read database time after acquiring the lock, never a pre-lock transaction timestamp.
	err = tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&now)
	return r, now, err
}
func fenced(r Run, l Lease, now time.Time) error {
	if r.State != process.Running || r.LeaseOwner != l.Owner || r.Generation != l.Generation || !r.LeaseUntil.After(now) {
		return ErrFence
	}
	return nil
}
func event(ctx context.Context, tx *sql.Tx, r Run, action string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO aios_durable_events(run_id,version,state,action,generation) VALUES($1,$2,$3,$4,$5)`, r.ID, r.Version, r.State, action, r.Generation)
	return err
}
func save(ctx context.Context, tx *sql.Tx, r *Run, action string) error {
	r.Version++
	if err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&r.UpdatedAt); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `UPDATE aios_durable_runs SET state=$2,lease_until=$3,document=$4,updated_at=clock_timestamp() WHERE id=$1 RETURNING document`, r.ID, r.State, r.LeaseUntil, b).Scan(&b); err != nil {
		return recordError(err)
	}
	if _, err = decodeRun(b); err != nil {
		return err
	}
	return event(ctx, tx, *r, action)
}
func clearLease(r *Run) { r.LeaseOwner = ""; r.LeaseUntil = time.Unix(0, 0).UTC() }

func readOperation(ctx context.Context, tx *sql.Tx, id string, step int64) (Operation, error) {
	var b []byte
	err := tx.QueryRowContext(ctx, "SELECT document FROM aios_operations WHERE run_id=$1 AND step=$2", id, step).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, ErrNotFound
	}
	if err != nil {
		return Operation{}, err
	}
	var op Operation
	if err = json.Unmarshal(b, &op); err != nil {
		return Operation{}, ErrInvalid
	}
	return op, nil
}
func writeOperation(ctx context.Context, tx *sql.Tx, op Operation) error {
	b, err := json.Marshal(op)
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO aios_operations(run_id,step,document) VALUES($1,$2,$3) ON CONFLICT(run_id,step) DO UPDATE SET document=excluded.document RETURNING document`, op.RunID, op.Step, b).Scan(&b)
	if err != nil {
		return recordError(err)
	}
	var stored Operation
	if json.Unmarshal(b, &stored) != nil || !validIntent(stored.Intent) || (stored.Outcome != nil && !validOutcome(*stored.Outcome, stored)) {
		return ErrInvalid
	}
	return nil
}

// Claim uses row locks and SKIP LOCKED to claim one run without queuing a goroutine
// per run. Expired external dispatches are parked; they are never replayed here.
func (s *Store) Claim(ctx context.Context, program, version, owner string, ttl time.Duration) (Run, error) {
	if !identifier.MatchString(owner) || !identifier.MatchString(program) || !identifier.MatchString(version) || !validTTL(ttl) {
		return Run{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	id, err := claimCandidate(ctx, tx, program, version)
	if err != nil {
		return Run{}, err
	}
	r, now, err := load(ctx, tx, id)
	if err != nil {
		return Run{}, err
	}
	if r.State == process.Running {
		r.Recovered = true
		op, e := readOperation(ctx, tx, id, r.Step)
		if e != nil && !errors.Is(e, ErrNotFound) {
			return Run{}, e
		}
		if e == nil && op.State == "in_flight" {
			if !op.Pure {
				op.State = "unknown"
				r.State = process.Suspended
				clearLease(&r)
				if err = writeOperation(ctx, tx, op); err != nil {
					return Run{}, err
				}
				if err = save(ctx, tx, &r, "outcome_unknown"); err != nil {
					return Run{}, err
				}
				if err = tx.Commit(); err != nil {
					return Run{}, err
				}
				return r, ErrUncertain
			}
			op.State = "pending"
			if err = writeOperation(ctx, tx, op); err != nil {
				return Run{}, err
			}
		}
	}
	if r.CancelRequested || r.PauseRequested {
		if r.CancelRequested {
			r.State = process.Cancelled
		} else {
			r.State = process.Suspended
		}
		clearLease(&r)
		if err = save(ctx, tx, &r, "control_recovered"); err != nil {
			return Run{}, err
		}
		if err = finishWorkflow(ctx, tx, &r); err != nil {
			return Run{}, err
		}
		if err = tx.Commit(); err != nil {
			return Run{}, err
		}
		return r, ErrNoWork
	}
	r.Generation++
	r.LeaseOwner = owner
	r.LeaseUntil = now.Add(ttl)
	r.State = process.Running
	if err = save(ctx, tx, &r, "claimed"); err != nil {
		return Run{}, err
	}
	if err = tx.Commit(); err != nil {
		return Run{}, err
	}
	return r, nil
}

// Renew returns current control flags so the owner can cancel cooperative execution.
func (s *Store) Renew(ctx context.Context, l Lease, ttl time.Duration) (Run, error) {
	if !validTTL(ttl) {
		return Run{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return Run{}, err
	}
	if err = fenced(r, l, now); err != nil {
		return Run{}, err
	}
	r.LeaseUntil = now.Add(ttl)
	// Heartbeats update the lease without creating unbounded event history.
	b, _ := json.Marshal(r)
	if _, err = tx.ExecContext(ctx, "UPDATE aios_durable_runs SET lease_until=$2,document=$3 WHERE id=$1", r.ID, r.LeaseUntil, b); err != nil {
		return Run{}, err
	}
	if err = tx.Commit(); err != nil {
		return Run{}, err
	}
	return r, nil
}

func (s *Store) Plan(ctx context.Context, l Lease, intent Intent) (Operation, error) {
	if !validIntent(intent) {
		return Operation{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Operation{}, err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return Operation{}, err
	}
	if err = fenced(r, l, now); err != nil {
		return Operation{}, err
	}
	old, err := readOperation(ctx, tx, r.ID, r.Step)
	if err == nil {
		return old, ErrConflict
	}
	if !errors.Is(err, ErrNotFound) {
		return Operation{}, err
	}
	op := Operation{Intent: intent, ID: fmt.Sprintf("%s:%d", r.ID, r.Step), RunID: r.ID, Step: r.Step, State: "pending"}
	if err = writeOperation(ctx, tx, op); err != nil {
		return Operation{}, err
	}
	if err = save(ctx, tx, &r, "operation_planned"); err != nil {
		return Operation{}, err
	}
	if err = tx.Commit(); err != nil {
		return Operation{}, err
	}
	return op, nil
}

func (s *Store) Operation(ctx context.Context, id string, step int64) (Operation, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Operation{}, err
	}
	defer tx.Rollback()
	return readOperation(ctx, tx, id, step)
}

func (s *Store) Dispatch(ctx context.Context, l Lease) (Operation, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Operation{}, err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return Operation{}, err
	}
	if err = fenced(r, l, now); err != nil {
		return Operation{}, err
	}
	if r.CancelRequested || r.PauseRequested {
		return Operation{}, ErrConflict
	}
	op, err := readOperation(ctx, tx, r.ID, r.Step)
	if err != nil {
		return Operation{}, err
	}
	if op.State != "pending" {
		return Operation{}, ErrConflict
	}
	if r.Calls >= r.CallBudget-r.ReservedCalls || op.TokenBound > r.TokenBudget-r.TokensCharged-r.ReservedTokens || op.CostBound > r.CostBudget-r.CostCharged-r.ReservedCost {
		return Operation{}, ErrBudget
	}
	r.Calls++
	r.TokensCharged += op.TokenBound
	r.CostCharged += op.CostBound
	op.State = "in_flight"
	op.Attempts++
	if err = writeOperation(ctx, tx, op); err != nil {
		return Operation{}, err
	}
	if err = save(ctx, tx, &r, "operation_dispatched"); err != nil {
		return Operation{}, err
	}
	if err = tx.Commit(); err != nil {
		return Operation{}, err
	}
	return op, nil
}

func complete(ctx context.Context, tx *sql.Tx, r *Run, op *Operation, outcome Outcome, action string) error {
	if !validOutcome(outcome, *op) {
		return ErrInvalid
	}
	if outcome.UsageKnown {
		r.TokensCharged -= op.TokenBound - outcome.Tokens
		r.CostCharged -= op.CostBound - outcome.Cost
	}
	if err := applyActions(ctx, tx, r, outcome.Actions); err != nil {
		return err
	}
	op.Outcome = &outcome
	op.State = "succeeded"
	if outcome.Next == process.Failed {
		op.State = "failed"
	}
	r.Checkpoint = append(json.RawMessage(nil), outcome.Checkpoint...)
	r.Step++
	r.State = outcome.Next
	if r.State == process.Completed && r.ReservedCalls > 0 {
		return ErrDelegation
	}
	if r.State == process.Waiting {
		var available bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM aios_messages WHERE recipient=$1 AND state='delivered' AND expires_at>clock_timestamp())`, r.ID).Scan(&available); err != nil {
			return err
		}
		if available {
			r.State = process.Ready
		}
	}
	if r.CancelRequested {
		r.State = process.Cancelled
	} else if r.State == process.Ready && r.PauseRequested {
		r.State = process.Suspended
	}
	clearLease(r)
	if err := writeOperation(ctx, tx, *op); err != nil {
		return err
	}
	if err := save(ctx, tx, r, action); err != nil {
		return err
	}
	return finishWorkflow(ctx, tx, r)
}

// Complete atomically stores outcome, settled usage, next state and checkpoint.
func (s *Store) Complete(ctx context.Context, l Lease, outcome Outcome) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return err
	}
	if err = fenced(r, l, now); err != nil {
		return err
	}
	op, err := readOperation(ctx, tx, r.ID, r.Step)
	if err != nil {
		return err
	}
	if op.State != "in_flight" {
		return ErrConflict
	}
	if err = complete(ctx, tx, &r, &op, outcome, "operation_committed"); err != nil {
		return err
	}
	return tx.Commit()
}

// Abandon retains every dispatched charge. External effects become unknown even
// when the worker reports an error. interrupted pure work may resume from input.
func (s *Store) Abandon(ctx context.Context, l Lease, interrupted bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return err
	}
	if err = fenced(r, l, now); err != nil {
		return err
	}
	op, e := readOperation(ctx, tx, r.ID, r.Step)
	if e != nil && !errors.Is(e, ErrNotFound) {
		return e
	}
	action := "step_failed"
	r.State = process.Failed
	if (errors.Is(e, ErrNotFound) || (e == nil && op.State == "pending")) && (r.PauseRequested || r.CancelRequested) {
		interrupted = true
	}
	if e == nil && op.State == "in_flight" && !op.Pure {
		op.State = "unknown"
		r.State = process.Suspended
		action = "outcome_unknown"
	} else {
		if interrupted {
			r.State = process.Ready
			action = "step_interrupted"
		}
		if r.CancelRequested {
			r.State = process.Cancelled
		} else if r.PauseRequested {
			r.State = process.Suspended
		}
		if e == nil {
			if interrupted {
				op.State = "pending"
			} else {
				op.State = "failed"
			}
		}
	}
	clearLease(&r)
	if e == nil {
		if err = writeOperation(ctx, tx, op); err != nil {
			return err
		}
	}
	if err = save(ctx, tx, &r, action); err != nil {
		return err
	}
	if err = finishWorkflow(ctx, tx, &r); err != nil {
		return err
	}
	return tx.Commit()
}

// Resolve is an explicit operator reconciliation using an external receipt/status
// lookup. Version and operation ID bind the decision; it never blindly replays.
func (s *Store) Resolve(ctx context.Context, id string, version int64, operationID, receipt string, outcome Outcome) error {
	if !identifier.MatchString(receipt) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, _, err := load(ctx, tx, id)
	if err != nil {
		return err
	}
	if r.Version != version || r.State != process.Suspended || r.LeaseOwner != "" {
		return ErrConflict
	}
	op, err := readOperation(ctx, tx, id, r.Step)
	if err != nil {
		return err
	}
	if op.State != "unknown" || op.ID != operationID {
		return ErrConflict
	}
	op.ReconciliationRef = receipt
	if err = complete(ctx, tx, &r, &op, outcome, "operation_reconciled"); err != nil {
		return err
	}
	return tx.Commit()
}

// Control never resumes an unresolved operation. Cancellation after external
// dispatch may require reconciliation before the run can be marked Cancelled.
func (s *Store) Control(ctx context.Context, id, action string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, _, err := load(ctx, tx, id)
	if err != nil {
		return err
	}
	op, e := readOperation(ctx, tx, id, r.Step)
	if e != nil && !errors.Is(e, ErrNotFound) {
		return e
	}
	unknown := e == nil && op.State == "unknown"
	if unknown && action != "cancel" {
		return ErrUncertain
	}
	switch action {
	case "start":
		if r.State != process.Created {
			return ErrConflict
		}
		r.State = process.Ready
	case "wake":
		if r.State != process.Waiting {
			return ErrConflict
		}
		r.State = process.Ready
		if r.PauseRequested {
			r.State = process.Suspended
		}
	case "resume":
		if r.State != process.Suspended {
			return ErrConflict
		}
		r.State = process.Ready
		r.PauseRequested = false
	case "pause":
		if r.State != process.Ready && r.State != process.Running && r.State != process.Waiting {
			return ErrConflict
		}
		r.PauseRequested = true
		if r.State == process.Ready {
			r.State = process.Suspended
		}
	case "cancel":
		if r.State.Terminal() {
			return ErrConflict
		}
		r.CancelRequested = true
		if r.State != process.Running && !unknown {
			r.State = process.Cancelled
		}
	default:
		return ErrInvalid
	}
	if err = save(ctx, tx, &r, action); err != nil {
		return err
	}
	if action == "cancel" {
		if err = cancelChildren(ctx, tx, r); err != nil {
			return err
		}
	}
	if err = finishWorkflow(ctx, tx, &r); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) History(ctx context.Context, id string, after int64, limit int) ([]Event, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT version,at,state,action,generation FROM aios_durable_events WHERE run_id=$1 AND version>$2 ORDER BY version LIMIT $3`, id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.Version, &e.At, &e.State, &e.Action, &e.Generation); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
