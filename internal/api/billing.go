package api

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/billing"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/httpx"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

func (s *Server) createCustomer(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	var body struct {
		DisplayName      string `json:"display_name"`
		Email            string `json:"email"`
		PaymentTermsDays int    `json:"payment_terms_days"`
		BillingAddress   string `json:"billing_address"`
		TaxID            string `json:"tax_id"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	customer, err := s.Billing.CreateCustomer(r.Context(), user.ID, ws.ID, httpx.RequestID(r.Context()), billing.CustomerInput{
		DisplayName: body.DisplayName, Email: body.Email, PaymentTermsDays: body.PaymentTermsDays,
		BillingAddress: body.BillingAddress, TaxID: body.TaxID,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, customer)
}

func (s *Server) listCustomers(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	customers, err := s.Billing.ListCustomers(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, customers)
}

func (s *Server) getCustomer(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	customerID, ok := pathUUID(w, r, "customerID", "customer")
	if !ok {
		return
	}
	customer, err := s.Billing.GetCustomer(r.Context(), user.ID, ws.ID, customerID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, customer)
}

func (s *Server) updateCustomer(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	customerID, ok := pathUUID(w, r, "customerID", "customer")
	if !ok {
		return
	}
	var body struct {
		DisplayName      string `json:"display_name"`
		Email            string `json:"email"`
		PaymentTermsDays int    `json:"payment_terms_days"`
		BillingAddress   string `json:"billing_address"`
		TaxID            string `json:"tax_id"`
		Archived         bool   `json:"archived"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	customer, err := s.Billing.UpdateCustomer(r.Context(), user.ID, ws.ID, customerID, httpx.RequestID(r.Context()), billing.CustomerInput{
		DisplayName: body.DisplayName, Email: body.Email, PaymentTermsDays: body.PaymentTermsDays,
		BillingAddress: body.BillingAddress, TaxID: body.TaxID,
	}, body.Archived)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, customer)
}

func (s *Server) createInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	in, ok := decodeInvoice(w, r, ws.BaseCurrency)
	if !ok {
		return
	}
	invoice, err := s.Billing.CreateInvoice(r.Context(), user.ID, ws.ID, httpx.RequestID(r.Context()), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, invoice)
}

func (s *Server) listInvoices(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	invoices, more, err := s.Billing.ListInvoices(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"data": invoices,
		"page": map[string]any{"next_cursor": nil, "has_more": more},
	})
}

func (s *Server) getInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, ok := s.invoice(w, r, false)
	if !ok {
		return
	}
	invoice, err := s.Billing.GetInvoice(r.Context(), user.ID, ws.ID, invoiceID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, invoice)
}

func (s *Server) updateInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, ok := s.invoice(w, r, true)
	if !ok {
		return
	}
	in, ok := decodeInvoice(w, r, ws.BaseCurrency)
	if !ok {
		return
	}
	invoice, err := s.Billing.UpdateInvoice(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context()), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, invoice)
}

func (s *Server) issueInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, key, ok := s.moneyWrite(w, r)
	if !ok {
		return
	}
	response, err := s.Billing.Issue(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context()), key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeStored(w, response)
}

func (s *Server) cancelInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, key, ok := s.moneyWrite(w, r)
	if !ok {
		return
	}
	response, err := s.Billing.Cancel(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context()), key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeStored(w, response)
}

