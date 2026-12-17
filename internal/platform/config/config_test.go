package config

import (
	"strings"
	"testing"
	"time"
)

func validHMAC() Config {
	return Config{
		AppEnv:          "development",
		HTTPAddr:        ":8080",
		DatabaseURL:     "postgres://recon_app:secret@localhost:5432/recon?sslmode=disable",
		AuthMode:        ModeHMAC,
		HMACSecret:      strings.Repeat("k", 32),
		JWTIssuer:       "http://localhost:8080",
		JWTAudience:     "recon-local",
		CORSOrigin:      "http://localhost:5173",
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: time.Hour,
	}
}

func TestHMACRejectedInProduction(t *testing.T) {
	cfg := validHMAC()
	cfg.AppEnv = "production"
	cfg.DatabaseURL = "postgres://recon_app:secret@db:5432/recon?sslmode=require"
	if err := cfg.ValidateAPI(); err == nil {
		t.Fatal("production accepted AUTH_MODE=hmac")
	}
}

func TestShortHMACSecretRejected(t *testing.T) {
	cfg := validHMAC()
	cfg.HMACSecret = "too-short"
	if err := cfg.ValidateAPI(); err == nil {
		t.Fatal("short HMAC secret accepted")
	}
}

func TestProductionRejectsDisabledTLS(t *testing.T) {
	cfg := validHMAC()
	cfg.AppEnv = "production"
	cfg.AuthMode = ModeSupabase
	cfg.JWKSURL = "https://example.supabase.co/auth/v1/.well-known/jwks.json"
	cfg.JWTIssuer = "https://example.supabase.co/auth/v1"
	cfg.JWTAudience = "authenticated"
	if err := cfg.ValidateAPI(); err == nil {
		t.Fatal("production accepted sslmode=disable")
	}
}

func TestDevelopmentHMACAccepted(t *testing.T) {
	if err := validHMAC().ValidateAPI(); err != nil {
		t.Fatal(err)
	}
}

func TestSupabaseRequiresJWKS(t *testing.T) {
	cfg := validHMAC()
	cfg.AuthMode = ModeSupabase
	cfg.JWKSURL = ""
	if err := cfg.ValidateAPI(); err == nil {
		t.Fatal("supabase mode accepted an empty JWKS URL")
	}
}

func TestMigrateRejectsDisabledTLSInProduction(t *testing.T) {
	cfg := Config{
		AppEnv:             "production",
		MigrateDatabaseURL: "postgres://recon:secret@db:5432/recon?sslmode=disable",
		MigrationsDir:      "migrations",
	}
	if err := cfg.ValidateMigrate(); err == nil {
		t.Fatal("production migrate accepted sslmode=disable")
	}
}
