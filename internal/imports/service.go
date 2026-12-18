package imports

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/jobs"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
)

const KindImport = jobs.KindImport

type Service struct {
	Pool *pgxpool.Pool
}

type Account struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Kind        string    `json:"kind"`
	Currency    string    `json:"currency"`
	MaskedHint  *string   `json:"masked_hint"`
}

type Batch struct {
	ID        uuid.UUID  `json:"id"`
	AccountID uuid.UUID  `json:"source_account_id"`
	Status    string     `json:"status"`
	Filename  string     `json:"original_filename"`
	ByteSize  int64      `json:"byte_size"`
	Counts    any        `json:"counts"`
	Rows      []Preview  `json:"rows,omitempty"`
	JobID     *uuid.UUID `json:"job_id,omitempty"`
}

type Preview struct {
	ID             uuid.UUID  `json:"id"`
	RowNumber      int        `json:"row_number"`
	Status         string     `json:"status"`
	DuplicateClass string     `json:"duplicate_class"`
	ExternalRef    *string    `json:"external_reference"`
	Parsed         any        `json:"parsed"`
	Errors         any        `json:"errors"`
	TransactionID  *uuid.UUID `json:"transaction_id"`
}

type Txn struct {
	ID             uuid.UUID `json:"id"`
	AccountID      uuid.UUID `json:"source_account_id"`
	PostedOn       string    `json:"posted_on"`
	Description    string    `json:"description"`
	Reference      *string   `json:"reference"`
	Direction      string    `json:"direction"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	AllocatedMinor int64     `json:"allocated_minor"`
	Unallocated    int64     `json:"unallocated_minor"`
	Status         string    `json:"status"`
}

type seen struct {
	reference string
	posted    string
	amount    int64
	direction string
	narration string
}

func (s *Service) CreateAccount(ctx context.Context, userID, workspaceID uuid.UUID, name, kind, hint string) (Account, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return Account{}, apperr.New(http.StatusUnprocessableEntity, "invalid_account", "Enter a name for this account.")
	}
	switch kind {
	case "bank", "gateway", "cash", "manual":
	default:
		return Account{}, apperr.New(http.StatusUnprocessableEntity, "invalid_account", "Choose bank, gateway, cash, or manual.")
	}
	var masked *string
	hint = strings.TrimSpace(hint)
	if hint != "" {
		if len(hint) > 4 {
			return Account{}, apperr.New(http.StatusUnprocessableEntity, "invalid_account", "The account hint is the last 4 characters only.")
		}
		masked = &hint
	}
	var account Account
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var currency string
		if err := tx.QueryRow(ctx, `SELECT base_currency FROM workspaces WHERE id = $1`, workspaceID).Scan(&currency); err != nil {
			return err
		}
		accountID, err := id.New()
		if err != nil {
			return err
		}
		account = Account{ID: accountID, DisplayName: name, Kind: kind, Currency: currency, MaskedHint: masked}
		_, err = tx.Exec(ctx, `
			INSERT INTO source_accounts (id, workspace_id, display_name, kind, currency, masked_hint)
			VALUES ($1,$2,$3,$4,$5,$6)`, accountID, workspaceID, name, kind, currency, masked)
		return err
	})
	return account, err
}

func (s *Service) ListAccounts(ctx context.Context, userID, workspaceID uuid.UUID) ([]Account, error) {
	var accounts []Account
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, display_name, kind, currency, masked_hint
			FROM source_accounts WHERE workspace_id = $1 ORDER BY display_name`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var account Account
			if err := rows.Scan(&account.ID, &account.DisplayName, &account.Kind, &account.Currency, &account.MaskedHint); err != nil {
				return err
			}
			accounts = append(accounts, account)
		}
		return rows.Err()
	})
	if accounts == nil {
		accounts = []Account{}
	}
	return accounts, err
}

