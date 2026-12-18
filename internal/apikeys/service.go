package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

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

type Key struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	RevokedAt *time.Time `json:"revoked_at"`
	CreatedAt time.Time  `json:"created_at"`
	Token     string     `json:"token,omitempty"`
	Workspace uuid.UUID  `json:"-"`
	UserID    uuid.UUID  `json:"-"`
}

func (s *Service) Create(ctx context.Context, userID, workspaceID uuid.UUID, name string) (Key, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return Key{}, apperr.New(http.StatusUnprocessableEntity, "invalid_name", "Name the key in 1 to 80 characters.")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return Key{}, err
	}
	token := "recon_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	keyID, err := id.New()
	if err != nil {
		return Key{}, err
	}
	prefix := token[:12]
	var created Key
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO api_keys (id, workspace_id, user_id, name, key_prefix, key_hash)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id, name, key_prefix, revoked_at, created_at`,
			keyID, workspaceID, userID, name, prefix, sum[:]).Scan(&created.ID, &created.Name, &created.Prefix, &created.RevokedAt, &created.CreatedAt)
	})
	created.Token = token
	return created, err
}

func (s *Service) List(ctx context.Context, userID, workspaceID uuid.UUID) ([]Key, error) {
	var keys []Key
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, name, key_prefix, revoked_at, created_at
			FROM api_keys WHERE workspace_id = $1 ORDER BY created_at`, workspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key Key
			if err := rows.Scan(&key.ID, &key.Name, &key.Prefix, &key.RevokedAt, &key.CreatedAt); err != nil {
				return err
			}
			keys = append(keys, key)
		}
		return rows.Err()
	})
	if keys == nil {
		keys = []Key{}
	}
	return keys, err
}

func (s *Service) Revoke(ctx context.Context, userID, workspaceID, keyID uuid.UUID) error {
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE api_keys SET revoked_at = now()
			WHERE id = $1 AND workspace_id = $2 AND revoked_at IS NULL`, keyID, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that key.")
		}
		return nil
	})
}

func (s *Service) Lookup(ctx context.Context, token string) (Key, error) {
	if !strings.HasPrefix(token, "recon_") || len(token) < 20 {
		return Key{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	sum := sha256.Sum256([]byte(token))
	var key Key
	err := s.Pool.QueryRow(ctx, `SELECT key_id, workspace_id, user_id FROM api_key_lookup($1)`, sum[:]).Scan(&key.ID, &key.Workspace, &key.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Key{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	return key, err
}
