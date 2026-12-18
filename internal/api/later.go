package api

import (
	"net/http"

	"github.com/srujanaelicherla/recon/internal/assistant"
	"github.com/srujanaelicherla/recon/internal/platform/httpx"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

func (s *Server) askAssistant(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	var body struct {
		Question string `json:"question"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	overview, err := s.Allocate.Overview(r.Context(), user.ID, ws.ID, ws.BaseCurrency, nil, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, assistant.Answer(body.Question, ws.BaseCurrency, overview.OutstandingMinor, overview.UnallocatedMinor))
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	if ws.Role != workspaces.RoleOwner {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", "Only an owner can create an API key.")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	key, err := s.Keys.Create(r.Context(), user.ID, ws.ID, body.Name)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, key)
}

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	keys, err := s.Keys.List(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, keys)
}

func (s *Server) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	if ws.Role != workspaces.RoleOwner {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", "Only an owner can revoke an API key.")
		return
	}
	keyID, ok := pathUUID(w, r, "keyID", "key")
	if !ok {
		return
	}
	if err := s.Keys.Revoke(r.Context(), user.ID, ws.ID, keyID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) saveWebhook(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	if ws.Role != workspaces.RoleOwner && ws.Role != workspaces.RoleAdministrator {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", "Only an owner or administrator can save a webhook.")
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.Notify.SaveWebhook(r.Context(), user.ID, ws.ID, body.URL); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "stored"})
}

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.workspace(w, r)
	if !ok {
		return
	}
	notices, err := s.Notify.List(r.Context(), user.ID, ws.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeList(w, notices)
}

func (s *Server) remindInvoice(w http.ResponseWriter, r *http.Request) {
	user, ws, ok := s.books(w, r)
	if !ok {
		return
	}
	invoiceID, ok := pathUUID(w, r, "invoiceID", "invoice")
	if !ok {
		return
	}
	notice, err := s.Notify.Remind(r.Context(), user.ID, ws.ID, invoiceID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, notice)
}
