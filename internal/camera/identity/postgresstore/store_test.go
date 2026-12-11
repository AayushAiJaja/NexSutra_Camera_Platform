package postgresstore

import (
	"crypto/aes"
	"crypto/cipher"
	"strings"
	"testing"
)

func TestProtectedSessionFieldsAreAuthenticatedCiphertext(t *testing.T) {
	block, err := aes.NewCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{aead: aead}
	for _, value := range []string{"csrf-sensitive-value", "oidc-id-token-sensitive-value"} {
		sealed, err := store.seal([]byte(value))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(sealed), value) {
			t.Fatal("plaintext BFF secret appeared in persisted ciphertext")
		}
		opened, err := store.open(sealed)
		if err != nil || string(opened) != value {
			t.Fatalf("encrypted BFF value did not round-trip: %v", err)
		}
		sealed[len(sealed)-1] ^= 0x01
		if _, err := store.open(sealed); err == nil {
			t.Fatal("tampered session ciphertext was accepted")
		}
	}
}
