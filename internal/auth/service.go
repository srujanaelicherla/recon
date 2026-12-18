package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID                uuid.UUID  `json:"id"`
	Email             string     `json:"email"`
	DisplayName       string     `json:"display_name"`
	ActiveWorkspaceID *uuid.UUID `json:"active_workspace_id"`
}

type Session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
	User         User   `json:"user"`
}

type Service struct {
	Pool       *pgxpool.Pool
	Tokens     *Tokens
	BcryptCost int
	RefreshTTL time.Duration
}

func (s *Service) Register(ctx context.Context, email, password, displayName string) (Session, error) {
	if s.Tokens.Mode != "hmac" {
		return Session{}, apperr.New(http.StatusForbidden, "use_supabase_auth", "Create the account with Supabase Auth. This API does not store passwords in supabase mode.")
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return Session{}, err
	}
	displayName, err = NormalizeDisplayName(displayName)
	if err != nil {
		return Session{}, err
	}
	if err := ValidatePassword(password, email); err != nil {
		return Session{}, err
	}
	hash, err := HashPassword(password, s.BcryptCost)
	if err != nil {
		return Session{}, err
	}
	userID, err := id.New()
	if err != nil {
		return Session{}, err
	}
	_, err = s.Pool.Exec(ctx, `SELECT auth_insert_user($1, $2, $3, $4)`, userID, email, displayName, hash)
	if db.IsUnique(err) {
		return Session{}, apperr.New(http.StatusConflict, "email_taken", "An account with that email already exists.")
	}
	if err != nil {
		return Session{}, err
	}
	return s.startSession(ctx, User{ID: userID, Email: email, DisplayName: displayName})
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	if s.Tokens.Mode != "hmac" {
		return Session{}, apperr.New(http.StatusForbidden, "use_supabase_auth", "Sign in with Supabase Auth. This API does not check passwords in supabase mode.")
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return Session{}, err
	}
	user, hash, ok, err := s.userByEmail(ctx, email)
	if err != nil {
		return Session{}, err
	}
	if !ok || hash == "" {
		_ = CheckPassword(dummyHash(), password)
		return Session{}, apperr.New(http.StatusUnauthorized, "invalid_credentials", "The email or password is incorrect.")
	}
	if !CheckPassword(hash, password) {
		return Session{}, apperr.New(http.StatusUnauthorized, "invalid_credentials", "The email or password is incorrect.")
	}
	current, err := s.Current(ctx, user.ID)
	if err != nil {
		return Session{}, err
	}
	return s.startSession(ctx, current)
}

func (s *Service) ConfirmPassword(ctx context.Context, user User, password string) error {
	if s.Tokens.Mode != "hmac" {
		return apperr.New(http.StatusForbidden, "use_supabase_auth", "Confirm this action with Supabase. This API does not check passwords in supabase mode.")
	}
	_, hash, ok, err := s.userByEmail(ctx, user.Email)
	if err != nil {
		return err
	}
	if !ok || hash == "" || !CheckPassword(hash, password) {
		return apperr.New(http.StatusUnauthorized, "invalid_credentials", "The password is incorrect.")
	}
	return nil
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	if s.Tokens.Mode != "hmac" {
		return Session{}, apperr.New(http.StatusForbidden, "use_supabase_auth", "Refresh the Supabase session. This API does not issue refresh tokens in supabase mode.")
	}
	sum, err := hashRefreshToken(refreshToken)
	if err != nil {
		return Session{}, err
	}
	var sessionID, userID uuid.UUID
	var expires time.Time
	var revoked *time.Time
	err = s.Pool.QueryRow(ctx, `SELECT id, user_id, expires_at, revoked_at FROM auth_session_by_hash($1)`, sum).
		Scan(&sessionID, &userID, &expires, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	if err != nil {
		return Session{}, err
	}
	if revoked != nil || time.Now().After(expires) {
		return Session{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	user, err := s.Current(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	var created Session
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, sessionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		}
		created, err = s.insertSession(ctx, tx, user)
		return err
	})
	return created, err
}

func (s *Service) Logout(ctx context.Context, userID uuid.UUID) error {
	return db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID)
		return err
	})
}

