package identity

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"path"
	"strings"
)

const ProfileSecure = "secure"

type PrincipalMapping struct {
	Issuer    string   `json:"issuer"`
	Subject   string   `json:"subject"`
	Principal string   `json:"principal_id"`
	Tenant    string   `json:"tenant_id"`
	CameraIDs []string `json:"camera_ids"`
}

// Config contains references to the configured OIDC trust root and exact
// issuer/subject mappings. ClientSecret is never serialized or logged.
type Config struct {
	Profile              string
	Issuer               string
	ClientID             string
	ClientSecret         string
	RedirectURI          string
	PublicOrigin         string
	SessionEncryptionKey []byte
	Mappings             []PrincipalMapping
}

func LoadConfig(getenv func(string) string) (Config, error) {
	profile := strings.TrimSpace(getenv("CAMERA_AUTH_PROFILE"))
	if profile == "" {
		if strings.EqualFold(strings.TrimSpace(getenv("APP_ENV")), "development") || strings.TrimSpace(getenv("APP_ENV")) == "" {
			profile = "development"
		} else {
			profile = ProfileSecure
		}
	}
	appEnv := strings.TrimSpace(getenv("APP_ENV"))
	if profile == "development" && appEnv != "" && !strings.EqualFold(appEnv, "development") {
		return Config{}, errors.New("camera development auth profile is permitted only when APP_ENV=development")
	}
	cfg := Config{Profile: profile}
	if profile == "development" {
		return cfg, nil
	}
	if profile != ProfileSecure {
		return Config{}, errors.New("CAMERA_AUTH_PROFILE must be development or secure")
	}
	cfg.Issuer = strings.TrimSpace(getenv("CAMERA_OIDC_ISSUER"))
	cfg.ClientID = strings.TrimSpace(getenv("CAMERA_OIDC_CLIENT_ID"))
	cfg.ClientSecret = getenv("CAMERA_OIDC_CLIENT_SECRET")
	cfg.RedirectURI = strings.TrimSpace(getenv("CAMERA_OIDC_REDIRECT_URI"))
	cfg.PublicOrigin = strings.TrimSpace(getenv("CAMERA_AUTH_PUBLIC_ORIGIN"))
	encodedSessionKey := strings.TrimSpace(getenv("CAMERA_BFF_SESSION_ENCRYPTION_KEY"))
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.RedirectURI == "" || cfg.PublicOrigin == "" {
		return Config{}, errors.New("secure camera auth requires issuer, client ID, client secret, redirect URI, and public origin")
	}
	if encodedSessionKey == "" {
		return Config{}, errors.New("secure camera auth requires CAMERA_BFF_SESSION_ENCRYPTION_KEY")
	}
	key, err := base64.StdEncoding.DecodeString(encodedSessionKey)
	if err != nil || len(key) != 32 {
		return Config{}, errors.New("CAMERA_BFF_SESSION_ENCRYPTION_KEY must be base64-encoded 32-byte key material")
	}
	cfg.SessionEncryptionKey = key
	if !secureURL(cfg.Issuer, false) || !secureURL(cfg.RedirectURI, true) || !secureURL(cfg.PublicOrigin, false) {
		return Config{}, errors.New("secure camera auth URLs must use HTTPS or loopback-only HTTP")
	}
	origin, _ := url.Parse(cfg.PublicOrigin)
	callback, _ := url.Parse(cfg.RedirectURI)
	issuer, _ := url.Parse(cfg.Issuer)
	reservedCallbackPath := callback.Path == "/healthz" || callback.Path == "/readyz" || callback.Path == "/api/v1/auth/session" || callback.Path == "/api/v1/auth/logout"
	if issuer.User != nil || issuer.RawQuery != "" || issuer.Fragment != "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || origin.Path != "" && origin.Path != "/" || callback.User != nil || callback.RawQuery != "" || callback.Fragment != "" || callback.Path == "" || callback.Path == "/" || callback.Path != path.Clean(callback.Path) || callback.EscapedPath() != callback.Path || strings.ContainsAny(callback.Path, "{}*\\;") || reservedCallbackPath || !strings.EqualFold(origin.Scheme, callback.Scheme) || !strings.EqualFold(origin.Hostname(), callback.Hostname()) {
		return Config{}, errors.New("secure camera auth public origin and callback must use the same secure host; their ports may differ for a local UI/API split")
	}
	cfg.PublicOrigin = canonicalOrigin(origin)
	var mappings []PrincipalMapping
	raw := strings.TrimSpace(getenv("CAMERA_AUTH_PRINCIPALS_JSON"))
	if raw == "" || json.Unmarshal([]byte(raw), &mappings) != nil || len(mappings) == 0 {
		return Config{}, errors.New("secure camera auth requires CAMERA_AUTH_PRINCIPALS_JSON with at least one exact issuer/subject mapping")
	}
	seen := map[string]bool{}
	for i := range mappings {
		m := &mappings[i]
		m.Issuer, m.Subject, m.Principal, m.Tenant = strings.TrimSpace(m.Issuer), strings.TrimSpace(m.Subject), strings.TrimSpace(m.Principal), strings.TrimSpace(m.Tenant)
		if m.Issuer != cfg.Issuer || m.Subject == "" || m.Principal == "" || m.Tenant == "" || strings.ContainsAny(m.Subject+m.Principal+m.Tenant, "\r\n") {
			return Config{}, errors.New("each secure camera principal mapping requires the exact configured issuer, subject, principal, and tenant")
		}
		for _, cameraID := range m.CameraIDs {
			if strings.TrimSpace(cameraID) == "" || strings.ContainsAny(cameraID, "\r\n") {
				return Config{}, errors.New("camera assignments in secure principal mappings must be non-empty identifiers")
			}
		}
		key := m.Issuer + "\x00" + m.Subject
		if seen[key] {
			return Config{}, errors.New("secure camera principal mappings must have unique issuer/subject pairs")
		}
		seen[key] = true
	}
	cfg.Mappings = mappings
	return cfg, nil
}

func httpsURL(raw string, requirePath bool) bool {
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Scheme, "https") && validAbsoluteURL(u, requirePath)
}

func secureURL(raw string, requirePath bool) bool {
	u, err := url.Parse(raw)
	if err != nil || !validAbsoluteURL(u, requirePath) {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return true
	case "http":
		return loopbackHostname(u.Hostname())
	default:
		return false
	}
}

func validAbsoluteURL(u *url.URL, requirePath bool) bool {
	if u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if requirePath {
		return u.Path != "" && u.Path != "/"
	}
	return true
}

func loopbackHostname(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// RequiresLoopbackListener reports whether the configured browser origin or
// issuer uses the explicitly permitted loopback HTTP development transport.
func (c Config) RequiresLoopbackListener() bool {
	return strings.HasPrefix(strings.ToLower(c.PublicOrigin), "http://") || strings.HasPrefix(strings.ToLower(c.Issuer), "http://")
}

func canonicalOrigin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if scheme == "https" && port == "443" || scheme == "http" && port == "80" {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host
}
