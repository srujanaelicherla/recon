package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
)

type Workspace struct {
	ID                  uuid.UUID `json:"id"`
	Name                string    `json:"name"`
	BusinessType        string    `json:"business_type"`
	BaseCurrency        string    `json:"base_currency"`
	Timezone            string    `json:"timezone"`
	FYStartMonth        int       `json:"fy_start_month"`
	GSTIN               *string   `json:"gstin"`
	InvoicePrefix       string    `json:"invoice_prefix"`
	PaymentInstructions string    `json:"payment_instructions"`
	AutoConfirmStrict   bool      `json:"auto_confirm_strict"`
	FileRetentionDays   int       `json:"file_retention_days"`
	IsDemo              bool      `json:"is_demo"`
	DataOrigin          string    `json:"data_origin"`
	Role                string    `json:"role,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

type Member struct {
	UserID      uuid.UUID `json:"user_id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"created_at"`
}

type AuditEvent struct {
	ID         uuid.UUID       `json:"id"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   *uuid.UUID      `json:"entity_id"`
	RequestID  *string         `json:"request_id"`
	Metadata   json.RawMessage `json:"metadata"`
	CreatedAt  time.Time       `json:"created_at"`
}

type Service struct {
	Pool *pgxpool.Pool
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, requestID, name, businessType, timezone, currency string, fyStart int) (Workspace, error) {
	name, businessType, timezone, currency, fyStart, err := ValidateCreate(name, businessType, timezone, currency, fyStart)
	if err != nil {
		return Workspace{}, err
	}
	workspaceID, err := id.New()
	if err != nil {
		return Workspace{}, err
	}
	var created Workspace
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO workspaces (
				id, name, business_type, base_currency, timezone, fy_start_month, created_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, name, business_type, base_currency, timezone, fy_start_month,
				gstin, invoice_prefix, payment_instructions, auto_confirm_strict,
				file_retention_days, is_demo, data_origin, created_at`,
			workspaceID, name, businessType, currency, timezone, fyStart, userID,
		).Scan(scanWorkspace(&created)...)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workspace_members (workspace_id, user_id, role)
			VALUES ($1, $2, 'owner')`, workspaceID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE users SET active_workspace_id = $1 WHERE id = $2`, workspaceID, userID); err != nil {
			return err
		}
		created.Role = RoleOwner
		return insertAudit(ctx, tx, &workspaceID, userID, requestID, "workspace.created", "workspace", &workspaceID, map[string]any{
			"name": name,
		})
	})
	return created, err
}

func (s *Service) CreateDemo(ctx context.Context, userID uuid.UUID, requestID string) (Workspace, error) {
	name, businessType, timezone, currency, fyStart, err := ValidateCreate("Demonstration books", "freelancer", "Asia/Kolkata", "INR", 4)
	if err != nil {
		return Workspace{}, err
	}
	workspaceID, err := id.New()
	if err != nil {
		return Workspace{}, err
	}
	var created Workspace
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO workspaces (
				id, name, business_type, base_currency, timezone, fy_start_month, created_by, is_demo, data_origin
			) VALUES ($1, $2, $3, $4, $5, $6, $7, true, 'demo')
			RETURNING id, name, business_type, base_currency, timezone, fy_start_month,
				gstin, invoice_prefix, payment_instructions, auto_confirm_strict,
				file_retention_days, is_demo, data_origin, created_at`,
			workspaceID, name, businessType, currency, timezone, fyStart, userID,
		).Scan(scanWorkspace(&created)...)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workspace_members (workspace_id, user_id, role)
			VALUES ($1, $2, 'owner')`, workspaceID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE users SET active_workspace_id = $1 WHERE id = $2`, workspaceID, userID); err != nil {
			return err
		}
		created.Role = RoleOwner
		return insertAudit(ctx, tx, &workspaceID, userID, requestID, "workspace.demo_created", "workspace", &workspaceID, map[string]any{
			"data_origin": "demo",
		})
	})
	return created, err
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Workspace, error) {
	var out []Workspace
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT w.id, w.name, w.business_type, w.base_currency, w.timezone, w.fy_start_month,
				w.gstin, w.invoice_prefix, w.payment_instructions, w.auto_confirm_strict,
				w.file_retention_days, w.is_demo, w.data_origin, w.created_at, m.role
			FROM workspaces w
			JOIN workspace_members m ON m.workspace_id = w.id AND m.user_id = $1
			ORDER BY w.created_at, w.id`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ws Workspace
			dest := scanWorkspace(&ws)
			dest = append(dest, &ws.Role)
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			out = append(out, ws)
		}
		return rows.Err()
	})
	if out == nil {
		out = []Workspace{}
	}
	return out, err
}

