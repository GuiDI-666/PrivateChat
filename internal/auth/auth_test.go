package auth

import (
	"regexp"
	"testing"
)

func TestPasswordHashAndCheck(t *testing.T) {
	hash, err := HashPassword("s3cr3t-pass!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !CheckPassword(hash, "s3cr3t-pass!") {
		t.Fatal("expected CheckPassword to succeed")
	}
	if CheckPassword(hash, "wrong-pass") {
		t.Fatal("expected CheckPassword to fail for wrong password")
	}
	// DummyCheckPassword must not panic
	DummyCheckPassword("any")
}

func TestTokensCodesAndRecoveryKeys(t *testing.T) {
	t1, err := GenerateToken(24)
	if err != nil || len(t1) < 24 {
		t.Fatalf("GenerateToken unexpected: len=%d err=%v", len(t1), err)
	}
	t2, _ := GenerateToken(24)
	if t1 == t2 {
		t.Fatal("expected distinct random tokens")
	}
	h1 := HashToken(t1)
	if len(h1) != 64 || h1 != HashToken(t1) || h1 == HashToken(t2) {
		t.Fatalf("unexpected token hash: %s", h1)
	}

	rk := GenerateRecoveryKey()
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(rk) {
		t.Fatalf("invalid recovery key format: %s", rk)
	}
	if norm := NormalizeRecoveryKey(" " + rk + " "); len(norm) != 16 {
		t.Fatalf("unexpected normalized recovery key: %s", norm)
	}

	no := GenerateNumericNo(7)
	if !regexp.MustCompile(`^[1-9][0-9]{6}$`).MatchString(no) {
		t.Fatalf("invalid numeric no: %s", no)
	}
	rid := RandomID("f_")
	if len(rid) != 26 || rid[:2] != "f_" {
		t.Fatalf("unexpected random id: %s", rid)
	}
}
