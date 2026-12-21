package recovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

func applyActions(ctx context.Context, tx *sql.Tx, r *Run, a *Actions) error {
	if a == nil {
		return nil
	}
	if !validActions(a) {
		return ErrInvalid
	}
	if r.CancelRequested && (len(a.Send) > 0 || len(a.Delegate) > 0) {
		return ErrDenied
	}
	for _, ack := range a.Acknowledge {
		if err := acknowledge(ctx, tx, *r, ack); err != nil {
			return err
		}
	}
	for _, d := range a.Delegate {
		if err := delegate(ctx, tx, r, d); err != nil {
			return err
		}
	}
	for _, m := range a.Send {
		if err := send(ctx, tx, *r, m, false); err != nil {
			return err
		}
	}
	return nil
}

func delegate(ctx context.Context, tx *sql.Tx, parent *Run, d Delegation) error {
	if !identifier.MatchString(d.ID) || !validCapabilities(d.Spec.Capabilities) {
		return ErrInvalid
	}
	b, err := json.Marshal(d.Spec)
	if err != nil {
		return ErrInvalid
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT request=$3::jsonb FROM aios_delegations WHERE parent_id=$1 AND request_id=$2`, parent.ID, d.ID, b).Scan(&same)
	if err == nil {
		if !same {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return recordError(err)
	}
	if parent.CancelRequested || !HasCapabilities(parent.Capabilities, []string{"spawn:" + d.Spec.Program + ":" + d.Spec.CodeVersion}) || !HasCapabilities(parent.Capabilities, d.Spec.Capabilities) {
		return ErrDenied
	}
	p, err := policy(ctx, tx, parent.RootID)
	if err != nil {
		return err
	}
	if parent.Depth >= p.MaxDepth {
		return ErrDelegation
	}
	if d.Spec.TokenBudget < 0 || d.Spec.CostBudget < 0 || d.Spec.CallBudget < 1 {
		return ErrInvalid
	}
	if d.Spec.TokenBudget > parent.TokenBudget-parent.TokensCharged-parent.ReservedTokens || d.Spec.CostBudget > parent.CostBudget-parent.CostCharged-parent.ReservedCost || d.Spec.CallBudget > parent.CallBudget-parent.Calls-parent.ReservedCalls {
		return ErrBudget
	}
	used, err := mailboxUsed(ctx, tx, parent.ID)
	if err != nil {
		return err
	}
	if used >= p.MailboxCapacity {
		return ErrMailbox
	}
	result, err := tx.ExecContext(ctx, `UPDATE aios_workflows SET descendants=descendants+1,outstanding=outstanding+1,messages=messages+1 WHERE root_id=$1 AND descendants<$2 AND outstanding<$3 AND messages<$4`, parent.RootID, p.MaxDescendants, p.MaxOutstanding, p.MaxMessages)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return ErrDelegation
	}
	child, err := create(ctx, tx, d.Spec, parent.RootID, parent.ID, parent.Depth+1)
	if err != nil {
		return err
	}
	child.State = process.Ready
	if err = save(ctx, tx, &child, "delegated"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO aios_delegations(parent_id,request_id,child_id,root_id,request) VALUES($1,$2,$3,$4,$5)`, parent.ID, d.ID, child.ID, parent.RootID, b); err != nil {
		return recordError(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO aios_routes(sender,recipient) VALUES($1,$2),($2,$1) ON CONFLICT DO NOTHING`, parent.ID, child.ID); err != nil {
		return err
	}
	parent.ReservedTokens += child.TokenBudget
	parent.ReservedCost += child.CostBudget
	parent.ReservedCalls += child.CallBudget
	return nil
}

// Children exposes direct-child status and explicit results, never child memory or
// checkpoints. Requests are scoped by the parent's current fenced assignment.
func (s *Store) Children(ctx context.Context, l Lease, after string, limit int) ([]Child, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return nil, err
	}
	if err = fenced(r, l, now); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.request_id,r.document,d.settled FROM aios_delegations d JOIN aios_durable_runs r ON r.id=d.child_id WHERE d.parent_id=$1 AND d.request_id>$2 ORDER BY d.request_id LIMIT $3`, r.ID, after, limit)
	if err != nil {
		return nil, err
	}
	var children []Child
	var runs []Run
	for rows.Next() {
		var c Child
		var b []byte
		if err = rows.Scan(&c.RequestID, &b, &c.Settled); err != nil {
			rows.Close()
			return nil, err
		}
		child, err := decodeRun(b)
		if err != nil {
			rows.Close()
			return nil, err
		}
		c.RunID = child.ID
		c.State = child.State
		children = append(children, c)
		runs = append(runs, child)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i, c := range runs {
		if children[i].Settled && c.Step > 0 {
			op, e := readOperation(ctx, tx, c.ID, c.Step-1)
			if e == nil && op.Outcome != nil {
				children[i].Result = append(json.RawMessage(nil), op.Outcome.Result...)
			} else if e != nil && !errors.Is(e, ErrNotFound) {
				return nil, e
			}
		}
	}
	return children, nil
}

func directChildren(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT child_id FROM aios_delegations WHERE parent_id=$1 AND NOT settled ORDER BY child_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// cancelChildren preserves unknown and running effects, but cancels every queued
// descendant. Their allocations remain reserved until all effects are settled.
func cancelChildren(ctx context.Context, tx *sql.Tx, parent Run) error {
	ids, err := directChildren(ctx, tx, parent.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		child, err := member(ctx, tx, parent.RootID, id)
		if err != nil {
			return err
		}
		if !child.State.Terminal() {
			child.CancelRequested = true
			op, e := readOperation(ctx, tx, id, child.Step)
			if e != nil && !errors.Is(e, ErrNotFound) {
				return e
			}
			unknown := e == nil && op.State == "unknown"
			if child.State != process.Running && !unknown {
				child.State = process.Cancelled
				clearLease(&child)
			}
			if err = save(ctx, tx, &child, "parent_cancelled"); err != nil {
				return err
			}
		}
		if err = cancelChildren(ctx, tx, child); err != nil {
			return err
		}
		child, err = member(ctx, tx, parent.RootID, id)
		if err != nil {
			return err
		}
		if err = settleChild(ctx, tx, child); err != nil {
			return err
		}
	}
	return nil
}

func finishWorkflow(ctx context.Context, tx *sql.Tx, r *Run) error {
	if !r.State.Terminal() {
		return nil
	}
	if r.State == process.Cancelled || r.State == process.Failed {
		if err := cancelChildren(ctx, tx, *r); err != nil {
			return err
		}
	}
	current, err := member(ctx, tx, r.RootID, r.ID)
	if err != nil {
		return err
	}
	*r = current
	return settleChild(ctx, tx, current)
}

func settleChild(ctx context.Context, tx *sql.Tx, child Run) error {
	if child.ParentID == "" || !child.State.Terminal() || child.ReservedCalls != 0 {
		return nil
	}
	var settled bool
	var requestID string
	err := tx.QueryRowContext(ctx, `SELECT settled,request_id FROM aios_delegations WHERE child_id=$1`, child.ID).Scan(&settled, &requestID)
	if err != nil {
		return err
	}
	if settled {
		return nil
	}
	parent, err := member(ctx, tx, child.RootID, child.ParentID)
	if err != nil {
		return err
	}
	if parent.ReservedTokens < child.TokenBudget || parent.ReservedCost < child.CostBudget || parent.ReservedCalls < child.CallBudget {
		return ErrConflict
	}
	parent.ReservedTokens -= child.TokenBudget
	parent.ReservedCost -= child.CostBudget
	parent.ReservedCalls -= child.CallBudget
	parent.TokensCharged += child.TokensCharged
	parent.CostCharged += child.CostCharged
	parent.Calls += child.Calls
	if _, err = tx.ExecContext(ctx, `UPDATE aios_delegations SET settled=true WHERE child_id=$1`, child.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE aios_workflows SET outstanding=outstanding-1 WHERE root_id=$1`, child.RootID); err != nil {
		return err
	}
	var now time.Time
	if err = tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"child_id": child.ID, "request_id": requestID, "state": child.State})
	notice := Message{ID: "runtime.completed", Recipient: parent.ID, Type: "runtime.child_result", CorrelationID: requestID, SchemaVersion: 1, Payload: payload, ExpiresAt: now.Add(24 * time.Hour)}
	if err = send(ctx, tx, child, notice, true); err != nil {
		return err
	}
	if err = save(ctx, tx, &parent, "child_settled"); err != nil {
		return err
	}
	return settleChild(ctx, tx, parent)
}
