// Command gateway-viewer is a minimal loopback-only operator/developer web UI
// for viewing live NexSutra Legacy Gateway streams through the real
// camera-platform admin APIs and TLS edge proxy. It keeps the admin token
// strictly server-side and is independent of legacy_subscriber_portal and ACS.
package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

//go:embed index.html
var indexHTML []byte

//go:embed subscriber.html
var subscriberHTML []byte

var safeIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

type viewerConfig struct {
	mode           string // "operator" (default) or "subscriber"
	listenAddr     string
	platformURL    string
	platformBFFURL string
	devFixture     string
	adminToken     string
	edgeURL        string
	platformCLI    *http.Client
	edgeCLI        *http.Client
}

func buildHTTPClient(caFile string) (*http.Client, error) {
	tr := &http.Transport{}
	if strings.TrimSpace(caFile) != "" {
		pemData, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, os.ErrInvalid
		}
		tr.TLSClientConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
		}
	}
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	listenAddr := strings.TrimSpace(os.Getenv("VIEWER_LISTEN_ADDR"))
	if listenAddr == "" {
		listenAddr = "127.0.0.1:18090"
	}
	host, _, err := net.SplitHostPort(listenAddr)
	if err != nil || (host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost")) {
		logger.Error("VIEWER_LISTEN_ADDR must be loopback-only (127.0.0.1, ::1, or localhost)")
		os.Exit(2)
	}
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("VIEWER_MODE")))
	if mode == "" {
		mode = "operator"
	}
	if mode != "operator" && mode != "subscriber" {
		logger.Error("VIEWER_MODE must be 'operator' or 'subscriber'")
		os.Exit(2)
	}
	platformURL := strings.TrimRight(strings.TrimSpace(os.Getenv("PLATFORM_ADMIN_URL")), "/")
	platformBFFURL := strings.TrimRight(strings.TrimSpace(os.Getenv("PLATFORM_BFF_URL")), "/")
	edgeURL := strings.TrimRight(strings.TrimSpace(os.Getenv("EDGE_WHEP_BASE_URL")), "/")
	adminToken := strings.TrimSpace(os.Getenv("PLATFORM_ADMIN_TOKEN"))
	if edgeURL == "" {
		logger.Error("EDGE_WHEP_BASE_URL is required")
		os.Exit(2)
	}
	if mode == "operator" && (platformURL == "" || adminToken == "") {
		logger.Error("PLATFORM_ADMIN_URL and PLATFORM_ADMIN_TOKEN are required in operator mode")
		os.Exit(2)
	}
	if mode == "subscriber" {
		if err := validatePlatformBFFURL(platformBFFURL); err != nil {
			logger.Error("invalid PLATFORM_BFF_URL", "error", err)
			os.Exit(2)
		}
		if err := validatePlatformBFFURL(edgeURL); err != nil {
			logger.Error("invalid EDGE_WHEP_BASE_URL (must be https:// for non-loopback hosts)", "error", err)
			os.Exit(2)
		}
		// Never hold administrative credentials in subscriber mode.
		adminToken = ""
	}

	platformCLI, err := buildHTTPClient(os.Getenv("PLATFORM_CA_FILE"))
	if err != nil {
		logger.Error("failed to configure PLATFORM_CA_FILE", "error", err)
		os.Exit(1)
	}
	edgeCLI, err := buildHTTPClient(os.Getenv("EDGE_CA_FILE"))
	if err != nil {
		logger.Error("failed to configure EDGE_CA_FILE", "error", err)
		os.Exit(1)
	}

	cfg := &viewerConfig{
		mode:           mode,
		listenAddr:     listenAddr,
		platformURL:    platformURL,
		platformBFFURL: platformBFFURL,
		devFixture:     strings.TrimSpace(os.Getenv("SUBSCRIBER_DEV_FIXTURE")),
		adminToken:     adminToken,
		edgeURL:        edgeURL,
		platformCLI:    platformCLI,
		edgeCLI:        edgeCLI,
	}

	srv := &http.Server{
		Addr:              cfg.listenAddr,
		Handler:           cfg.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	logger.Info("gateway-viewer listening", "address", cfg.listenAddr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("gateway-viewer stopped", "error", err)
		os.Exit(1)
	}
}

