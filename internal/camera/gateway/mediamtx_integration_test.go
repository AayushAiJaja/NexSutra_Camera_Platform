package gateway

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestMediaMTXLiveIntegration verifies MediaAuthAuthority against a live
// bluenviron/mediamtx:1.12.2 instance configured with authMethod: http and NO
// authHTTPExclude for action: api. Run via env vars:
//   GATEWAY_MEDIAMTX_API_URL (e.g. http://127.0.0.1:19997)
//   GATEWAY_MEDIAMTX_WEBRTC_URL (e.g. http://127.0.0.1:18889)
//   GATEWAY_MEDIAMTX_API_USER / GATEWAY_MEDIAMTX_API_PASSWORD
func TestMediaMTXLiveIntegration(t *testing.T) {
	apiURL := os.Getenv("GATEWAY_MEDIAMTX_API_URL")
	webrtcURL := os.Getenv("GATEWAY_MEDIAMTX_WEBRTC_URL")
	apiUser := os.Getenv("GATEWAY_MEDIAMTX_API_USER")
	apiPass := os.Getenv("GATEWAY_MEDIAMTX_API_PASSWORD")
	if apiURL == "" || webrtcURL == "" || apiUser == "" || apiPass == "" {
		t.Skip("set GATEWAY_MEDIAMTX_API_URL, GATEWAY_MEDIAMTX_WEBRTC_URL, API_USER, API_PASSWORD to run live MediaMTX test")
	}
	ctrl, err := NewHTTPControlClient(apiURL, apiUser, apiPass)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Unauthenticated Control API request MUST be denied (no authHTTPExclude).
	unauthReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/v3/webrtcsessions/list", nil)
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatalf("unauth API call error: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode == http.StatusOK {
		t.Fatalf("expected unauthenticated Control API call to be denied, got HTTP 200")
	}

	// 2. Authenticated Control API request MUST succeed.
	sessions, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("authenticated ListWebRTCSessions failed: %v", err)
	}
	t.Logf("live MediaMTX authenticated Control API reachable; active sessions=%d", len(sessions))

	// 3. Unauthenticated WHIP publish to gateway namespace MUST be denied.
	whipURL := webrtcURL + "/" + GatewayPath("gw-live", "child-a", "main") + "/whip"
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, bytes.NewReader([]byte("v=0\r\n")))
	req.Header.Set("Content-Type", "application/sdp")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("WHIP call error: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK {
		t.Fatalf("expected unauthenticated WHIP publish to be denied, got %d", resp.StatusCode)
	}

	// 4. Static Basic auth WHIP publish to gateway namespace MUST be denied.
	basicReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, bytes.NewReader([]byte("v=0\r\n")))
	basicReq.Header.Set("Content-Type", "application/sdp")
	basicReq.SetBasicAuth("legacy", "secret")
	basicResp, err := http.DefaultClient.Do(basicReq)
	if err != nil {
		t.Fatalf("Basic WHIP call error: %v", err)
	}
	_ = basicResp.Body.Close()
	if basicResp.StatusCode == http.StatusCreated || basicResp.StatusCode == http.StatusOK {
		t.Fatalf("expected Basic auth WHIP publish to be denied, got %d", basicResp.StatusCode)
	}
}
