package billing

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/money"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

func (s *Service) CreateInvoice(ctx context.Context, userID, workspaceID uuid.UUID, requestID string, in InvoiceInput) (Invoice, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return Invoice{}, err
	}
	priced, err := priceInput(in.Lines)
	if err != nil {
		return Invoice{}, err
	}
	issueDate, dueDate, err := optionalDates(in.IssueDate, in.DueDate)
	if err != nil {
		return Invoice{}, err
	}
	invoiceID, err := id.New()
	if err != nil {
		return Invoice{}, err
	}
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var currency, origin, customerCurrency string
		var archived bool
		err := tx.QueryRow(ctx, `
			SELECT w.base_currency, w.data_origin, c.archived_at IS NOT NULL, c.currency
			FROM workspaces w
			JOIN customers c ON c.workspace_id = w.id
			WHERE w.id = $1 AND c.id = $2`, workspaceID, in.CustomerID).Scan(&currency, &origin, &archived, &customerCurrency)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("customer")
		}
		if err != nil {
			return err
		}
		if archived {
			return apperr.New(http.StatusUnprocessableEntity, "customer_archived", "Choose an active customer.")
		}
		if customerCurrency != currency {
			return apperr.New(http.StatusUnprocessableEntity, "currency_mismatch", "The customer currency must match the workspace currency.")
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO invoices (
				id, workspace_id, customer_id, status, currency,
				issue_date, due_date, subtotal_minor, discount_minor, tax_minor, total_minor, data_origin
			) VALUES (
				$1, $2, $3, 'draft', $4,
				$5, $6, $7, $8, $9, $10, $11
			)`,
			invoiceID, workspaceID, in.CustomerID, currency,
			dateArg(issueDate), dateArg(dueDate), priced.Subtotal, priced.Discount, priced.Tax, priced.Total, origin)
		if err != nil {
			return err
		}
		if err := insertLines(ctx, tx, workspaceID, invoiceID, in.Lines, priced); err != nil {
			return err
		}
		return workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "invoice.created", "invoice", &invoiceID, map[string]any{
			"customer_id": in.CustomerID.String(),
			"total_minor": priced.Total,
			"currency":    currency,
		})
	})
	if err != nil {
		return Invoice{}, err
	}
	return s.GetInvoice(ctx, userID, workspaceID, invoiceID)
}

func (s *Service) ListInvoices(ctx context.Context, userID, workspaceID uuid.UUID) ([]Invoice, bool, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return nil, false, err
	}
	var out []Invoice
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, invoiceSelect+`
			WHERE i.workspace_id = $1
			ORDER BY i.created_at DESC, i.id DESC
			LIMIT 51`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			invoice, err := scanInvoice(rows)
			if err != nil {
				return err
			}
			out = append(out, invoice)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return attachLines(ctx, tx, out)
	})
	if out == nil {
		out = []Invoice{}
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	return out, more, err
}

func (s *Service) GetInvoice(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID) (Invoice, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return Invoice{}, err
	}
	var invoice Invoice
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var err error
		invoice, err = loadInvoice(ctx, tx, workspaceID, invoiceID)
		return err
	})
	return invoice, err
}

func (s *Service) UpdateInvoice(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID string, in InvoiceInput) (Invoice, error) {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return Invoice{}, err
	}
	priced, err := priceInput(in.Lines)
	if err != nil {
		return Invoice{}, err
	}
	issueDate, dueDate, err := optionalDates(in.IssueDate, in.DueDate)
	if err != nil {
		return Invoice{}, err
	}
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `
			SELECT status FROM invoices WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, invoiceID, workspaceID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("invoice")
		}
		if err != nil {
			return err
		}
		if status != "draft" {
			return apperr.New(http.StatusConflict, "invoice_not_draft", "Only a draft can be edited.")
		}
		var archived bool
		err = tx.QueryRow(ctx, `
			SELECT archived_at IS NOT NULL FROM customers WHERE id = $1 AND workspace_id = $2`, in.CustomerID, workspaceID).Scan(&archived)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("customer")
		}
		if err != nil {
			return err
		}
		if archived {
			return apperr.New(http.StatusUnprocessableEntity, "customer_archived", "Choose an active customer.")
		}
		tag, err := tx.Exec(ctx, `
			UPDATE invoices SET
				customer_id = $1, issue_date = $2, due_date = $3,
				subtotal_minor = $4, discount_minor = $5, tax_minor = $6, total_minor = $7
			WHERE id = $8 AND workspace_id = $9 AND status = 'draft'`,
			in.CustomerID, dateArg(issueDate), dateArg(dueDate),
			priced.Subtotal, priced.Discount, priced.Tax, priced.Total, invoiceID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return missing("invoice")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM invoice_lines WHERE invoice_id = $1 AND workspace_id = $2`, invoiceID, workspaceID); err != nil {
			return err
		}
		if err := insertLines(ctx, tx, workspaceID, invoiceID, in.Lines, priced); err != nil {
			return err
		}
		return workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "invoice.updated", "invoice", &invoiceID, map[string]any{
			"total_minor": priced.Total,
		})
	})
	if err != nil {
		return Invoice{}, err
	}
	return s.GetInvoice(ctx, userID, workspaceID, invoiceID)
}

func (s *Service) Issue(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID, key string) (Response, error) {
	hash := requestHash("issue", invoiceID.String())
	var response Response
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		if replay, ok, err := readIdempotency(ctx, tx, workspaceID, key, hash); err != nil || ok {
			response = replay
			return err
		}
		var status, currency string
		var subtotal, discount, tax, total int64
		var issueDate, dueDate *string
		err := tx.QueryRow(ctx, `
			SELECT status, currency, subtotal_minor, discount_minor, tax_minor, total_minor,
				to_char(issue_date, 'YYYY-MM-DD'), to_char(due_date, 'YYYY-MM-DD')
			FROM invoices
			WHERE id = $1 AND workspace_id = $2
			FOR UPDATE`, invoiceID, workspaceID).Scan(&status, &currency, &subtotal, &discount, &tax, &total, &issueDate, &dueDate)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("invoice")
		}
		if err != nil {
			return err
		}
		if status != "draft" {
			return apperr.New(http.StatusConflict, "invoice_not_draft", "This invoice is no longer a draft.")
		}
		lines, err := loadLines(ctx, tx, invoiceID)
		if err != nil {
			return err
		}
		inputs := make([]LineInput, len(lines))
		for i, line := range lines {
			inputs[i] = LineInput{
				Description: line.Description, QuantityMicros: line.QuantityMicros,
				UnitAmount: line.UnitAmountMinor, Discount: line.DiscountMinor, TaxRateBps: line.TaxRateBps,
			}
		}
		priced, err := priceInput(inputs)
		if err != nil {
			return err
		}
		if priced.Subtotal != subtotal || priced.Discount != discount || priced.Tax != tax || priced.Total != total {
			return apperr.New(http.StatusConflict, "totals_mismatch", "The stored totals do not match the lines. Save the draft again.")
		}
		var prefix, timezone, instructions, baseCurrency string
		var fyStart, terms int
		var customerID uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT w.invoice_prefix, w.fy_start_month, w.timezone, w.payment_instructions, w.base_currency,
				c.payment_terms_days, i.customer_id
			FROM invoices i
			JOIN workspaces w ON w.id = i.workspace_id
			JOIN customers c ON c.id = i.customer_id
			WHERE i.id = $1`, invoiceID).Scan(&prefix, &fyStart, &timezone, &instructions, &baseCurrency, &terms, &customerID)
		if err != nil {
			return err
		}
		if currency != baseCurrency {
			return apperr.New(http.StatusUnprocessableEntity, "currency_mismatch", "The invoice currency must match the workspace currency.")
		}
		issuedOn, err := resolveIssueDate(issueDate, timezone)
		if err != nil {
			return err
		}
		dueOn, err := resolveDueDate(dueDate, issuedOn, terms)
		if err != nil {
			return err
		}
		year := financialYear(issuedOn, fyStart)
		seq, err := nextNumber(ctx, tx, workspaceID, fmt.Sprintf("%d", year))
		if err != nil {
			return err
		}
		number := fmt.Sprintf("%s-%d-%04d", prefix, year, seq)
		tag, err := tx.Exec(ctx, `
			UPDATE invoices SET
				number = $1, status = 'issued', issue_date = $2, due_date = $3,
				payment_instructions = $4, issued_at = now()
			WHERE id = $5 AND workspace_id = $6 AND status = 'draft'`,
			number, issuedOn.Format("2006-01-02"), dueOn.Format("2006-01-02"), instructions, invoiceID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return missing("invoice")
		}
		if err := postJournal(ctx, tx, workspaceID, currency, "issue_invoice", "invoice", invoiceID, key, &invoiceID, &customerID, "accounts_receivable", "invoiced", total); err != nil {
			return err
		}
		if err := workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "invoice.issued", "invoice", &invoiceID, map[string]any{
			"number": number, "total_minor": total, "currency": currency,
		}); err != nil {
			return err
		}
		invoice, err := loadInvoice(ctx, tx, workspaceID, invoiceID)
		if err != nil {
			return err
		}
		response, err = storeIdempotency(ctx, tx, workspaceID, key, hash, http.StatusOK, invoice)
		return err
	})
	return response, err
}

