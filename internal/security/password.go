package security

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var sensitiveQueryParamPattern = regexp.MustCompile(`(?i)((?:[?&]|^)(?:apikey|api_key|passkey|token|access_token|auth_token|password|passwd|secret|key)=)([^&\s"']+)`)

// ScrubSensitiveQueryParams masks credential query parameters in URLs and network error strings.
func ScrubSensitiveQueryParams(raw string) string {
	if raw == "" {
		return ""
	}
	return sensitiveQueryParamPattern.ReplaceAllString(raw, "${1}***")
}

const (
	pbkdf2Iterations = 120000
	pbkdf2KeyLen     = 32
	saltLen          = 16
)

// HashPassword derives a salted PBKDF2-HMAC-SHA256 password hash formatted as "pbkdf2$sha256$iter$salt$dk".
func HashPassword(password string) (string, error) {
	if len(password) < 6 {
		return "", errors.New("password must be at least 6 characters")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2$sha256$%d$%s$%s",
		pbkdf2Iterations,
		hex.EncodeToString(salt),
		hex.EncodeToString(dk),
	), nil
}

// VerifyPassword checks plaintext password against a stored PBKDF2 hash in constant time.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "pbkdf2" || parts[1] != "sha256" {
		return false
	}
	var iter int
	if _, err := fmt.Sscanf(parts[2], "%d", &iter); err != nil || iter <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(parts[4])
	if err != nil {
		return false
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, iter, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(dk, expected) == 1
}

// GenerateAPIKey produces a prefixed 32-hex-char API key ("jm_<hex>").
func GenerateAPIKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "jm_" + hex.EncodeToString(b), nil
}

// GenerateSessionToken produces a random 256-bit token and its SHA-256 hex hash for storage.
func GenerateSessionToken() (rawToken string, tokenHash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	rawToken = "jms_" + hex.EncodeToString(b)
	tokenHash = HashToken(rawToken)
	return rawToken, tokenHash, nil
}

// HashToken hashes a raw bearer session token using SHA-256.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	return hex.EncodeToString(sum[:])
}

// GenerateID creates a short collision-resistant ID with prefix.
func GenerateID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b))
}
