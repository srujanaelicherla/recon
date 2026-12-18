// Package allocate posts payment allocations and reversals under row locks.
package allocate

import (
	"context"
	"crypto/sha256"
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

type Service struct {
	Pool *pgxpool.Pool
}

type Slice struct {
	InvoiceID uuid.UUID `json:"invoice_id"`
	Amount    int64     `json:"amount_minor"`
}

type Allocation struct {
	ID            uuid.UUID  `json:"id"`
	TransactionID uuid.UUID  `json:"transaction_id"`
	InvoiceID     uuid.UUID  `json:"invoice_id"`
	AmountMinor   int64      `json:"amount_minor"`
	Currency      string     `json:"currency"`
	Kind          string     `json:"kind"`
	ReversedAt    *time.Time `json:"reversed_at"`
	ReversalOf    *uuid.UUID `json:"reversal_of"`
}

type Result struct {
	Allocations []Allocation `json:"allocations"`
}

type AgingBucket struct {
	Bucket      string `json:"bucket"`
	AmountMinor int64  `json:"amount_minor"`
}

type Overview struct {
	Currency              string        `json:"currency"`
	From                  string        `json:"from,omitempty"`
	To                    string        `json:"to,omitempty"`
	DataOrigin            string        `json:"data_origin"`
	InvoicedMinor         int64         `json:"invoiced_minor"`
	OutstandingMinor      int64         `json:"outstanding_minor"`
	OverdueMinor          int64         `json:"overdue_minor"`
	CashInMinor           int64         `json:"cash_in_minor"`
	UnallocatedMinor      int64         `json:"unallocated_minor"`
	CashOutMinor          int64         `json:"cash_out_minor"`
	ReconciliationRateBps int           `json:"reconciliation_rate_bps"`
	Aging                 []AgingBucket `json:"aging"`
}

func (s *Service) Apply(ctx context.Context, userID, workspaceID, transactionID uuid.UUID, key string, hash []byte, slices []Slice) (int, []byte, error) {
	if len(key) < 8 || len(key) > 96 {
		return 0, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_idempotency_key", "Idempotency-Key must be between 8 and 96 characters.")
	}
	var status int
	var body []byte
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		stored, code, done, err := claim(ctx, tx, workspaceID, key, hash)
		if err != nil || done {
			status, body = code, stored
			return err
		}
		locked, err := lockPayment(ctx, tx, workspaceID, transactionID)
		if err != nil {
			return err
		}
		if locked.Direction != "credit" || locked.Status != "posted" {
			return apperr.New(http.StatusUnprocessableEntity, "payment_not_allocatable", "Only a posted credit can be allocated to an invoice.")
		}
		if len(slices) == 0 {
			return apperr.New(http.StatusUnprocessableEntity, "invalid_allocation", "Choose at least one invoice amount.")
		}
		invoiceIDs := make([]uuid.UUID, len(slices))
		var requested int64
		for i, slice := range slices {
			if slice.Amount < 1 {
				return apperr.New(http.StatusUnprocessableEntity, "invalid_amount", "Each allocation must be at least 1 minor unit.")
			}
			requested += slice.Amount
			invoiceIDs[i] = slice.InvoiceID
		}
		if requested > locked.Unallocated {
			return apperr.New(http.StatusUnprocessableEntity, "allocation_exceeds_payment", "This allocation is larger than the unallocated payment.")
		}
		if err := lockInvoices(ctx, tx, workspaceID, invoiceIDs); err != nil {
			return err
		}
		created := make([]Allocation, 0, len(slices))
		for _, slice := range slices {
			outstanding, currency, status, err := invoiceOutstanding(ctx, tx, workspaceID, slice.InvoiceID)
			if err != nil {
				return err
			}
			if status != "issued" {
				return apperr.New(http.StatusUnprocessableEntity, "invoice_not_issued", "Only an issued invoice can receive a payment.")
			}
			if currency != locked.Currency {
				return apperr.New(http.StatusUnprocessableEntity, "currency_mismatch", "The payment and the invoice use different currencies.")
			}
			if slice.Amount > outstanding {
				return apperr.New(http.StatusUnprocessableEntity, "allocation_exceeds_invoice", "This allocation is larger than the invoice outstanding balance.")
			}
			allocationID, err := id.New()
			if err != nil {
				return err
			}
			allocKey := key
			if len(slices) > 1 {
				allocKey = key + ":" + slice.InvoiceID.String()[:8]
			}
			row := Allocation{
				ID: allocationID, TransactionID: transactionID, InvoiceID: slice.InvoiceID,
				AmountMinor: slice.Amount, Currency: locked.Currency, Kind: "payment",
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO allocations (
					id, workspace_id, transaction_id, invoice_id, amount_minor, currency, kind, idempotency_key, created_by
				) VALUES ($1,$2,$3,$4,$5,$6,'payment',$7,$8)`,
				row.ID, workspaceID, transactionID, slice.InvoiceID, slice.Amount, locked.Currency, allocKey, userID); err != nil {
				if db.IsUnique(err) {
					return apperr.New(http.StatusConflict, "idempotency_conflict", "This Idempotency-Key was already used.")
				}
				return err
			}
			if err := postAllocation(ctx, tx, workspaceID, locked.Currency, allocationID, transactionID, slice.InvoiceID, slice.Amount, false, nil); err != nil {
				return err
			}
			created = append(created, row)
		}
		if err := refreshCaches(ctx, tx, transactionID, invoiceIDs); err != nil {
			return err
		}
		meta, err := json.Marshal(map[string]int{"count": len(created)})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO audit_events (id, workspace_id, actor_user_id, action, entity_type, entity_id, metadata)
			VALUES ($1,$2,$3,'allocation.posted','transaction',$4,$5)`,
			mustID(), workspaceID, userID, transactionID, meta); err != nil {
			return err
		}
		raw, err := json.Marshal(Result{Allocations: created})
		if err != nil {
			return err
		}
		status, body = http.StatusOK, raw
		return finish(ctx, tx, workspaceID, key, status, body)
	})
	return status, body, err
}

