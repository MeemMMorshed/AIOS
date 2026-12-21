package recovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

// Lock order is workflow advisory lock, then run/message rows. Even heartbeats
// follow this order. Transaction locks never span application execution.
func lockWorkflow(ctx context.Context, tx *sql.Tx, id string, try bool) (bool, error) {
	var root string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(document->>'RootID',''),id) FROM aios_durable_runs WHERE id=$1`, id).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if try {
		var locked bool
		err = tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,62451969))`, root).Scan(&locked)
		return locked, err
	}
	_, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,62451969))`, root)
	return err == nil, err
}

func claimCandidate(ctx context.Context, tx *sql.Tx, program, version string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM aios_durable_runs WHERE program=$1 AND code_version=$2 AND (state='Ready' OR (state='Running' AND lease_until<=clock_timestamp())) ORDER BY updated_at,id LIMIT 32`, program, version)
	if err != nil {
		return "", err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return "", err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		locked, err := lockWorkflow(ctx, tx, id, true)
		if err != nil {
			return "", err
		}
		if !locked {
			continue
		}
		var selected string
		err = tx.QueryRowContext(ctx, `SELECT id FROM aios_durable_runs WHERE id=$1 AND (state='Ready' OR (state='Running' AND lease_until<=clock_timestamp())) FOR UPDATE SKIP LOCKED`, id).Scan(&selected)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		return selected, err
	}
	return "", ErrNoWork
}

func member(ctx context.Context, tx *sql.Tx, root, id string) (Run, error) {
	var b []byte
	err := tx.QueryRowContext(ctx, `SELECT document FROM aios_durable_runs WHERE id=$1`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrDenied
	}
	if err != nil {
		return Run{}, err
	}
	r, err := decodeRun(b)
	if err != nil {
		return Run{}, err
	}
	if r.RootID != root {
		return Run{}, ErrDenied
	}
	return r, nil
}
func policy(ctx context.Context, tx *sql.Tx, root string) (WorkflowPolicy, error) {
	var b []byte
	err := tx.QueryRowContext(ctx, `SELECT policy FROM aios_workflows WHERE root_id=$1`, root).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkflowPolicy{}, ErrDenied
	}
	if err != nil {
		return WorkflowPolicy{}, err
	}
	var p WorkflowPolicy
	if json.Unmarshal(b, &p) != nil {
		return p, ErrInvalid
	}
	return p, nil
}

// ConfigureWorkflow is host-only and immutable after creation. It grants no tool
// or memory access. Program-specific capabilities are explicit registration data.
func (s *Store) ConfigureWorkflow(ctx context.Context, id string, p WorkflowPolicy) error {
	if p.MaxDepth < 1 || p.MaxDepth > 8 || p.MaxDescendants < 1 || p.MaxDescendants > 256 || p.MaxOutstanding < 1 || p.MaxOutstanding > 64 || p.MailboxCapacity < 1 || p.MailboxCapacity > 1024 || p.MaxMessages < 1 || p.MaxMessages > 100000 {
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
	if r.ParentID != "" || r.State != process.Created {
		return ErrDenied
	}
	b, _ := json.Marshal(p)
	result, err := tx.ExecContext(ctx, `INSERT INTO aios_workflows(root_id,policy) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, b)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}

// GrantRoute is a host-only, directional grant within one existing workflow.
func (s *Store) GrantRoute(ctx context.Context, root, sender, recipient string, allow bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, _, err = load(ctx, tx, root); err != nil {
		return err
	}
	if _, err = policy(ctx, tx, root); err != nil {
		return err
	}
	if _, err = member(ctx, tx, root, sender); err != nil {
		return err
	}
	if _, err = member(ctx, tx, root, recipient); err != nil {
		return err
	}
	if allow {
		_, err = tx.ExecContext(ctx, `INSERT INTO aios_routes VALUES($1,$2) ON CONFLICT DO NOTHING`, sender, recipient)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM aios_routes WHERE sender=$1 AND recipient=$2`, sender, recipient)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func route(ctx context.Context, tx *sql.Tx, sender, recipient string) (bool, error) {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM aios_routes WHERE sender=$1 AND recipient=$2)`, sender, recipient).Scan(&allowed)
	return allowed, err
}

func mailboxUsed(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	var used int
	err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM aios_messages WHERE recipient=$1 AND state IN ('accepted','delivered') AND expires_at>clock_timestamp()) + (SELECT count(*) FROM aios_delegations WHERE parent_id=$1 AND NOT settled)`, id).Scan(&used)
	return used, err
}

