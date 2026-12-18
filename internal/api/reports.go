package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/observability"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/httpx"
	"github.com/srujanaelicherla/recon/internal/reports"
)

func (s *Server) createDemo(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	if s.Demo == nil {
		httpx.Error(w, r, http.StatusServiceUnavailable, "not_ready", "Demonstration books are unavailable.")
		return
	}
	ws, err := s.Demo.Create(r.Context(), user.ID, httpx.RequestID(r.Context()))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, ws)
}

func (s *Server) reconciliationReport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	lines, err := s.Reports.Lines(r.Context(), user.ID, ws.ID, ws.BaseCurrency)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"currency": ws.BaseCurrency, "data_origin": ws.DataOrigin, "lines": lines})
}

func (s *Server) exportReport(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	started := time.Now()
	defer observability.Span(s.Log, "report.export", started, "workspace_id", ws.ID.String())
	var body struct {
		Format string `json:"format"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	format := strings.ToLower(strings.TrimSpace(body.Format))
	lines, err := s.Reports.Lines(r.Context(), user.ID, ws.ID, ws.BaseCurrency)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	table := reports.Table(lines)
	var payload []byte
	var contentType, filename string
	switch format {
	case "csv":
		payload, err = reports.CSV(table)
		contentType = "text/csv; charset=utf-8"
		filename = "reconciliation.csv"
	case "xlsx":
		payload, err = reports.XLSX(table)
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		filename = "reconciliation.xlsx"
	default:
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_format", "Choose csv or xlsx.")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (s *Server) deleteWorkspaceData(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.Auth.ConfirmPassword(r.Context(), user, body.Password); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.Workspaces.DeleteFinancialData(r.Context(), user.ID, ws.ID, httpx.RequestID(r.Context())); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func reportDates(r *http.Request) (*time.Time, *time.Time, error) {
	from, err := parseReportDate(r.URL.Query().Get("from"))
	if err != nil {
		return nil, nil, err
	}
	to, err := parseReportDate(r.URL.Query().Get("to"))
	if err != nil {
		return nil, nil, err
	}
	if from != nil && to != nil && from.After(*to) {
		return nil, nil, apperr.New(http.StatusUnprocessableEntity, "invalid_range", "The start date must be on or before the end date.")
	}
	return from, to, nil
}

func parseReportDate(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, apperr.New(http.StatusUnprocessableEntity, "invalid_range", "Use dates as YYYY-MM-DD.")
	}
	return &parsed, nil
}
