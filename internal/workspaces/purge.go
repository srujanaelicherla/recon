package workspaces

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/srujanaelicherla/recon/internal/db"
)

func (s *Service) DeleteFinancialData(ctx context.Context, userID, workspaceID uuid.UUID, requestID string) error {
	current, err := s.Get(ctx, userID, workspaceID)
	if err != nil {
		return err
	}
	if current.Role != RoleOwner {
		return forbidden()
	}
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT delete_workspace_financial_data($1)`, workspaceID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "42501" {
				return forbidden()
			}
			return err
		}
		return insertAudit(ctx, tx, &workspaceID, userID, requestID, "workspace.data_deleted", "workspace", &workspaceID, map[string]any{
			"kept": "workspace settings and membership",
		})
	})
}