func (s *Service) Cancel(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID, key string) (Response, error) {
	hash := requestHash("cancel", invoiceID.String())
	var response Response
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		if replay, ok, err := readIdempotency(ctx, tx, workspaceID, key, hash); err != nil || ok {
			response = replay
			return err
		}
		var status, currency string
		var total, allocated, credited int64
		var customerID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT status, currency, total_minor, allocated_minor, credited_minor, customer_id
			FROM invoices WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, invoiceID, workspaceID).
			Scan(&status, &currency, &total, &allocated, &credited, &customerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("invoice")
		}
		if err != nil {
			return err
		}
		if status == "cancelled" {
			return apperr.New(http.StatusConflict, "invoice_cancelled", "This invoice is already cancelled.")
		}
		if allocated > 0 || credited > 0 {
			return apperr.New(http.StatusConflict, "invoice_has_activity", "This invoice has a credit or a payment, so it cannot be cancelled.")
		}
		if status == "issued" {
			if err := postJournal(ctx, tx, workspaceID, currency, "cancel_invoice", "invoice", invoiceID, key, &invoiceID, &customerID, "invoiced", "accounts_receivable", total); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `
			UPDATE invoices SET status = 'cancelled', cancelled_at = now()
			WHERE id = $1 AND workspace_id = $2 AND status = $3`, invoiceID, workspaceID, status)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return missing("invoice")
		}
		if err := workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "invoice.cancelled", "invoice", &invoiceID, map[string]any{
			"previous_status": status,
		}); err != nil {
			return err
		}
		invoice, err := loadInvoice(ctx, tx, workspaceID, invoiceID)
		if err != nil {
			return err
		}
		response, err = storeIdempotency(ctx, tx, workspaceID, key, hash, http.StatusOK, invoice)
		return err
	})
	return response, err
}

