package gateway

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net/url"
	"strings"
	"time"
)

// PeerIdentity is the verified identity extracted from an mTLS client certificate.
type PeerIdentity struct {
	GatewayID             string
	SANURI                string
	CertFingerprintSHA256 string
	SerialNumber          string
	NotBefore             time.Time
	NotAfter              time.Time
}

// BuildServerTLSConfig returns a fail-closed mTLS server configuration:
// TLS 1.2 minimum (TLS 1.3 preferred) and RequireAndVerifyClientCert.
func BuildServerTLSConfig(serverCert tls.Certificate, clientCAPool *x509.CertPool) (*tls.Config, error) {
	if clientCAPool == nil {
		return nil, errors.New("gateway client CA pool is required")
	}
	return &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientCAs:    clientCAPool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// ExtractPeerIdentity extracts and validates the gateway SAN URI and SHA-256
// fingerprint from the verified TLS peer certificate chain.
func ExtractPeerIdentity(state *tls.ConnectionState, now time.Time) (PeerIdentity, bool) {
	if state == nil || len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return PeerIdentity{}, false
	}
	leaf := state.PeerCertificates[0]
	if leaf == nil || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return PeerIdentity{}, false
	}
	var matchedGateway, matchedURI string
	for _, uri := range leaf.URIs {
		if uri == nil {
			continue
		}
		raw := uri.String()
		if !strings.HasPrefix(raw, SANURIPrefix) {
			continue
		}
		gwID := strings.TrimPrefix(raw, SANURIPrefix)
		if !SafeIdentifier(gwID) {
			return PeerIdentity{}, false
		}
		if matchedGateway != "" {
			// Ambiguous multiple gateway SAN URIs are denied.
			return PeerIdentity{}, false
		}
		matchedGateway = gwID
		matchedURI = raw
	}
	if matchedGateway == "" {
		return PeerIdentity{}, false
	}
	sum := sha256.Sum256(leaf.Raw)
	serial := strings.ToLower(leaf.SerialNumber.Text(16))
	if serial == "" {
		return PeerIdentity{}, false
	}
	return PeerIdentity{
		GatewayID:             matchedGateway,
		SANURI:                matchedURI,
		CertFingerprintSHA256: hex.EncodeToString(sum[:]),
		SerialNumber:          serial,
		NotBefore:             leaf.NotBefore.UTC(),
		NotAfter:              leaf.NotAfter.UTC(),
	}, true
}

func constantTimeEqualString(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// CertSigner validates gateway PKCS#10 CSRs (ECDSA P-256 or Ed25519 only) and
// signs leaf client certificates bearing SAN URI urn:nexsutra:gateway:<gateway_id>.
// Private keys are never transmitted to or stored by the Platform.
type CertSigner struct {
	caCert *x509.Certificate
	caKey  crypto.Signer
}

func NewCertSigner(caCert *x509.Certificate, caKey crypto.Signer) (*CertSigner, error) {
	if caCert == nil || caKey == nil {
		return nil, errors.New("gateway CA certificate and signer are required")
	}
	return &CertSigner{caCert: caCert, caKey: caKey}, nil
}

type SignedLeafCert struct {
	CertPEM               string
	CertFingerprintSHA256 string
	SerialNumber          string
	SANURI                string
	NotBefore             time.Time
	NotAfter              time.Time
}

// SignGatewayCSR parses and verifies the CSR signature and public key algorithm
// (ECDSA P-256 or Ed25519), then issues a leaf client-auth certificate.
func (s *CertSigner) SignGatewayCSR(gatewayID, csrPEM string, validityDays int, now time.Time) (SignedLeafCert, error) {
	if !SafeIdentifier(gatewayID) || validityDays < 1 || validityDays > 365 {
		return SignedLeafCert{}, errors.New("invalid gateway CSR signing parameters")
	}
	block, rest := pem.Decode([]byte(csrPEM))
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(strings.TrimSpace(string(rest))) != 0 {
		return SignedLeafCert{}, errors.New("invalid CSR PEM")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return SignedLeafCert{}, errors.New("invalid PKCS#10 CSR")
	}
	if err := csr.CheckSignature(); err != nil {
		return SignedLeafCert{}, errors.New("CSR signature verification failed")
	}
	switch pub := csr.PublicKey.(type) {
	case *ecdsa.PublicKey:
		if pub.Curve != elliptic.P256() {
			return SignedLeafCert{}, errors.New("only ECDSA P-256 or Ed25519 CSR keys are accepted")
		}
	case ed25519.PublicKey:
	default:
		return SignedLeafCert{}, errors.New("only ECDSA P-256 or Ed25519 CSR keys are accepted")
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 127)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil || serial.Sign() <= 0 {
		return SignedLeafCert{}, errors.New("failed to generate certificate serial")
	}
	sanURI := ExpectedSANURI(gatewayID)
	parsedURI, err := url.Parse(sanURI)
	if err != nil {
		return SignedLeafCert{}, errors.New("invalid gateway SAN URI")
	}
	notBefore := now.UTC().Add(-1 * time.Minute)
	notAfter := now.UTC().Add(time.Duration(validityDays) * 24 * time.Hour)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      csr.Subject,
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{parsedURI},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, s.caCert, csr.PublicKey, s.caKey)
	if err != nil {
		return SignedLeafCert{}, errors.New("failed to sign gateway leaf certificate")
	}
	sum := sha256.Sum256(der)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return SignedLeafCert{
		CertPEM:               string(certPEM),
		CertFingerprintSHA256: hex.EncodeToString(sum[:]),
		SerialNumber:          strings.ToLower(serial.Text(16)),
		SANURI:                sanURI,
		NotBefore:             notBefore,
		NotAfter:              notAfter,
	}, nil
}
