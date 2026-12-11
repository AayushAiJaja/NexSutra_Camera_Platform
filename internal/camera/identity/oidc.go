package identity

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type VerifiedIdentity struct {
	Issuer, Subject string
	IDToken         string
}

var ErrProviderUnavailable = errors.New("OIDC provider unavailable")

type Provider interface {
	AuthorizationURL(state, nonce, challenge string) (string, error)
	Exchange(context.Context, string, string, string) (VerifiedIdentity, error)
}

type oidcProvider struct {
	issuer, clientID, clientSecret, redirectURI   string
	authorizationEndpoint, tokenEndpoint, jwksURI string
	endSessionEndpoint                            string
	httpClient                                    *http.Client
}

type discovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	EndSessionEndpoint    string `json:"end_session_endpoint"`
}

// NewOIDCProvider performs discovery before the secure listener is created.
// Provider uncertainty is a startup failure, never a downgrade to demo mode.
func NewOIDCProvider(ctx context.Context, cfg Config) (Provider, error) {
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	u := strings.TrimSuffix(cfg.Issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, errors.New("OIDC discovery request is invalid")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("OIDC discovery is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("OIDC discovery is unavailable")
	}
	var doc discovery
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc) != nil || doc.Issuer != cfg.Issuer || !secureURL(doc.AuthorizationEndpoint, false) || !secureURL(doc.TokenEndpoint, false) || !secureURL(doc.JWKSURI, false) || !secureURL(doc.EndSessionEndpoint, false) {
		return nil, errors.New("OIDC discovery document does not match the configured issuer or secure endpoints")
	}
	return &oidcProvider{issuer: cfg.Issuer, clientID: cfg.ClientID, clientSecret: cfg.ClientSecret, redirectURI: cfg.RedirectURI, authorizationEndpoint: doc.AuthorizationEndpoint, tokenEndpoint: doc.TokenEndpoint, jwksURI: doc.JWKSURI, endSessionEndpoint: doc.EndSessionEndpoint, httpClient: client}, nil
}