func (s *Service) Credit(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID, key, reason string, amount int64) (Response, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return Response{}, apperr.New(http.StatusUnprocessableEntity, "invalid_reason", "Enter a reason of 1 to 500 characters.")
	}
	if amount < 1 {
		return Response{}, apperr.New(http.StatusUnprocessableEntity, "invalid_amount", "The credit must be at least 1 minor unit.")
	}
	hash := requestHash("credit", invoiceID.String(), fmt.Sprintf("%d", amount), reason)
	var response Response
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		if replay, ok, err := readIdempotency(ctx, tx, workspaceID, key, hash); err != nil || ok {
			response = replay
			return err
		}
		var status, currency string
		var total, allocated, credited int64
		var customerID uuid.UUID
		var fyStart int
		err := tx.QueryRow(ctx, `
			SELECT i.status, i.currency, i.total_minor, i.allocated_minor, i.credited_minor, i.customer_id, w.fy_start_month
			FROM invoices i
			JOIN workspaces w ON w.id = i.workspace_id
			WHERE i.id = $1 AND i.workspace_id = $2
			FOR UPDATE OF i`, invoiceID, workspaceID).Scan(&status, &currency, &total, &allocated, &credited, &customerID, &fyStart)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("invoice")
		}
		if err != nil {
			return err
		}
		if status != "issued" {
			return apperr.New(http.StatusConflict, "invoice_not_issued", "Credit notes apply to issued invoices.")
		}
		if allocated+credited+amount > total {
			return apperr.New(http.StatusUnprocessableEntity, "credit_exceeds_invoice", "The credit is larger than the amount still collectible.")
		}
		loc, err := time.LoadLocation(mustTimezone(ctx, tx, workspaceID))
		if err != nil {
			return err
		}
		year := financialYear(time.Now().In(loc), fyStart)
		seq, err := nextNumber(ctx, tx, workspaceID, fmt.Sprintf("CN%d", year))
		if err != nil {
			return err
		}
		noteID, err := id.New()
		if err != nil {
			return err
		}
		number := fmt.Sprintf("CN-%d-%04d", year, seq)
		var note CreditNote
		err = tx.QueryRow(ctx, `
			INSERT INTO credit_notes (id, workspace_id, invoice_id, number, amount_minor, currency, reason, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'issued')
			RETURNING id, invoice_id, number, amount_minor, currency, reason, status, issued_at`,
			noteID, workspaceID, invoiceID, number, amount, currency, reason).
			Scan(&note.ID, &note.InvoiceID, &note.Number, &note.AmountMinor, &note.Currency, &note.Reason, &note.Status, &note.IssuedAt)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE invoices SET credited_minor = credited_minor + $1
			WHERE id = $2 AND workspace_id = $3 AND status = 'issued'
			  AND allocated_minor + credited_minor + $1 <= total_minor`, amount, invoiceID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.New(http.StatusUnprocessableEntity, "credit_exceeds_invoice", "The credit is larger than the amount still collectible.")
		}
		if err := postJournal(ctx, tx, workspaceID, currency, "credit_note", "credit_note", noteID, key, &invoiceID, &customerID, "invoiced", "accounts_receivable", amount); err != nil {
			return err
		}
		if err := workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "credit_note.issued", "credit_note", &noteID, map[string]any{
			"invoice_id": invoiceID.String(), "amount_minor": amount, "currency": currency, "number": number,
		}); err != nil {
			return err
		}
		invoice, err := loadInvoice(ctx, tx, workspaceID, invoiceID)
		if err != nil {
			return err
		}
		response, err = storeIdempotency(ctx, tx, workspaceID, key, hash, http.StatusOK, map[string]any{
			"credit_note": note,
			"invoice":     invoice,
		})
		return err
	})
	return response, err
}

func (s *Service) PublicLink(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID, key string) (Response, error) {
	hash := requestHash("link", invoiceID.String())
	var response Response
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		if replay, ok, err := readIdempotency(ctx, tx, workspaceID, key, hash); err != nil || ok {
			response = replay
			return err
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM invoices WHERE id = $1 AND workspace_id = $2`, invoiceID, workspaceID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("invoice")
		}
		if err != nil {
			return err
		}
		if status != "issued" {
			return apperr.New(http.StatusConflict, "invoice_not_issued", "A public link is available after the invoice is issued.")
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		token := hex.EncodeToString(raw)
		sum := sha256.Sum256([]byte(token))
		_, err = tx.Exec(ctx, `
			INSERT INTO invoice_public_tokens (invoice_id, workspace_id, token_hash)
			VALUES ($1, $2, $3)
			ON CONFLICT (invoice_id) DO UPDATE
			SET token_hash = EXCLUDED.token_hash, revoked_at = NULL, created_at = now()`,
			invoiceID, workspaceID, sum[:])
		if err != nil {
			return err
		}
		if err := workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "invoice_link.created", "invoice", &invoiceID, map[string]any{}); err != nil {
			return err
		}
		response, err = storeIdempotency(ctx, tx, workspaceID, key, hash, http.StatusOK, map[string]string{"token": token})
		return err
	})
	return response, err
}

