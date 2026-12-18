// Package api is the HTTP edge of Recon. Domain packages own the rules.
package api

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/allocate"
	"github.com/srujanaelicherla/recon/internal/apikeys"
	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/billing"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/demo"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/jobs"
	"github.com/srujanaelicherla/recon/internal/matching"
	"github.com/srujanaelicherla/recon/internal/notify"
	"github.com/srujanaelicherla/recon/internal/platform/config"
	"github.com/srujanaelicherla/recon/internal/platform/httpx"
	"github.com/srujanaelicherla/recon/internal/platform/limit"
	"github.com/srujanaelicherla/recon/internal/reports"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

type Server struct {
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Auth       *auth.Service
	Tokens     *auth.Tokens
	Workspaces *workspaces.Service
	Billing    *billing.Service
	Imports    *imports.Service
	Matching   *matching.Service
	Allocate   *allocate.Service
	Reports    *reports.Service
	Demo       *demo.Service
	Keys       *apikeys.Service
	Notify     *notify.Service
	AuthMode   string
	CORSOrigin string
	Limiter    *limit.Limiter
	Jobs       *jobs.Worker
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /ready", s.ready)
	mux.HandleFunc("GET /v1/auth/config", s.authConfig)
	mux.HandleFunc("POST /v1/auth/register", s.limitAuth(s.register))
	mux.HandleFunc("POST /v1/auth/login", s.limitAuth(s.login))
	mux.HandleFunc("POST /v1/auth/refresh", s.limitAuth(s.refresh))
	mux.HandleFunc("POST /v1/auth/logout", s.withAuth(s.logout))
	mux.HandleFunc("GET /v1/me", s.withAuth(s.me))
	mux.HandleFunc("PATCH /v1/me", s.withAuth(s.updateMe))
	mux.HandleFunc("POST /v1/me/password", s.withAuth(s.changePassword))
	mux.HandleFunc("PUT /v1/me/active-workspace", s.withAuth(s.setActiveWorkspace))
	mux.HandleFunc("POST /v1/workspaces", s.withAuth(s.createWorkspace))
	mux.HandleFunc("POST /v1/workspaces/demo", s.withAuth(s.createDemo))
	mux.HandleFunc("GET /v1/workspaces", s.withAuth(s.listWorkspaces))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}", s.withAuth(s.getWorkspace))
	mux.HandleFunc("PATCH /v1/workspaces/{workspaceID}", s.withAuth(s.updateWorkspace))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/members", s.withAuth(s.listMembers))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/members", s.withAuth(s.addMember))
	mux.HandleFunc("PATCH /v1/workspaces/{workspaceID}/members/{userID}", s.withAuth(s.changeRole))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/audit", s.withAuth(s.audit))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/customers", s.withAuth(s.createCustomer))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/customers", s.withAuth(s.listCustomers))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/customers/{customerID}", s.withAuth(s.getCustomer))
	mux.HandleFunc("PATCH /v1/workspaces/{workspaceID}/customers/{customerID}", s.withAuth(s.updateCustomer))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices", s.withAuth(s.createInvoice))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/invoices", s.withAuth(s.listInvoices))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/invoices/{invoiceID}", s.withAuth(s.getInvoice))
	mux.HandleFunc("PATCH /v1/workspaces/{workspaceID}/invoices/{invoiceID}", s.withAuth(s.updateInvoice))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/issue", s.withAuth(s.issueInvoice))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/cancel", s.withAuth(s.cancelInvoice))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/credit-notes", s.withAuth(s.creditInvoice))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/duplicate", s.withAuth(s.duplicateInvoice))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/link", s.withAuth(s.invoiceLink))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/link/revoke", s.withAuth(s.revokeInvoiceLink))
	mux.HandleFunc("GET /v1/public/invoices/{token}", s.publicInvoice)
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/source-accounts", s.withAuth(s.createAccount))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/source-accounts", s.withAuth(s.listAccounts))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/imports", s.withAuth(s.uploadImport))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/imports", s.withAuth(s.listImports))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/imports/{importID}", s.withAuth(s.getImport))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/imports/{importID}/mapping", s.withAuth(s.mapImport))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/imports/{importID}/rows/{rowID}/decision", s.withAuth(s.decideRow))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/imports/{importID}/confirm", s.withAuth(s.confirmImport))
	mux.HandleFunc("DELETE /v1/workspaces/{workspaceID}/imports/{importID}/file", s.withAuth(s.deleteImportFile))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/transactions", s.withAuth(s.listTransactions))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/transactions", s.withAuth(s.createTransaction))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/reconciliation/suggestions/generate", s.withAuth(s.generateSuggestions))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/reconciliation/suggestions", s.withAuth(s.listSuggestions))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/reconciliation/suggestions/{suggestionID}/confirm", s.withAuth(s.confirmSuggestion))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/reconciliation/suggestions/{suggestionID}/reject", s.withAuth(s.rejectSuggestion))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/allocations", s.withAuth(s.createAllocation))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/allocations/{allocationID}/reverse", s.withAuth(s.reverseAllocation))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/reports/overview", s.withAuth(s.overviewReport))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/reports/reconciliation", s.withAuth(s.reconciliationReport))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/reports/exports", s.withAuth(s.exportReport))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/data-deletion", s.withAuth(s.deleteWorkspaceData))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/assistant", s.withAuth(s.askAssistant))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/api-keys", s.withAuth(s.createAPIKey))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/api-keys", s.withAuth(s.listAPIKeys))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/api-keys/{keyID}/revoke", s.withAuth(s.revokeAPIKey))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/webhooks", s.withAuth(s.saveWebhook))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/notifications", s.withAuth(s.listNotifications))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/invoices/{invoiceID}/reminders", s.withAuth(s.remindInvoice))
	mux.HandleFunc("POST /v1/workspaces/{workspaceID}/jobs/ping", s.withAuth(s.pingJob))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/jobs", s.withAuth(s.listJobs))
	mux.HandleFunc("GET /v1/workspaces/{workspaceID}/jobs/{jobID}", s.withAuth(s.getJob))

	var handler http.Handler = mux
	handler = httpx.Logging(s.Log, handler)
	handler = httpx.CORS(s.corsOrigin(), handler)
	handler = httpx.RequestIDMiddleware(handler)
	handler = httpx.SecurityHeaders(handler)
	return handler
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.Pool == nil {
		httpx.Error(w, r, http.StatusServiceUnavailable, "not_ready", "Database is unavailable.")
		return
	}
	if err := s.Pool.Ping(ctx); err != nil {
		httpx.Error(w, r, http.StatusServiceUnavailable, "not_ready", "Database is unavailable.")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) authConfig(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"mode": s.AuthMode})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	session, err := s.Auth.Register(r.Context(), body.Email, body.Password, body.DisplayName)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, session)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	session, err := s.Auth.Login(r.Context(), body.Email, body.Password)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, session)
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	session, err := s.Auth.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, session)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	if err := s.Auth.Logout(r.Context(), user.ID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "signed_out"})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	httpx.JSON(w, http.StatusOK, user)
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	var body struct {
		DisplayName string `json:"display_name"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	updated, err := s.Auth.UpdateDisplayName(r.Context(), user.ID, body.DisplayName)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, updated)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	session, err := s.Auth.ChangePassword(r.Context(), user, body.CurrentPassword, body.NewPassword)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, session)
}

func (s *Server) setActiveWorkspace(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	var body struct {
		WorkspaceID uuid.UUID `json:"workspace_id"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := s.Workspaces.Get(r.Context(), user.ID, body.WorkspaceID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	updated, err := s.Auth.SetActiveWorkspace(r.Context(), user.ID, body.WorkspaceID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, updated)
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	var body struct {
		Name         string `json:"name"`
		BusinessType string `json:"business_type"`
		Timezone     string `json:"timezone"`
		BaseCurrency string `json:"base_currency"`
		FYStartMonth int    `json:"fy_start_month"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	created, err := s.Workspaces.Create(r.Context(), user.ID, httpx.RequestID(r.Context()), body.Name, body.BusinessType, body.Timezone, body.BaseCurrency, body.FYStartMonth)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, created)
}

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	list, err := s.Workspaces.List(r.Context(), user.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, list)
}

func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	_ = user
	httpx.JSON(w, http.StatusOK, ws)
}

func (s *Server) updateWorkspace(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	var body struct {
		Name                string `json:"name"`
		BusinessType        string `json:"business_type"`
		Timezone            string `json:"timezone"`
		BaseCurrency        string `json:"base_currency"`
		FYStartMonth        int    `json:"fy_start_month"`
		GSTIN               string `json:"gstin"`
		InvoicePrefix       string `json:"invoice_prefix"`
		PaymentInstructions string `json:"payment_instructions"`
		AutoConfirmStrict   bool   `json:"auto_confirm_strict"`
		FileRetentionDays   int    `json:"file_retention_days"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	gstin := body.GSTIN
	updated, err := s.Workspaces.Update(r.Context(), user.ID, ws.ID, httpx.RequestID(r.Context()), workspaces.Settings{
		Name:                body.Name,
		BusinessType:        body.BusinessType,
		Timezone:            body.Timezone,
		BaseCurrency:        body.BaseCurrency,
		FYStartMonth:        body.FYStartMonth,
		GSTIN:               &gstin,
		InvoicePrefix:       body.InvoicePrefix,
		PaymentInstructions: body.PaymentInstructions,
		AutoConfirmStrict:   body.AutoConfirmStrict,
		FileRetentionDays:   body.FileRetentionDays,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, updated)
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	members, err := s.Workspaces.Members(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, members)
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	email, err := auth.NormalizeEmail(body.Email)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	member, err := s.Workspaces.AddMember(r.Context(), user.ID, ws.ID, httpx.RequestID(r.Context()), email, body.Role)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, member)
}

func (s *Server) changeRole(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	memberID, err := uuid.Parse(r.PathValue("userID"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", "We couldn't find that member.")
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.Workspaces.ChangeRole(r.Context(), user.ID, ws.ID, memberID, httpx.RequestID(r.Context()), body.Role); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	events, err := s.Workspaces.Audit(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, events)
}

func (s *Server) pingJob(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	if !workspaces.CanEnqueueJob(ws.Role) {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", "You don't have permission to do that.")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_idempotency_key", "Send an Idempotency-Key header between 8 and 128 characters.")
		return
	}
	var job jobs.Job
	err := db.WithUser(r.Context(), s.Pool, user.ID, func(tx pgx.Tx) error {
		var err error
		job, err = jobs.Insert(r.Context(), tx, jobs.NewJob{
			WorkspaceID:    ws.ID,
			Kind:           jobs.KindPing,
			IdempotencyKey: key,
			Payload:        map[string]string{"requested_by": user.ID.String()},
		})
		if err != nil {
			return err
		}
		return workspaces.Record(r.Context(), tx, &ws.ID, user.ID, httpx.RequestID(r.Context()), "job.enqueued", "job", &job.ID, map[string]string{"kind": job.Kind})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, job)
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	var list []jobs.Job
	err := db.WithUser(r.Context(), s.Pool, user.ID, func(tx pgx.Tx) error {
		var err error
		list, err = jobs.List(r.Context(), tx, ws.ID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, list)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	jobID, err := uuid.Parse(r.PathValue("jobID"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", "We couldn't find that job.")
		return
	}
	var job jobs.Job
	err = db.WithUser(r.Context(), s.Pool, user.ID, func(tx pgx.Tx) error {
		var err error
		job, err = jobs.Get(r.Context(), tx, ws.ID, jobID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, job)
}

func (s *Server) workspace(w http.ResponseWriter, r *http.Request) (auth.User, workspaces.Workspace, bool) {
	user, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return auth.User{}, workspaces.Workspace{}, false
	}
	workspaceID, err := uuid.Parse(r.PathValue("workspaceID"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", "We couldn't find that workspace.")
		return auth.User{}, workspaces.Workspace{}, false
	}
	ws, err := s.Workspaces.Get(r.Context(), user.ID, workspaceID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return auth.User{}, workspaces.Workspace{}, false
	}
	return user, ws, true
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := httpx.Bearer(r)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if strings.HasPrefix(raw, "recon_") {
			if s.Keys == nil {
				httpx.Error(w, r, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
				return
			}
			key, err := s.Keys.Lookup(r.Context(), raw)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			user, err := s.Auth.Current(r.Context(), key.UserID)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			next(w, r.WithContext(auth.WithReadOnly(r.Context(), user)))
			return
		}
		ident, err := s.Tokens.Verify(r.Context(), raw)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		var user auth.User
		if s.Tokens.Mode == config.ModeSupabase {
			user, err = s.Auth.EnsureExternalUser(r.Context(), ident)
		} else {
			user, err = s.Auth.Current(r.Context(), ident.UserID)
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		next(w, r.WithContext(auth.WithUser(r.Context(), user)))
	}
}

func (s *Server) limitAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Limiter != nil && !s.Limiter.Allow(clientIP(r)) {
			httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", "Too many attempts. Wait a minute and try again.")
			return
		}
		next(w, r)
	}
}

func (s *Server) corsOrigin() string {
	return s.CORSOrigin
}

func writeList[T any](w http.ResponseWriter, data []T) {
	httpx.JSON(w, http.StatusOK, map[string]any{
		"data": data,
		"page": map[string]any{"next_cursor": nil, "has_more": false},
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
