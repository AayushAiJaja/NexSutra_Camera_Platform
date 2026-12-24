package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeControlClient struct {
	mu       sync.Mutex
	sessions map[string]MediaMTXWebRTCSession
	kicked   []string
	failKick bool
}

func newFakeControlClient() *fakeControlClient {
	return &fakeControlClient{sessions: make(map[string]MediaMTXWebRTCSession)}
}

func (f *fakeControlClient) add(id, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[id] = MediaMTXWebRTCSession{ID: id, Path: path, State: "connected"}
}

func (f *fakeControlClient) ListWebRTCSessions(_ context.Context) ([]MediaMTXWebRTCSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]MediaMTXWebRTCSession, 0, len(f.sessions))
	for _, s := range f.sessions {
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeControlClient) KickWebRTCSession(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failKick {
		return errors.New("simulated kick failure")
	}
	f.kicked = append(f.kicked, id)
	delete(f.sessions, id)
	return nil
}

func TestMediaAuthSpikeCasesAndRedaction(t *testing.T) {
	ctrl := newFakeControlClient()
	var events []SanitizedAuthEvent
	var eventsMu sync.Mutex
	var nowMu sync.Mutex
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)

	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "ctrl-svc",
		APIPassword:    "ctrl-pass-super-secret",
		ControlClient:  ctrl,
		Now: func() time.Time {
			nowMu.Lock()
			defer nowMu.Unlock()
			return now
		},
		OnEvent: func(ev SanitizedAuthEvent) {
			eventsMu.Lock()
			defer eventsMu.Unlock()
			events = append(events, ev)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	callAuth := func(req MediaMTXAuthRequest) int {
		b, _ := json.Marshal(req)
		r := httptest.NewRequest(http.MethodPost, GatewayMediaAuthRoute, bytes.NewReader(b))
		r.Header.Set(CallbackSecretHeader, "0123456789abcdef0123456789abcdef")
		w := httptest.NewRecorder()
		auth.ServeHTTP(w, r)
		return w.Code
	}

	// Secret passed in URL query string must be rejected.
	rURLSecret := httptest.NewRequest(http.MethodPost, GatewayMediaAuthRoute+"?secret=bad", bytes.NewReader([]byte(`{}`)))
	wURLSecret := httptest.NewRecorder()
	auth.ServeHTTP(wURLSecret, rURLSecret)
	if wURLSecret.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when query string present on /auth, got %d", wURLSecret.Code)
	}

	// Authenticated Control API (action: api).
	if st := callAuth(MediaMTXAuthRequest{Action: "api", User: "ctrl-svc", Password: "ctrl-pass-super-secret"}); st != http.StatusOK {
		t.Fatalf("expected 200 for valid API auth, got %d", st)
	}
	if st := callAuth(MediaMTXAuthRequest{Action: "api", User: "ctrl-svc", Password: "wrong"}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid API auth, got %d", st)
	}

	pathA := GatewayPath("gw-01", "child-a", "main")
	pathB := GatewayPath("gw-01", "child-b", "main")
	pubUUID := "11111111-1111-1111-1111-111111111111"
	r1UUID := "22222222-2222-2222-2222-222222222222"
	r2UUID := "33333333-3333-3333-3333-333333333333"

	pubGrant, pubTok, err := auth.IssuePublishGrant("gw-01", "aa", "sess-1", "child-a", 1, "main", "stream-1", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r1Grant, r1Tok, err := auth.IssueReadGrant("gw-01", "child-a", 1, "main", "stream-1", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, r2Tok, err := auth.IssueReadGrant("gw-01", "child-a", 1, "main", "stream-1", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1a: missing Bearer
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: pubUUID, Query: ""}); st != http.StatusUnauthorized {
		t.Fatalf("case 1a: expected 401, got %d", st)
	}
	// Extra query param alongside jwt -> denied
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: pubUUID, Query: "jwt=" + pubTok + "&foo=bar"}); st != http.StatusUnauthorized {
		t.Fatalf("extra query param: expected 401, got %d", st)
	}
	// Case 1b: wrong token
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: pubUUID, Query: "jwt=wrong-token"}); st != http.StatusUnauthorized {
		t.Fatalf("case 1b: expected 401, got %d", st)
	}
	// Case 1c: static Basic creds forbidden on gateway paths
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: pubUUID, User: "legacy", Password: "secret"}); st != http.StatusUnauthorized {
		t.Fatalf("case 1c: expected 401, got %d", st)
	}
	// Case 1d: read grant used for publish
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: pubUUID, Query: "jwt=" + r1Tok}); st != http.StatusUnauthorized {
		t.Fatalf("case 1d: expected 401, got %d", st)
	}
	// Case 1e: publish grant used for read
	if st := callAuth(MediaMTXAuthRequest{Action: "read", Path: pathA, Protocol: "webrtc", ID: r1UUID, Query: "jwt=" + pubTok}); st != http.StatusUnauthorized {
		t.Fatalf("case 1e: expected 401, got %d", st)
	}
	// Case 1f: cross-child path mismatch
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathB, Protocol: "webrtc", ID: pubUUID, Query: "jwt=" + pubTok}); st != http.StatusUnauthorized {
		t.Fatalf("case 1f: expected 401, got %d", st)
	}

	// Case 2: valid publish
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: pubUUID, Query: "jwt=" + pubTok}); st != http.StatusOK {
		t.Fatalf("case 2: expected 200, got %d", st)
	}
	ctrl.add(pubUUID, pathA)

	// Case 3: single-use publish replay denied
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: "44444444-4444-4444-4444-444444444444", Query: "jwt=" + pubTok}); st != http.StatusUnauthorized {
		t.Fatalf("case 3: expected 401 on replay, got %d", st)
	}

	// Case 4: two concurrent readers
	if st := callAuth(MediaMTXAuthRequest{Action: "read", Path: pathA, Protocol: "webrtc", ID: r1UUID, Query: "jwt=" + r1Tok}); st != http.StatusOK {
		t.Fatalf("case 4 r1: expected 200, got %d", st)
	}
	ctrl.add(r1UUID, pathA)
	if st := callAuth(MediaMTXAuthRequest{Action: "read", Path: pathA, Protocol: "webrtc", ID: r2UUID, Query: "jwt=" + r2Tok}); st != http.StatusOK {
		t.Fatalf("case 4 r2: expected 200, got %d", st)
	}
	ctrl.add(r2UUID, pathA)

	// Case 5: scoped reader #1 kick leaves publisher & reader #2 alive
	if err := auth.RevokeGrant(context.Background(), r1Grant.GrantID); err != nil {
		t.Fatal(err)
	}
	if _, alive := ctrl.sessions[r1UUID]; alive {
		t.Fatal("case 5: reader #1 should have been kicked")
	}
	if _, alive := ctrl.sessions[pubUUID]; !alive {
		t.Fatal("case 5: publisher must survive reader #1 kick")
	}
	if _, alive := ctrl.sessions[r2UUID]; !alive {
		t.Fatal("case 5: reader #2 must survive reader #1 kick")
	}

	// Case 6: active publisher kick
	if err := auth.RevokeGrant(context.Background(), pubGrant.GrantID); err != nil {
		t.Fatal(err)
	}
	if _, alive := ctrl.sessions[pubUUID]; alive {
		t.Fatal("case 6: publisher should have been kicked")
	}

	// Case 1g: expired grant
	_, expTok, err := auth.IssuePublishGrant("gw-01", "aa", "sess-1", "child-a", 1, "main", "stream-2", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	nowMu.Lock()
	now = now.Add(10 * time.Second)
	nowMu.Unlock()
	if st := callAuth(MediaMTXAuthRequest{Action: "publish", Path: pathA, Protocol: "webrtc", ID: "55555555-5555-5555-5555-555555555555", Query: "jwt=" + expTok}); st != http.StatusUnauthorized {
		t.Fatalf("case 1g: expected 401 on expired grant, got %d", st)
	}

	// Case 7: orphan reconciliation kicks gw/* session without active grant
	orphanUUID := "66666666-6666-6666-6666-666666666666"
	ctrl.add(orphanUUID, pathA)
	kicked, err := auth.ReconcileOrphans(context.Background())
	if err != nil || kicked < 1 {
		t.Fatalf("case 7: expected >= 1 orphan kicked, got kicked=%d err=%v", kicked, err)
	}
	if _, alive := ctrl.sessions[orphanUUID]; alive {
		t.Fatal("case 7: orphan session should have been kicked")
	}

	// Verify NO sanitized event ever contains a raw token or query string
	eventsMu.Lock()
	for _, ev := range events {
		raw, _ := json.Marshal(ev)
		s := string(raw)
		if strings.Contains(s, pubTok) || strings.Contains(s, r1Tok) || strings.Contains(s, "jwt=") {
			t.Fatalf("redaction violation in event: %s", s)
		}
	}
	eventsMu.Unlock()
}

