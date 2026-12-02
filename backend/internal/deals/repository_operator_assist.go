package deals

import (
	"context"
	"database/sql"
	"fmt"
)

const operatorAssistColumns = `id, deal_id, freelancer_id, reason, status, created_at, resolved_at, resolved_by`

func scanOperatorAssist(row interface{ Scan(dest ...any) error }) (*OperatorAssist, error) {
	a := &OperatorAssist{}
	var resolvedAt sql.NullTime
	var resolvedBy sql.NullString
	if err := row.Scan(
		&a.ID, &a.DealID, &a.FreelancerID, &a.Reason, &a.Status, &a.CreatedAt, &resolvedAt, &resolvedBy,
	); err != nil {
		return nil, err
	}
	if resolvedAt.Valid {
		t := resolvedAt.Time
		a.ResolvedAt = &t
	}
	a.ResolvedBy = resolvedBy.String
	return a, nil
}

func (r *Repository) CreateOperatorAssist(ctx context.Context, assist *OperatorAssist) error {
	query := `INSERT INTO operator_assists (deal_id, freelancer_id, reason, status, created_at)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`
	return r.q.QueryRowContext(ctx, query,
		assist.DealID, assist.FreelancerID, assist.Reason, assist.Status, assist.CreatedAt,
	).Scan(&assist.ID)
}

func (r *Repository) GetOperatorAssist(ctx context.Context, assistID string) (*OperatorAssist, error) {
	query := `SELECT ` + operatorAssistColumns + `
		FROM operator_assists WHERE id = $1`
	a, err := scanOperatorAssist(r.q.QueryRowContext(ctx, query, assistID))
	if err == sql.ErrNoRows {
		return nil, ErrOperatorAssistNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get operator assist: %w", err)
	}
	return a, nil
}

func (r *Repository) UpdateOperatorAssist(ctx context.Context, assist *OperatorAssist) error {
	query := `UPDATE operator_assists SET status = $1, resolved_at = $2, resolved_by = $3 WHERE id = $4`
	res, err := r.q.ExecContext(ctx, query, assist.Status, assist.ResolvedAt, nullString(assist.ResolvedBy), assist.ID)
	if err != nil {
		return fmt.Errorf("update operator assist: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update operator assist rows: %w", err)
	}
	if n == 0 {
		return ErrOperatorAssistNotFound
	}
	return nil
}

func (r *Repository) ListOperatorAssists(ctx context.Context, dealID, freelancerID string) ([]OperatorAssist, error) {
	query := `SELECT ` + operatorAssistColumns + `
		FROM operator_assists WHERE ($1 = '' OR deal_id::text = $1) AND ($2 = '' OR freelancer_id::text = $2)
		ORDER BY created_at DESC`
	rows, err := r.q.QueryContext(ctx, query, dealID, freelancerID)
	if err != nil {
		return nil, fmt.Errorf("list operator assists: %w", err)
	}
	defer rows.Close()

	var assists []OperatorAssist
	for rows.Next() {
		a, err := scanOperatorAssist(rows)
		if err != nil {
			return nil, fmt.Errorf("scan operator assist: %w", err)
		}
		assists = append(assists, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list operator assists rows: %w", err)
	}
	if assists == nil {
		assists = []OperatorAssist{}
	}
	return assists, nil
}