func (s *Service) Reverse(ctx context.Context, userID, workspaceID, allocationID uuid.UUID, key string, hash []byte) (int, []byte, error) {
	var status int
	var body []byte
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		stored, code, done, err := claim(ctx, tx, workspaceID, key, hash)
		if err != nil || done {
			status, body = code, stored
			return err
		}
		var original Allocation
		var txnID uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT id, transaction_id, invoice_id, amount_minor, currency, kind, reversed_at, reversal_of
			FROM allocations WHERE id = $1 AND workspace_id = $2`, allocationID, workspaceID).Scan(
			&original.ID, &txnID, &original.InvoiceID, &original.AmountMinor, &original.Currency, &original.Kind, &original.ReversedAt, &original.ReversalOf)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that allocation.")
		}
		if err != nil {
			return err
		}
		original.TransactionID = txnID
		if original.ReversedAt != nil || original.ReversalOf != nil {
			return apperr.New(http.StatusConflict, "already_reversed", "This allocation was already reversed.")
		}
		if _, err := lockPayment(ctx, tx, workspaceID, txnID); err != nil {
			return err
		}
		if err := lockInvoices(ctx, tx, workspaceID, []uuid.UUID{original.InvoiceID}); err != nil {
			return err
		}
		reversal, err := writeReversal(ctx, tx, userID, workspaceID, original, key)
		if err != nil {
			return err
		}
		if err := refreshCaches(ctx, tx, txnID, []uuid.UUID{original.InvoiceID}); err != nil {
			return err
		}
		raw, err := json.Marshal(map[string]any{"allocation": original, "reversal": reversal})
		if err != nil {
			return err
		}
		status, body = http.StatusOK, raw
		return finish(ctx, tx, workspaceID, key, status, body)
	})
	return status, body, err
}

func (s *Service) ReverseBank(ctx context.Context, userID, workspaceID, debitID, creditID uuid.UUID, key string, hash []byte) (int, []byte, error) {
	var status int
	var body []byte
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		stored, code, done, err := claim(ctx, tx, workspaceID, key, hash)
		if err != nil || done {
			status, body = code, stored
			return err
		}
		ids := []uuid.UUID{debitID, creditID}
		if ids[0].String() > ids[1].String() {
			ids[0], ids[1] = ids[1], ids[0]
		}
		payments := map[uuid.UUID]paymentRow{}
		for _, paymentID := range ids {
			row, err := lockPayment(ctx, tx, workspaceID, paymentID)
			if err != nil {
				return err
			}
			payments[paymentID] = row
		}
		debit, credit := payments[debitID], payments[creditID]
		if debit.Direction != "debit" || credit.Direction != "credit" || debit.Status != "posted" || credit.Status != "posted" {
			return apperr.New(http.StatusUnprocessableEntity, "not_a_reversal", "A bank reversal pairs a posted debit with a posted credit.")
		}
		if debit.SourceAccount != credit.SourceAccount || debit.Amount != credit.Amount || debit.Currency != credit.Currency {
			return apperr.New(http.StatusUnprocessableEntity, "not_a_reversal", "The debit does not match that credit.")
		}
		rows, err := tx.Query(ctx, `
			SELECT id, transaction_id, invoice_id, amount_minor, currency, kind
			FROM allocations
			WHERE transaction_id = $1 AND workspace_id = $2 AND reversed_at IS NULL AND reversal_of IS NULL
			ORDER BY invoice_id`, creditID, workspaceID)
		if err != nil {
			return err
		}
		var open []Allocation
		for rows.Next() {
			var item Allocation
			if err := rows.Scan(&item.ID, &item.TransactionID, &item.InvoiceID, &item.AmountMinor, &item.Currency, &item.Kind); err != nil {
				rows.Close()
				return err
			}
			open = append(open, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		invoiceIDs := make([]uuid.UUID, len(open))
		for i, item := range open {
			invoiceIDs[i] = item.InvoiceID
		}
		sortUUIDs(invoiceIDs)
		if err := lockInvoices(ctx, tx, workspaceID, invoiceIDs); err != nil {
			return err
		}
		for _, item := range open {
			if _, err := writeReversal(ctx, tx, userID, workspaceID, item, key+":"+item.ID.String()[:8]); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE transactions SET status = 'reversed' WHERE id = $1`, creditID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE transactions SET status = 'reversal' WHERE id = $1`, debitID); err != nil {
			return err
		}
		if err := refreshCaches(ctx, tx, creditID, invoiceIDs); err != nil {
			return err
		}
		raw, err := json.Marshal(map[string]any{"credit_id": creditID, "debit_id": debitID, "reversed_allocations": len(open)})
		if err != nil {
			return err
		}
		status, body = http.StatusOK, raw
		return finish(ctx, tx, workspaceID, key, status, body)
	})
	return status, body, err
}

func (s *Service) Overview(ctx context.Context, userID, workspaceID uuid.UUID, currency string, from, to *time.Time) (Overview, error) {
	var out Overview
	out.Currency = currency
	if from != nil {
		out.From = from.Format("2006-01-02")
	}
	if to != nil {
		out.To = to.Format("2006-01-02")
	}
	var fromArg, toArg any
	if from != nil {
		fromArg = out.From
	}
	if to != nil {
		toArg = out.To
	}
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var origin, timezone string
		err := tx.QueryRow(ctx, `SELECT data_origin, timezone FROM workspaces WHERE id = $1`, workspaceID).Scan(&origin, &timezone)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that workspace.")
		}
		if err != nil {
			return err
		}
		out.DataOrigin = origin
		loc, err := time.LoadLocation(timezone)
		if err != nil {
			loc = time.UTC
		}
		now := time.Now().In(loc)
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		var current, d30, d60, d90, over int64
		if err := tx.QueryRow(ctx, `
			SELECT
				COALESCE(sum(total_minor) FILTER (WHERE status = 'issued'), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (WHERE status = 'issued'), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (
					WHERE status = 'issued' AND due_date IS NOT NULL AND due_date < $5::date
				), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (
					WHERE status = 'issued' AND (due_date IS NULL OR due_date >= $5::date)
				), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (
					WHERE status = 'issued' AND due_date < $5::date AND due_date >= ($5::date - 30)
				), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (
					WHERE status = 'issued' AND due_date < ($5::date - 30) AND due_date >= ($5::date - 60)
				), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (
					WHERE status = 'issued' AND due_date < ($5::date - 60) AND due_date >= ($5::date - 90)
				), 0),
				COALESCE(sum(total_minor - allocated_minor - credited_minor) FILTER (
					WHERE status = 'issued' AND due_date < ($5::date - 90)
				), 0)
			FROM invoices
			WHERE workspace_id = $1 AND currency = $2
				AND ($3::date IS NULL OR issue_date >= $3::date)
				AND ($4::date IS NULL OR issue_date <= $4::date)`,
			workspaceID, currency, fromArg, toArg, today).Scan(
			&out.InvoicedMinor, &out.OutstandingMinor, &out.OverdueMinor, &current, &d30, &d60, &d90, &over); err != nil {
			return err
		}
		out.Aging = []AgingBucket{
			{Bucket: "current", AmountMinor: current},
			{Bucket: "1_30", AmountMinor: d30},
			{Bucket: "31_60", AmountMinor: d60},
			{Bucket: "61_90", AmountMinor: d90},
			{Bucket: "over_90", AmountMinor: over},
		}
		var allocated int64
		if err := tx.QueryRow(ctx, `
			SELECT
				COALESCE(sum(amount_minor) FILTER (WHERE direction = 'credit' AND status IN ('posted', 'reversed')), 0),
				COALESCE(sum(amount_minor - allocated_minor) FILTER (WHERE direction = 'credit' AND status = 'posted'), 0),
				COALESCE(sum(amount_minor) FILTER (WHERE direction = 'debit'), 0),
				COALESCE(sum(allocated_minor) FILTER (WHERE direction = 'credit' AND status IN ('posted', 'reversed')), 0)
			FROM transactions
			WHERE workspace_id = $1 AND currency = $2
				AND ($3::date IS NULL OR posted_on >= $3::date)
				AND ($4::date IS NULL OR posted_on <= $4::date)`,
			workspaceID, currency, fromArg, toArg).Scan(&out.CashInMinor, &out.UnallocatedMinor, &out.CashOutMinor, &allocated); err != nil {
			return err
		}
		if out.CashInMinor > 0 {
			out.ReconciliationRateBps = int(allocated * 10000 / out.CashInMinor)
		}
		return nil
	})
	return out, err
}

type paymentRow struct {
	ID            uuid.UUID
	SourceAccount uuid.UUID
	Direction     string
	Currency      string
	Amount        int64
	Allocated     int64
	Unallocated   int64
	Status        string
}

func lockPayment(ctx context.Context, tx pgx.Tx, workspaceID, transactionID uuid.UUID) (paymentRow, error) {
	var row paymentRow
	err := tx.QueryRow(ctx, `
		SELECT id, source_account_id, direction, currency, amount_minor, allocated_minor, status
		FROM transactions WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, transactionID, workspaceID).Scan(
		&row.ID, &row.SourceAccount, &row.Direction, &row.Currency, &row.Amount, &row.Allocated, &row.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, apperr.New(http.StatusNotFound, "not_found", "We couldn't find that payment.")
	}
	row.Unallocated = row.Amount - row.Allocated
	return row, err
}

