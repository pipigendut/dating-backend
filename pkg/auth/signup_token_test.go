package auth

import (
	"testing"
	"time"
)

func TestSignupToken(t *testing.T) {
	id := SignupIdentity{Provider: "google", Subject: "g-1", Email: "ana@example.com", Name: "Ana"}
	token, _, err := GenerateSignupToken(id, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := ValidateSignupToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if *got != id {
		t.Fatalf("identity = %+v, want %+v", *got, id)
	}

	if _, err := ValidateToken(token); err == nil {
		t.Fatal("a signup token was accepted as an access token")
	}

	expired, _, _ := GenerateSignupToken(id, time.Now().Add(-SignupTokenTTL-time.Minute))
	if _, err := ValidateSignupToken(expired); err == nil {
		t.Fatal("an expired signup token was accepted")
	}
}