func (c *viewerConfig) handler() http.Handler {
	mux := http.NewServeMux()
	mode := c.mode
	if mode == "" {
		mode = "operator"
	}
	if mode == "subscriber" {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/subscriber", http.StatusFound)
		})
		mux.HandleFunc("GET /subscriber", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(subscriberHTML)
		})
		mux.HandleFunc("GET /api/v1/auth/session", c.requireSameOrigin(c.proxyBFFAuth))
		mux.HandleFunc("POST /api/v1/auth/sessions", c.requireSameOriginJSON(c.proxyBFFAuth))
		mux.HandleFunc("POST /api/v1/auth/sessions/{flowId}/complete", c.requireSameOriginJSON(c.proxyBFFAuth))
		mux.HandleFunc("POST /api/v1/auth/logout", c.requireSameOrigin(c.proxyBFFAuth))
		mux.HandleFunc("GET /auth/callback", c.proxyOIDCCallback)
		mux.HandleFunc("POST /api/subscriber-read-grants", c.requireSameOriginJSON(c.proxySubscriberReadGrant))
		mux.HandleFunc("POST /api/whep/{gateway_id}/{child_id}/{profile_id}", c.requireSameOrigin(c.proxyWHEP))
		return mux
	}
	// Operator mode: privileged admin routes only (no subscriber BFF routes on same listener).
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	})
	mux.HandleFunc("POST /api/streams/start", c.requireSameOriginJSON(c.proxyStreamOp("streams/start")))
	mux.HandleFunc("POST /api/streams/stop", c.requireSameOriginJSON(c.proxyStreamOp("streams/stop")))
	mux.HandleFunc("POST /api/read-grants", c.requireSameOriginJSON(c.proxyStreamOp("read-grants")))
	mux.HandleFunc("POST /api/whep/{gateway_id}/{child_id}/{profile_id}", c.requireSameOrigin(c.proxyWHEP))
	return mux
}

func isLoopbackHost(hostPort string) bool {
	h := hostPort
	if host, _, err := net.SplitHostPort(hostPort); err == nil {
		h = host
	}
	return h == "127.0.0.1" || h == "::1" || strings.EqualFold(h, "localhost")
}

func (c *viewerConfig) requireSameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || strings.Contains(r.RequestURI, "?") {
			http.Error(w, "query strings are forbidden", http.StatusBadRequest)
			return
		}
		if !isLoopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
			http.Error(w, "cross-site request forbidden", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			if origin != "http://"+r.Host && origin != "https://"+r.Host {
				http.Error(w, "cross-origin request forbidden", http.StatusForbidden)
				return
			}
		}
		next(w, r)
	}
}

func (c *viewerConfig) requireSameOriginJSON(next http.HandlerFunc) http.HandlerFunc {
	return c.requireSameOrigin(func(w http.ResponseWriter, r *http.Request) {
		ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
		if !strings.HasPrefix(ct, "application/json") {
			http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		next(w, r)
	})
}

func (c *viewerConfig) proxyStreamOp(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			GatewayID  string `json:"gateway_id"`
			ChildID    string `json:"child_id"`
			ProfileID  string `json:"profile_id"`
			StreamID   string `json:"stream_id"`
			TTLSeconds int    `json:"ttl_seconds,omitempty"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, 16*1024))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if !safeIDRe.MatchString(req.GatewayID) || !safeIDRe.MatchString(req.ChildID) || !safeIDRe.MatchString(req.ProfileID) || !safeIDRe.MatchString(req.StreamID) {
			http.Error(w, "invalid identifier", http.StatusBadRequest)
			return
		}
		body, _ := json.Marshal(map[string]any{
			"profile_id":  req.ProfileID,
			"stream_id":   req.StreamID,
			"ttl_seconds": req.TTLSeconds,
		})
		target := c.platformURL + "/gateway/admin/v1/gateways/" + req.GatewayID + "/children/" + req.ChildID + "/" + op
		upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		upReq.Header.Set("Content-Type", "application/json")
		upReq.Header.Set("Authorization", "Bearer "+c.adminToken)
		upReq.Header.Set("Idempotency-Key", "viewer-"+strings.ReplaceAll(op, "/", "-")+"-"+time.Now().UTC().Format("20060102T150405.000000000Z"))
		c.forwardResponse(w, c.platformCLI, upReq, false)
	}
}

func (c *viewerConfig) proxySubscriberReadGrant(w http.ResponseWriter, r *http.Request) {
	if c.platformBFFURL == "" {
		http.Error(w, "PLATFORM_BFF_URL is not configured", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		CameraID          string `json:"camera_id"`
		GatewayID         string `json:"gateway_id"`
		ChildID           string `json:"child_id"`
		ProfileID         string `json:"profile_id"`
		StreamID          string `json:"stream_id"`
		TTLSeconds        int    `json:"ttl_seconds,omitempty"`
		SubscriberFixture string `json:"subscriber_fixture,omitempty"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 16*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if !safeIDRe.MatchString(req.CameraID) || !safeIDRe.MatchString(req.GatewayID) || !safeIDRe.MatchString(req.ChildID) || !safeIDRe.MatchString(req.ProfileID) || !safeIDRe.MatchString(req.StreamID) {
		http.Error(w, "invalid identifier", http.StatusBadRequest)
		return
	}
	body, _ := json.Marshal(map[string]any{
		"gateway_id":  req.GatewayID,
		"child_id":    req.ChildID,
		"profile_id":  req.ProfileID,
		"stream_id":   req.StreamID,
		"ttl_seconds": req.TTLSeconds,
	})
	target := c.platformBFFURL + "/api/v1/cameras/" + req.CameraID + "/gateway-read-grants"
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	copyBFFHeaders(upReq.Header, r.Header)
	fixture := strings.TrimSpace(req.SubscriberFixture)
	if fixture == "" {
		fixture = c.devFixture
	}
	if fixture != "" {
		upReq.Header.Set("X-Camera-Dev-Fixture", fixture)
	}
	c.forwardResponse(w, c.platformCLI, upReq, false)
}

func validatePlatformBFFURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return os.ErrInvalid
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return os.ErrInvalid
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
		return os.ErrPermission
	default:
		return os.ErrInvalid
	}
}