// EndSessionURL builds a provider logout request using only the discovered
// endpoint and the caller's already-validated fixed post-logout target.
func (p *oidcProvider) EndSessionURL(idTokenHint, postLogoutRedirectURI string) (string, error) {
	u, err := url.Parse(p.endSessionEndpoint)
	if err != nil || !secureURL(p.endSessionEndpoint, false) || u.User != nil || u.Fragment != "" {
		return "", errors.New("OIDC end-session endpoint is invalid")
	}
	if idTokenHint == "" || len(idTokenHint) > 16384 || strings.ContainsAny(idTokenHint, "\r\n") || !secureURL(postLogoutRedirectURI, false) {
		return "", errors.New("OIDC logout parameters are invalid")
	}
	q := u.Query()
	q.Set("id_token_hint", idTokenHint)
	q.Set("post_logout_redirect_uri", postLogoutRedirectURI)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (p *oidcProvider) AuthorizationURL(state, nonce, challenge string) (string, error) {
	u, err := url.Parse(p.authorizationEndpoint)
	if err != nil {
		return "", errors.New("OIDC authorization endpoint is invalid")
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.clientID)
	q.Set("redirect_uri", p.redirectURI)
	q.Set("scope", "openid")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (p *oidcProvider) Exchange(ctx context.Context, code, verifier, nonce string) (VerifiedIdentity, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.redirectURI}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return VerifiedIdentity{}, errors.New("OIDC token exchange failed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(p.clientID), url.QueryEscape(p.clientSecret))
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return VerifiedIdentity{}, ErrProviderUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode >= 500 {
			return VerifiedIdentity{}, ErrProviderUnavailable
		}
		return VerifiedIdentity{}, errors.New("OIDC token exchange rejected")
	}
	var token struct {
		IDToken string `json:"id_token"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&token) != nil || token.IDToken == "" {
		return VerifiedIdentity{}, ErrProviderUnavailable
	}
	return p.verifyIDToken(ctx, token.IDToken, nonce)
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}
type jwtClaims struct {
	Issuer          string          `json:"iss"`
	Subject         string          `json:"sub"`
	Audience        json.RawMessage `json:"aud"`
	AuthorizedParty string          `json:"azp"`
	Nonce           string          `json:"nonce"`
	Exp             int64           `json:"exp"`
	IssuedAt        int64           `json:"iat"`
	NotBefore       int64           `json:"nbf"`
}
type jwkSet struct {
	Keys []jwk `json:"keys"`
}
type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (p *oidcProvider) verifyIDToken(ctx context.Context, raw, nonce string) (VerifiedIdentity, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return VerifiedIdentity{}, errors.New("invalid ID token")
	}
	var h jwtHeader
	var c jwtClaims
	if decodeJSONPart(parts[0], &h) != nil || decodeJSONPart(parts[1], &c) != nil || h.Kid == "" || h.Typ != "JWT" || c.Issuer != p.issuer || c.Subject == "" || c.Nonce == "" || c.Nonce != nonce {
		return VerifiedIdentity{}, errors.New("invalid ID token claims")
	}
	var audiences []string
	if json.Unmarshal(c.Audience, &audiences) != nil {
		var one string
		if json.Unmarshal(c.Audience, &one) != nil {
			return VerifiedIdentity{}, errors.New("invalid ID token audience")
		}
		audiences = []string{one}
	}
	found := false
	for _, aud := range audiences {
		if aud == p.clientID {
			found = true
		}
	}
	if !found || len(audiences) > 1 && c.AuthorizedParty != p.clientID || c.AuthorizedParty != "" && c.AuthorizedParty != p.clientID {
		return VerifiedIdentity{}, errors.New("invalid ID token audience")
	}
	now := time.Now()
	exp := time.Unix(c.Exp, 0)
	iat := time.Unix(c.IssuedAt, 0)
	if c.Exp == 0 || !now.Before(exp) || c.IssuedAt == 0 || iat.After(now.Add(60*time.Second)) || c.NotBefore != 0 && now.Add(60*time.Second).Before(time.Unix(c.NotBefore, 0)) || exp.Sub(iat) > 24*time.Hour {
		return VerifiedIdentity{}, errors.New("ID token is outside its valid time window")
	}
	set, err := p.fetchKeys(ctx)
	if err != nil {
		return VerifiedIdentity{}, err
	}
	var key *jwk
	for i := range set.Keys {
		if set.Keys[i].Kid == h.Kid && (set.Keys[i].Use == "" || set.Keys[i].Use == "sig") {
			key = &set.Keys[i]
			break
		}
	}
	if key == nil {
		return VerifiedIdentity{}, errors.New("OIDC signing key is unavailable")
	}
	if err = verifyJWTSignature(h.Alg, *key, parts[0]+"."+parts[1], parts[2]); err != nil {
		return VerifiedIdentity{}, err
	}
	return VerifiedIdentity{Issuer: c.Issuer, Subject: c.Subject, IDToken: raw}, nil
}

func (p *oidcProvider) fetchKeys(ctx context.Context) (jwkSet, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.jwksURI, nil)
	if err != nil {
		return jwkSet{}, ErrProviderUnavailable
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return jwkSet{}, ErrProviderUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return jwkSet{}, ErrProviderUnavailable
	}
	var set jwkSet
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&set) != nil {
		return jwkSet{}, ErrProviderUnavailable
	}
	return set, nil
}

func decodeJSONPart(part string, v any) error {
	b, e := base64.RawURLEncoding.DecodeString(part)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func b64int(s string) (*big.Int, error) {
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil || len(b) == 0 {
		return nil, errors.New("invalid JWK integer")
	}
	return new(big.Int).SetBytes(b), nil
}
func verifyJWTSignature(alg string, k jwk, input, sigPart string) error {
	sig, e := base64.RawURLEncoding.DecodeString(sigPart)
	if e != nil {
		return errors.New("invalid ID token signature")
	}
	var hash crypto.Hash
	var digest []byte
	switch alg {
	case "RS256", "ES256":
		hash = crypto.SHA256
		d := sha256.Sum256([]byte(input))
		digest = d[:]
	case "RS384", "ES384":
		hash = crypto.SHA384
		d := sha512.Sum384([]byte(input))
		digest = d[:]
	case "RS512", "ES512":
		hash = crypto.SHA512
		d := sha512.Sum512([]byte(input))
		digest = d[:]
	default:
		return errors.New("unsupported ID token signing algorithm")
	}
	switch k.Kty {
	case "RSA":
		if !strings.HasPrefix(alg, "RS") || k.Alg != "" && k.Alg != alg {
			return errors.New("ID token key algorithm mismatch")
		}
		n, e := b64int(k.N)
		if e != nil {
			return e
		}
		ex, e := b64int(k.E)
		if e != nil || !ex.IsInt64() || ex.Int64() < 3 || ex.Int64()%2 == 0 || n.BitLen() < 2048 {
			return errors.New("invalid RSA JWK")
		}
		pub := &rsa.PublicKey{N: n, E: int(ex.Int64())}
		if e = rsa.VerifyPKCS1v15(pub, hash, digest, sig); e != nil {
			return errors.New("invalid ID token signature")
		}
	case "EC":
		if !strings.HasPrefix(alg, "ES") || k.Alg != "" && k.Alg != alg {
			return errors.New("ID token key algorithm mismatch")
		}
		var curve ellipticCurve
		switch k.Crv {
		case "P-256":
			curve = p256{}
		case "P-384":
			curve = p384{}
		case "P-521":
			curve = p521{}
		default:
			return errors.New("unsupported OIDC signing curve")
		}
		x, e := b64int(k.X)
		if e != nil {
			return e
		}
		y, e := b64int(k.Y)
		if e != nil {
			return e
		}
		pub := &ecdsa.PublicKey{Curve: curve.curve(), X: x, Y: y}
		n := (curve.curve().Params().BitSize + 7) / 8
		if len(sig) != 2*n {
			return errors.New("invalid ECDSA signature")
		}
		r := new(big.Int).SetBytes(sig[:n])
		s := new(big.Int).SetBytes(sig[n:])
		if !ecdsa.Verify(pub, digest, r, s) {
			return errors.New("invalid ID token signature")
		}
	default:
		return errors.New("unsupported OIDC signing key")
	}
	return nil
}

// Small curve wrappers keep the supported JOSE curves explicit.
type ellipticCurve interface{ curve() elliptic.Curve }
type p256 struct{}

func (p256) curve() elliptic.Curve { return elliptic.P256() }

type p384 struct{}

func (p384) curve() elliptic.Curve { return elliptic.P384() }

type p521 struct{}

func (p521) curve() elliptic.Curve { return elliptic.P521() }
