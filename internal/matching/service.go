package matching

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/allocate"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
)

type Service struct {
	Pool     *pgxpool.Pool
	Allocate *allocate.Service
}

type View struct {
	ID            uuid.UUID  `json:"id"`
	TransactionID uuid.UUID  `json:"transaction_id"`
	Algorithm     string     `json:"algorithm"`
	Score         int        `json:"score"`
	Action        string     `json:"action"`
	Status        string     `json:"status"`
	Evidence      any        `json:"evidence"`
	Candidates    []ViewLine `json:"candidates"`
}

type ViewLine struct {
	InvoiceID      uuid.UUID `json:"invoice_id"`
	InvoiceNumber  string    `json:"invoice_number"`
	Rank           int       `json:"rank"`
	Score          int       `json:"score"`
	ProposedAmount int64     `json:"proposed_amount_minor"`
	Signals        any       `json:"signals"`
}

func (s *Service) Generate(ctx context.Context, userID, workspaceID uuid.UUID) ([]View, error) {
	var views []View
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var auto bool
		if err := tx.QueryRow(ctx, `SELECT auto_confirm_strict FROM workspaces WHERE id = $1`, workspaceID).Scan(&auto); err != nil {
			return err
		}
		payments, err := loadPayments(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(payments))
		for i, payment := range payments {
			ids[i] = payment.ID
		}
		if len(ids) > 0 {
			if _, err := tx.Exec(ctx, `
				DELETE FROM match_suggestions
				WHERE workspace_id = $1 AND status = 'open' AND transaction_id = ANY($2::uuid[])`, workspaceID, ids); err != nil {
				return err
			}
		}
		built := make([]Suggestion, 0, len(payments))
		for _, payment := range payments {
			suggestion, err := build(ctx, tx, workspaceID, payment)
			if err != nil {
				return err
			}
			built = append(built, suggestion)
		}
		built = Assign(built)
		for i, payment := range payments {
			suggestion := built[i]
			view, err := saveSuggestion(ctx, tx, workspaceID, payment.ID, suggestion)
			if err != nil {
				return err
			}
			views = append(views, view)
			if auto && suggestion.Action == "ready_to_confirm" && suggestion.ReversalOf == nil && len(suggestion.Candidates) == 1 {
				slice := []allocate.Slice{{InvoiceID: suggestion.Candidates[0].Invoice.ID, Amount: suggestion.Candidates[0].ProposedAmount}}
				if _, _, err := s.Allocate.Apply(ctx, userID, workspaceID, payment.ID, "suggestion:"+view.ID.String(), hashSuggestion(view.ID, slice), slice); err == nil {
					if _, err := tx.Exec(ctx, `UPDATE match_suggestions SET status = 'confirmed' WHERE id = $1`, view.ID); err != nil {
						return err
					}
					view.Status = "confirmed"
					views[len(views)-1] = view
				}
			}
		}
		return nil
	})
	if views == nil {
		views = []View{}
	}
	return views, err
}