func send(ctx context.Context, tx *sql.Tx, r Run, m Message, system bool) error {
	if !identifier.MatchString(m.ID) || !identifier.MatchString(m.Type) || !identifier.MatchString(m.CorrelationID) || m.SchemaVersion != 1 || len(m.Payload) > 32768 || !payload(m.Payload) || (!system && (strings.HasPrefix(m.Type, "runtime.") || strings.HasPrefix(m.ID, "runtime."))) {
		return ErrInvalid
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ErrInvalid
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT message=$3::jsonb FROM aios_messages WHERE sender=$1 AND id=$2`, r.ID, m.ID, b).Scan(&same)
	if err == nil {
		if !same {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return recordError(err)
	}
	p, err := policy(ctx, tx, r.RootID)
	if err != nil {
		return err
	}
	recipient, err := member(ctx, tx, r.RootID, m.Recipient)
	if err != nil {
		return err
	}
	var now time.Time
	if err = tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return err
	}
	if !m.ExpiresAt.After(now) || m.ExpiresAt.After(now.Add(24*time.Hour)) {
		return ErrInvalid
	}
	if !system {
		if r.CancelRequested || !HasCapabilities(r.Capabilities, []string{"message.send"}) || !HasCapabilities(recipient.Capabilities, []string{"message.receive"}) || recipient.State.Terminal() {
			return ErrDenied
		}
		allowed, err := route(ctx, tx, r.ID, recipient.ID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrDenied
		}
		used, err := mailboxUsed(ctx, tx, recipient.ID)
		if err != nil {
			return err
		}
		if used >= p.MailboxCapacity {
			return ErrMailbox
		}
		result, err := tx.ExecContext(ctx, `UPDATE aios_workflows SET messages=messages+1 WHERE root_id=$1 AND messages<$2`, r.RootID, p.MaxMessages)
		if err != nil {
			return err
		}
		n, _ := result.RowsAffected()
		if n != 1 {
			return ErrMailbox
		}
	}
	var stored []byte
	err = tx.QueryRowContext(ctx, `INSERT INTO aios_messages(sender,id,recipient,root_id,message,state,expires_at,system) VALUES($1,$2,$3,$4,$5,'accepted',$6,$7) RETURNING message`, r.ID, m.ID, m.Recipient, r.RootID, b, m.ExpiresAt, system).Scan(&stored)
	if err != nil {
		return recordError(err)
	}
	var normalized Message
	if json.Unmarshal(stored, &normalized) != nil || len(normalized.Payload) > 32768 {
		return ErrInvalid
	}
	return nil
}

func acknowledge(ctx context.Context, tx *sql.Tx, r Run, a Acknowledgement) error {
	if !identifier.MatchString(a.ID) || !identifier.MatchString(a.Sender) {
		return ErrInvalid
	}
	var state string
	var live bool
	err := tx.QueryRowContext(ctx, `SELECT state,expires_at>clock_timestamp() FROM aios_messages WHERE sender=$1 AND id=$2 AND recipient=$3`, a.Sender, a.ID, r.ID).Scan(&state, &live)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDenied
	}
	if err != nil {
		return err
	}
	if state == "acknowledged" {
		return nil
	}
	if state != "delivered" || !live {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE aios_messages SET state='acknowledged' WHERE sender=$1 AND id=$2`, a.Sender, a.ID)
	return err
}

