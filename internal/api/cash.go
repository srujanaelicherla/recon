package api

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/srujanaelicherla/recon/internal/allocate"
	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/observability"
	"github.com/srujanaelicherla/recon/internal/platform/httpx"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	var body struct {
		DisplayName string `json:"display_name"`
		Kind        string `json:"kind"`
		MaskedHint  string `json:"masked_hint"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	account, err := s.Imports.CreateAccount(r.Context(), user.ID, ws.ID, body.DisplayName, body.Kind, body.MaskedHint)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, account)
}

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	accounts, err := s.Imports.ListAccounts(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, accounts)
}

func (s *Server) uploadImport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	if err := r.ParseMultipartForm(6 << 20); err != nil {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_file", "The upload could not be read.")
		return
	}
	accountID, err := uuid.Parse(r.FormValue("source_account_id"))
	if err != nil {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_account", "Choose an account for this file.")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_file", "Choose a CSV or XLSX file.")
		return
	}
	defer file.Close()
	body, err := io.ReadAll(file)
	if err != nil {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_file", "The upload could not be read.")
		return
	}
	if strings.HasSuffix(strings.ToLower(header.Filename), ".pdf") || strings.Contains(http.DetectContentType(body), "pdf") {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "pdf_not_imported", "PDF bank statements are not imported. Upload a CSV or XLSX file.")
		return
	}
	batch, err := s.Imports.Upload(r.Context(), user.ID, ws.ID, accountID, header.Filename, body)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, batch)
}

func (s *Server) listImports(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	batches, err := s.Imports.List(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, batches)
}

func (s *Server) getImport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	batchID, ok := pathUUID(w, r, "importID", "import")
	if !ok {
		return
	}
	if s.Jobs != nil {
		if _, err := s.Jobs.ProcessOne(r.Context()); err != nil && s.Log != nil {
			s.Log.Error("import job", "err", err.Error())
		}
	}
	batch, err := s.Imports.Get(r.Context(), user.ID, ws.ID, batchID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, batch)
}

func (s *Server) mapImport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	batchID, ok := pathUUID(w, r, "importID", "import")
	if !ok {
		return
	}
	var mapping imports.Mapping
	if err := httpx.Decode(w, r, &mapping); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	batch, err := s.Imports.Map(r.Context(), user.ID, ws.ID, batchID, mapping)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, batch)
}

func (s *Server) decideRow(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	batchID, ok := pathUUID(w, r, "importID", "import")
	if !ok {
		return
	}
	rowID, ok := pathUUID(w, r, "rowID", "row")
	if !ok {
		return
	}
	var body struct {
		Decision string `json:"decision"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.Imports.Decide(r.Context(), user.ID, ws.ID, batchID, rowID, body.Decision); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": body.Decision})
}

func (s *Server) confirmImport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	started := time.Now()
	defer observability.Span(s.Log, "import.confirm", started, "workspace_id", ws.ID.String())
	batchID, ok := pathUUID(w, r, "importID", "import")
	if !ok {
		return
	}
	batch, err := s.Imports.Confirm(r.Context(), user.ID, ws.ID, batchID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, batch)
}

