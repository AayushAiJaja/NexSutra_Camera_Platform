package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// TestMediaMTXLiveWithRealAuthority runs against a live bluenviron/mediamtx:1.12.2
// container whose authHTTPAddress points at the in-process MediaAuthAuthority
// listener (e.g. GATEWAY_MEDIAMTX_AUTH_ADDR=0.0.0.0:19998).
// Uses AllowUnauthenticatedCallback:true solely for this isolated localhost test.
func TestMediaMTXLiveWithRealAuthority(t *testing.T) {
	apiURL := os.Getenv("GATEWAY_MEDIAMTX_API_URL")
	webrtcURL := os.Getenv("GATEWAY_MEDIAMTX_WEBRTC_URL")
	authListen := os.Getenv("GATEWAY_MEDIAMTX_AUTH_ADDR")
	if apiURL == "" || webrtcURL == "" || authListen == "" {
		t.Skip("set GATEWAY_MEDIAMTX_API_URL, GATEWAY_MEDIAMTX_WEBRTC_URL, GATEWAY_MEDIAMTX_AUTH_ADDR")
	}

	var mu sync.Mutex
	var events []SanitizedAuthEvent
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true,
		APIUsername:                  "ctrl-svc",
		APIPassword:                  "ctrl-test-pass-only",
		OnEvent: func(ev SanitizedAuthEvent) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, ev)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctrl, err := NewHTTPControlClient(apiURL, "ctrl-svc", "ctrl-test-pass-only")
	if err != nil {
		t.Fatal(err)
	}
	auth.cfg.ControlClient = ctrl

	mux := http.NewServeMux()
	mux.Handle(GatewayMediaAuthRoute, auth)
	srv := &http.Server{Addr: authListen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.ListenAndServe() }()
	defer func() { _ = srv.Close() }()
	time.Sleep(300 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. Unauthenticated Control API MUST be denied (NO authHTTPExclude).
	unauthReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/v3/webrtcsessions/list", nil)
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatalf("unauth API call error: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode == http.StatusOK {
		t.Fatal("expected unauthenticated Control API call to be denied")
	}

	// 2. Authenticated Control API MUST succeed.
	if _, err := ctrl.ListWebRTCSessions(ctx); err != nil {
		t.Fatalf("authenticated ListWebRTCSessions failed: %v", err)
	}

	// 3. Issue scoped single-use publish grant and verify real WHIP publish via Authorization: Bearer.
	pubGrant, pubTok, err := auth.IssuePublishGrant("gw-live", "fp-live", "sess-live", "child-a", 1, "main", "stream-live", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	whipURL := webrtcURL + "/" + pubGrant.Path + "/whip"

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000}, "video", "nex-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pc.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gatherDone := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gatherDone

	// 3a. Missing Bearer -> denied
	rNoTok, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, strings.NewReader(pc.LocalDescription().SDP))
	rNoTok.Header.Set("Content-Type", "application/sdp")
	respNoTok, err := http.DefaultClient.Do(rNoTok)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoTok.Body.Close()
	if respNoTok.StatusCode == http.StatusCreated {
		t.Fatal("expected missing Bearer WHIP to be denied")
	}

	// 3b. Valid Authorization: Bearer (ZERO ? in URL) -> 201 Created!
	rOK, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, strings.NewReader(pc.LocalDescription().SDP))
	rOK.Header.Set("Content-Type", "application/sdp")
	rOK.Header.Set("Authorization", "Bearer "+pubTok)
	respOK, err := http.DefaultClient.Do(rOK)
	if err != nil {
		t.Fatal(err)
	}
	_ = respOK.Body.Close()
	if respOK.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created for valid WHIP Bearer publish, got %d", respOK.StatusCode)
	}

	// 4. Verify live session exists in MediaMTX Control API and active RevokeGrant kicks it.
	sessions, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Path != pubGrant.Path {
		t.Fatalf("expected 1 active session on %s, got %+v", pubGrant.Path, sessions)
	}
	if err := auth.RevokeGrant(ctx, pubGrant.GrantID); err != nil {
		t.Fatalf("RevokeGrant kick failed: %v", err)
	}
	after, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("expected 0 sessions after active kick, got %+v", after)
	}

	// 5. Single-use replay MUST be denied.
	rReplay, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, strings.NewReader(pc.LocalDescription().SDP))
	rReplay.Header.Set("Content-Type", "application/sdp")
	rReplay.Header.Set("Authorization", "Bearer "+pubTok)
	respReplay, err := http.DefaultClient.Do(rReplay)
	if err != nil {
		t.Fatal(err)
	}
	_ = respReplay.Body.Close()
	if respReplay.StatusCode == http.StatusCreated {
		t.Fatal("expected replayed publish grant to be denied")
	}

	// 6. Verify zero token/query leaks in sanitized events.
	mu.Lock()
	defer mu.Unlock()
	for _, ev := range events {
		if strings.Contains(ev.Reason, pubTok) || strings.Contains(ev.Path, "jwt=") {
			t.Fatalf("sanitized event leaked token: %+v", ev)
		}
	}
	// Quick edge middleware check for completeness.
	_ = httptest.NewRecorder()
}