func (s *Service) Upload(ctx context.Context, userID, workspaceID, accountID uuid.UUID, filename string, body []byte) (Batch, error) {
	if len(body) == 0 || len(body) > 5_000_000 {
		return Batch{}, apperr.New(http.StatusUnprocessableEntity, "invalid_file", "The file must be between 1 byte and 5 MB.")
	}
	filename = strings.TrimSpace(filename)
	if filename == "" {
		filename = "statement.csv"
	}
	sum := sha256.Sum256(body)
	var batch Batch
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var currency string
		err := tx.QueryRow(ctx, `SELECT currency FROM source_accounts WHERE id = $1 AND workspace_id = $2`, accountID, workspaceID).Scan(&currency)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that account.")
		}
		if err != nil {
			return err
		}
		batchID, err := id.New()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO import_batches (
				id, workspace_id, source_account_id, created_by, status, original_filename,
				content_sha256, byte_size, storage_key, file_body
			) VALUES ($1,$2,$3,$4,'uploaded',$5,$6,$7,'db',$8)`,
			batchID, workspaceID, accountID, userID, filename, sum[:], len(body), body)
		if db.IsUnique(err) {
			return apperr.New(http.StatusConflict, "duplicate_file", "This file was already imported for this account. Cash totals were not changed.")
		}
		if err != nil {
			return err
		}
		batch = Batch{ID: batchID, AccountID: accountID, Status: "uploaded", Filename: filename, ByteSize: int64(len(body)), Counts: map[string]int{}}
		return nil
	})
	return batch, err
}

func (s *Service) Map(ctx context.Context, userID, workspaceID, batchID uuid.UUID, mapping Mapping) (Batch, error) {
	if mapping.DateColumn == "" || mapping.DescriptionColumn == "" {
		return Batch{}, apperr.New(http.StatusUnprocessableEntity, "invalid_mapping", "Choose the date and description columns.")
	}
	var batch Batch
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var accountID uuid.UUID
		var filename string
		var body []byte
		var status string
		err := tx.QueryRow(ctx, `
			SELECT source_account_id, original_filename, file_body, status
			FROM import_batches WHERE id = $1 AND workspace_id = $2`, batchID, workspaceID).Scan(&accountID, &filename, &body, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that import.")
		}
		if err != nil {
			return err
		}
		if status != "uploaded" && status != "mapped" && status != "previewed" {
			return apperr.New(http.StatusConflict, "import_closed", "This import can no longer be remapped.")
		}
		if len(body) == 0 {
			return apperr.New(http.StatusUnprocessableEntity, "file_deleted", "The original file has been deleted.")
		}
		parsed, err := Parse(filename, body, mapping)
		if err != nil {
			return apperr.New(http.StatusUnprocessableEntity, "unreadable_file", "The file could not be read with that mapping.")
		}
		existing, err := loadSeen(ctx, tx, workspaceID, accountID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM import_rows WHERE batch_id = $1`, batchID); err != nil {
			return err
		}
		rawMapping, err := json.Marshal(mapping)
		if err != nil {
			return err
		}
		previews := make([]Preview, 0, len(parsed))
		for _, row := range parsed {
			classStatus, class := classify(row, existing)
			if classStatus == "valid" {
				existing = append(existing, seen{reference: row.Reference, posted: row.PostedOn, amount: row.AmountMinor, direction: row.Direction, narration: normalize(row.Description)})
			}
			item, err := insertPreview(ctx, tx, workspaceID, batchID, row, classStatus, class)
			if err != nil {
				return err
			}
			previews = append(previews, item)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE import_batches SET status = 'previewed', mapping = $2 WHERE id = $1`, batchID, rawMapping); err != nil {
			return err
		}
		batch = Batch{ID: batchID, AccountID: accountID, Status: "previewed", Filename: filename, Rows: previews, Counts: countRows(previews)}
		return nil
	})
	return batch, err
}

func (s *Service) Get(ctx context.Context, userID, workspaceID, batchID uuid.UUID) (Batch, error) {
	var batch Batch
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var counts []byte
		err := tx.QueryRow(ctx, `
			SELECT id, source_account_id, status, original_filename, byte_size, counts
			FROM import_batches WHERE id = $1 AND workspace_id = $2`, batchID, workspaceID).Scan(
			&batch.ID, &batch.AccountID, &batch.Status, &batch.Filename, &batch.ByteSize, &counts)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that import.")
		}
		if err != nil {
			return err
		}
		_ = json.Unmarshal(counts, &batch.Counts)
		rows, err := tx.Query(ctx, `
			SELECT id, row_number, status, duplicate_class, external_reference, parsed, errors, transaction_id
			FROM import_rows WHERE batch_id = $1 ORDER BY row_number`, batchID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Preview
			var parsed, errs []byte
			if err := rows.Scan(&item.ID, &item.RowNumber, &item.Status, &item.DuplicateClass, &item.ExternalRef, &parsed, &errs, &item.TransactionID); err != nil {
				return err
			}
			_ = json.Unmarshal(parsed, &item.Parsed)
			_ = json.Unmarshal(errs, &item.Errors)
			batch.Rows = append(batch.Rows, item)
		}
		return rows.Err()
	})
	return batch, err
}

func (s *Service) List(ctx context.Context, userID, workspaceID uuid.UUID) ([]Batch, error) {
	var batches []Batch
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, source_account_id, status, original_filename, byte_size, counts
			FROM import_batches WHERE workspace_id = $1 ORDER BY created_at DESC LIMIT 50`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var batch Batch
			var counts []byte
			if err := rows.Scan(&batch.ID, &batch.AccountID, &batch.Status, &batch.Filename, &batch.ByteSize, &counts); err != nil {
				return err
			}
			_ = json.Unmarshal(counts, &batch.Counts)
			batches = append(batches, batch)
		}
		return rows.Err()
	})
	if batches == nil {
		batches = []Batch{}
	}
	return batches, err
}

