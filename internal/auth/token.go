package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
)

type Identity struct {
	UserID uuid.UUID
	Email  string
}

type accessClaims struct {
	jwt.RegisteredClaims
	Email string `json:"email,omitempty"`
}

// Tokens issues development HMAC access tokens and verifies either those tokens
// or Supabase JWKS tokens, depending on mode. One process does not do both.
type Tokens struct {
	Mode      string
	Secret    []byte
	Issuer    string
	Audience  string
	AccessTTL time.Duration
	JWKSURL   string
	Client    *http.Client

	mu      sync.Mutex
	keys    map[string]any
	fetched time.Time
}

func (t *Tokens) Issue(userID uuid.UUID, email string) (string, time.Time, error) {
	if t.Mode != "hmac" {
		return "", time.Time{}, errors.New("access tokens are issued only in hmac mode")
	}
	now := time.Now().UTC()
	expires := now.Add(t.AccessTTL)
	jti, err := id.New()
	if err != nil {
		return "", time.Time{}, err
	}
	claims := accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    t.Issuer,
			Audience:  jwt.ClaimStrings{t.Audience},
			ExpiresAt: jwt.NewNumericDate(expires),
			IssuedAt:  jwt.NewNumericDate(now),
			ID:        jti.String(),
		},
		Email: email,
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.Secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, expires, nil
}

func (t *Tokens) Verify(ctx context.Context, raw string) (Identity, error) {
	claims := &accessClaims{}
	methods := []string{"HS256"}
	if t.Mode == "supabase" {
		methods = []string{"RS256", "ES256"}
	}
	parser := jwt.NewParser(
		jwt.WithValidMethods(methods),
		jwt.WithIssuer(t.Issuer),
		jwt.WithAudience(t.Audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second),
	)
	token, err := parser.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		if t.Mode == "hmac" {
			if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, errors.New("unexpected signing method")
			}
			return t.Secret, nil
		}
		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("missing key id")
		}
		return t.lookupKey(ctx, kid)
	})
	if err != nil || !token.Valid {
		return Identity{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return Identity{}, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	if t.Mode == "supabase" && claims.Email == "" {
		return Identity{}, apperr.New(http.StatusUnauthorized, "email_required", "The access token does not include an email address.")
	}
	return Identity{UserID: userID, Email: claims.Email}, nil
}

func (t *Tokens) lookupKey(ctx context.Context, kid string) (any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if key, ok := t.keys[kid]; ok && time.Since(t.fetched) < 10*time.Minute {
		return key, nil
	}
	if err := t.fetch(ctx); err != nil {
		return nil, err
	}
	key, ok := t.keys[kid]
	if !ok {
		return nil, fmt.Errorf("unknown signing key")
	}
	return key, nil
}

func (t *Tokens) fetch(ctx context.Context) error {
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.JWKSURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jwks status %d", resp.StatusCode)
	}
	var set jwkSet
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&set); err != nil {
		return err
	}
	keys := make(map[string]any, len(set.Keys))
	for _, key := range set.Keys {
		pub, err := key.public()
		if err != nil || key.Kid == "" {
			continue
		}
		keys[key.Kid] = pub
	}
	if len(keys) == 0 {
		return errors.New("jwks contained no usable keys")
	}
	t.keys = keys
	t.fetched = time.Now()
	return nil
}

type jwkSet struct {
	Keys []jwk `json:"keys"`
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (k jwk) public() (any, error) {
	switch k.Kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, err
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return nil, err
		}
		e := 0
		for _, b := range eBytes {
			e = e<<8 + int(b)
		}
		if e == 0 {
			return nil, errors.New("invalid rsa exponent")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, nil
	case "EC":
		if k.Crv != "P-256" {
			return nil, errors.New("unsupported curve")
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, err
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, err
		}
		return &ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(xBytes),
			Y:     new(big.Int).SetBytes(yBytes),
		}, nil
	default:
		return nil, errors.New("unsupported key type")
	}
}
