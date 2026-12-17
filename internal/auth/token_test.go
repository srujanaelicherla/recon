package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestHMACRejectsExpiredWrongAudienceAndBadSignature(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	tokens := &Tokens{
		Mode:      "hmac",
		Secret:    secret,
		Issuer:    "http://issuer.test",
		Audience:  "recon-test",
		AccessTTL: time.Minute,
	}
	userID := uuid.Must(uuid.NewV7())
	raw, _, err := tokens.Issue(userID, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	ident, err := tokens.Verify(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if ident.UserID != userID || ident.Email != "ada@example.com" {
		t.Fatalf("identity = %+v", ident)
	}

	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    tokens.Issuer,
			Audience:  jwt.ClaimStrings{tokens.Audience},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
		},
		Email: "ada@example.com",
	})
	expiredRaw, err := expired.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Verify(context.Background(), expiredRaw); err == nil {
		t.Fatal("expired token was accepted")
	}

	wrongAud := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    tokens.Issuer,
			Audience:  jwt.ClaimStrings{"other"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
	})
	wrongRaw, err := wrongAud.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Verify(context.Background(), wrongRaw); err == nil {
		t.Fatal("wrong audience was accepted")
	}

	other := &Tokens{Mode: "hmac", Secret: []byte("zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"), Issuer: tokens.Issuer, Audience: tokens.Audience, AccessTTL: time.Minute}
	foreign, _, err := other.Issue(userID, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Verify(context.Background(), foreign); err == nil {
		t.Fatal("token signed with another secret was accepted")
	}

	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"`+userID.String()+`","iss":"http://issuer.test","aud":["recon-test"],"exp":4102444800}`)) + "."
	if _, err := tokens.Verify(context.Background(), none); err == nil {
		t.Fatal("unsigned token was accepted")
	}
}

func TestSupabaseJWKSValidatesES256(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwk := map[string]string{
		"kty": "EC",
		"crv": "P-256",
		"kid": "test-key",
		"alg": "ES256",
		"use": "sig",
		"x":   base64.RawURLEncoding.EncodeToString(key.X.FillBytes(make([]byte, 32))),
		"y":   base64.RawURLEncoding.EncodeToString(key.Y.FillBytes(make([]byte, 32))),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{jwk}})
	}))
	defer srv.Close()

	tokens := &Tokens{
		Mode:     "supabase",
		Issuer:   "https://example.supabase.co/auth/v1",
		Audience: "authenticated",
		JWKSURL:  srv.URL,
		Client:   srv.Client(),
	}
	userID := uuid.Must(uuid.NewV7())
	claims := accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    tokens.Issuer,
			Audience:  jwt.ClaimStrings{tokens.Audience},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
		Email: "ada@example.com",
	}
	signed := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	signed.Header["kid"] = "test-key"
	raw, err := signed.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	ident, err := tokens.Verify(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if ident.UserID != userID || ident.Email != "ada@example.com" {
		t.Fatalf("identity = %+v", ident)
	}

	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	expired := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	expired.Header["kid"] = "test-key"
	expiredRaw, err := expired.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Verify(context.Background(), expiredRaw); err == nil {
		t.Fatal("expired supabase token was accepted")
	}

	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(time.Minute))
	claims.Audience = jwt.ClaimStrings{"not-the-api"}
	wrong := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	wrong.Header["kid"] = "test-key"
	wrongRaw, err := wrong.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Verify(context.Background(), wrongRaw); err == nil {
		t.Fatal("wrong supabase audience was accepted")
	}
}