func lockInvoices(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT id FROM invoices WHERE workspace_id = $1 AND id = ANY($2::uuid[]) ORDER BY id FOR UPDATE`, workspaceID, ids)
	if err != nil {
		return err
	}
	count := 0
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		count++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(unique(ids)) {
		return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that invoice.")
	}
	return nil
}

func invoiceOutstanding(ctx context.Context, tx pgx.Tx, workspaceID, invoiceID uuid.UUID) (int64, string, string, error) {
	var total, allocated, credited int64
	var currency, status string
	err := tx.QueryRow(ctx, `
		SELECT total_minor, allocated_minor, credited_minor, currency, status
		FROM invoices WHERE id = $1 AND workspace_id = $2`, invoiceID, workspaceID).Scan(&total, &allocated, &credited, &currency, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", "", apperr.New(http.StatusNotFound, "not_found", "We couldn't find that invoice.")
	}
	return total - allocated - credited, currency, status, err
}

func writeReversal(ctx context.Context, tx pgx.Tx, userID, workspaceID uuid.UUID, original Allocation, key string) (Allocation, error) {
	if _, err := tx.Exec(ctx, `UPDATE allocations SET reversed_at = now() WHERE id = $1 AND reversed_at IS NULL`, original.ID); err != nil {
		return Allocation{}, err
	}
	reversalID, err := id.New()
	if err != nil {
		return Allocation{}, err
	}
	now := time.Now().UTC()
	reversal := Allocation{
		ID: reversalID, TransactionID: original.TransactionID, InvoiceID: original.InvoiceID,
		AmountMinor: original.AmountMinor, Currency: original.Currency, Kind: original.Kind,
		ReversedAt: &now, ReversalOf: &original.ID,
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO allocations (
			id, workspace_id, transaction_id, invoice_id, amount_minor, currency, kind, idempotency_key, reversed_at, reversal_of, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now(),$9,$10)`,
		reversal.ID, workspaceID, original.TransactionID, original.InvoiceID, original.AmountMinor, original.Currency, original.Kind, fitKey(key), original.ID, userID); err != nil {
		return Allocation{}, err
	}
	var entryID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT id FROM ledger_entries
		WHERE workspace_id = $1 AND source_type = 'allocation' AND source_id = $2`, workspaceID, original.ID).Scan(&entryID)
	if err != nil {
		return Allocation{}, err
	}
	if err := postAllocation(ctx, tx, workspaceID, original.Currency, reversal.ID, original.TransactionID, original.InvoiceID, original.AmountMinor, true, &entryID); err != nil {
		return Allocation{}, err
	}
	return reversal, nil
}

func postAllocation(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, currency string, allocationID, transactionID, invoiceID uuid.UUID, amount int64, reverse bool, reversalOf *uuid.UUID) error {
	entryID, err := id.New()
	if err != nil {
		return err
	}
	debit, credit := "unapplied_cash", "accounts_receivable"
	if reverse {
		debit, credit = "accounts_receivable", "unapplied_cash"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ledger_entries (id, workspace_id, currency, kind, source_type, source_id, idempotency_key, reversal_of)
		VALUES ($1,$2,$3,$4,'allocation',$5,$6,$7)`,
		entryID, workspaceID, currency, map[bool]string{false: "allocation", true: "allocation_reversal"}[reverse], allocationID, "allocation:"+allocationID.String(), reversalOf); err != nil {
		return err
	}
	for _, line := range []struct {
		account string
		amount  int64
	}{{debit, amount}, {credit, -amount}} {
		lineID, err := id.New()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ledger_lines (id, entry_id, workspace_id, account, amount_minor, currency, invoice_id, transaction_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			lineID, entryID, workspaceID, line.account, line.amount, currency, invoiceID, transactionID); err != nil {
			return err
		}
	}
	return nil
}

