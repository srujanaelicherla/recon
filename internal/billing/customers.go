package billing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

type Service struct {
	Pool *pgxpool.Pool
}

type Customer struct {
	ID               uuid.UUID `json:"id"`
	DisplayName      string    `json:"display_name"`
	Email            *string   `json:"email"`
	Currency         string    `json:"currency"`
	PaymentTermsDays int       `json:"payment_terms_days"`
	OutstandingMinor int64     `json:"outstanding_minor"`
	Archived         bool      `json:"archived"`
}

type CustomerInput struct {
	DisplayName      string
	Email            string
	PaymentTermsDays int
	BillingAddress   string
	TaxID            string
}

type Line struct {
	ID              uuid.UUID `json:"id"`
	Description     string    `json:"description"`
	QuantityMicros  int64     `json:"quantity_micros"`
	UnitAmountMinor int64     `json:"unit_amount_minor"`
	DiscountMinor   int64     `json:"discount_minor"`
	TaxRateBps      int       `json:"tax_rate_bps"`
	TaxMinor        int64     `json:"tax_minor"`
	LineTotalMinor  int64     `json:"line_total_minor"`
}

type Invoice struct {
	ID                  uuid.UUID `json:"id"`
	CustomerID          uuid.UUID `json:"customer_id"`
	Number              *string   `json:"number"`
	Status              string    `json:"status"`
	DerivedState        string    `json:"derived_state"`
	Currency            string    `json:"currency"`
	IssueDate           *string   `json:"issue_date"`
	DueDate             *string   `json:"due_date"`
	SubtotalMinor       int64     `json:"subtotal_minor"`
	DiscountMinor       int64     `json:"discount_minor"`
	TaxMinor            int64     `json:"tax_minor"`
	TotalMinor          int64     `json:"total_minor"`
	AllocatedMinor      int64     `json:"allocated_minor"`
	CreditedMinor       int64     `json:"credited_minor"`
	OutstandingMinor    int64     `json:"outstanding_minor"`
	DataOrigin          string    `json:"data_origin"`
	PaymentInstructions string    `json:"payment_instructions"`
	Lines               []Line    `json:"lines"`
}

type LineInput struct {
	Description    string
	QuantityMicros int64
	UnitAmount     int64
	Discount       int64
	TaxRateBps     int
}

type InvoiceInput struct {
	CustomerID uuid.UUID
	IssueDate  string
	DueDate    string
	Lines      []LineInput
}

type CreditNote struct {
	ID          uuid.UUID `json:"id"`
	InvoiceID   uuid.UUID `json:"invoice_id"`
	Number      string    `json:"number"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Reason      string    `json:"reason"`
	Status      string    `json:"status"`
	IssuedAt    time.Time `json:"issued_at"`
}

type PublicLine struct {
	Description     string `json:"description"`
	QuantityMicros  int64  `json:"quantity_micros"`
	UnitAmountMinor int64  `json:"unit_amount_minor"`
	DiscountMinor   int64  `json:"discount_minor"`
	TaxRateBps      int    `json:"tax_rate_bps"`
	TaxMinor        int64  `json:"tax_minor"`
	LineTotalMinor  int64  `json:"line_total_minor"`
}

type PublicInvoice struct {
	BusinessName        string       `json:"business_name"`
	CustomerName        string       `json:"customer_name"`
	Number              string       `json:"number"`
	Status              string       `json:"status"`
	Currency            string       `json:"currency"`
	TotalMinor          int64        `json:"total_minor"`
	OutstandingMinor    int64        `json:"outstanding_minor"`
	DueDate             *string      `json:"due_date"`
	PaymentInstructions string       `json:"payment_instructions"`
	Lines               []PublicLine `json:"lines"`
	DataOrigin          string       `json:"data_origin"`
}

type Response struct {
	Status int
	Body   []byte
}

func (s *Service) CreateCustomer(ctx context.Context, userID, workspaceID uuid.UUID, requestID string, in CustomerInput) (Customer, error) {
	ws, err := s.workspace(ctx, userID, workspaceID)
	if err != nil {
		return Customer{}, err
	}
	name, email, address, taxID, err := validateCustomer(in)
	if err != nil {
		return Customer{}, err
	}
	customerID, err := id.New()
	if err != nil {
		return Customer{}, err
	}
	var created Customer
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO customers (
				id, workspace_id, display_name, email, billing_address, tax_id, payment_terms_days, currency
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7, $8
			)
			RETURNING id, display_name, email, currency, payment_terms_days, 0::bigint, archived_at IS NOT NULL`,
			customerID, workspaceID, name, email, address, taxID, in.PaymentTermsDays, ws.BaseCurrency,
		).Scan(&created.ID, &created.DisplayName, &created.Email, &created.Currency, &created.PaymentTermsDays, &created.OutstandingMinor, &created.Archived)
		if err != nil {
			return err
		}
		return workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "customer.created", "customer", &customerID, map[string]any{
			"display_name": name,
		})
	})
	return created, err
}