func (s *Service) ChangePassword(ctx context.Context, user User, current, next string) (Session, error) {
	if s.Tokens.Mode != "hmac" {
		return Session{}, apperr.New(http.StatusForbidden, "use_supabase_auth", "Change the password in Supabase Auth.")
	}
	if err := ValidatePassword(next, user.Email); err != nil {
		return Session{}, err
	}
	_, hash, ok, err := s.userByEmail(ctx, user.Email)
	if err != nil {
		return Session{}, err
	}
	if !ok || !CheckPassword(hash, current) {
		return Session{}, apperr.New(http.StatusUnauthorized, "invalid_credentials", "The current password is incorrect.")
	}
	nextHash, err := HashPassword(next, s.BcryptCost)
	if err != nil {
		return Session{}, err
	}
	if _, err := s.Pool.Exec(ctx, `SELECT auth_update_password($1, $2)`, user.ID, nextHash); err != nil {
		return Session{}, err
	}
	if err := s.Logout(ctx, user.ID); err != nil {
		return Session{}, err
	}
	return s.startSession(ctx, user)
}

func (s *Service) Current(ctx context.Context, userID uuid.UUID) (User, error) {
	var user User
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, email, display_name, active_workspace_id
			FROM users WHERE id = $1`, userID).Scan(&user.ID, &user.Email, &user.DisplayName, &user.ActiveWorkspaceID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	return user, err
}

func (s *Service) UpdateDisplayName(ctx context.Context, userID uuid.UUID, displayName string) (User, error) {
	displayName, err := NormalizeDisplayName(displayName)
	if err != nil {
		return User{}, err
	}
	err = db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET display_name = $1 WHERE id = $2`, displayName, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		}
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return s.Current(ctx, userID)
}

func (s *Service) SetActiveWorkspace(ctx context.Context, userID, workspaceID uuid.UUID) (User, error) {
	err := db.WithUser(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET active_workspace_id = $1 WHERE id = $2`, workspaceID, userID)
		if db.IsRLS(err) || db.IsForeignKey(err) {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that workspace.")
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.New(http.StatusNotFound, "not_found", "We couldn't find that workspace.")
		}
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return s.Current(ctx, userID)
}

func (s *Service) EnsureExternalUser(ctx context.Context, ident Identity) (User, error) {
	user, err := s.Current(ctx, ident.UserID)
	if err == nil {
		return user, nil
	}
	var appErr *apperr.Error
	if !errors.As(err, &appErr) || appErr.Code != "unauthenticated" {
		return User{}, err
	}
	email, err := NormalizeEmail(ident.Email)
	if err != nil {
		return User{}, apperr.New(http.StatusUnauthorized, "email_required", "The access token does not include a usable email address.")
	}
	display := strings.Split(email, "@")[0]
	if display == "" {
		display = "Account"
	}
	_, err = s.Pool.Exec(ctx, `SELECT auth_insert_user($1, $2, $3, NULL)`, ident.UserID, email, display)
	if err != nil && !db.IsUnique(err) {
		return User{}, err
	}
	return s.Current(ctx, ident.UserID)
}

func (s *Service) startSession(ctx context.Context, user User) (Session, error) {
	var session Session
	err := db.WithUser(ctx, s.Pool, user.ID, func(tx pgx.Tx) error {
		var err error
		session, err = s.insertSession(ctx, tx, user)
		return err
	})
	return session, err
}

func (s *Service) insertSession(ctx context.Context, tx pgx.Tx, user User) (Session, error) {
	refresh, sum, err := newRefreshToken()
	if err != nil {
		return Session{}, err
	}
	sessionID, err := id.New()
	if err != nil {
		return Session{}, err
	}
	expires := time.Now().UTC().Add(s.RefreshTTL)
	_, err = tx.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)`, sessionID, user.ID, sum, expires)
	if err != nil {
		return Session{}, err
	}
	access, accessExp, err := s.Tokens.Issue(user.ID, user.Email)
	if err != nil {
		return Session{}, err
	}
	return Session{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    int(time.Until(accessExp).Seconds()),
		TokenType:    "Bearer",
		User:         user,
	}, nil
}

func (s *Service) userByEmail(ctx context.Context, email string) (User, string, bool, error) {
	var user User
	var hash *string
	err := s.Pool.QueryRow(ctx, `SELECT id, email, display_name, password_hash FROM auth_user_by_email($1)`, email).
		Scan(&user.ID, &user.Email, &user.DisplayName, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, "", false, nil
	}
	if err != nil {
		return User{}, "", false, err
	}
	if hash != nil {
		return user, *hash, true, nil
	}
	return user, "", true, nil
}

var (
	dummyOnce sync.Once
	dummy     string
)

func dummyHash() string {
	dummyOnce.Do(func() {
		hash, err := bcrypt.GenerateFromPassword([]byte("recon-dummy-password"), bcrypt.MinCost)
		if err != nil {
			panic(err)
		}
		dummy = string(hash)
	})
	return dummy
}