func refreshCaches(ctx context.Context, tx pgx.Tx, transactionID uuid.UUID, invoiceIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		UPDATE transactions SET allocated_minor = COALESCE((
			SELECT sum(amount_minor) FROM allocations
			WHERE transaction_id = $1 AND reversed_at IS NULL AND reversal_of IS NULL
		), 0) WHERE id = $1`, transactionID); err != nil {
		return err
	}
	for _, invoiceID := range unique(invoiceIDs) {
		if _, err := tx.Exec(ctx, `
			UPDATE invoices SET allocated_minor = COALESCE((
				SELECT sum(amount_minor) FROM allocations
				WHERE invoice_id = $1 AND reversed_at IS NULL AND reversal_of IS NULL
			), 0) WHERE id = $1`, invoiceID); err != nil {
			return err
		}
	}
	return nil
}

func claim(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, key string, hash []byte) ([]byte, int, bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_keys (workspace_id, key, request_hash, status_code, response)
		VALUES ($1, $2, $3, 0, '{}'::jsonb) ON CONFLICT DO NOTHING`, workspaceID, key, hash)
	if err != nil {
		return nil, 0, false, err
	}
	if tag.RowsAffected() == 1 {
		return nil, 0, false, nil
	}
	var stored []byte
	var status int
	var response []byte
	err = tx.QueryRow(ctx, `
		SELECT request_hash, status_code, response FROM idempotency_keys WHERE workspace_id = $1 AND key = $2`, workspaceID, key).Scan(&stored, &status, &response)
	if err != nil {
		return nil, 0, false, err
	}
	if shaEqual(stored, hash) && status != 0 {
		return response, status, true, nil
	}
	if status == 0 {
		return nil, 0, false, apperr.New(http.StatusConflict, "idempotency_in_progress", "A request with this Idempotency-Key is already running.")
	}
	return nil, 0, false, apperr.New(http.StatusConflict, "idempotency_conflict", "This Idempotency-Key was already used for a different request.")
}

func finish(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, key string, status int, body []byte) error {
	_, err := tx.Exec(ctx, `
		UPDATE idempotency_keys SET status_code = $3, response = $4 WHERE workspace_id = $1 AND key = $2`,
		workspaceID, key, status, body)
	return err
}

func fitKey(key string) string {
	if len(key) > 128 {
		sum := sha256.Sum256([]byte(key))
		return "rev:" + encodeHex(sum[:16])
	}
	if len(key) < 8 {
		return "reversal-" + key
	}
	return key
}

func encodeHex(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, value := range b {
		out[i*2] = digits[value>>4]
		out[i*2+1] = digits[value&0x0f]
	}
	return string(out)
}

func shaEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

func unique(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func sortUUIDs(ids []uuid.UUID) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j].String() < ids[j-1].String(); j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
}

func mustID() uuid.UUID {
	value, err := id.New()
	if err != nil {
		return uuid.New()
	}
	return value
}
