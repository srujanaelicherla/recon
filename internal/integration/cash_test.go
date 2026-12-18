package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/srujanaelicherla/recon/internal/allocate"
	"github.com/srujanaelicherla/recon/internal/api"
	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/billing"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/matching"
	"github.com/srujanaelicherla/recon/internal/platform/limit"
	"github.com/srujanaelicherla/recon/internal/workspaces"
	"golang.org/x/crypto/bcrypt"
)

func TestCashImportMatchAndAllocate(t *testing.T) {
	adminURL := os.Getenv("TEST_DATABASE_ADMIN_URL")
	if adminURL == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("TEST_DATABASE_ADMIN_URL is required in CI")
		}
		t.Skip("TEST_DATABASE_ADMIN_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'recon_phase1' AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS recon_phase1`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE recon_phase1`); err != nil {
		t.Fatal(err)
	}
	dbURL, err := withDatabase(adminURL, "recon_phase1")
	if err != nil {
		t.Fatal(err)
	}
	migrator, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { migrator.Close(ctx) })
	if err := db.EnsureRoles(ctx, migrator, appPassword, workerPassword); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyMigrations(ctx, migrator, migrationsDir(t)); err != nil {
		t.Fatal(err)
	}
	appPool := mustPool(t, ctx, mustUserURL(t, dbURL, "recon_app", appPassword))
	workerPool := mustPool(t, ctx, mustUserURL(t, dbURL, "recon_worker", workerPassword))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	secret := strings.Repeat("s", 32)
	tokens := &auth.Tokens{Mode: "hmac", Secret: []byte(secret), Issuer: "http://recon.test", Audience: "recon-test", AccessTTL: 15 * time.Minute}
	httpSrv := httptest.NewServer((&api.Server{
		Log: log, Pool: appPool,
		Auth:       &auth.Service{Pool: appPool, Tokens: tokens, BcryptCost: bcrypt.MinCost, RefreshTTL: time.Hour},
		Tokens:     tokens,
		Workspaces: &workspaces.Service{Pool: appPool},
		Billing:    &billing.Service{Pool: appPool},
		Imports:    &imports.Service{Pool: appPool},
		Matching:   &matching.Service{Pool: appPool, Allocate: &allocate.Service{Pool: appPool}},
		Allocate:   &allocate.Service{Pool: appPool},
		AuthMode:   "hmac", CORSOrigin: "http://localhost:5173",
		Limiter: &limit.Limiter{Limit: 100, Window: time.Minute},
	}).Handler())
	t.Cleanup(httpSrv.Close)

	owner := register(t, httpSrv.URL, "cash@example.com", "Cash Owner")
	created := postJSON(t, httpSrv.URL+"/v1/workspaces", map[string]any{"name": "Cash Books", "business_type": "freelancer"}, owner.AccessToken, http.StatusCreated)
	workspaceID, _ := created["id"].(string)
	account := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/source-accounts", map[string]any{"display_name": "Current", "kind": "bank"}, owner.AccessToken, http.StatusCreated)
	accountID, _ := account["id"].(string)

	first := "Date,Narration,Debit,Credit,Reference\n18/03/2026,UPI ACME INV-1042,,15000.00,99881\n25/01/2026,UPI payment,,1000.00,998877\n26/01/2026,UPI payment,,1000.00,\n"
	batch := uploadCSV(t, httpSrv.URL, workspaceID, accountID, "jan.csv", first, owner.AccessToken)
	batchID, _ := batch["id"].(string)
	mapped := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/imports/"+batchID+"/mapping", map[string]any{
		"date_format": "DD/MM/YYYY", "amount_mode": "split_columns",
		"date_column": "Date", "description_column": "Narration", "reference_column": "Reference",
		"debit_column": "Debit", "credit_column": "Credit",
	}, owner.AccessToken, http.StatusOK)
	rows, _ := mapped["rows"].([]any)
	if len(rows) != 3 {
		t.Fatalf("preview rows = %d", len(rows))
	}
	postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/imports/"+batchID+"/confirm", map[string]any{}, owner.AccessToken, http.StatusAccepted)
	if err := (&imports.Service{Pool: workerPool}).Process(ctx, owner.User.ID, uuid.MustParse(batchID)); err != nil {
		t.Fatal(err)
	}
	if cash := cashIn(t, httpSrv.URL, workspaceID, owner.AccessToken); cash != 1_700_000 {
		t.Fatalf("cash in after first import = %d", cash)
	}

	if code, _ := uploadCSVStatus(t, httpSrv.URL, workspaceID, accountID, "jan-again.csv", first, owner.AccessToken); code != http.StatusConflict {
		t.Fatalf("same file status %d", code)
	}
	if cash := cashIn(t, httpSrv.URL, workspaceID, owner.AccessToken); cash != 1_700_000 {
		t.Fatalf("cash changed after duplicate file: %d", cash)
	}

	overlap := "Date,Narration,Debit,Credit,Reference\n25/01/2026,UPI payment,,1000.00,998877\n26/01/2026,UPI payment,,1000.00,\n"
	second := uploadCSV(t, httpSrv.URL, workspaceID, accountID, "overlap.csv", overlap, owner.AccessToken)
	secondID, _ := second["id"].(string)
	mapped = postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/imports/"+secondID+"/mapping", map[string]any{
		"date_format": "DD/MM/YYYY", "amount_mode": "split_columns",
		"date_column": "Date", "description_column": "Narration", "reference_column": "Reference",
		"debit_column": "Debit", "credit_column": "Credit",
	}, owner.AccessToken, http.StatusOK)
	rows, _ = mapped["rows"].([]any)
	if statusOf(rows[0]) != "skipped" || classOf(rows[0]) != "definitive" {
		t.Fatalf("reference duplicate = %#v", rows[0])
	}
	if statusOf(rows[1]) != "needs_review" || classOf(rows[1]) != "possible" {
		t.Fatalf("possible duplicate = %#v", rows[1])
	}
	postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/imports/"+secondID+"/confirm", map[string]any{}, owner.AccessToken, http.StatusAccepted)
	if err := (&imports.Service{Pool: workerPool}).Process(ctx, owner.User.ID, uuid.MustParse(secondID)); err != nil {
		t.Fatal(err)
	}
	if cash := cashIn(t, httpSrv.URL, workspaceID, owner.AccessToken); cash != 1_700_000 {
		t.Fatalf("cash changed by overlap: %d", cash)
	}
	possibleID := rows[1].(map[string]any)["id"].(string)
	postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/imports/"+secondID+"/rows/"+possibleID+"/decision", map[string]any{"decision": "import_as_new"}, owner.AccessToken, http.StatusOK)
	if cash := cashIn(t, httpSrv.URL, workspaceID, owner.AccessToken); cash != 1_800_000 {
		t.Fatalf("cash after import as new = %d", cash)
	}

	customer := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/customers", map[string]any{"display_name": "Acme Consulting"}, owner.AccessToken, http.StatusCreated)
	invoice := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices", map[string]any{
		"customer_id": customer["id"], "currency": "INR",
		"lines": []map[string]any{{"description": "Work", "quantity_micros": 1_000_000, "unit_amount_minor": 100_000, "tax_rate_bps": 0}},
	}, owner.AccessToken, http.StatusCreated)
	invoiceID, _ := invoice["id"].(string)
	issued := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/issue", nil, owner.AccessToken, http.StatusOK, "issue-cash-0001")
	if issued["total_minor"] != float64(100_000) {
		t.Fatalf("issued = %#v", issued)
	}
	pay := func(reference, key string) string {
		txn := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/transactions", map[string]any{
			"source_account_id": accountID, "posted_on": "2026-03-18", "description": "NEFT " + reference,
			"reference": reference, "direction": "credit", "amount_minor": 100_000,
		}, owner.AccessToken, http.StatusCreated, key)
		return txn["id"].(string)
	}
	firstPay := pay("UTR-A", "manual-key-0001")
	secondPay := pay("UTR-B", "manual-key-0002")
	var codes [2]int
	var bodies [2][]byte
	var wg sync.WaitGroup
	wg.Add(2)
	for i, paymentID := range []string{firstPay, secondPay} {
		go func(i int, paymentID, key string) {
			defer wg.Done()
			codes[i], bodies[i] = call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/allocations", map[string]any{
				"transaction_id": paymentID,
				"allocations":    []map[string]any{{"invoice_id": invoiceID, "amount_minor": 100_000}},
			}, owner.AccessToken, key)
		}(i, paymentID, "alloc-key-000"+string(rune('1'+i)))
	}
	wg.Wait()
	successes := 0
	for _, code := range codes {
		if code == http.StatusOK {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent allocations codes %d %d bodies %s %s", codes[0], codes[1], bodies[0], bodies[1])
	}
	var allocated int64
	if err := migrator.QueryRow(ctx, `SELECT allocated_minor FROM invoices WHERE id = $1`, invoiceID).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if allocated != 100_000 {
		t.Fatalf("allocated = %d", allocated)
	}
	var winner []byte
	var winnerKey, winnerPay string
	keys := []string{"alloc-key-0001", "alloc-key-0002"}
	pays := []string{firstPay, secondPay}
	for i, code := range codes {
		if code == http.StatusOK {
			winner = bodies[i]
			winnerKey = keys[i]
			winnerPay = pays[i]
		}
	}
	againCode, againBody := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/allocations", map[string]any{
		"transaction_id": winnerPay,
		"allocations":    []map[string]any{{"invoice_id": invoiceID, "amount_minor": 100_000}},
	}, owner.AccessToken, winnerKey)
	if againCode != http.StatusOK || !bytes.Contains(againBody, []byte(allocationIDFrom(winner))) {
		t.Fatalf("replay status %d body %s", againCode, againBody)
	}
	if err := migrator.QueryRow(ctx, `SELECT allocated_minor FROM invoices WHERE id = $1`, invoiceID).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if allocated != 100_000 {
		t.Fatalf("replay changed allocated to %d", allocated)
	}
	var allocationID string
	if err := migrator.QueryRow(ctx, `
		SELECT id FROM allocations WHERE invoice_id = $1 AND reversed_at IS NULL AND reversal_of IS NULL`, invoiceID).Scan(&allocationID); err != nil {
		t.Fatal(err)
	}
	sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/allocations/"+allocationID+"/reverse", nil, owner.AccessToken, http.StatusOK, "reverse-key-0001")
	if err := migrator.QueryRow(ctx, `SELECT allocated_minor FROM invoices WHERE id = $1`, invoiceID).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if allocated != 0 {
		t.Fatalf("reversal left allocated %d", allocated)
	}
	var kept int
	if err := migrator.QueryRow(ctx, `SELECT count(*) FROM allocations WHERE invoice_id = $1`, invoiceID).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 2 {
		t.Fatalf("allocation rows = %d, want the original and the reversal", kept)
	}
	var balanced bool
	if err := migrator.QueryRow(ctx, `
		SELECT bool_and(total = 0) FROM (
			SELECT sum(amount_minor) AS total FROM ledger_lines GROUP BY entry_id
		) sums`).Scan(&balanced); err != nil || !balanced {
		t.Fatalf("balanced %v err %v", balanced, err)
	}

	suggestions := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/reconciliation/suggestions/generate", map[string]any{}, owner.AccessToken, http.StatusOK)
	data, _ := suggestions["data"].([]any)
	if len(data) == 0 {
		t.Fatal("expected suggestions for the unallocated credits")
	}
}

