package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/allocate"
	"github.com/srujanaelicherla/recon/internal/api"
	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/billing"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/jobs"
	"github.com/srujanaelicherla/recon/internal/matching"
	"github.com/srujanaelicherla/recon/internal/platform/limit"
	"github.com/srujanaelicherla/recon/internal/workspaces"
	"golang.org/x/crypto/bcrypt"
)

const (
	appPassword    = "recon-phase1-app-password"
	workerPassword = "recon-phase1-worker-password"
)

func TestPhase1(t *testing.T) {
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
	dir := migrationsDir(t)
	if err := db.ApplyMigrations(ctx, migrator, dir); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyMigrations(ctx, migrator, dir); err != nil {
		t.Fatal(err)
	}
	var versions int
	if err := migrator.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions != 5 {
		t.Fatalf("schema_migrations = %d, want 5 after a second apply", versions)
	}

	appPool := mustPool(t, ctx, mustUserURL(t, dbURL, "recon_app", appPassword))
	workerPool := mustPool(t, ctx, mustUserURL(t, dbURL, "recon_worker", workerPassword))
	if err := appPool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	secret := strings.Repeat("s", 32)
	tokens := &auth.Tokens{
		Mode:      "hmac",
		Secret:    []byte(secret),
		Issuer:    "http://recon.test",
		Audience:  "recon-test",
		AccessTTL: 15 * time.Minute,
	}
	authSvc := &auth.Service{Pool: appPool, Tokens: tokens, BcryptCost: bcrypt.MinCost, RefreshTTL: time.Hour}
	wsSvc := &workspaces.Service{Pool: appPool}
	httpSrv := httptest.NewServer((&api.Server{
		Log:        log,
		Pool:       appPool,
		Auth:       authSvc,
		Tokens:     tokens,
		Workspaces: wsSvc,
		Billing:    &billing.Service{Pool: appPool},
		Imports:    &imports.Service{Pool: appPool},
		Matching:   &matching.Service{Pool: appPool, Allocate: &allocate.Service{Pool: appPool}},
		Allocate:   &allocate.Service{Pool: appPool},
		AuthMode:   "hmac",
		CORSOrigin: "http://localhost:5173",
		Limiter:    &limit.Limiter{Limit: 100, Window: time.Minute},
	}).Handler())
	t.Cleanup(httpSrv.Close)

	reset := func() {
		t.Helper()
		if _, err := migrator.Exec(ctx, `TRUNCATE audit_events, jobs, sessions, workspace_members, workspaces, users CASCADE`); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("auth workspace isolation and roles", func(t *testing.T) {
		reset()
		owner := register(t, httpSrv.URL, "owner@example.com", "Owner One")
		other := register(t, httpSrv.URL, "other@example.com", "Other Two")
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/auth/login", map[string]string{"email": "owner@example.com", "password": "wrong-password-1"}, ""); code != http.StatusUnauthorized {
			t.Fatalf("wrong password status %d", code)
		}
		me := getJSON(t, httpSrv.URL+"/v1/me", owner.AccessToken, http.StatusOK)
		if me["email"] != "owner@example.com" {
			t.Fatalf("me = %#v", me)
		}

		created := postJSON(t, httpSrv.URL+"/v1/workspaces", map[string]any{
			"name":          "Northwind",
			"business_type": "freelancer",
		}, owner.AccessToken, http.StatusCreated)
		if created["base_currency"] != "INR" || created["timezone"] != "Asia/Kolkata" || created["auto_confirm_strict"] != false {
			t.Fatalf("defaults = %#v", created)
		}
		workspaceID, _ := created["id"].(string)
		if postJSON(t, httpSrv.URL+"/v1/workspaces", map[string]any{"name": "Other Co", "business_type": "agency"}, other.AccessToken, http.StatusCreated)["id"] == workspaceID {
			t.Fatal("workspaces collided")
		}
		list := getJSON(t, httpSrv.URL+"/v1/workspaces", other.AccessToken, http.StatusOK)
		data, _ := list["data"].([]any)
		if len(data) != 1 {
			t.Fatalf("other user sees %d workspaces", len(data))
		}
		if code, _ := call(t, http.MethodGet, httpSrv.URL+"/v1/workspaces/"+workspaceID, nil, other.AccessToken); code != http.StatusNotFound {
			t.Fatalf("cross-workspace status %d, want 404", code)
		}

		var visible int
		err := db.WithUser(ctx, appPool, uuid.MustParse(otherUserID(t, httpSrv.URL, other.AccessToken)), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM workspaces WHERE id = $1`, workspaceID).Scan(&visible)
		})
		if err != nil {
			t.Fatal(err)
		}
		if visible != 0 {
			t.Fatalf("RLS exposed %d rows of another workspace", visible)
		}

		viewer := register(t, httpSrv.URL, "viewer@example.com", "View Person")
		adminUser := register(t, httpSrv.URL, "admin@example.com", "Admin Person")
		accountant := register(t, httpSrv.URL, "books@example.com", "Book Keeper")
		postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/members", map[string]string{"email": "viewer@example.com", "role": "viewer"}, owner.AccessToken, http.StatusCreated)
		postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/members", map[string]string{"email": "admin@example.com", "role": "administrator"}, owner.AccessToken, http.StatusCreated)
		postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/members", map[string]string{"email": "books@example.com", "role": "accountant"}, owner.AccessToken, http.StatusCreated)

		settings := settingsBody()
		if code, _ := call(t, http.MethodPatch, httpSrv.URL+"/v1/workspaces/"+workspaceID, settings, viewer.AccessToken); code != http.StatusForbidden {
			t.Fatalf("viewer update status %d", code)
		}
		if code, _ := call(t, http.MethodPatch, httpSrv.URL+"/v1/workspaces/"+workspaceID, settings, accountant.AccessToken); code != http.StatusForbidden {
			t.Fatalf("accountant update status %d", code)
		}
		settings["name"] = "Northwind Studio"
		updated := sendJSON(t, http.MethodPatch, httpSrv.URL+"/v1/workspaces/"+workspaceID, settings, adminUser.AccessToken, http.StatusOK)
		if updated["name"] != "Northwind Studio" || updated["auto_confirm_strict"] != false {
			t.Fatalf("updated = %#v", updated)
		}

		var name string
		err = db.WithUser(ctx, appPool, uuid.MustParse(otherUserID(t, httpSrv.URL, accountant.AccessToken)), func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE workspaces SET name = 'hacked' WHERE id = $1`, workspaceID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Fatalf("accountant SQL update changed %d rows", tag.RowsAffected())
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := migrator.QueryRow(ctx, `SELECT name FROM workspaces WHERE id = $1`, workspaceID).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name != "Northwind Studio" {
			t.Fatalf("name after rejected SQL update = %s", name)
		}

		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/jobs/ping", nil, viewer.AccessToken, "idem-viewer-01"); code != http.StatusForbidden {
			t.Fatalf("viewer ping status %d", code)
		}
		job := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/jobs/ping", nil, accountant.AccessToken, http.StatusAccepted, "idem-accountant-01")
		jobID, _ := job["id"].(string)
		again := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/jobs/ping", nil, accountant.AccessToken, http.StatusAccepted, "idem-accountant-01")
		if again["id"] != jobID {
			t.Fatal("idempotency key created a second job")
		}
		var jobCount int
		if err := migrator.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE idempotency_key = 'idem-accountant-01'`).Scan(&jobCount); err != nil {
			t.Fatal(err)
		}
		if jobCount != 1 {
			t.Fatalf("job rows = %d", jobCount)
		}

		if code, _ := call(t, http.MethodPut, httpSrv.URL+"/v1/me/active-workspace", map[string]string{"workspace_id": workspaceID}, other.AccessToken); code != http.StatusNotFound {
			t.Fatalf("active workspace swap status %d", code)
		}

		expired := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub": otherUserID(t, httpSrv.URL, owner.AccessToken),
			"iss": "http://recon.test",
			"aud": []string{"recon-test"},
			"exp": time.Now().Add(-time.Hour).Unix(),
			"iat": time.Now().Add(-2 * time.Hour).Unix(),
		})
		expiredRaw, err := expired.SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		if code, _ := call(t, http.MethodGet, httpSrv.URL+"/v1/me", nil, expiredRaw); code != http.StatusUnauthorized {
			t.Fatalf("expired token status %d", code)
		}
		if code, _ := call(t, http.MethodGet, httpSrv.URL+"/v1/me", nil, "not-a-token"); code != http.StatusUnauthorized {
			t.Fatalf("invalid token status %d", code)
		}

		refreshed := postJSON(t, httpSrv.URL+"/v1/auth/refresh", map[string]string{"refresh_token": owner.RefreshToken}, "", http.StatusOK)
		if refreshed["access_token"] == "" {
			t.Fatal("refresh did not return an access token")
		}
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/auth/refresh", map[string]string{"refresh_token": owner.RefreshToken}, ""); code != http.StatusUnauthorized {
			t.Fatalf("rotated refresh token status %d", code)
		}
		newAccess, _ := refreshed["access_token"].(string)
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/auth/logout", map[string]any{}, newAccess); code != http.StatusOK {
			t.Fatalf("logout status %d", code)
		}
		newRefresh, _ := refreshed["refresh_token"].(string)
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/auth/refresh", map[string]string{"refresh_token": newRefresh}, ""); code != http.StatusUnauthorized {
			t.Fatalf("refresh after logout status %d", code)
		}

		ready, err := http.Get(httpSrv.URL + "/ready")
		if err != nil {
			t.Fatal(err)
		}
		defer ready.Body.Close()
		if ready.StatusCode != http.StatusOK {
			t.Fatalf("ready status %d", ready.StatusCode)
		}
		_ = viewer
		_ = adminUser
	})

	t.Run("worker executes retries and recovers leases", func(t *testing.T) {
		reset()
		owner := register(t, httpSrv.URL, "jobs@example.com", "Job Owner")
		created := postJSON(t, httpSrv.URL+"/v1/workspaces", map[string]any{"name": "Jobs", "business_type": "startup"}, owner.AccessToken, http.StatusCreated)
		workspaceID := uuid.MustParse(created["id"].(string))
		ownerID := uuid.MustParse(otherUserID(t, httpSrv.URL, owner.AccessToken))

		var pingID uuid.UUID
		err := db.WithUser(ctx, appPool, ownerID, func(tx pgx.Tx) error {
			job, err := jobs.Insert(ctx, tx, jobs.NewJob{
				WorkspaceID: workspaceID, Kind: jobs.KindPing, IdempotencyKey: "ping-key-0001", Payload: map[string]any{},
			})
			if err != nil {
				return err
			}
			pingID = job.ID
			_, err = jobs.Insert(ctx, tx, jobs.NewJob{
				WorkspaceID: workspaceID, Kind: "fail_until", IdempotencyKey: "fail-key-0001", MaxAttempts: 3,
				Payload: map[string]int{"succeed_on_attempt": 3},
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}

		worker := &jobs.Worker{
			Store:    &jobs.Store{Pool: workerPool},
			ID:       "test-worker",
			Lease:    30 * time.Second,
			IdleWait: 10 * time.Millisecond,
			Backoff:  func(int) time.Duration { return 0 },
			Log:      log,
			Handlers: map[string]jobs.Handler{
				jobs.KindPing: jobs.Ping,
				"fail_until":  jobs.FailUntil,
			},
		}
		worked, err := worker.ProcessOne(ctx)
		if err != nil || !worked {
			t.Fatalf("first claim worked=%v err=%v", worked, err)
		}
		assertStatus(t, ctx, migrator, pingID, "succeeded")

		var failID uuid.UUID
		if err := migrator.QueryRow(ctx, `SELECT id FROM jobs WHERE kind = 'fail_until'`).Scan(&failID); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			worked, err = worker.ProcessOne(ctx)
			if err != nil || !worked {
				t.Fatalf("retry %d worked=%v err=%v", i, worked, err)
			}
			assertStatus(t, ctx, migrator, failID, "failed")
		}
		worked, err = worker.ProcessOne(ctx)
		if err != nil || !worked {
			t.Fatal(err)
		}
		assertStatus(t, ctx, migrator, failID, "succeeded")

		var blocked uuid.UUID
		err = db.WithUser(ctx, appPool, ownerID, func(tx pgx.Tx) error {
			job, err := jobs.Insert(ctx, tx, jobs.NewJob{
				WorkspaceID: workspaceID, Kind: "block", IdempotencyKey: "block-key-0001", Payload: map[string]any{},
			})
			blocked = job.ID
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		claimed, ok, err := worker.Store.Claim(ctx, "lease-a", time.Minute)
		if err != nil || !ok || claimed.ID != blocked {
			t.Fatalf("claim ok=%v err=%v id=%s", ok, err, claimed.ID)
		}
		if _, err := migrator.Exec(ctx, `UPDATE jobs SET locked_until = now() - interval '1 minute' WHERE id = $1`, blocked); err != nil {
			t.Fatal(err)
		}
		reclaimed, ok, err := worker.Store.Claim(ctx, "lease-b", time.Minute)
		if err != nil || !ok || reclaimed.ID != blocked || reclaimed.Attempts != 2 {
			t.Fatalf("reclaim ok=%v err=%v attempts=%d", ok, err, reclaimed.Attempts)
		}
		if err := worker.Store.Succeed(ctx, blocked); err != nil {
			t.Fatal(err)
		}
		assertStatus(t, ctx, migrator, blocked, "succeeded")

		started := make(chan struct{})
		release := make(chan struct{})
		worker.Handlers["block"] = func(context.Context, jobs.Job) error {
			close(started)
			<-release
			return nil
		}
		err = db.WithUser(ctx, appPool, ownerID, func(tx pgx.Tx) error {
			_, err := jobs.Insert(ctx, tx, jobs.NewJob{
				WorkspaceID: workspaceID, Kind: "block", IdempotencyKey: "block-key-0002", Payload: map[string]any{},
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		runCtx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- worker.Run(runCtx) }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("worker did not start the in-flight job")
		}
		cancel()
		close(release)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("worker did not shut down after the in-flight job")
		}
	})

	t.Run("invoices round issue credit and stay inside the workspace", func(t *testing.T) {
		reset()
		owner := register(t, httpSrv.URL, "owner@example.com", "Owner One")
		other := register(t, httpSrv.URL, "other@example.com", "Other Two")
		viewer := register(t, httpSrv.URL, "viewer@example.com", "View Person")
		created := postJSON(t, httpSrv.URL+"/v1/workspaces", map[string]any{
			"name": "Northwind", "business_type": "freelancer",
		}, owner.AccessToken, http.StatusCreated)
		workspaceID, _ := created["id"].(string)
		postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/members", map[string]string{
			"email": "viewer@example.com", "role": "viewer",
		}, owner.AccessToken, http.StatusCreated)

		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/customers", map[string]any{
			"display_name": "Viewer Cannot",
		}, viewer.AccessToken); code != http.StatusForbidden {
			t.Fatalf("viewer create customer status %d", code)
		}
		customer := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/customers", map[string]any{
			"display_name": "Asha Rao", "email": "asha@example.com", "payment_terms_days": 15,
		}, owner.AccessToken, http.StatusCreated)
		if customer["currency"] != "INR" || customer["outstanding_minor"] != float64(0) {
			t.Fatalf("customer = %#v", customer)
		}
		customerID, _ := customer["id"].(string)

		invoice := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices", map[string]any{
			"customer_id": customerID,
			"currency":    "INR",
			"issue_date":  "2026-06-01",
			"due_date":    "2099-06-30",
			"lines": []map[string]any{{
				"description": "Design", "quantity_micros": 1_500_000, "unit_amount_minor": 10_000, "tax_rate_bps": 1800,
			}},
		}, owner.AccessToken, http.StatusCreated)
		if invoice["total_minor"] != float64(17_700) || invoice["tax_minor"] != float64(2_700) || invoice["subtotal_minor"] != float64(15_000) {
			t.Fatalf("totals = %#v", invoice)
		}
		if invoice["status"] != "draft" || invoice["number"] != nil {
			t.Fatalf("draft = %#v", invoice)
		}
		invoiceID, _ := invoice["id"].(string)

		issued := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/issue", nil, owner.AccessToken, http.StatusOK, "issue-key-0001")
		if issued["number"] != "INV-2026-0001" || issued["derived_state"] != "unpaid" || issued["outstanding_minor"] != float64(17_700) {
			t.Fatalf("issued = %#v", issued)
		}
		again := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/issue", nil, owner.AccessToken, http.StatusOK, "issue-key-0001")
		if again["number"] != "INV-2026-0001" {
			t.Fatalf("replay = %#v", again)
		}

		prior := postJSON(t, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices", map[string]any{
			"customer_id": customerID, "currency": "INR", "issue_date": "2026-01-15", "due_date": "2026-02-01",
			"lines": []map[string]any{{"description": "Earlier", "quantity_micros": 1_000_000, "unit_amount_minor": 500, "tax_rate_bps": 0}},
		}, owner.AccessToken, http.StatusCreated)
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+prior["id"].(string)+"/issue", nil, owner.AccessToken, "issue-key-0001"); code != http.StatusConflict {
			t.Fatalf("reused key status %d", code)
		}
		january := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+prior["id"].(string)+"/issue", nil, owner.AccessToken, http.StatusOK, "issue-key-0002")
		if january["number"] != "INV-2025-0001" || january["derived_state"] != "overdue" {
			t.Fatalf("january invoice = %#v", january)
		}

		if code, _ := call(t, http.MethodGet, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID, nil, other.AccessToken); code != http.StatusNotFound {
			t.Fatalf("cross workspace invoice status %d", code)
		}

		credited := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/credit-notes", map[string]any{
			"amount_minor": 2_700, "reason": "Scope reduced",
		}, owner.AccessToken, http.StatusOK, "credit-key-0001")
		creditedInvoice, _ := credited["invoice"].(map[string]any)
		if creditedInvoice["credited_minor"] != float64(2_700) || creditedInvoice["outstanding_minor"] != float64(15_000) || creditedInvoice["derived_state"] != "partially_paid" {
			t.Fatalf("credited = %#v", credited)
		}
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/credit-notes", map[string]any{
			"amount_minor": 1, "reason": "Too much",
		}, owner.AccessToken, "credit-key-0001"); code != http.StatusConflict {
			t.Fatalf("credit key reuse status %d", code)
		}
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/credit-notes", map[string]any{
			"amount_minor": 20_000, "reason": "Too much",
		}, owner.AccessToken, "credit-key-0002"); code != http.StatusUnprocessableEntity {
			t.Fatalf("oversized credit status %d", code)
		}
		if code, _ := call(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/cancel", nil, owner.AccessToken, "cancel-key-0001"); code != http.StatusConflict {
			t.Fatalf("cancel with credit status %d", code)
		}

		var entries int
		var balanced bool
		if err := migrator.QueryRow(ctx, `
			SELECT count(*), bool_and(total = 0)
			FROM (
				SELECT sum(amount_minor) AS total
				FROM ledger_lines
				WHERE workspace_id = $1
				GROUP BY entry_id
			) sums`, workspaceID).Scan(&entries, &balanced); err != nil {
			t.Fatal(err)
		}
		if entries != 3 || !balanced {
			t.Fatalf("ledger entries = %d balanced = %v", entries, balanced)
		}

		link := sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/link", nil, owner.AccessToken, http.StatusOK, "link-key-0001")
		token, _ := link["token"].(string)
		if len(token) < 32 {
			t.Fatalf("token = %q", token)
		}
		publicInvoice := getJSON(t, httpSrv.URL+"/v1/public/invoices/"+token, "", http.StatusOK)
		if publicInvoice["number"] != "INV-2026-0001" || publicInvoice["outstanding_minor"] != float64(15_000) || publicInvoice["business_name"] != "Northwind" {
			t.Fatalf("public = %#v", publicInvoice)
		}
		if code, _ := call(t, http.MethodGet, httpSrv.URL+"/v1/public/invoices/not-a-real-token-with-enough-length", nil, ""); code != http.StatusNotFound {
			t.Fatalf("bad token status %d", code)
		}
		sendJSON(t, http.MethodPost, httpSrv.URL+"/v1/workspaces/"+workspaceID+"/invoices/"+invoiceID+"/link/revoke", nil, owner.AccessToken, http.StatusOK)
		if code, _ := call(t, http.MethodGet, httpSrv.URL+"/v1/public/invoices/"+token, nil, ""); code != http.StatusNotFound {
			t.Fatalf("revoked token status %d", code)
		}

		tx, err := migrator.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var entryID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO ledger_entries (id, workspace_id, currency, kind, source_type, source_id, idempotency_key)
			VALUES (gen_random_uuid(), $1, 'INR', 'issue_invoice', 'invoice', $2, 'unbalanced-key')
			RETURNING id`, workspaceID, invoiceID).Scan(&entryID); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ledger_lines (id, entry_id, workspace_id, account, amount_minor, currency)
			VALUES (gen_random_uuid(), $1, $2, 'accounts_receivable', 10, 'INR')`, entryID, workspaceID); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err == nil {
			t.Fatal("unbalanced ledger entry committed")
		}
	})
}

func register(t *testing.T, base, email, name string) auth.Session {
	t.Helper()
	body := postJSON(t, base+"/v1/auth/register", map[string]string{
		"email": email, "password": "correct-horse", "display_name": name,
	}, "", http.StatusCreated)
	raw, _ := json.Marshal(body)
	var session auth.Session
	if err := json.Unmarshal(raw, &session); err != nil {
		t.Fatal(err)
	}
	if session.AccessToken == "" || session.RefreshToken == "" {
		t.Fatal("missing tokens")
	}
	return session
}

func otherUserID(t *testing.T, base, token string) string {
	t.Helper()
	me := getJSON(t, base+"/v1/me", token, http.StatusOK)
	id, _ := me["id"].(string)
	if id == "" {
		t.Fatal("missing user id")
	}
	return id
}

func settingsBody() map[string]any {
	return map[string]any{
		"name": "Northwind", "business_type": "freelancer", "timezone": "Asia/Kolkata",
		"base_currency": "INR", "fy_start_month": 4, "gstin": "", "invoice_prefix": "INV",
		"payment_instructions": "UPI: demo@upi", "auto_confirm_strict": false, "file_retention_days": 30,
	}
}

func assertStatus(t *testing.T, ctx context.Context, conn *pgx.Conn, id uuid.UUID, want string) {
	t.Helper()
	var status string
	if err := conn.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != want {
		t.Fatalf("job %s status %s, want %s", id, status, want)
	}
}

func mustPool(t *testing.T, ctx context.Context, raw string) *pgxpool.Pool {
	t.Helper()
	pool, err := db.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func withDatabase(raw, name string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

func mustUserURL(t *testing.T, raw, user, password string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(user, password)
	return u.String()
}

func migrationsDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "migrations")
}

func postJSON(t *testing.T, url string, body any, token string, want int) map[string]any {
	t.Helper()
	return sendJSON(t, http.MethodPost, url, body, token, want)
}

func getJSON(t *testing.T, url, token string, want int) map[string]any {
	t.Helper()
	return sendJSON(t, http.MethodGet, url, nil, token, want)
}

func sendJSON(t *testing.T, method, url string, body any, token string, want int, idem ...string) map[string]any {
	t.Helper()
	code, payload := call(t, method, url, body, token, idem...)
	if code != want {
		t.Fatalf("%s %s status %d, want %d, body %s", method, url, code, want, payload)
	}
	if len(payload) == 0 {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func call(t *testing.T, method, url string, body any, token string, idem ...string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(idem) > 0 {
		req.Header.Set("Idempotency-Key", idem[0])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, payload
}
