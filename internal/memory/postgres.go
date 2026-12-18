// Package memory stores owner-scoped working and episodic records.
package memory

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed schema.sql
var schema string

var ErrUnavailable = errors.New("memory unavailable or access denied")
var ErrConflict = errors.New("memory revision conflict")

type Record struct {
	Owner, Namespace, ID, RunID, Kind, Payload string
	SchemaVersion                              int
	Revision                                   int64
	CreatedAt                                  time.Time
	ExpiresAt                                  *time.Time
}

type Store struct{ db *sql.DB }

// Session binds a trusted runtime identity. Never construct it from an unchecked
// request field. Read grants confer access only; writes always require ownership.
type Session struct {
	store     *Store
	principal string
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}
func (s *Store) Close() error { return s.db.Close() }

// Migrate applies the initial schema atomically and serializes concurrent startup.
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(62451961)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) ForPrincipal(principal string) (*Session, error) {
	if principal == "" || len(principal) > 256 {
		return nil, errors.New("invalid memory principal")
	}
	return &Session{store: s, principal: principal}, nil
}
func validate(r Record) error {
	if r.Namespace == "" || len(r.Namespace) > 256 || r.ID == "" || len(r.ID) > 256 || r.RunID == "" || len(r.RunID) > 256 || (r.Kind != "working" && r.Kind != "episodic") || r.SchemaVersion != 1 || len(r.Payload) > 1<<20 {
		return errors.New("invalid memory record")
	}
	return nil
}

// Put uses expected=0 for creation and compare-and-swap for later writes.
// Retrying an ambiguous write requires reading its revision first.
func (s *Session) Put(ctx context.Context, r Record, expected int64) (int64, error) {
	if err := validate(r); err != nil {
		return 0, err
	}
	if expected < 0 || expected == 1<<63-1 {
		return 0, ErrConflict
	}
	if r.Owner != "" && r.Owner != s.principal {
		return 0, ErrUnavailable
	}
	var revision int64
	var err error
	if expected == 0 {
		err = s.store.db.QueryRowContext(ctx, `INSERT INTO aios_memory(owner,namespace,id,run_id,kind,schema_version,revision,payload,expires_at)
   VALUES($1,$2,$3,$4,$5,$6,1,$7,$8) ON CONFLICT DO NOTHING RETURNING revision`, s.principal, r.Namespace, r.ID, r.RunID, r.Kind, r.SchemaVersion, r.Payload, r.ExpiresAt).Scan(&revision)
	} else {
		err = s.store.db.QueryRowContext(ctx, `UPDATE aios_memory SET payload=$1,expires_at=$2,revision=revision+1
   WHERE owner=$3 AND namespace=$4 AND id=$5 AND revision=$6 AND run_id=$7 AND kind=$8
   AND (expires_at IS NULL OR expires_at>statement_timestamp()) RETURNING revision`, r.Payload, r.ExpiresAt, s.principal, r.Namespace, r.ID, expected, r.RunID, r.Kind).Scan(&revision)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrConflict
	}
	return revision, err
}

const columns = "owner,namespace,id,run_id,kind,schema_version,revision,payload,created_at,expires_at"
const visible = "(owner=$1 OR readers ? $1) AND (expires_at IS NULL OR expires_at>statement_timestamp())"

func scan(row interface{ Scan(...any) error }) (Record, error) {
	var r Record
	err := row.Scan(&r.Owner, &r.Namespace, &r.ID, &r.RunID, &r.Kind, &r.SchemaVersion, &r.Revision, &r.Payload, &r.CreatedAt, &r.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrUnavailable
	}
	return r, err
}
func (s *Session) Get(ctx context.Context, owner, namespace, id string) (Record, error) {
	return scan(s.store.db.QueryRowContext(ctx, "SELECT "+columns+" FROM aios_memory WHERE "+visible+" AND owner=$2 AND namespace=$3 AND id=$4", s.principal, owner, namespace, id))
}

// Search applies authorization and expiry before matching or limiting results.
func (s *Session) Search(ctx context.Context, namespace, query string, limit int) ([]Record, error) {
	if namespace == "" || limit < 1 || limit > 100 || len(query) > 4096 {
		return nil, errors.New("invalid memory query")
	}
	rows, err := s.store.db.QueryContext(ctx, "SELECT "+columns+" FROM aios_memory WHERE "+visible+" AND namespace=$2 AND position(lower($3) in lower(payload))>0 ORDER BY created_at DESC,owner,id LIMIT $4", s.principal, namespace, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Record{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
func (s *Session) Grant(ctx context.Context, namespace, id, reader string, allow bool) error {
	if reader == "" || len(reader) > 256 {
		return errors.New("invalid reader")
	}
	expression := "readers - $1"
	if allow {
		expression = "CASE WHEN readers ? $1 THEN readers ELSE readers || jsonb_build_array($1::text) END"
	}
	result, err := s.store.db.ExecContext(ctx, "UPDATE aios_memory SET readers="+expression+" WHERE owner=$2 AND namespace=$3 AND id=$4 AND (expires_at IS NULL OR expires_at>statement_timestamp())", reader, s.principal, namespace, id)
	return changed(result, err)
}
func (s *Session) Delete(ctx context.Context, namespace, id string) error {
	result, err := s.store.db.ExecContext(ctx, "DELETE FROM aios_memory WHERE owner=$1 AND namespace=$2 AND id=$3", s.principal, namespace, id)
	return changed(result, err)
}
func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrUnavailable
	}
	return nil
}