// Inbox is bound to an active runtime assignment. Reading does not acknowledge;
// acknowledgement belongs in Outcome.Actions with the consumer checkpoint.
func (s *Store) Inbox(ctx context.Context, l Lease, limit int) ([]Delivery, error) {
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
	rows, err := tx.QueryContext(ctx, `SELECT message,sender,state,created_at FROM aios_messages WHERE recipient=$1 AND state='delivered' AND expires_at>clock_timestamp() ORDER BY created_at,sender,id LIMIT $2`, r.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var deliveries []Delivery
	for rows.Next() {
		var d Delivery
		var b []byte
		if err = rows.Scan(&b, &d.Sender, &d.State, &d.CreatedAt); err != nil {
			return nil, err
		}
		if json.Unmarshal(b, &d.Message) != nil {
			return nil, ErrInvalid
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

// MessageStatus lets the authenticated sender observe a recorded delivery state.
func (s *Store) MessageStatus(ctx context.Context, l Lease, id string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	r, now, err := load(ctx, tx, l.RunID)
	if err != nil {
		return "", err
	}
	if err = fenced(r, l, now); err != nil {
		return "", err
	}
	var status string
	err = tx.QueryRowContext(ctx, `SELECT CASE WHEN state IN ('accepted','delivered') AND expires_at<=clock_timestamp() THEN 'expired' ELSE state END FROM aios_messages WHERE sender=$1 AND id=$2`, r.ID, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

// Deliver drains a bounded outbox batch. A crash before commit leaves accepted
// work; after commit Inbox can redeliver until checkpoint and ack commit together.
func (s *Store) Deliver(ctx context.Context, limit int) (int, error) {
	return s.deliver(ctx, limit, "", "")
}

// DeliverFor restricts a worker to recipients handled by its registered program.
func (s *Store) DeliverFor(ctx context.Context, program, version string, limit int) (int, error) {
	if !identifier.MatchString(program) || !identifier.MatchString(version) {
		return 0, ErrInvalid
	}
	return s.deliver(ctx, limit, program, version)
}
func (s *Store) deliver(ctx context.Context, limit int, program, version string) (int, error) {
	if limit < 1 || limit > 100 {
		return 0, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.sender,m.id FROM aios_messages m JOIN aios_durable_runs r ON r.id=m.recipient WHERE (m.state='accepted' OR (m.state='delivered' AND m.expires_at<=clock_timestamp())) AND ($2='' OR (r.program=$2 AND r.code_version=$3)) ORDER BY m.created_at,m.sender,m.id LIMIT $1`, limit, program, version)
	if err != nil {
		return 0, err
	}
	var ids []Acknowledgement
	for rows.Next() {
		var a Acknowledgement
		if err = rows.Scan(&a.Sender, &a.ID); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, a := range ids {
		done, err := s.deliverOne(ctx, a)
		if err != nil {
			return count, err
		}
		if done {
			count++
		}
	}
	return count, nil
}
func (s *Store) deliverOne(ctx context.Context, a Acknowledgement) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	locked, err := lockWorkflow(ctx, tx, a.Sender, true)
	if err != nil {
		return false, err
	}
	if !locked {
		return false, nil
	}
	var b []byte
	var state, root, recipientID string
	var live, system bool
	err = tx.QueryRowContext(ctx, `SELECT message,state,root_id,recipient,expires_at>clock_timestamp(),system FROM aios_messages WHERE sender=$1 AND id=$2 FOR UPDATE`, a.Sender, a.ID).Scan(&b, &state, &root, &recipientID, &live, &system)
	if err != nil {
		return false, err
	}
	if state != "accepted" && !(state == "delivered" && !live) {
		return false, nil
	}
	recipient, err := member(ctx, tx, root, recipientID)
	if err != nil {
		return false, err
	}
	next := "delivered"
	if !live {
		next = "expired"
	} else if recipient.State.Terminal() || recipient.CancelRequested {
		next = "rejected"
	} else if !system {
		allowed, err := route(ctx, tx, a.Sender, recipientID)
		if err != nil {
			return false, err
		}
		if !allowed {
			next = "rejected"
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE aios_messages SET state=$3 WHERE sender=$1 AND id=$2`, a.Sender, a.ID, next); err != nil {
		return false, err
	}
	if next == "delivered" && recipient.State == process.Waiting {
		recipient.State = process.Ready
		if recipient.PauseRequested {
			recipient.State = process.Suspended
		}
		if err = save(ctx, tx, &recipient, "message_delivered"); err != nil {
			return false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