func (s *Service) RevokeLink(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID string) error {
	if _, err := s.workspace(ctx, userID, workspaceID); err != nil {
		return err
	}
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE invoice_public_tokens SET revoked_at = now()
			WHERE invoice_id = $1 AND workspace_id = $2 AND revoked_at IS NULL`, invoiceID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return missing("invoice")
		}
		return workspaces.Record(ctx, tx, &workspaceID, userID, requestID, "invoice_link.revoked", "invoice", &invoiceID, map[string]any{})
	})
}

func (s *Service) Public(ctx context.Context, token string) (PublicInvoice, error) {
	if len(token) < 32 || len(token) > 128 {
		return PublicInvoice{}, missing("invoice")
	}
	sum := sha256.Sum256([]byte(token))
	var invoice PublicInvoice
	var due *time.Time
	var lines []byte
	err := s.Pool.QueryRow(ctx, `
		SELECT business_name, customer_name, number, status, currency, total_minor, outstanding_minor,
			due_date, payment_instructions, lines, data_origin
		FROM public_invoice_by_token($1)`, sum[:]).Scan(
		&invoice.BusinessName, &invoice.CustomerName, &invoice.Number, &invoice.Status, &invoice.Currency,
		&invoice.TotalMinor, &invoice.OutstandingMinor, &due, &invoice.PaymentInstructions, &lines, &invoice.DataOrigin)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicInvoice{}, missing("invoice")
	}
	if err != nil {
		return PublicInvoice{}, err
	}
	if due != nil {
		value := due.Format("2006-01-02")
		invoice.DueDate = &value
	}
	if err := json.Unmarshal(lines, &invoice.Lines); err != nil {
		return PublicInvoice{}, err
	}
	if invoice.Lines == nil {
		invoice.Lines = []PublicLine{}
	}
	return invoice, nil
}

func (s *Service) Duplicate(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID, requestID string) (Invoice, error) {
	source, err := s.GetInvoice(ctx, userID, workspaceID, invoiceID)
	if err != nil {
		return Invoice{}, err
	}
	lines := make([]LineInput, len(source.Lines))
	for i, line := range source.Lines {
		lines[i] = LineInput{
			Description: line.Description, QuantityMicros: line.QuantityMicros,
			UnitAmount: line.UnitAmountMinor, Discount: line.DiscountMinor, TaxRateBps: line.TaxRateBps,
		}
	}
	return s.CreateInvoice(ctx, userID, workspaceID, requestID, InvoiceInput{CustomerID: source.CustomerID, Lines: lines})
}

const invoiceSelect = `
	SELECT i.id, i.customer_id, i.number, i.status, i.currency,
		to_char(i.issue_date, 'YYYY-MM-DD'), to_char(i.due_date, 'YYYY-MM-DD'),
		i.subtotal_minor, i.discount_minor, i.tax_minor, i.total_minor,
		i.allocated_minor, i.credited_minor, i.data_origin, i.payment_instructions, w.timezone
	FROM invoices i
	JOIN workspaces w ON w.id = i.workspace_id
`

func loadInvoice(ctx context.Context, tx pgx.Tx, workspaceID, invoiceID uuid.UUID) (Invoice, error) {
	rows, err := tx.Query(ctx, invoiceSelect+` WHERE i.id = $1 AND i.workspace_id = $2`, invoiceID, workspaceID)
	if err != nil {
		return Invoice{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Invoice{}, err
		}
		return Invoice{}, missing("invoice")
	}
	invoice, err := scanInvoice(rows)
	if err != nil {
		return Invoice{}, err
	}
	if err := rows.Err(); err != nil {
		return Invoice{}, err
	}
	rows.Close()
	list := []Invoice{invoice}
	if err := attachLines(ctx, tx, list); err != nil {
		return Invoice{}, err
	}
	return list[0], nil
}

type invoiceScanner interface {
	Scan(dest ...any) error
}

func scanInvoice(row invoiceScanner) (Invoice, error) {
	var invoice Invoice
	var timezone string
	err := row.Scan(
		&invoice.ID, &invoice.CustomerID, &invoice.Number, &invoice.Status, &invoice.Currency,
		&invoice.IssueDate, &invoice.DueDate,
		&invoice.SubtotalMinor, &invoice.DiscountMinor, &invoice.TaxMinor, &invoice.TotalMinor,
		&invoice.AllocatedMinor, &invoice.CreditedMinor, &invoice.DataOrigin, &invoice.PaymentInstructions, &timezone,
	)
	if err != nil {
		return Invoice{}, err
	}
	invoice.OutstandingMinor = invoice.TotalMinor - invoice.AllocatedMinor - invoice.CreditedMinor
	invoice.DerivedState = derivedState(invoice, today(timezone))
	invoice.Lines = []Line{}
	return invoice, nil
}

func loadLines(ctx context.Context, tx pgx.Tx, invoiceID uuid.UUID) ([]Line, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, description, quantity_micros, unit_amount_minor, discount_minor,
			tax_rate_bps, tax_minor, line_total_minor
		FROM invoice_lines
		WHERE invoice_id = $1
		ORDER BY position`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []Line
	for rows.Next() {
		var line Line
		if err := rows.Scan(&line.ID, &line.Description, &line.QuantityMicros, &line.UnitAmountMinor, &line.DiscountMinor, &line.TaxRateBps, &line.TaxMinor, &line.LineTotalMinor); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func attachLines(ctx context.Context, tx pgx.Tx, invoices []Invoice) error {
	if len(invoices) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(invoices))
	byID := map[uuid.UUID]*Invoice{}
	for i := range invoices {
		ids[i] = invoices[i].ID
		byID[invoices[i].ID] = &invoices[i]
	}
	rows, err := tx.Query(ctx, `
		SELECT invoice_id, id, description, quantity_micros, unit_amount_minor, discount_minor,
			tax_rate_bps, tax_minor, line_total_minor
		FROM invoice_lines
		WHERE invoice_id = ANY($1)
		ORDER BY position`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var invoiceID uuid.UUID
		var line Line
		if err := rows.Scan(&invoiceID, &line.ID, &line.Description, &line.QuantityMicros, &line.UnitAmountMinor, &line.DiscountMinor, &line.TaxRateBps, &line.TaxMinor, &line.LineTotalMinor); err != nil {
			return err
		}
		if invoice := byID[invoiceID]; invoice != nil {
			invoice.Lines = append(invoice.Lines, line)
		}
	}
	return rows.Err()
}

func insertLines(ctx context.Context, tx pgx.Tx, workspaceID, invoiceID uuid.UUID, inputs []LineInput, priced money.Document) error {
	for i, line := range inputs {
		lineID, err := id.New()
		if err != nil {
			return err
		}
		got := priced.Lines[i]
		_, err = tx.Exec(ctx, `
			INSERT INTO invoice_lines (
				id, workspace_id, invoice_id, position, description, quantity_micros,
				unit_amount_minor, discount_minor, tax_rate_bps, tax_minor, line_total_minor
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			lineID, workspaceID, invoiceID, i+1, line.Description, line.QuantityMicros,
			line.UnitAmount, got.Discount, line.TaxRateBps, got.Tax, got.Total)
		if err != nil {
			return err
		}
	}
	return nil
}

func postJournal(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, currency, kind, sourceType string, sourceID uuid.UUID, key string, invoiceID, customerID *uuid.UUID, debitAccount, creditAccount string, amount int64) error {
	if amount < 1 {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_amount", "The amount must be at least 1 minor unit.")
	}
	entryID, err := id.New()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO ledger_entries (
			id, workspace_id, currency, kind, source_type, source_id, idempotency_key
		) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		entryID, workspaceID, currency, kind, sourceType, sourceID, key)
	if db.IsUnique(err) {
		return apperr.New(http.StatusConflict, "idempotency_conflict", "This Idempotency-Key was already used for a different request.")
	}
	if err != nil {
		return err
	}
	for _, line := range []struct {
		account string
		amount  int64
	}{
		{debitAccount, amount},
		{creditAccount, -amount},
	} {
		lineID, err := id.New()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO ledger_lines (id, entry_id, workspace_id, account, amount_minor, currency, invoice_id, customer_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			lineID, entryID, workspaceID, line.account, line.amount, currency, invoiceID, customerID)
		if err != nil {
			return err
		}
	}
	return nil
}

func nextNumber(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, label string) (int64, error) {
	var seq int64
	err := tx.QueryRow(ctx, `
		INSERT INTO invoice_counters (workspace_id, fy_label, last_value)
		VALUES ($1, $2, 1)
		ON CONFLICT (workspace_id, fy_label) DO UPDATE
		SET last_value = invoice_counters.last_value + 1
		RETURNING last_value`, workspaceID, label).Scan(&seq)
	return seq, err
}

func readIdempotency(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, key string, hash []byte) (Response, bool, error) {
	var response Response
	var stored []byte
	err := tx.QueryRow(ctx, `
		SELECT status_code, response, request_hash
		FROM idempotency_keys WHERE workspace_id = $1 AND key = $2`, workspaceID, key).Scan(&response.Status, &response.Body, &stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return Response{}, false, nil
	}
	if err != nil {
		return Response{}, false, err
	}
	if !bytes.Equal(stored, hash) {
		return Response{}, false, apperr.New(http.StatusConflict, "idempotency_conflict", "This Idempotency-Key was already used for a different request.")
	}
	return response, true, nil
}

func storeIdempotency(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, key string, hash []byte, status int, body any) (Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO idempotency_keys (workspace_id, key, request_hash, status_code, response)
		VALUES ($1, $2, $3, $4, $5::jsonb)`, workspaceID, key, hash, status, raw)
	if err != nil {
		return Response{}, err
	}
	return Response{Status: status, Body: raw}, nil
}

func priceInput(lines []LineInput) (money.Document, error) {
	inputs := make([]money.LineInput, len(lines))
	for i, line := range lines {
		description := strings.TrimSpace(line.Description)
		if description == "" || utf8.RuneCountInString(description) > 500 {
			return money.Document{}, apperr.New(http.StatusUnprocessableEntity, "invalid_line", "Each line needs a description of 1 to 500 characters.")
		}
		lines[i].Description = description
		inputs[i] = money.LineInput{
			QuantityMicros: line.QuantityMicros,
			UnitAmount:     line.UnitAmount,
			Discount:       line.Discount,
			TaxRateBps:     line.TaxRateBps,
		}
	}
	priced, err := money.Price(inputs)
	if err != nil {
		return money.Document{}, apperr.New(http.StatusUnprocessableEntity, "invalid_amount", "Check the quantity, price, discount, and tax. Each line must total at least 1 minor unit.")
	}
	return priced, nil
}

func optionalDates(issue, due string) (string, string, error) {
	if issue != "" {
		if _, err := parseDate(issue); err != nil {
			return "", "", err
		}
	}
	if due != "" {
		if _, err := parseDate(due); err != nil {
			return "", "", err
		}
	}
	if issue != "" && due != "" && due < issue {
		return "", "", apperr.New(http.StatusUnprocessableEntity, "invalid_date", "The due date cannot be before the issue date.")
	}
	return issue, due, nil
}

func parseDate(value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Year() < 2000 || parsed.Year() > 2100 {
		return time.Time{}, apperr.New(http.StatusUnprocessableEntity, "invalid_date", "Use a date as YYYY-MM-DD.")
	}
	return parsed, nil
}

func dateArg(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func resolveIssueDate(existing *string, timezone string) (time.Time, error) {
	if existing != nil && *existing != "" {
		return parseDate(*existing)
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, apperr.New(http.StatusUnprocessableEntity, "invalid_timezone", "The workspace time zone is not valid.")
	}
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), nil
}

func resolveDueDate(existing *string, issued time.Time, terms int) (time.Time, error) {
	if existing != nil && *existing != "" {
		due, err := parseDate(*existing)
		if err != nil {
			return time.Time{}, err
		}
		if due.Before(issued) {
			return time.Time{}, apperr.New(http.StatusUnprocessableEntity, "invalid_date", "The due date cannot be before the issue date.")
		}
		return due, nil
	}
	return issued.AddDate(0, 0, terms), nil
}

func financialYear(issued time.Time, startMonth int) int {
	if int(issued.Month()) < startMonth {
		return issued.Year() - 1
	}
	return issued.Year()
}

func derivedState(invoice Invoice, today string) string {
	switch invoice.Status {
	case "draft":
		return "draft"
	case "cancelled":
		return "cancelled"
	}
	if invoice.OutstandingMinor <= 0 {
		return "paid"
	}
	if invoice.DueDate != nil && *invoice.DueDate != "" && *invoice.DueDate < today {
		return "overdue"
	}
	if invoice.AllocatedMinor > 0 || invoice.CreditedMinor > 0 {
		return "partially_paid"
	}
	return "unpaid"
}

func today(timezone string) string {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.UTC
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func mustTimezone(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID) string {
	var timezone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM workspaces WHERE id = $1`, workspaceID).Scan(&timezone); err != nil {
		return "UTC"
	}
	return timezone
}