func TestEdgeRawQueryRejectionAndFailedKickQuarantine(t *testing.T) {
	// Edge proxy middleware rejects any raw ? query string before MediaMTX
	h := RejectRawQueryStringMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	wBad := httptest.NewRecorder()
	h.ServeHTTP(wBad, httptest.NewRequest(http.MethodPost, "/gw/gw-01/child/c1/main/whip?jwt=forbidden", nil))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for raw ? query string, got %d", wBad.Code)
	}
	wGood := httptest.NewRecorder()
	h.ServeHTTP(wGood, httptest.NewRequest(http.MethodPost, "/gw/gw-01/child/c1/main/whip", nil))
	if wGood.Code != http.StatusCreated {
		t.Fatalf("expected 201 for clean path, got %d", wGood.Code)
	}

	// Failed kick quarantines path and blocks new grants until cleared
	ctrl := newFakeControlClient()
	ctrl.failKick = true
	quarantined := ""
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true,
		APIUsername:                  "ctrl-svc",
		APIPassword:                  "ctrl-pass-super-secret",
		ControlClient:                ctrl,
		OnQuarantine:                 func(path, _, _ string) { quarantined = path },
	})
	if err != nil {
		t.Fatal(err)
	}
	g, tok, err := auth.IssuePublishGrant("gw-01", "aa", "sess-1", "c1", 1, "main", "s1", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, GatewayMediaAuthRoute, bytes.NewReader([]byte(`{"action":"publish","path":"gw/gw-01/child/c1/main","protocol":"webrtc","id":"77777777-7777-7777-7777-777777777777","query":"jwt=`+tok+`"}`)))
	w := httptest.NewRecorder()
	auth.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if err := auth.RevokeGrant(context.Background(), g.GrantID); err == nil {
		t.Fatal("expected kick failure error")
	}
	if !auth.IsQuarantined(g.Path) || quarantined != g.Path {
		t.Fatal("expected path to be quarantined after failed kick")
	}
	if _, _, err := auth.IssuePublishGrant("gw-01", "aa", "sess-1", "c1", 1, "main", "s2", 60*time.Second); err == nil {
		t.Fatal("expected new grant on quarantined path to be blocked")
	}
	auth.ClearQuarantine(g.Path)
	if _, _, err := auth.IssuePublishGrant("gw-01", "aa", "sess-1", "c1", 1, "main", "s2", 60*time.Second); err != nil {
		t.Fatalf("expected grant after quarantine clear to succeed: %v", err)
	}
}
