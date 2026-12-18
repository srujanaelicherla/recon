// Package demo creates an isolated workspace of synthetic books.
package demo

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/srujanaelicherla/recon/internal/billing"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

type Service struct {
	Workspaces *workspaces.Service
	Billing    *billing.Service
	Imports    *imports.Service
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, requestID string) (workspaces.Workspace, error) {
	ws, err := s.Workspaces.CreateDemo(ctx, userID, requestID)
	if err != nil {
		return workspaces.Workspace{}, err
	}
	customer, err := s.Billing.CreateCustomer(ctx, userID, ws.ID, requestID, billing.CustomerInput{
		DisplayName:      "Acme Consulting",
		Email:            "accounts@example.com",
		PaymentTermsDays: 14,
	})
	if err != nil {
		return workspaces.Workspace{}, err
	}
	invoice, err := s.Billing.CreateInvoice(ctx, userID, ws.ID, requestID, billing.InvoiceInput{
		CustomerID: customer.ID,
		IssueDate:  "2026-03-01",
		DueDate:    "2026-03-15",
		Lines: []billing.LineInput{{
			Description:    "Design session",
			QuantityMicros: 1_500_000,
			UnitAmount:     10_000,
			TaxRateBps:     1800,
		}},
	})
	if err != nil {
		return workspaces.Workspace{}, err
	}
	issued, err := s.Billing.Issue(ctx, userID, ws.ID, invoice.ID, requestID, "demo-issue-"+ws.ID.String())
	if err != nil {
		return workspaces.Workspace{}, err
	}
	var body struct {
		Number     string `json:"number"`
		TotalMinor int64  `json:"total_minor"`
	}
	if err := json.Unmarshal(issued.Body, &body); err != nil {
		return workspaces.Workspace{}, err
	}
	account, err := s.Imports.CreateAccount(ctx, userID, ws.ID, "Demonstration bank", "bank", "")
	if err != nil {
		return workspaces.Workspace{}, err
	}
	_, err = s.Imports.CreateTransaction(ctx, userID, ws.ID, account.ID, "demo-pay-"+ws.ID.String(), "2026-03-18", "UPI ACME CONSULTING "+body.Number, "UTR-DEMO-1", "credit", body.TotalMinor)
	return ws, err
}
