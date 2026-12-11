package ownership

import "testing"

func TestNewClaimSecretIsHighEntropyEncodedAndHashOnly(t *testing.T) {
	encoded, digest, err := NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	secret, err := ParseClaimSecret(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 32 {
		t.Fatalf("secret size = %d, want 32", len(secret))
	}
	calculated, err := HashClaimSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	if calculated != digest {
		t.Fatal("generated digest does not match generated secret")
	}
	otherEncoded, otherDigest, err := NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	if encoded == otherEncoded || digest == otherDigest {
		t.Fatal("independent claim secrets collided")
	}
	if digest == [32]byte(secret) {
		t.Fatal("claim secret digest equals the plaintext secret")
	}
}

func TestClaimSecretParsersRejectWrongLengthAndEncoding(t *testing.T) {
	if _, err := HashClaimSecret(make([]byte, 31)); err != ErrInvalidClaimSecret {
		t.Fatalf("HashClaimSecret error = %v, want invalid length", err)
	}
	if _, err := ParseClaimSecret("not a claim secret"); err != ErrInvalidEncodedSecret {
		t.Fatalf("ParseClaimSecret error = %v, want invalid encoding", err)
	}
}
