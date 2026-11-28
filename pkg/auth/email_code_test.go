package auth

import (
	"regexp"
	"testing"
	"time"
)

func TestEmailCode(t *testing.T) {
	code, err := NewEmailCode()
	if err != nil || !regexp.MustCompile(`^\d{6}$`).MatchString(code) {
		t.Fatalf("code = %q, %v", code, err)
	}
	hash := HashEmailCode("ana@example.com", "sign_up", code)
	if !EmailCodeMatches("ana@example.com", "sign_up", code, hash) {
		t.Fatal("the code does not match its hash")
	}
	if EmailCodeMatches("ana@example.com", "password_reset", code, hash) || EmailCodeMatches("bob@example.com", "sign_up", code, hash) {
		t.Fatal("a code matched for another purpose or address")
	}
}

func TestEmailToken(t *testing.T) {
	token, _, err := GenerateEmailToken("ana@example.com", "sign_up", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if email, err := ValidateEmailToken(token, "sign_up"); err != nil || email != "ana@example.com" {
		t.Fatalf("email = %q, %v", email, err)
	}
	if _, err := ValidateEmailToken(token, "password_reset"); err == nil {
		t.Fatal("a sign-up token was accepted for a password reset")
	}
	if _, err := ValidateToken(token); err == nil {
		t.Fatal("an email token was accepted as an access token")
	}
	if _, err := ValidateSignupToken(token); err == nil {
		t.Fatal("an email token was accepted as a signup token")
	}
}
