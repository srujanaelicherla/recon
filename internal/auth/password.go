package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"golang.org/x/crypto/bcrypt"
)

const maxPasswordBytes = 72

func ValidatePassword(password, email string) error {
	if utf8.RuneCountInString(password) < 10 {
		return apperr.New(http.StatusUnprocessableEntity, "weak_password", "Use a password of at least 10 characters.")
	}
	if len(password) > maxPasswordBytes {
		return apperr.New(http.StatusUnprocessableEntity, "weak_password", "Use a password of at most 72 bytes.")
	}
	if strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(email)) {
		return apperr.New(http.StatusUnprocessableEntity, "weak_password", "The password cannot match the email address.")
	}
	return nil
}

func HashPassword(password string, cost int) (string, error) {
	if cost == 0 {
		cost = 12
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func CheckPassword(hash, password string) bool {
	if hash == "" || len(password) > maxPasswordBytes {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func newRefreshToken() (string, []byte, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(buf)
	return base64.RawURLEncoding.EncodeToString(buf), sum[:], nil
}

func hashRefreshToken(token string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		return nil, apperr.New(http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) < 3 || len(email) > 254 || strings.Count(email, "@") != 1 {
		return "", apperr.New(http.StatusUnprocessableEntity, "invalid_email", "Enter a valid email address.")
	}
	local, domain, _ := strings.Cut(email, "@")
	if local == "" || !strings.Contains(domain, ".") || strings.ContainsAny(email, " \t\r\n") {
		return "", apperr.New(http.StatusUnprocessableEntity, "invalid_email", "Enter a valid email address.")
	}
	return email, nil
}

func NormalizeDisplayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n\t") {
		return "", apperr.New(http.StatusUnprocessableEntity, "invalid_display_name", "Enter a display name of 1 to 80 characters.")
	}
	return name, nil
}