func (s *Service) Decide(ctx context.Context, userID, workspaceID, batchID, rowID uuid.UUID, decision string) error {
	if decision != "skip" && decision != "import_as_new" {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_decision", "Choose skip or import as new.")
	}
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var status, class, batchStatus string
		var accountID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT r.status, r.duplicate_class, b.status, b.source_account_id
			FROM import_rows r JOIN import_batches b ON b.id = r.batch_id
			WHERE r.id = $1 AND r.batch_id = $2 AND r.workspace_id = $3`, rowID, batchID, workspaceID).Scan(&status, &class, &batchStatus, &accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that row.")
		}
		if err != nil {
			return err
		}
		if status != "needs_review" {
			return apperr.New(http.StatusConflict, "row_decided", "This row is not waiting for a decision.")
		}
		if decision == "skip" {
			_, err = tx.Exec(ctx, `UPDATE import_rows SET status = 'skipped' WHERE id = $1`, rowID)
			return err
		}
		if class != "possible" {
			return apperr.New(http.StatusUnprocessableEntity, "definitive_duplicate", "A bank reference that already exists cannot be imported again.")
		}
		if _, err := tx.Exec(ctx, `UPDATE import_rows SET status = 'valid', duplicate_class = 'none' WHERE id = $1`, rowID); err != nil {
			return err
		}
		if batchStatus == "completed" {
			return importRow(ctx, tx, workspaceID, accountID, rowID, true)
		}
		return nil
	})
}

func (s *Service) Confirm(ctx context.Context, userID, workspaceID, batchID uuid.UUID) (Batch, error) {
	var batch Batch
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status, source_account_id FROM import_batches WHERE id = $1 AND workspace_id = $2`, batchID, workspaceID).Scan(&status, &batch.AccountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that import.")
		}
		if err != nil {
			return err
		}
		if status != "previewed" && status != "confirmed" && status != "processing" && status != "completed" {
			return apperr.New(http.StatusConflict, "import_not_ready", "Map the columns before confirming.")
		}
		if status == "previewed" {
			if _, err := tx.Exec(ctx, `UPDATE import_batches SET status = 'confirmed', confirmed_at = now() WHERE id = $1`, batchID); err != nil {
				return err
			}
		}
		job, err := jobs.Insert(ctx, tx, jobs.NewJob{
			WorkspaceID: workspaceID, Kind: jobs.KindImport, IdempotencyKey: batchID.String(),
			Payload: map[string]string{"user_id": userID.String(), "batch_id": batchID.String()},
		})
		if err != nil {
			return err
		}
		batch.ID = batchID
		batch.Status = "confirmed"
		batch.JobID = &job.ID
		return nil
	})
	return batch, err
}

