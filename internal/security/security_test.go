package security

import (
	"strings"
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("jumai2026")
	if err != nil {
		t.Fatalf("unexpected error hashing password: %v", err)
	}
	if !VerifyPassword("jumai2026", hash) {
		t.Fatalf("expected password verification to succeed")
	}
	if VerifyPassword("wrongpass", hash) {
		t.Fatalf("expected wrong password to fail verification")
	}
}

func TestTOTPGenerateAndVerify(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("failed to generate TOTP secret: %v", err)
	}
	uri := BuildOTPAuthURI("Jumai", "admin@jumai.local", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}

	now := time.Unix(1765180800, 0)
	code, err := ComputeTOTPCode(secret, now)
	if err != nil {
		t.Fatalf("failed to compute TOTP code: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code)
	}
	if !VerifyTOTPCode(secret, code, now.Add(20*time.Second)) {
		t.Fatalf("expected valid TOTP code within skew window")
	}
	if VerifyTOTPCode(secret, "000000", now) && code != "000000" {
		t.Fatalf("expected invalid TOTP code to fail")
	}
}
