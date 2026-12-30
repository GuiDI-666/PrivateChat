package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

const secretEncPrefix = "enc:v1:"

// DeriveSecretKey derives a deterministic 32-byte AES-256 key from arbitrary secret material.
func DeriveSecretKey(material []byte) []byte {
	sum := sha256.Sum256(material)
	out := make([]byte, 32)
	copy(out, sum[:])
	return out
}

// EncryptSecret encrypts plaintext using AES-256-GCM and encodes it with an explicit version prefix.
func EncryptSecret(key32 []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key32) != 32 {
		return "", errors.New("invalid encryption key length")
	}
	block, err := aes.NewCipher(key32)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return secretEncPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// DecryptSecret decrypts an AES-256-GCM value produced by EncryptSecret.
func DecryptSecret(key32 []byte, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, secretEncPrefix) {
		// Legacy unencrypted fallback
		return stored, nil
	}
	if len(key32) != 32 {
		return "", errors.New("invalid decryption key length")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, secretEncPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key32)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) <= ns {
		return "", errors.New("corrupted ciphertext")
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// MaskAPIKey returns a safe, irreversible display mask for an API key (e.g. "sk-1...abcd").
func MaskAPIKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 8 {
		return "****"
	}
	return string(r[:4]) + "****" + string(r[len(r)-4:])
}