func (s *Service) DeleteFile(ctx context.Context, userID, workspaceID, batchID uuid.UUID) error {
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE import_batches SET file_body = NULL, storage_key = NULL
			WHERE id = $1 AND workspace_id = $2`, batchID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that import.")
		}
		return nil
	})
}

func (s *Service) Process(ctx context.Context, userID, batchID uuid.UUID) error {
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var workspaceID, accountID uuid.UUID
		var status string
		var last int
		err := tx.QueryRow(ctx, `
			SELECT workspace_id, source_account_id, status, last_committed_row
			FROM import_batches WHERE id = $1 FOR UPDATE`, batchID).Scan(&workspaceID, &accountID, &status, &last)
		if err != nil {
			return err
		}
		if status == "completed" || status == "cancelled" {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE import_batches SET status = 'processing' WHERE id = $1`, batchID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id, row_number, status FROM import_rows
			WHERE batch_id = $1 AND row_number > $2 ORDER BY row_number`, batchID, last)
		if err != nil {
			return err
		}
		type pending struct {
			id     uuid.UUID
			number int
			status string
		}
		var pendingRows []pending
		for rows.Next() {
			var item pending
			if err := rows.Scan(&item.id, &item.number, &item.status); err != nil {
				rows.Close()
				return err
			}
			pendingRows = append(pendingRows, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, item := range pendingRows {
			if item.status == "valid" {
				if err := importRow(ctx, tx, workspaceID, accountID, item.id, false); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE import_batches SET last_committed_row = $2 WHERE id = $1`, batchID, item.number); err != nil {
				return err
			}
		}
		counts, err := rowCounts(ctx, tx, batchID)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(counts)
		_, err = tx.Exec(ctx, `
			UPDATE import_batches SET status = 'completed', completed_at = now(), counts = $2 WHERE id = $1`, batchID, raw)
		return err
	})
}

func (s *Service) Job(ctx context.Context, job jobs.Job) error {
	var payload struct {
		UserID  uuid.UUID `json:"user_id"`
		BatchID uuid.UUID `json:"batch_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return err
	}
	return s.Process(ctx, payload.UserID, payload.BatchID)
}

func (s *Service) ListTransactions(ctx context.Context, userID, workspaceID uuid.UUID) ([]Txn, error) {
	var txns []Txn
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, source_account_id, posted_on, description, reference, direction, amount_minor, currency, allocated_minor, status
			FROM transactions WHERE workspace_id = $1 ORDER BY posted_on DESC, created_at DESC LIMIT 100`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Txn
			var posted time.Time
			if err := rows.Scan(&item.ID, &item.AccountID, &posted, &item.Description, &item.Reference, &item.Direction, &item.AmountMinor, &item.Currency, &item.AllocatedMinor, &item.Status); err != nil {
				return err
			}
			item.PostedOn = posted.Format("2006-01-02")
			item.Unallocated = item.AmountMinor - item.AllocatedMinor
			txns = append(txns, item)
		}
		return rows.Err()
	})
	if txns == nil {
		txns = []Txn{}
	}
	return txns, err
}

