package auth

import (
	"strings"
	"testing"
)

func TestSecretBoxEncryptDecryptAndMask(t *testing.T) {
	key := DeriveSecretKey([]byte("unit-test-master-secret"))
	if len(key) != 32 {
		t.Fatalf("expected 32-byte key, got %d", len(key))
	}

	plain := "sk-proj-1234567890abcdef"
	c1, err := EncryptSecret(key, plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	c2, err := EncryptSecret(key, plain)
	if err != nil {
		t.Fatalf("encrypt2: %v", err)
	}
	if !strings.HasPrefix(c1, "enc:v1:") {
		t.Fatalf("expected enc:v1: prefix, got %q", c1)
	}
	if c1 == c2 {
		t.Fatalf("expected unique random nonce per encryption")
	}
	dec, err := DecryptSecret(key, c1)
	if err != nil || dec != plain {
		t.Fatalf("decrypt mismatch: got %q err=%v", dec, err)
	}

	// Wrong key must fail authentication tag
	otherKey := DeriveSecretKey([]byte("different-master-secret"))
	if _, err := DecryptSecret(otherKey, c1); err == nil {
		t.Fatalf("expected wrong key decryption to fail")
	}

	// Empty round-trip
	if enc, err := EncryptSecret(key, ""); err != nil || enc != "" {
		t.Fatalf("empty encrypt unexpected: %q err=%v", enc, err)
	}
	if dec, err := DecryptSecret(key, ""); err != nil || dec != "" {
		t.Fatalf("empty decrypt unexpected: %q err=%v", dec, err)
	}

	// Masking
	if got := MaskAPIKey(plain); got != "sk-p****cdef" {
		t.Fatalf("unexpected mask: %q", got)
	}
	if got := MaskAPIKey("short"); got != "****" {
		t.Fatalf("unexpected short mask: %q", got)
	}
	if got := MaskAPIKey(""); got != "" {
		t.Fatalf("unexpected empty mask: %q", got)
	}
}
