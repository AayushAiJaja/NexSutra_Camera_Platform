package identity

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAuthorizationURLPreservesOIDCParametersWithoutForcingReauthentication(t *testing.T) {
	p := &oidcProvider{
		clientID:              "synthetic-client",
		redirectURI:           "https://camera.example.invalid/oidc/callback",
		authorizationEndpoint: "https://idp.example.invalid/authorize",
	}
	raw, err := p.AuthorizationURL("state", "nonce", "challenge")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := u.Query()["prompt"]; present {
		t.Fatalf("authorization prompt was present: %q, want omitted", u.Query().Get("prompt"))
	}
	for key, want := range map[string]string{
		"response_type":         "code",
		"client_id":             "synthetic-client",
		"redirect_uri":          "https://camera.example.invalid/oidc/callback",
		"scope":                 "openid",
		"state":                 "state",
		"nonce":                 "nonce",
		"code_challenge":        "challenge",
		"code_challenge_method": "S256",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("authorization %s = %q, want %q", key, got, want)
		}
	}
}

func TestIDTokenSignatureAndClaimsAreValidated(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "fixture-key", "use": "sig", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(privateKey.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privateKey.E)).Bytes())}}})
	}))
	defer server.Close()
	p := &oidcProvider{issuer: "https://issuer.example.invalid", clientID: "synthetic-client", jwksURI: server.URL, httpClient: server.Client()}
	now := time.Now().Unix()
	claims := map[string]any{"iss": p.issuer, "sub": "synthetic-subject", "aud": p.clientID, "nonce": "synthetic-nonce", "iat": now, "exp": now + 300}
	token := signedTestToken(t, privateKey, claims)
	identity, err := p.verifyIDToken(context.Background(), token, "synthetic-nonce")
	if err != nil || identity.Issuer != p.issuer || identity.Subject != "synthetic-subject" {
		t.Fatalf("valid ID token rejected: %#v %v", identity, err)
	}
	for _, change := range []func(map[string]any){func(c map[string]any) { c["aud"] = "wrong-client" }, func(c map[string]any) { c["nonce"] = "wrong-nonce" }, func(c map[string]any) { c["iss"] = "https://attacker.example.invalid" }, func(c map[string]any) { c["exp"] = now - 1 }} {
		bad := map[string]any{}
		for k, v := range claims {
			bad[k] = v
		}
		change(bad)
		if _, err := p.verifyIDToken(context.Background(), signedTestToken(t, privateKey, bad), "synthetic-nonce"); err == nil {
			t.Fatal("invalid ID token claims were accepted")
		}
	}
	parts := strings.Split(token, ".")
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) == 0 {
		t.Fatalf("decode valid signature for corruption test: %v", err)
	}
	signature[0] ^= 1
	corrupt := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(signature)
	if _, err := p.verifyIDToken(context.Background(), corrupt, "synthetic-nonce"); err == nil {
		t.Fatal("invalid ID token signature was accepted")
	}
}

func signedTestToken(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "RS256", "kid": "fixture-key"})
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}