func (s *Service) CreateTransaction(ctx context.Context, userID, workspaceID, accountID uuid.UUID, key string, posted, description, reference, direction string, amount int64) (Txn, error) {
	if len(key) < 8 || len(key) > 128 {
		return Txn{}, apperr.New(http.StatusUnprocessableEntity, "invalid_idempotency_key", "Idempotency-Key must be between 8 and 128 characters.")
	}
	if direction != "credit" && direction != "debit" {
		return Txn{}, apperr.New(http.StatusUnprocessableEntity, "invalid_transaction", "Direction must be credit or debit.")
	}
	if amount < 1 || strings.TrimSpace(description) == "" {
		return Txn{}, apperr.New(http.StatusUnprocessableEntity, "invalid_transaction", "Enter a description and an amount of at least 0.01.")
	}
	var txn Txn
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		var currency string
		err := tx.QueryRow(ctx, `SELECT currency FROM source_accounts WHERE id = $1 AND workspace_id = $2`, accountID, workspaceID).Scan(&currency)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that account.")
		}
		if err != nil {
			return err
		}
		txnID, err := id.New()
		if err != nil {
			return err
		}
		var ref *string
		if strings.TrimSpace(reference) != "" {
			value := strings.TrimSpace(reference)
			ref = &value
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO transactions (
				id, workspace_id, source_account_id, posted_on, description, reference, direction, amount_minor, currency, status
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'posted')`,
			txnID, workspaceID, accountID, posted, strings.TrimSpace(description), ref, direction, amount, currency)
		if db.IsUnique(err) {
			return apperr.New(http.StatusConflict, "duplicate_reference", "That reference is already stored for this account.")
		}
		if err != nil {
			return err
		}
		if err := postCash(ctx, tx, workspaceID, currency, txnID, uuid.Nil, direction, amount, "manual:"+key); err != nil {
			return err
		}
		txn = Txn{ID: txnID, AccountID: accountID, PostedOn: posted, Description: strings.TrimSpace(description), Reference: ref, Direction: direction, AmountMinor: amount, Currency: currency, Unallocated: amount, Status: "posted"}
		return nil
	})
	return txn, err
}

func importRow(ctx context.Context, tx pgx.Tx, workspaceID, accountID, rowID uuid.UUID, force bool) error {
	var number int
	var status, class string
	var parsedRaw []byte
	var reference *string
	err := tx.QueryRow(ctx, `
		SELECT row_number, status, duplicate_class, external_reference, parsed
		FROM import_rows WHERE id = $1 FOR UPDATE`, rowID).Scan(&number, &status, &class, &reference, &parsedRaw)
	if err != nil {
		return err
	}
	if status == "imported" {
		return nil
	}
	if status != "valid" {
		return nil
	}
	var parsed struct {
		PostedOn    string `json:"posted_on"`
		Description string `json:"description"`
		Reference   string `json:"reference"`
		Direction   string `json:"direction"`
		AmountMinor int64  `json:"amount_minor"`
	}
	if err := json.Unmarshal(parsedRaw, &parsed); err != nil {
		return err
	}
	existing, err := loadSeen(ctx, tx, workspaceID, accountID)
	if err != nil {
		return err
	}
	row := Row{Number: number, PostedOn: parsed.PostedOn, Description: parsed.Description, Reference: parsed.Reference, Direction: parsed.Direction, AmountMinor: parsed.AmountMinor}
	nextStatus, nextClass := classify(row, existing)
	if !force && nextStatus != "valid" {
		_, err = tx.Exec(ctx, `UPDATE import_rows SET status = $2, duplicate_class = $3 WHERE id = $1`, rowID, nextStatus, nextClass)
		return err
	}
	var currency string
	if err := tx.QueryRow(ctx, `SELECT currency FROM source_accounts WHERE id = $1`, accountID).Scan(&currency); err != nil {
		return err
	}
	txnID, err := id.New()
	if err != nil {
		return err
	}
	var ref *string
	if parsed.Reference != "" {
		ref = &parsed.Reference
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO transactions (
			id, workspace_id, source_account_id, import_row_id, posted_on, description, reference,
			direction, amount_minor, currency, channel, status
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'posted')`,
		txnID, workspaceID, accountID, rowID, parsed.PostedOn, parsed.Description, ref, parsed.Direction, parsed.AmountMinor, currency, channel(parsed.Description))
	if db.IsUnique(err) {
		_, err = tx.Exec(ctx, `UPDATE import_rows SET status = 'needs_review', duplicate_class = 'definitive' WHERE id = $1`, rowID)
		return err
	}
	if err != nil {
		return err
	}
	if err := postCash(ctx, tx, workspaceID, currency, txnID, rowID, parsed.Direction, parsed.AmountMinor, "import-row:"+rowID.String()); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE import_rows SET status = 'imported', duplicate_class = 'none', transaction_id = $2 WHERE id = $1`, rowID, txnID)
	return err
}

func postCash(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, currency string, txnID, rowID uuid.UUID, direction string, amount int64, key string) error {
	entryID, err := id.New()
	if err != nil {
		return err
	}
	debit, creditAccount := "outflow", "bank_clearing"
	if direction == "credit" {
		debit, creditAccount = "bank_clearing", "unapplied_cash"
	}
	sourceID := txnID
	sourceType := "transaction"
	if rowID != uuid.Nil {
		sourceID = rowID
		sourceType = "import_row"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO ledger_entries (id, workspace_id, currency, kind, source_type, source_id, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		entryID, workspaceID, currency, "import_"+direction, sourceType, sourceID, key)
	if db.IsUnique(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, line := range []struct {
		account string
		amount  int64
	}{{debit, amount}, {creditAccount, -amount}} {
		lineID, err := id.New()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ledger_lines (id, entry_id, workspace_id, account, amount_minor, currency, transaction_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			lineID, entryID, workspaceID, line.account, line.amount, currency, txnID); err != nil {
			return err
		}
	}
	return nil
}

func insertPreview(ctx context.Context, tx pgx.Tx, workspaceID, batchID uuid.UUID, row Row, status, class string) (Preview, error) {
	rowID, err := id.New()
	if err != nil {
		return Preview{}, err
	}
	parsed, _ := json.Marshal(map[string]any{
		"posted_on": row.PostedOn, "value_on": row.ValueOn, "description": row.Description,
		"reference": row.Reference, "direction": row.Direction, "amount_minor": row.AmountMinor,
	})
	if row.Errors == nil {
		row.Errors = []string{}
	}
	errs, _ := json.Marshal(row.Errors)
	var ref *string
	if row.Reference != "" {
		ref = &row.Reference
	}
	sum := sha256.Sum256([]byte(row.PostedOn + "|" + row.Direction + "|" + row.Description + "|" + row.Reference))
	_, err = tx.Exec(ctx, `
		INSERT INTO import_rows (
			id, workspace_id, batch_id, row_number, fingerprint, external_reference, duplicate_class, status, parsed, errors
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		rowID, workspaceID, batchID, row.Number, sum[:], ref, class, status, parsed, errs)
	return Preview{ID: rowID, RowNumber: row.Number, Status: status, DuplicateClass: class, ExternalRef: ref, Parsed: json.RawMessage(parsed), Errors: json.RawMessage(errs)}, err
}

