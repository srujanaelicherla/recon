// Package reports builds read-only reconciliation exports.
package reports

import (
	"context"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/db"
)

type Service struct {
	Pool *pgxpool.Pool
}

type Line struct {
	Kind        string `json:"kind"`
	Reference   string `json:"reference"`
	Description string `json:"description"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

func (s *Service) Lines(ctx context.Context, userID, workspaceID uuid.UUID, currency string) ([]Line, error) {
	var lines []Line
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT 'invoice', COALESCE(i.number, ''), c.display_name, i.total_minor - i.allocated_minor - i.credited_minor, i.currency
			FROM invoices i
			JOIN customers c ON c.id = i.customer_id
			WHERE i.workspace_id = $1 AND i.currency = $2 AND i.status = 'issued'
			ORDER BY i.issue_date, i.number`, workspaceID, currency)
		if err != nil {
			return err
		}
		for rows.Next() {
			var line Line
			if err := rows.Scan(&line.Kind, &line.Reference, &line.Description, &line.AmountMinor, &line.Currency); err != nil {
				rows.Close()
				return err
			}
			lines = append(lines, line)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			SELECT 'payment', COALESCE(reference, ''), description, amount_minor - allocated_minor, currency
			FROM transactions
			WHERE workspace_id = $1 AND currency = $2 AND direction = 'credit' AND status = 'posted'
			ORDER BY posted_on, id`, workspaceID, currency)
		if err != nil {
			return err
		}
		for rows.Next() {
			var line Line
			if err := rows.Scan(&line.Kind, &line.Reference, &line.Description, &line.AmountMinor, &line.Currency); err != nil {
				rows.Close()
				return err
			}
			lines = append(lines, line)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			SELECT 'allocation', COALESCE(i.number, ''), t.description, a.amount_minor, a.currency
			FROM allocations a
			JOIN invoices i ON i.id = a.invoice_id
			JOIN transactions t ON t.id = a.transaction_id
			WHERE a.workspace_id = $1 AND a.currency = $2 AND a.reversed_at IS NULL AND a.reversal_of IS NULL
			ORDER BY a.created_at, a.id`, workspaceID, currency)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var line Line
			if err := rows.Scan(&line.Kind, &line.Reference, &line.Description, &line.AmountMinor, &line.Currency); err != nil {
				return err
			}
			lines = append(lines, line)
		}
		return rows.Err()
	})
	if lines == nil {
		lines = []Line{}
	}
	return lines, err
}

func Table(lines []Line) [][]string {
	rows := [][]string{{"kind", "reference", "description", "amount_minor", "currency"}}
	for _, line := range lines {
		rows = append(rows, []string{line.Kind, line.Reference, line.Description, strconv.FormatInt(line.AmountMinor, 10), line.Currency})
	}
	return rows
}