func (s *Server) deleteImportFile(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	if ws.Role != workspaces.RoleOwner {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", "Only an owner can delete the uploaded file.")
		return
	}
	batchID, ok := pathUUID(w, r, "importID", "import")
	if !ok {
		return
	}
	if err := s.Imports.DeleteFile(r.Context(), user.ID, ws.ID, batchID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTransactions(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	txns, err := s.Imports.ListTransactions(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, txns)
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request) {
	user, ws, key, ok := s.keyed(w, r)
	if !ok {
		return
	}
	var body struct {
		AccountID   uuid.UUID `json:"source_account_id"`
		PostedOn    string    `json:"posted_on"`
		Description string    `json:"description"`
		Reference   string    `json:"reference"`
		Direction   string    `json:"direction"`
		AmountMinor int64     `json:"amount_minor"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	txn, err := s.Imports.CreateTransaction(r.Context(), user.ID, ws.ID, body.AccountID, key, body.PostedOn, body.Description, body.Reference, body.Direction, body.AmountMinor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, txn)
}

func (s *Server) generateSuggestions(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	views, err := s.Matching.Generate(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, views)
}

func (s *Server) listSuggestions(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	views, err := s.Matching.List(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, views)
}

func (s *Server) confirmSuggestion(w http.ResponseWriter, r *http.Request) {
	user, ws, key, ok := s.keyed(w, r)
	if !ok {
		return
	}
	suggestionID, ok := pathUUID(w, r, "suggestionID", "suggestion")
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_json", "The request body could not be read.")
		return
	}
	var body struct {
		Allocations []allocate.Slice `json:"allocations"`
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		if err := httpx.Decode(w, r, &body); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	sum := sha256.Sum256(append([]byte(suggestionID.String()), raw...))
	status, stored, err := s.Matching.Confirm(r.Context(), user.ID, ws.ID, suggestionID, key, sum[:], body.Allocations)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(stored)
}

func (s *Server) rejectSuggestion(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	suggestionID, ok := pathUUID(w, r, "suggestionID", "suggestion")
	if !ok {
		return
	}
	if err := s.Matching.Reject(r.Context(), user.ID, ws.ID, suggestionID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "rejected"})
}

func (s *Server) createAllocation(w http.ResponseWriter, r *http.Request) {
	user, ws, key, ok := s.keyed(w, r)
	if !ok {
		return
	}
	started := time.Now()
	defer observability.Span(s.Log, "allocation.create", started, "workspace_id", ws.ID.String())
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_json", "The request body could not be read.")
		return
	}
	var body struct {
		TransactionID uuid.UUID        `json:"transaction_id"`
		Allocations   []allocate.Slice `json:"allocations"`
	}
	r.Body = io.NopCloser(strings.NewReader(string(raw)))
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sum := sha256.Sum256(raw)
	status, stored, err := s.Allocate.Apply(r.Context(), user.ID, ws.ID, body.TransactionID, key, sum[:], body.Allocations)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(stored)
	if s.Notify != nil && status < 300 {
		var storedBody struct {
			Allocations []struct {
				Amount int64 `json:"amount_minor"`
			} `json:"allocations"`
		}
		_ = json.Unmarshal(stored, &storedBody)
		var amount int64
		for _, allocation := range storedBody.Allocations {
			amount += allocation.Amount
		}
		_ = s.Notify.QueueWebhook(r.Context(), user.ID, ws.ID, amount)
	}
}

func (s *Server) reverseAllocation(w http.ResponseWriter, r *http.Request) {
	user, ws, key, ok := s.keyed(w, r)
	if !ok {
		return
	}
	allocationID, ok := pathUUID(w, r, "allocationID", "allocation")
	if !ok {
		return
	}
	sum := sha256.Sum256([]byte(key + allocationID.String()))
	status, stored, err := s.Allocate.Reverse(r.Context(), user.ID, ws.ID, allocationID, key, sum[:])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(stored)
}

func (s *Server) overviewReport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("currency")))
	if currency == "" {
		currency = ws.BaseCurrency
	}
	if currency != ws.BaseCurrency {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "currency_mismatch", "This report uses the workspace currency only.")
		return
	}
	from, to, err := reportDates(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	report, err := s.Allocate.Overview(r.Context(), user.ID, ws.ID, currency, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (s *Server) keyed(w http.ResponseWriter, r *http.Request) (auth.User, workspaces.Workspace, string, bool) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return auth.User{}, workspaces.Workspace{}, "", false
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_idempotency_key", "Send an Idempotency-Key header between 8 and 128 characters.")
		return auth.User{}, workspaces.Workspace{}, "", false
	}
	return user, ws, key, true
}