func (s *Server) creditInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, key, ok := s.moneyWrite(w, r)
	if !ok {
		return
	}
	var body struct {
		AmountMinor int64  `json:"amount_minor"`
		Reason      string `json:"reason"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	response, err := s.Billing.Credit(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context()), key, body.Reason, body.AmountMinor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeStored(w, response)
}

func (s *Server) duplicateInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, ok := s.invoice(w, r, true)
	if !ok {
		return
	}
	invoice, err := s.Billing.Duplicate(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context()))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, invoice)
}

func (s *Server) invoiceLink(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, key, ok := s.moneyWrite(w, r)
	if !ok {
		return
	}
	response, err := s.Billing.PublicLink(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context()), key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeStored(w, response)
}

func (s *Server) revokeInvoiceLink(w http.ResponseWriter, r *http.Request) {
	user, ws, invoiceID, ok := s.invoice(w, r, true)
	if !ok {
		return
	}
	if err := s.Billing.RevokeLink(r.Context(), user.ID, ws.ID, invoiceID, httpx.RequestID(r.Context())); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) publicInvoice(w http.ResponseWriter, r *http.Request) {
	invoice, err := s.Billing.Public(r.Context(), r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, invoice)
}

func (s *Server) books(w http.ResponseWriter, r *http.Request) (auth.User, workspaces.Workspace, bool) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return auth.User{}, workspaces.Workspace{}, false
	}
	if auth.ReadOnly(r.Context()) {
		httpx.Error(w, r, http.StatusForbidden, "api_key_readonly", "This API key can read records. It cannot change them.")
		return auth.User{}, workspaces.Workspace{}, false
	}
	if !workspaces.CanRecordBooks(ws.Role) {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", "You don't have permission to change invoices.")
		return auth.User{}, workspaces.Workspace{}, false
	}
	return user, ws, true
}

func (s *Server) invoice(w http.ResponseWriter, r *http.Request, write bool) (auth.User, workspaces.Workspace, uuid.UUID, bool) {
	var user auth.User
	var ws workspaces.Workspace
	var ok bool
	if write {
		user, ws, ok = s.books(w, r)
	} else {
		user, ws, ok = s.workspace(w, r)
	}
	if !ok {
		return auth.User{}, workspaces.Workspace{}, uuid.Nil, false
	}
	invoiceID, ok := pathUUID(w, r, "invoiceID", "invoice")
	if !ok {
		return auth.User{}, workspaces.Workspace{}, uuid.Nil, false
	}
	return user, ws, invoiceID, true
}

func (s *Server) moneyWrite(w http.ResponseWriter, r *http.Request) (auth.User, workspaces.Workspace, uuid.UUID, string, bool) {
	user, ws, invoiceID, ok := s.invoice(w, r, true)
	if !ok {
		return auth.User{}, workspaces.Workspace{}, uuid.Nil, "", false
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_idempotency_key", "Send an Idempotency-Key header between 8 and 128 characters.")
		return auth.User{}, workspaces.Workspace{}, uuid.Nil, "", false
	}
	return user, ws, invoiceID, key, true
}

func decodeInvoice(w http.ResponseWriter, r *http.Request, workspaceCurrency string) (billing.InvoiceInput, bool) {
	var body struct {
		CustomerID uuid.UUID `json:"customer_id"`
		Currency   string    `json:"currency"`
		IssueDate  string    `json:"issue_date"`
		DueDate    string    `json:"due_date"`
		Lines      []struct {
			Description     string `json:"description"`
			QuantityMicros  int64  `json:"quantity_micros"`
			UnitAmountMinor int64  `json:"unit_amount_minor"`
			DiscountMinor   int64  `json:"discount_minor"`
			TaxRateBps      int    `json:"tax_rate_bps"`
		} `json:"lines"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return billing.InvoiceInput{}, false
	}
	if body.Currency != "" && body.Currency != workspaceCurrency {
		httpx.WriteError(w, r, apperr.New(http.StatusUnprocessableEntity, "currency_mismatch", "The invoice currency must match the workspace currency."))
		return billing.InvoiceInput{}, false
	}
	in := billing.InvoiceInput{CustomerID: body.CustomerID, IssueDate: body.IssueDate, DueDate: body.DueDate}
	for _, line := range body.Lines {
		in.Lines = append(in.Lines, billing.LineInput{
			Description: line.Description, QuantityMicros: line.QuantityMicros,
			UnitAmount: line.UnitAmountMinor, Discount: line.DiscountMinor, TaxRateBps: line.TaxRateBps,
		})
	}
	return in, true
}

func pathUUID(w http.ResponseWriter, r *http.Request, name, noun string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", "We couldn't find that "+noun+".")
		return uuid.Nil, false
	}
	return id, true
}

func writeStored(w http.ResponseWriter, response billing.Response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.Status)
	_, _ = w.Write(response.Body)
}
