// Package config loads process configuration and refuses unsafe combinations.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	ModeHMAC     = "hmac"
	ModeSupabase = "supabase"
)

type Config struct {
	AppEnv             string
	HTTPAddr           string
	DatabaseURL        string
	MigrateDatabaseURL string
	WorkerDatabaseURL  string
	MigrationsDir      string
	AppDBPassword      string
	WorkerDBPassword   string
	AuthMode           string
	HMACSecret         string
	JWTIssuer          string
	JWTAudience        string
	JWKSURL            string
	AccessTokenTTL     time.Duration
	RefreshTokenTTL    time.Duration
	CORSOrigin         string
	ShutdownTimeout    time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		AppEnv:             strings.TrimSpace(os.Getenv("APP_ENV")),
		HTTPAddr:           envDefault("HTTP_ADDR", ":8080"),
		DatabaseURL:        strings.TrimSpace(os.Getenv("DATABASE_URL")),
		MigrateDatabaseURL: strings.TrimSpace(os.Getenv("DATABASE_MIGRATE_URL")),
		WorkerDatabaseURL:  strings.TrimSpace(os.Getenv("WORKER_DATABASE_URL")),
		MigrationsDir:      envDefault("MIGRATIONS_DIR", "migrations"),
		AppDBPassword:      os.Getenv("RECON_APP_PASSWORD"),
		WorkerDBPassword:   os.Getenv("RECON_WORKER_PASSWORD"),
		AuthMode:           strings.TrimSpace(os.Getenv("AUTH_MODE")),
		HMACSecret:         os.Getenv("HMAC_SECRET"),
		JWTIssuer:          strings.TrimSpace(os.Getenv("JWT_ISSUER")),
		JWTAudience:        strings.TrimSpace(os.Getenv("JWT_AUDIENCE")),
		JWKSURL:            strings.TrimSpace(os.Getenv("SUPABASE_JWKS_URL")),
		CORSOrigin:         envDefault("CORS_ORIGIN", "http://localhost:5173"),
	}
	var err error
	if cfg.AccessTokenTTL, err = durationEnv("ACCESS_TOKEN_TTL", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.RefreshTokenTTL, err = durationEnv("REFRESH_TOKEN_TTL", 14*24*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationEnv("SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) ValidateAPI() error {
	if err := c.validateEnv(); err != nil {
		return err
	}
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	if err := c.rejectUnsafeDatabaseURL(c.DatabaseURL); err != nil {
		return err
	}
	if c.HTTPAddr == "" {
		return fmt.Errorf("HTTP_ADDR is required")
	}
	if c.CORSOrigin == "" {
		return fmt.Errorf("CORS_ORIGIN is required")
	}
	if c.AccessTokenTTL < time.Minute || c.AccessTokenTTL > time.Hour {
		return fmt.Errorf("ACCESS_TOKEN_TTL must be between 1 minute and 1 hour")
	}
	return c.validateAuth()
}

func (c Config) ValidateWorker() error {
	if err := c.validateEnv(); err != nil {
		return err
	}
	if c.WorkerDatabaseURL == "" {
		return fmt.Errorf("WORKER_DATABASE_URL is required")
	}
	return c.rejectUnsafeDatabaseURL(c.WorkerDatabaseURL)
}

func (c Config) ValidateMigrate() error {
	if c.MigrateDatabaseURL == "" {
		return fmt.Errorf("DATABASE_MIGRATE_URL is required")
	}
	if c.MigrationsDir == "" {
		return fmt.Errorf("MIGRATIONS_DIR is required")
	}
	if (c.AppDBPassword == "") != (c.WorkerDBPassword == "") {
		return fmt.Errorf("RECON_APP_PASSWORD and RECON_WORKER_PASSWORD must both be set, or both be empty")
	}
	return c.rejectUnsafeDatabaseURL(c.MigrateDatabaseURL)
}

func (c Config) validateEnv() error {
	switch c.AppEnv {
	case "development", "test", "production":
	default:
		return fmt.Errorf("APP_ENV must be development, test, or production")
	}
	return nil
}

func (c Config) validateAuth() error {
	switch c.AuthMode {
	case ModeHMAC:
		if c.AppEnv == "production" {
			return fmt.Errorf("AUTH_MODE=hmac cannot be used when APP_ENV=production")
		}
		if len(c.HMACSecret) < 32 {
			return fmt.Errorf("HMAC_SECRET must be at least 32 bytes")
		}
		if c.JWTIssuer == "" || c.JWTAudience == "" {
			return fmt.Errorf("JWT_ISSUER and JWT_AUDIENCE are required")
		}
	case ModeSupabase:
		if c.JWKSURL == "" || c.JWTIssuer == "" || c.JWTAudience == "" {
			return fmt.Errorf("SUPABASE_JWKS_URL, JWT_ISSUER, and JWT_AUDIENCE are required when AUTH_MODE=supabase")
		}
		if !strings.HasPrefix(c.JWKSURL, "https://") && c.AppEnv == "production" {
			return fmt.Errorf("SUPABASE_JWKS_URL must use https in production")
		}
	default:
		return fmt.Errorf("AUTH_MODE must be hmac or supabase")
	}
	return nil
}

func (c Config) rejectUnsafeDatabaseURL(raw string) error {
	if c.AppEnv == "production" && strings.Contains(raw, "sslmode=disable") {
		return fmt.Errorf("database URL must not disable TLS when APP_ENV=production")
	}
	return nil
}

func envDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}