func (s *Service) Get(ctx context.Context, userID, workspaceID uuid.UUID) (Workspace, error) {
	var ws Workspace
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return scanOne(ctx, tx, userID, workspaceID, &ws)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, notFound()
	}
	return ws, err
}

func (s *Service) Update(ctx context.Context, userID, workspaceID uuid.UUID, requestID string, in Settings) (Workspace, error) {
	current, err := s.Get(ctx, userID, workspaceID)
	if err != nil {
		return Workspace{}, err
	}
	if !CanUpdateSettings(current.Role) {
		return Workspace{}, forbidden()
	}
	in, err = ValidateSettings(in)
	if err != nil {
		return Workspace{}, err
	}
	var updated Workspace
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE workspaces SET
				name = $1,
				business_type = $2,
				base_currency = $3,
				timezone = $4,
				fy_start_month = $5,
				gstin = $6,
				invoice_prefix = $7,
				payment_instructions = $8,
				auto_confirm_strict = $9,
				file_retention_days = $10
			WHERE id = $11
			RETURNING id, name, business_type, base_currency, timezone, fy_start_month,
				gstin, invoice_prefix, payment_instructions, auto_confirm_strict,
				file_retention_days, is_demo, data_origin, created_at`,
			in.Name, in.BusinessType, in.BaseCurrency, in.Timezone, in.FYStartMonth, in.GSTIN,
			in.InvoicePrefix, in.PaymentInstructions, in.AutoConfirmStrict, in.FileRetentionDays, workspaceID,
		).Scan(scanWorkspace(&updated)...)
		if errors.Is(err, pgx.ErrNoRows) || db.IsRLS(err) {
			return forbidden()
		}
		if err != nil {
			return err
		}
		updated.Role = current.Role
		return insertAudit(ctx, tx, &workspaceID, userID, requestID, "workspace.updated", "workspace", &workspaceID, map[string]any{
			"name": in.Name,
		})
	})
	return updated, err
}

func (s *Service) Members(ctx context.Context, userID, workspaceID uuid.UUID) ([]Member, error) {
	if _, err := s.Get(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	var out []Member
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT u.id, u.email, u.display_name, m.role, m.created_at
			FROM workspace_members m
			JOIN users u ON u.id = m.user_id
			WHERE m.workspace_id = $1
			ORDER BY m.created_at, u.email`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var member Member
			if err := rows.Scan(&member.UserID, &member.Email, &member.DisplayName, &member.Role, &member.CreatedAt); err != nil {
				return err
			}
			out = append(out, member)
		}
		return rows.Err()
	})
	if out == nil {
		out = []Member{}
	}
	return out, err
}

