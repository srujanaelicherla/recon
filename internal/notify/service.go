// Package notify stores reminders and webhook deliveries.
// Reminders are not emailed. Webhook delivery runs only when the caller asks.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
)

type Service struct {
	Pool *pgxpool.Pool
}

type Notice struct {
	ID        uuid.UUID       `json:"id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	Status    string          `json:"status"`
	CreatedAt time.Time       `json:"created_at"`
}

func (s *Service) Remind(ctx context.Context, userID, workspaceID, invoiceID uuid.UUID) (Notice, error) {
	var number string
	var outstanding int64
	var currency string
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(number, ''), total_minor - allocated_minor - credited_minor, currency
			FROM invoices
			WHERE id = $1 AND workspace_id = $2 AND status = 'issued'`, invoiceID, workspaceID).Scan(&number, &outstanding, &currency)
		if err != nil {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that invoice.")
		}
		if outstanding < 1 {
			return apperr.New(http.StatusUnprocessableEntity, "nothing_due", "This invoice has nothing left to remind.")
		}
		return nil
	})
	if err != nil {
		return Notice{}, err
	}
	payload, _ := json.Marshal(map[string]any{
		"invoice_id": invoiceID, "number": number, "outstanding_minor": outstanding, "currency": currency,
	})
	return s.insert(ctx, userID, workspaceID, "reminder", payload, "stored")
}

func (s *Service) SaveWebhook(ctx context.Context, userID, workspaceID uuid.UUID, rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_url", "Enter an http or https URL.")
	}
	if !hostAllowed(parsed.Hostname()) {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_url", "That address is not allowed.")
	}
	webhookID, err := id.New()
	if err != nil {
		return err
	}
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO webhooks (id, workspace_id, url) VALUES ($1, $2, $3)
			ON CONFLICT (workspace_id) DO UPDATE SET url = EXCLUDED.url`, webhookID, workspaceID, parsed.String())
		return err
	})
}

func (s *Service) QueueWebhook(ctx context.Context, userID, workspaceID uuid.UUID, amount int64) error {
	var target string
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT url FROM webhooks WHERE workspace_id = $1`, workspaceID).Scan(&target)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || target == "" {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"event": "allocation.created", "amount_minor": amount})
	_, err = s.insert(ctx, userID, workspaceID, "webhook", payload, "stored")
	return err
}

func (s *Service) List(ctx context.Context, userID, workspaceID uuid.UUID) ([]Notice, error) {
	var notices []Notice
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, kind, payload, status, created_at
			FROM notification_outbox WHERE workspace_id = $1 ORDER BY created_at`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var notice Notice
			if err := rows.Scan(&notice.ID, &notice.Kind, &notice.Payload, &notice.Status, &notice.CreatedAt); err != nil {
				return err
			}
			notices = append(notices, notice)
		}
		return rows.Err()
	})
	if notices == nil {
		notices = []Notice{}
	}
	return notices, err
}

func (s *Service) DeliverStoredWebhooks(ctx context.Context, userID, workspaceID uuid.UUID) error {
	var target string
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT url FROM webhooks WHERE workspace_id = $1`, workspaceID).Scan(&target)
	})
	if err != nil {
		return err
	}
	if !hostAllowed(mustHost(target)) {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_url", "That address is not allowed.")
	}
	notices, err := s.List(ctx, userID, workspaceID)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	for _, notice := range notices {
		if notice.Kind != "webhook" || notice.Status != "stored" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(notice.Payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		status := "failed"
		if err == nil {
			res.Body.Close()
			if res.StatusCode >= 200 && res.StatusCode < 300 {
				status = "delivered"
			}
		}
		if err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE notification_outbox SET status = $1 WHERE id = $2 AND workspace_id = $3`, status, notice.ID, workspaceID)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) insert(ctx context.Context, userID, workspaceID uuid.UUID, kind string, payload []byte, status string) (Notice, error) {
	noticeID, err := id.New()
	if err != nil {
		return Notice{}, err
	}
	var notice Notice
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO notification_outbox (id, workspace_id, kind, payload, status)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, kind, payload, status, created_at`,
			noticeID, workspaceID, kind, payload, status).Scan(&notice.ID, &notice.Kind, &notice.Payload, &notice.Status, &notice.CreatedAt)
	})
	return notice, err
}

func hostAllowed(host string) bool {
	if host == "" {
		return false
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if ip.IsLoopback() {
			continue
		}
		if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return false
		}
	}
	return true
}

func mustHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