func loadSeen(ctx context.Context, tx pgx.Tx, workspaceID, accountID uuid.UUID) ([]seen, error) {
	rows, err := tx.Query(ctx, `
		SELECT COALESCE(reference, ''), posted_on::text, amount_minor, direction, description
		FROM transactions WHERE workspace_id = $1 AND source_account_id = $2`, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []seen
	for rows.Next() {
		var item seen
		var description string
		if err := rows.Scan(&item.reference, &item.posted, &item.amount, &item.direction, &description); err != nil {
			return nil, err
		}
		item.narration = normalize(description)
		out = append(out, item)
	}
	return out, rows.Err()
}

func classify(row Row, existing []seen) (string, string) {
	if len(row.Errors) > 0 {
		return "invalid", "none"
	}
	narration := normalize(row.Description)
	if row.Reference != "" {
		for _, item := range existing {
			if item.reference == row.Reference {
				if item.amount == row.AmountMinor && item.direction == row.Direction {
					return "skipped", "definitive"
				}
				return "needs_review", "definitive"
			}
		}
		return "valid", "none"
	}
	for _, item := range existing {
		if item.posted == row.PostedOn && item.amount == row.AmountMinor && item.direction == row.Direction && item.narration == narration {
			return "needs_review", "possible"
		}
	}
	return "valid", "none"
}

func countRows(rows []Preview) map[string]int {
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.Status]++
	}
	return counts
}

func rowCounts(ctx context.Context, tx pgx.Tx, batchID uuid.UUID) (map[string]int, error) {
	rows, err := tx.Query(ctx, `SELECT status, count(*) FROM import_rows WHERE batch_id = $1 GROUP BY status`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		counts[status] = count
	}
	return counts, rows.Err()
}

func normalize(value string) string {
	return strings.Join(strings.Fields(strings.ToUpper(value)), " ")
}

func channel(description string) string {
	if strings.Contains(strings.ToUpper(description), "UPI") {
		return "upi"
	}
	return "unknown"
}