func uploadCSV(t *testing.T, base, workspaceID, accountID, name, csv, token string) map[string]any {
	t.Helper()
	code, body := uploadCSVStatus(t, base, workspaceID, accountID, name, csv, token)
	if code != http.StatusCreated {
		t.Fatalf("upload status %d body %s", code, body)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func uploadCSVStatus(t *testing.T, base, workspaceID, accountID, name, csv, token string) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("source_account_id", accountID)
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(csv))
	_ = writer.Close()
	req, err := http.NewRequest(http.MethodPost, base+"/v1/workspaces/"+workspaceID+"/imports", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, body
}

func cashIn(t *testing.T, base, workspaceID, token string) int64 {
	t.Helper()
	report := getJSON(t, base+"/v1/workspaces/"+workspaceID+"/reports/overview", token, http.StatusOK)
	value, _ := report["cash_in_minor"].(float64)
	return int64(value)
}

func allocationIDFrom(body []byte) string {
	var payload struct {
		Allocations []struct {
			ID string `json:"id"`
		} `json:"allocations"`
	}
	_ = json.Unmarshal(body, &payload)
	if len(payload.Allocations) == 0 {
		return ""
	}
	return payload.Allocations[0].ID
}

func statusOf(row any) string { return row.(map[string]any)["status"].(string) }
func classOf(row any) string  { return row.(map[string]any)["duplicate_class"].(string) }