func (s *Service) List(ctx context.Context, userID, workspaceID uuid.UUID) ([]View, error) {
	var views []View
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, transaction_id, algorithm, score, action, status, evidence
			FROM match_suggestions WHERE workspace_id = $1 AND status = 'open'
			ORDER BY created_at DESC LIMIT 100`, workspaceID)
		if err != nil {
			return err
		}
		for rows.Next() {
			view, err := scanView(rows)
			if err != nil {
				rows.Close()
				return err
			}
			views = append(views, view)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range views {
			lines, err := loadLines(ctx, tx, views[i].ID)
			if err != nil {
				return err
			}
			views[i].Candidates = lines
		}
		return nil
	})
	if views == nil {
		views = []View{}
	}
	return views, err
}

func (s *Service) Confirm(ctx context.Context, userID, workspaceID, suggestionID uuid.UUID, key string, hash []byte, slices []allocate.Slice) (int, []byte, error) {
	var txnID uuid.UUID
	var evidence map[string]any
	var action, status string
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var raw []byte
		err := tx.QueryRow(ctx, `
			SELECT transaction_id, action, status, evidence
			FROM match_suggestions WHERE id = $1 AND workspace_id = $2`, suggestionID, workspaceID).Scan(&txnID, &action, &status, &raw)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &evidence)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return 0, nil, apperr.New(http.StatusNotFound, "not_found", "We couldn't find that suggestion.")
		}
		return 0, nil, err
	}
	if status != "open" {
		return 0, nil, apperr.New(http.StatusConflict, "suggestion_closed", "This suggestion is no longer open.")
	}
	if len(slices) == 0 && evidence["kind"] != "reversal" {
		lines, err := s.lines(ctx, userID, suggestionID)
		if err != nil {
			return 0, nil, err
		}
		for _, line := range lines {
			if line.ProposedAmount > 0 {
				slices = append(slices, allocate.Slice{InvoiceID: line.InvoiceID, Amount: line.ProposedAmount})
			}
		}
	}
	var code int
	var body []byte
	if evidence["kind"] == "reversal" {
		credit, err := uuid.Parse(stringValue(evidence["reversal_of_transaction_id"]))
		if err != nil {
			return 0, nil, apperr.New(http.StatusUnprocessableEntity, "not_a_reversal", "This suggestion has no credit to reverse.")
		}
		code, body, err = s.Allocate.ReverseBank(ctx, userID, workspaceID, txnID, credit, key, hash)
	} else {
		code, body, err = s.Allocate.Apply(ctx, userID, workspaceID, txnID, key, hash, slices)
	}
	if err != nil {
		return code, body, err
	}
	_ = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE match_suggestions SET status = 'confirmed' WHERE id = $1 AND status = 'open'`, suggestionID)
		return err
	})
	return code, body, nil
}