func filterCameraCookies(raw string) string {
	if raw == "" {
		return ""
	}
	req := http.Request{Header: http.Header{"Cookie": {raw}}}
	var kept []string
	for _, c := range req.Cookies() {
		if c.Name == "__Host-camera-flow" || c.Name == "__Host-camera-session" {
			kept = append(kept, c.Name+"="+c.Value)
		}
	}
	return strings.Join(kept, "; ")
}

func copyBFFHeaders(dst, src http.Header) {
	for _, h := range []string{"Origin", "Referer", "X-CSRF-Token"} {
		if v := src.Get(h); v != "" {
			dst.Set(h, v)
		}
	}
	if filtered := filterCameraCookies(src.Get("Cookie")); filtered != "" {
		dst.Set("Cookie", filtered)
	}
}

func (c *viewerConfig) proxyBFFAuth(w http.ResponseWriter, r *http.Request) {
	if c.platformBFFURL == "" {
		http.Error(w, "PLATFORM_BFF_URL is not configured", http.StatusServiceUnavailable)
		return
	}
	target := c.platformBFFURL + r.URL.Path
	var body io.Reader
	if r.Method == http.MethodPost && r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 16*1024))
		if err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		body = bytes.NewReader(raw)
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		upReq.Header.Set("Content-Type", ct)
	}
	copyBFFHeaders(upReq.Header, r.Header)
	c.forwardResponse(w, c.platformCLI, upReq, true)
}

func (c *viewerConfig) proxyOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if c.platformBFFURL == "" {
		http.Error(w, "PLATFORM_BFF_URL is not configured", http.StatusServiceUnavailable)
		return
	}
	if !isLoopbackHost(r.Host) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	target := c.platformBFFURL + r.URL.Path
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if filtered := filterCameraCookies(r.Header.Get("Cookie")); filtered != "" {
		upReq.Header.Set("Cookie", filtered)
	}
	resp, err := c.platformCLI.Do(upReq)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, sc := range resp.Header.Values("Set-Cookie") {
		w.Header().Add("Set-Cookie", sc)
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		w.Header().Set("Location", loc)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 1<<20))
}

func (c *viewerConfig) proxyWHEP(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || strings.Contains(r.RequestURI, "?") {
		http.Error(w, "query strings are forbidden", http.StatusBadRequest)
		return
	}
	gwID := r.PathValue("gateway_id")
	childID := r.PathValue("child_id")
	profileID := r.PathValue("profile_id")
	if !safeIDRe.MatchString(gwID) || !safeIDRe.MatchString(childID) || !safeIDRe.MatchString(profileID) {
		http.Error(w, "invalid path identifier", http.StatusBadRequest)
		return
	}
	authHdr := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHdr, "Bearer ") {
		http.Error(w, "missing bearer reader grant", http.StatusUnauthorized)
		return
	}
	sdp, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	if err != nil || len(sdp) == 0 {
		http.Error(w, "invalid SDP body", http.StatusBadRequest)
		return
	}
	target := c.edgeURL + "/gw/" + gwID + "/child/" + childID + "/" + profileID + "/whep"
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(sdp))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	upReq.Header.Set("Content-Type", "application/sdp")
	upReq.Header.Set("Authorization", authHdr)
	c.forwardResponse(w, c.edgeCLI, upReq, false)
}

func (c *viewerConfig) forwardResponse(w http.ResponseWriter, cli *http.Client, req *http.Request, forwardCookies bool) {
	resp, err := cli.Do(req)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if forwardCookies {
		for _, sc := range resp.Header.Values("Set-Cookie") {
			w.Header().Add("Set-Cookie", sc)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 1<<20))
}