func (s *Service) ListCustomers(ctx context.Context, userID, workspaceID uuid.UUID) ([]Customer, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	var out []Customer
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT c.id, c.display_name, c.email, c.currency, c.payment_terms_days,
				COALESCE((
					SELECT sum(i.total_minor - i.allocated_minor - i.credited_minor)
					FROM invoices i
					WHERE i.customer_id = c.id AND i.workspace_id = c.workspace_id
					  AND i.status = 'issued' AND i.currency = c.currency
				), 0),
				c.archived_at IS NOT NULL
			FROM customers c
			WHERE c.workspace_id = $1 AND c.archived_at IS NULL
			ORDER BY c.display_name, c.id
			LIMIT 100`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var customer Customer
			if err := rows.Scan(&customer.ID, &customer.DisplayName, &customer.Email, &customer.Currency, &customer.PaymentTermsDays, &customer.OutstandingMinor, &customer.Archived); err != nil {
				return err
			}
			out = append(out, customer)
		}
		return rows.Err()
	})
	if out == nil {
		out = []Customer{}
	}
	return out, err
}

func (s *Service) GetCustomer(ctx context.Context, userID, workspaceID, customerID uuid.UUID) (Customer, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return Customer{}, err
	}
	var customer Customer
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT c.id, c.display_name, c.email, c.currency, c.payment_terms_days,
				COALESCE((
					SELECT sum(i.total_minor - i.allocated_minor - i.credited_minor)
					FROM invoices i
					WHERE i.customer_id = c.id AND i.workspace_id = c.workspace_id
					  AND i.status = 'issued' AND i.currency = c.currency
				), 0),
				c.archived_at IS NOT NULL
			FROM customers c
			WHERE c.id = $1 AND c.workspace_id = $2`, customerID, workspaceID).
			Scan(&customer.ID, &customer.DisplayName, &customer.Email, &customer.Currency, &customer.PaymentTermsDays, &customer.OutstandingMinor, &customer.Archived)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, missing("customer")
	}
	return customer, err
}

func (s *Service) UpdateCustomer(ctx context.Context, userID, workspaceID, customerID uuid.UUID, requestID string, in CustomerInput, archive bool) (Customer, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return Customer{}, err
	}
	name, email, address, taxID, err := validateCustomer(in)
	if err != nil {
		return Customer{}, err
	}
	var customer Customer
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var archivedAt any
		if archive {
			archivedAt = time.Now().UTC()
		}
		err := tx.QueryRow(ctx, `
			UPDATE customers SET
				display_name = $1,
				email = $2,
				billing_address = $3,
				tax_id = $4,
				payment_terms_days = $5,
				archived_at = $6
			WHERE id = $7 AND workspace_id = $8
			RETURNING id, display_name, email, currency, payment_terms_days, 0::bigint, archived_at IS NOT NULL`,
			name, email, address, taxID, in.PaymentTermsDays, archivedAt, customerID, workspaceID,
		).Scan(&customer.ID, &customer.DisplayName, &customer.Email, &customer.Currency, &customer.PaymentTermsDays, &customer.OutstandingMinor, &customer.Archived)
		if errors.Is(err, pgx.ErrNoRows) || db.IsRLS(err) {
			return missing("customer")
		}
		if err != nil {
			return err
		}
		return workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "customer.updated", "customer", &customerID, map[string]any{
			"display_name": name,
			"archived":     archive,
		})
	})
	if err != nil {
		return Customer{}, err
	}
	return s.GetCustomer(ctx, userID, workspaceID, customerID)
}

func (s *Service) workspace(ctx context.Context, userID, workspaceID uuid.UUID) (workspaces.Workspace, error) {
	return (&workspaces.Service{Pool: s.Pool}).Get(ctx, userID, workspaceID)
}

func validateCustomer(in CustomerInput) (string, any, any, any, error) {
	name := strings.TrimSpace(in.DisplayName)
	if name == "" || utf8.RuneCountInString(name) > 160 {
		return "", nil, nil, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_name", "Enter a customer name of 1 to 160 characters.")
	}
	if in.PaymentTermsDays < 0 || in.PaymentTermsDays > 365 {
		return "", nil, nil, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_terms", "Payment terms must be from 0 to 365 days.")
	}
	var email any
	if trimmed := strings.ToLower(strings.TrimSpace(in.Email)); trimmed != "" {
		if !strings.Contains(trimmed, "@") || utf8.RuneCountInString(trimmed) > 200 {
			return "", nil, nil, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_email", "Enter a valid email address, or leave it blank.")
		}
		email = trimmed
	}
	var address any
	if text := strings.TrimSpace(in.BillingAddress); text != "" {
		if utf8.RuneCountInString(text) > 500 {
			return "", nil, nil, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_address", "The billing address must be 500 characters or fewer.")
		}
		raw, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			return "", nil, nil, nil, err
		}
		address = raw
	}
	var tax any
	if value := strings.ToUpper(strings.TrimSpace(in.TaxID)); value != "" {
		if utf8.RuneCountInString(value) > 20 {
			return "", nil, nil, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_tax_id", "The tax id must be 20 characters or fewer.")
		}
		tax = value
	}
	return name, email, address, tax, nil
}

func missing(noun string) error {
	switch noun {
	case "customer":
		return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that customer.")
	case "invoice":
		return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that invoice.")
	default:
		return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that record.")
	}
}

func requestHash(parts ...string) []byte {
	h := sha256.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum(nil)
}