func (s *Service) AddMember(ctx context.Context, actor uuid.UUID, workspaceID uuid.UUID, requestID, email, role string) (Member, error) {
	current, err := s.Get(ctx, actor, workspaceID)
	if err != nil {
		return Member{}, err
	}
	if !CanManageMembers(current.Role) {
		return Member{}, forbidden()
	}
	if err := ValidateAssignableRole(role); err != nil {
		return Member{}, err
	}
	var target uuid.UUID
	var display string
	err = s.Pool.QueryRow(ctx, `SELECT id, display_name FROM auth_user_by_email($1)`, email).Scan(&target, &display)
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, apperr.New(http.StatusNotFound, "user_not_found", "That person needs an account before they can be added.")
	}
	if err != nil {
		return Member{}, err
	}
	if target == actor {
		return Member{}, apperr.New(http.StatusUnprocessableEntity, "invalid_member", "You are already a member of this workspace.")
	}
	var created Member
	err = db.WithUser(ctx, s.Pool, actor, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO workspace_members (workspace_id, user_id, role)
			VALUES ($1, $2, $3)
			RETURNING user_id, role, created_at`, workspaceID, target, role).Scan(&created.UserID, &created.Role, &created.CreatedAt)
		if db.IsUnique(err) {
			return apperr.New(http.StatusConflict, "already_member", "That person is already a member.")
		}
		if err != nil {
			return err
		}
		created.Email = email
		created.DisplayName = display
		return insertAudit(ctx, tx, &workspaceID, actor, requestID, "member.added", "membership", &target, map[string]string{"role": role})
	})
	return created, err
}

func (s *Service) ChangeRole(ctx context.Context, actor, workspaceID, memberID uuid.UUID, requestID, role string) error {
	current, err := s.Get(ctx, actor, workspaceID)
	if err != nil {
		return err
	}
	if !CanManageMembers(current.Role) {
		return forbidden()
	}
	if err := ValidateAssignableRole(role); err != nil {
		return err
	}
	if memberID == actor {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_role", "The owner role cannot be changed here.")
	}
	return db.WithUser(ctx, s.Pool, actor, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE workspace_members SET role = $1
			WHERE workspace_id = $2 AND user_id = $3`, role, workspaceID, memberID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return notFound()
		}
		return insertAudit(ctx, tx, &workspaceID, actor, requestID, "member.role_changed", "membership", &memberID, map[string]string{"role": role})
	})
}

func (s *Service) Audit(ctx context.Context, userID, workspaceID uuid.UUID) ([]AuditEvent, error) {
	if _, err := s.Get(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	var out []AuditEvent
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, action, entity_type, entity_id, request_id, metadata, created_at
			FROM audit_events
			WHERE workspace_id = $1
			ORDER BY created_at DESC
			LIMIT 50`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event AuditEvent
			if err := rows.Scan(&event.ID, &event.Action, &event.EntityType, &event.EntityID, &event.RequestID, &event.Metadata, &event.CreatedAt); err != nil {
				return err
			}
			out = append(out, event)
		}
		return rows.Err()
	})
	if out == nil {
		out = []AuditEvent{}
	}
	return out, err
}

func scanOne(ctx context.Context, tx pgx.Tx, userID, workspaceID uuid.UUID, ws *Workspace) error {
	dest := scanWorkspace(ws)
	dest = append(dest, &ws.Role)
	return tx.QueryRow(ctx, `
		SELECT w.id, w.name, w.business_type, w.base_currency, w.timezone, w.fy_start_month,
			w.gstin, w.invoice_prefix, w.payment_instructions, w.auto_confirm_strict,
			w.file_retention_days, w.is_demo, w.data_origin, w.created_at, m.role
		FROM workspaces w
		JOIN workspace_members m ON m.workspace_id = w.id AND m.user_id = $2
		WHERE w.id = $1`, workspaceID, userID).Scan(dest...)
}

func scanWorkspace(ws *Workspace) []any {
	return []any{
		&ws.ID, &ws.Name, &ws.BusinessType, &ws.BaseCurrency, &ws.Timezone, &ws.FYStartMonth,
		&ws.GSTIN, &ws.InvoicePrefix, &ws.PaymentInstructions, &ws.AutoConfirmStrict,
		&ws.FileRetentionDays, &ws.IsDemo, &ws.DataOrigin, &ws.CreatedAt,
	}
}

func insertAudit(ctx context.Context, tx pgx.Tx, workspaceID *uuid.UUID, actor uuid.UUID, requestID, action, entityType string, entityID *uuid.UUID, metadata any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	auditID, err := id.New()
	if err != nil {
		return err
	}
	var request any
	if requestID != "" {
		request = requestID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_events (id, workspace_id, actor_user_id, request_id, action, entity_type, entity_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		auditID, workspaceID, actor, request, action, entityType, entityID, raw)
	return err
}

func Record(ctx context.Context, tx pgx.Tx, workspaceID *uuid.UUID, actor uuid.UUID, requestID, action, entityType string, entityID *uuid.UUID, metadata any) error {
	return insertAudit(ctx, tx, workspaceID, actor, requestID, action, entityType, entityID, metadata)
}

func notFound() error {
	return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that workspace.")
}

func forbidden() error {
	return apperr.New(http.StatusForbidden, "forbidden", "You don't have permission to do that.")
}