func (s *Service) Reject(ctx context.Context, userID, workspaceID, suggestionID uuid.UUID) error {
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE match_suggestions SET status = 'rejected'
			WHERE id = $1 AND workspace_id = $2 AND status = 'open'`, suggestionID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find an open suggestion.")
		}
		return nil
	})
}

func (s *Service) lines(ctx context.Context, userID, suggestionID uuid.UUID) ([]ViewLine, error) {
	var lines []ViewLine
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var err error
		lines, err = loadLines(ctx, tx, suggestionID)
		return err
	})
	return lines, err
}

func build(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, payment Payment) (Suggestion, error) {
	narration := Normalize(payment.Description + " " + payment.Reference)
	if payment.Direction == "debit" {
		credits, err := priorCredits(ctx, tx, payment)
		if err != nil {
			return Suggestion{}, err
		}
		return Decide(payment, Books{Credits: credits}), nil
	}
	tokens := Tokens(narration)
	tokenList := make([]string, 0, len(tokens))
	for token := range tokens {
		tokenList = append(tokenList, token)
	}
	byID := map[uuid.UUID]Invoice{}
	add := func(rows pgx.Rows) error {
		defer rows.Close()
		for rows.Next() {
			invoice, err := scanInvoice(rows)
			if err != nil {
				return err
			}
			if len(byID) >= 25 && byID[invoice.ID].ID == uuid.Nil {
				continue
			}
			byID[invoice.ID] = invoice
		}
		return rows.Err()
	}
	if len(tokenList) > 0 {
		rows, err := tx.Query(ctx, openInvoiceSQL+` AND upper(i.number) = ANY($3::text[])`, workspaceID, payment.Currency, tokenList)
		if err != nil {
			return Suggestion{}, err
		}
		if err := add(rows); err != nil {
			return Suggestion{}, err
		}
	}
	rows, err := tx.Query(ctx, openInvoiceSQL+` AND (i.total_minor - i.allocated_minor - i.credited_minor) = $3 LIMIT 10`, workspaceID, payment.Currency, payment.Unallocated)
	if err != nil {
		return Suggestion{}, err
	}
	if err := add(rows); err != nil {
		return Suggestion{}, err
	}
	custRows, err := tx.Query(ctx, `
		SELECT id FROM customers
		WHERE workspace_id = $1 AND archived_at IS NULL
		  AND word_similarity(upper(display_name), upper($2)) > 0.45
		LIMIT 10`, workspaceID, payment.Description)
	if err != nil {
		return Suggestion{}, err
	}
	var customers []uuid.UUID
	for custRows.Next() {
		var id uuid.UUID
		if err := custRows.Scan(&id); err != nil {
			custRows.Close()
			return Suggestion{}, err
		}
		customers = append(customers, id)
	}
	custRows.Close()
	if len(customers) > 0 {
		rows, err = tx.Query(ctx, openInvoiceSQL+` AND i.customer_id = ANY($3::uuid[]) LIMIT 10`, workspaceID, payment.Currency, customers)
		if err != nil {
			return Suggestion{}, err
		}
		if err := add(rows); err != nil {
			return Suggestion{}, err
		}
	}
	invoices := make([]Invoice, 0, len(byID))
	for _, invoice := range byID {
		invoices = append(invoices, invoice)
	}
	if err := attachAliases(ctx, tx, workspaceID, invoices); err != nil {
		return Suggestion{}, err
	}
	return Decide(payment, Books{Invoices: invoices}), nil
}

const openInvoiceSQL = `
	SELECT i.id, i.number, i.customer_id, c.display_name, i.currency, i.issue_date, i.due_date,
	       i.total_minor - i.allocated_minor - i.credited_minor
	FROM invoices i
	JOIN customers c ON c.id = i.customer_id
	WHERE i.workspace_id = $1 AND i.status = 'issued' AND i.currency = $2
	  AND i.total_minor - i.allocated_minor - i.credited_minor > 0`

func loadPayments(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID) ([]Payment, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, source_account_id, direction, currency, amount_minor - allocated_minor, posted_on, description, COALESCE(reference, '')
		FROM transactions
		WHERE workspace_id = $1 AND status = 'posted'
		  AND ((direction = 'credit' AND allocated_minor < amount_minor) OR direction = 'debit')
		ORDER BY posted_on
		LIMIT 100`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		var payment Payment
		var posted time.Time
		if err := rows.Scan(&payment.ID, &payment.SourceAccount, &payment.Direction, &payment.Currency, &payment.Unallocated, &posted, &payment.Description, &payment.Reference); err != nil {
			return nil, err
		}
		payment.PostedOn = posted
		out = append(out, payment)
	}
	return out, rows.Err()
}

