package recovery

import (
	"context"
	"encoding/json"
)

// WorkflowStatus is a host-only bounded inspection API for reconciliation. It
// includes the root checkpoint, but excludes descendant payloads and checkpoints.
func (s *Store) WorkflowStatus(ctx context.Context, root string) (WorkflowReport, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowReport{}, err
	}
	defer tx.Rollback()
	r, _, err := load(ctx, tx, root)
	if err != nil {
		return WorkflowReport{}, err
	}
	if r.ParentID != "" {
		return WorkflowReport{}, ErrDenied
	}
	report := WorkflowReport{Root: r}
	var b []byte
	if err = tx.QueryRowContext(ctx, `SELECT policy,descendants,outstanding,messages FROM aios_workflows WHERE root_id=$1`, root).Scan(&b, &report.Descendants, &report.Outstanding, &report.Messages); err != nil {
		return WorkflowReport{}, err
	}
	if json.Unmarshal(b, &report.Policy) != nil {
		return WorkflowReport{}, ErrInvalid
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,COALESCE(document->>'ParentID',''),state,(document->>'Step')::bigint,COALESCE((document->>'ReservedCalls')::bigint,0) FROM aios_durable_runs WHERE id=$1 OR document->>'RootID'=$1 ORDER BY id LIMIT 257`, root)
	if err != nil {
		return WorkflowReport{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var m WorkflowMember
		if err = rows.Scan(&m.ID, &m.ParentID, &m.State, &m.Step, &m.ReservedCalls); err != nil {
			return WorkflowReport{}, err
		}
		report.Members = append(report.Members, m)
	}
	return report, rows.Err()
}