func priorCredits(ctx context.Context, tx pgx.Tx, payment Payment) ([]PriorCredit, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, amount_minor, COALESCE(reference, ''), description
		FROM transactions
		WHERE source_account_id = $1 AND direction = 'credit' AND status = 'posted'
		  AND (
		    ($2 <> '' AND reference = $2)
		    OR (reference <> '' AND amount_minor = $3 AND position(upper(reference) in upper($4)) > 0)
		  )
		LIMIT 20`, payment.SourceAccount, payment.Reference, payment.Unallocated, payment.Description)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PriorCredit
	for rows.Next() {
		var credit PriorCredit
		if err := rows.Scan(&credit.ID, &credit.Amount, &credit.Reference, &credit.Description); err != nil {
			return nil, err
		}
		out = append(out, credit)
	}
	return out, rows.Err()
}

func scanInvoice(rows pgx.Rows) (Invoice, error) {
	var invoice Invoice
	var issued time.Time
	var due *time.Time
	err := rows.Scan(&invoice.ID, &invoice.Number, &invoice.CustomerID, &invoice.CustomerName, &invoice.Currency, &issued, &due, &invoice.Outstanding)
	invoice.IssueDate = issued
	if due != nil {
		invoice.DueDate = *due
	}
	return invoice, err
}

func attachAliases(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, invoices []Invoice) error {
	if len(invoices) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(invoices))
	for i, invoice := range invoices {
		ids[i] = invoice.CustomerID
	}
	rows, err := tx.Query(ctx, `
		SELECT customer_id, alias_normalized FROM customer_aliases
		WHERE workspace_id = $1 AND status = 'confirmed' AND customer_id = ANY($2::uuid[])`, workspaceID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	byCustomer := map[uuid.UUID][]string{}
	for rows.Next() {
		var customerID uuid.UUID
		var alias string
		if err := rows.Scan(&customerID, &alias); err != nil {
			return err
		}
		byCustomer[customerID] = append(byCustomer[customerID], alias)
	}
	for i := range invoices {
		invoices[i].Aliases = byCustomer[invoices[i].CustomerID]
	}
	return rows.Err()
}

func saveSuggestion(ctx context.Context, tx pgx.Tx, workspaceID, transactionID uuid.UUID, suggestion Suggestion) (View, error) {
	suggestionID, err := id.New()
	if err != nil {
		return View{}, err
	}
	if suggestion.Evidence == nil {
		suggestion.Evidence = map[string]any{}
	}
	raw, err := json.Marshal(suggestion.Evidence)
	if err != nil {
		return View{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO match_suggestions (id, workspace_id, transaction_id, algorithm, score, action, status, evidence)
		VALUES ($1,$2,$3,$4,$5,$6,'open',$7)`,
		suggestionID, workspaceID, transactionID, Algorithm, suggestion.Score, suggestion.Action, raw); err != nil {
		return View{}, err
	}
	lines := make([]ViewLine, 0, len(suggestion.Candidates))
	for i, candidate := range suggestion.Candidates {
		signals, _ := json.Marshal(candidate.Signals)
		if _, err := tx.Exec(ctx, `
			INSERT INTO match_candidates (suggestion_id, invoice_id, rank, score, proposed_amount_minor, signals)
			VALUES ($1,$2,$3,$4,$5,$6)`,
			suggestionID, candidate.Invoice.ID, i+1, candidate.Score, candidate.ProposedAmount, signals); err != nil {
			return View{}, err
		}
		lines = append(lines, ViewLine{
			InvoiceID: candidate.Invoice.ID, InvoiceNumber: candidate.Invoice.Number, Rank: i + 1,
			Score: candidate.Score, ProposedAmount: candidate.ProposedAmount, Signals: json.RawMessage(signals),
		})
	}
	return View{
		ID: suggestionID, TransactionID: transactionID, Algorithm: Algorithm, Score: suggestion.Score,
		Action: suggestion.Action, Status: "open", Evidence: json.RawMessage(raw), Candidates: lines,
	}, nil
}

func scanView(rows pgx.Rows) (View, error) {
	var view View
	var raw []byte
	err := rows.Scan(&view.ID, &view.TransactionID, &view.Algorithm, &view.Score, &view.Action, &view.Status, &raw)
	_ = json.Unmarshal(raw, &view.Evidence)
	return view, err
}

func loadLines(ctx context.Context, tx pgx.Tx, suggestionID uuid.UUID) ([]ViewLine, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.invoice_id, i.number, c.rank, c.score, c.proposed_amount_minor, c.signals
		FROM match_candidates c JOIN invoices i ON i.id = c.invoice_id
		WHERE c.suggestion_id = $1 ORDER BY c.rank`, suggestionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []ViewLine
	for rows.Next() {
		var line ViewLine
		var signals []byte
		if err := rows.Scan(&line.InvoiceID, &line.InvoiceNumber, &line.Rank, &line.Score, &line.ProposedAmount, &signals); err != nil {
			return nil, err
		}
		line.Signals = json.RawMessage(signals)
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func hashSuggestion(suggestionID uuid.UUID, slices []allocate.Slice) []byte {
	raw, _ := json.Marshal(struct {
		ID     uuid.UUID
		Slices []allocate.Slice
	}{suggestionID, slices})
	return raw
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}
