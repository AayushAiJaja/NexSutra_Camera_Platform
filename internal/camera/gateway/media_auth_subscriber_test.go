package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type fakeSubscriberControlClient struct {
	mu       sync.Mutex
	kicked   []string
	kickErr  error
	sessions []MediaMTXWebRTCSession
	listErr  error
}

func (f *fakeSubscriberControlClient) ListWebRTCSessions(context.Context) ([]MediaMTXWebRTCSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]MediaMTXWebRTCSession, len(f.sessions))
	copy(out, f.sessions)
	return out, nil
}

func (f *fakeSubscriberControlClient) KickWebRTCSession(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kickErr != nil {
		return f.kickErr
	}
	f.kicked = append(f.kicked, sessionID)
	return nil
}

func TestSubscriberGrantLifecycleRealAuthority(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	// Issue two independent subscriber grants + one publisher grant on the same camera path.
	g1, tok1, err := auth.IssueSubscriberReadGrant("gw-1", "child-1", 2, "main", "st-1", "sub-1", "tenant-a", "child-1", "sess-1", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, tok2, err := auth.IssueSubscriberReadGrant("gw-1", "child-1", 2, "main", "st-1", "sub-2", "tenant-a", "child-1", "sess-2", 120*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, pubTok, err := auth.IssuePublishGrant("gw-1", "fp-1", "gw-sess-1", "child-1", 2, "main", "st-pub", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	// Stale binding revision check denies redemption (R1).
	auth.SetBindingValidator(func(gw, child string, rev int64) bool {
		return gw == "gw-1" && child == "child-1" && rev == 3
	})
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g1.Path, Protocol: "webrtc",
		ID: "11111111-1111-1111-1111-111111111111", Query: "jwt=" + tok1,
	}); ok || reason != "binding_revoked_or_stale" {
		t.Fatalf("expected binding_revoked_or_stale, got ok=%v reason=%q", ok, reason)
	}

	// Restore active binding revision 2 -> all three redeem on their own session IDs.
	auth.SetBindingValidator(func(gw, child string, rev int64) bool {
		return gw == "gw-1" && child == "child-1" && rev == 2
	})
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g1.Path, Protocol: "webrtc",
		ID: "11111111-1111-1111-1111-111111111111", Query: "jwt=" + tok1,
	}); !ok {
		t.Fatalf("expected tok1 authorized, got %q", reason)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g1.Path, Protocol: "webrtc",
		ID: "22222222-2222-2222-2222-222222222222", Query: "jwt=" + tok2,
	}); !ok {
		t.Fatalf("expected tok2 authorized, got %q", reason)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "publish", Path: g1.Path, Protocol: "webrtc",
		ID: "99999999-9999-9999-9999-999999999999", Query: "jwt=" + pubTok,
	}); !ok {
		t.Fatalf("expected pubTok authorized, got %q", reason)
	}

	// Subscriber grant is bound to a single WebRTC session ID (R2):
	// same-session retry allowed, different session ID rejected.
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g1.Path, Protocol: "webrtc",
		ID: "22222222-2222-2222-2222-222222222222", Query: "jwt=" + tok2,
	}); !ok {
		t.Fatalf("expected same-session retry allowed for tok2, got %q", reason)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g1.Path, Protocol: "webrtc",
		ID: "44444444-4444-4444-4444-444444444444", Query: "jwt=" + tok2,
	}); ok || reason != "subscriber_grant_replayed" {
		t.Fatalf("expected subscriber_grant_replayed, got ok=%v reason=%q", ok, reason)
	}

	// Logout revocation kicks ONLY sess-1; sess-2 remains valid on its session ID.
	if err := auth.RevokeByBFFSession(context.Background(), "sess-1"); err != nil {
		t.Fatalf("RevokeByBFFSession: %v", err)
	}
	if len(ctrl.kicked) != 1 || ctrl.kicked[0] != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("expected only sess-1 kicked, got %v", ctrl.kicked)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g1.Path, Protocol: "webrtc",
		ID: "11111111-1111-1111-1111-111111111111", Query: "jwt=" + tok1,
	}); ok || reason != "grant_revoked" {
		t.Fatalf("expected tok1 revoked, got ok=%v reason=%q", ok, reason)
	}

	// Advance past tok2 & pubTok expiry -> SweepExpired kicks ONLY subscriber sess-2,
	// removes ALL expired bearer hashes, and RETAINS active publisher grant so explicit
	// child/gateway revocation can still terminate it (F2, F3, R3).
	ctrl.mu.Lock()
	ctrl.sessions = []MediaMTXWebRTCSession{{ID: "99999999-9999-9999-9999-999999999999", Path: g1.Path, State: "publish"}}
	ctrl.mu.Unlock()
	now = now.Add(121 * time.Second)
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if len(ctrl.kicked) != 2 || ctrl.kicked[1] != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("expected exact expiry kick for sess-2 only (not publisher), got %v", ctrl.kicked)
	}
	auth.mu.Lock()
	remainingGrants, remainingHashes := len(auth.grants), len(auth.grantByHash)
	auth.mu.Unlock()
	if remainingHashes != 0 || remainingGrants != 1 {
		t.Fatalf("expected 0 hashes and 1 retained active publisher grant, got grants=%d hashes=%d", remainingGrants, remainingHashes)
	}
	// Explicit revocation after bearer expiry still terminates the active publisher session!
	if err := auth.RevokeChildMedia(context.Background(), "gw-1", "child-1"); err != nil {
		t.Fatalf("RevokeChildMedia after expiry: %v", err)
	}
	if len(ctrl.kicked) != 3 || ctrl.kicked[2] != "99999999-9999-9999-9999-999999999999" {
		t.Fatalf("expected publisher session kicked on explicit revocation, got %v", ctrl.kicked)
	}

	// Failed kick quarantines path and returns error.
	ctrl.kickErr = errors.New("mediamtx down")
	g3, tok3, err := auth.IssueSubscriberReadGrant("gw-1", "child-2", 2, "main", "st-2", "sub-3", "tenant-a", "child-2", "sess-3", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	auth.SetBindingValidator(nil)
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g3.Path, Protocol: "webrtc",
		ID: "55555555-5555-5555-5555-555555555555", Query: "jwt=" + tok3,
	}); !ok {
		t.Fatalf("expected tok3 authorized, got %q", reason)
	}
	if err := auth.RevokeByPrincipalCamera(context.Background(), "sub-3", "tenant-a", "child-2"); err == nil {
		t.Fatalf("expected error on failed kick")
	}
	auth.mu.Lock()
	quarantined := len(auth.quarantineReasons[g3.Path]) > 0
	auth.mu.Unlock()
	if !quarantined {
		t.Fatalf("expected path %q quarantined after failed kick", g3.Path)
	}

	// Without ControlClient, SweepExpired returns error for active expired subscriber grant (R4).
	noCtrlAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	g4, tok4, err := noCtrlAuth.IssueSubscriberReadGrant("gw-1", "child-3", 1, "main", "st-3", "sub-4", "tenant-a", "child-3", "sess-4", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := noCtrlAuth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g4.Path, Protocol: "webrtc",
		ID: "66666666-6666-6666-6666-666666666666", Query: "jwt=" + tok4,
	}); !ok {
		t.Fatalf("expected tok4 authorized, got %q", reason)
	}
	now = now.Add(15 * time.Second)
	if err := noCtrlAuth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected SweepExpired error when ControlClient is nil for active subscriber grant")
	}

	// Expiry kick failure quarantines path, and successful retry clears expiry_kick_failed quarantine (R2).
	retryCtrl := &fakeSubscriberControlClient{kickErr: errors.New("temporary outage")}
	retryAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  retryCtrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	g5, tok5, err := retryAuth.IssueSubscriberReadGrant("gw-1", "child-4", 1, "main", "st-4", "sub-5", "tenant-a", "child-4", "sess-5", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := retryAuth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g5.Path, Protocol: "webrtc",
		ID: "77777777-7777-7777-7777-777777777777", Query: "jwt=" + tok5,
	}); !ok {
		t.Fatalf("expected tok5 authorized, got %q", reason)
	}
	now = now.Add(15 * time.Second)
	if err := retryAuth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected SweepExpired error on first failed kick")
	}
	retryAuth.mu.Lock()
	qReason := retryAuth.quarantineReasons[g5.Path]["77777777-7777-7777-7777-777777777777"]
	retryAuth.mu.Unlock()
	if qReason != "expiry_kick_failed" {
		t.Fatalf("expected expiry_kick_failed quarantine, got %q", qReason)
	}
	retryCtrl.kickErr = nil
	if err := retryAuth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("expected SweepExpired retry to succeed, got %v", err)
	}
	retryAuth.mu.Lock()
	stillQuarantined := len(retryAuth.quarantineReasons[g5.Path]) > 0
	retryAuth.mu.Unlock()
	if stillQuarantined {
		t.Fatalf("expected expiry_kick_failed quarantine cleared after successful retry kick")
	}

	// Failed expiry kick followed by successful RevokeByBFFSession clears quarantine
	// even when an expired publisher grant remains active on the same path (R1, R2).
	mixedCtrl := &fakeSubscriberControlClient{kickErr: errors.New("temporary outage")}
	mixedAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  mixedCtrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	g6, tok6, err := mixedAuth.IssueSubscriberReadGrant("gw-1", "child-5", 1, "main", "st-5", "sub-6", "tenant-a", "child-5", "sess-6", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, pub6Tok, err := mixedAuth.IssuePublishGrant("gw-1", "fp-6", "gw-sess-6", "child-5", 1, "main", "st-pub-6", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := mixedAuth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g6.Path, Protocol: "webrtc",
		ID: "88888888-8888-8888-8888-888888888888", Query: "jwt=" + tok6,
	}); !ok {
		t.Fatalf("expected tok6 authorized, got %q", reason)
	}
	if ok, reason := mixedAuth.evaluate(MediaMTXAuthRequest{
		Action: "publish", Path: g6.Path, Protocol: "webrtc",
		ID: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Query: "jwt=" + pub6Tok,
	}); !ok {
		t.Fatalf("expected pub6Tok authorized, got %q", reason)
	}
	now = now.Add(15 * time.Second)
	if err := mixedAuth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected SweepExpired error on failed kick")
	}
	mixedAuth.mu.Lock()
	mixedQReason := mixedAuth.quarantineReasons[g6.Path]["88888888-8888-8888-8888-888888888888"]
	mixedAuth.mu.Unlock()
	if mixedQReason != "expiry_kick_failed" {
		t.Fatalf("expected expiry_kick_failed quarantine before logout, got %q", mixedQReason)
	}
	mixedCtrl.kickErr = nil
	if err := mixedAuth.RevokeByBFFSession(context.Background(), "sess-6"); err != nil {
		t.Fatalf("expected RevokeByBFFSession recovery to succeed, got %v", err)
	}
	if len(mixedCtrl.kicked) != 1 || mixedCtrl.kicked[0] != "88888888-8888-8888-8888-888888888888" {
		t.Fatalf("expected exact kick target for sess-6, got %v", mixedCtrl.kicked)
	}
	mixedAuth.mu.Lock()
	mixedStillQ := len(mixedAuth.quarantineReasons[g6.Path]) > 0
	mixedAuth.mu.Unlock()
	if mixedStillQ {
		t.Fatalf("expected expiry_kick_failed quarantine cleared after successful logout revocation even with active expired publisher")
	}
	// Old token remains denied and fresh issuance succeeds after recovery (R3).
	if ok, _ := mixedAuth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g6.Path, Protocol: "webrtc",
		ID: "88888888-8888-8888-8888-888888888888", Query: "jwt=" + tok6,
	}); ok {
		t.Fatalf("expected old tok6 denied after recovery")
	}
	if _, _, err := mixedAuth.IssueSubscriberReadGrant("gw-1", "child-5", 1, "main", "st-5", "sub-6", "tenant-a", "child-5", "sess-7", 30*time.Second); err != nil {
		t.Fatalf("expected fresh grant issuance after quarantine cleared, got %v", err)
	}
}

func TestQuarantineReasonsIndependentAcrossConcurrentFailures(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{kickErr: errors.New("mediamtx outage")}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	gSub, subTok, err := auth.IssueSubscriberReadGrant("gw-1", "child-6", 1, "main", "st-6", "sub-6", "tenant-a", "child-6", "sess-6", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, pubTok, err := auth.IssuePublishGrant("gw-1", "fp-6", "gw-sess-6", "child-6", 1, "main", "st-pub-6", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	subSID := "11111111-1111-1111-1111-111111111111"
	pubSID := "22222222-2222-2222-2222-222222222222"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: gSub.Path, Protocol: "webrtc", ID: subSID, Query: "jwt=" + subTok}); !ok {
		t.Fatalf("expected subTok authorized, got %q", reason)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "publish", Path: gSub.Path, Protocol: "webrtc", ID: pubSID, Query: "jwt=" + pubTok}); !ok {
		t.Fatalf("expected pubTok authorized, got %q", reason)
	}

	// Both subscriber expiry kick and explicit publisher revocation kick fail on the same path.
	now = now.Add(15 * time.Second)
	if err := auth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected SweepExpired error")
	}
	if err := auth.RevokeChildMedia(context.Background(), "gw-1", "child-6"); err == nil {
		t.Fatalf("expected RevokeChildMedia error")
	}
	auth.mu.Lock()
	subReason := auth.quarantineReasons[gSub.Path][subSID]
	pubReason := auth.quarantineReasons[gSub.Path][pubSID]
	auth.mu.Unlock()
	if subReason != "expiry_kick_failed" || pubReason != "kick_failed" {
		t.Fatalf("expected independent quarantine reasons, got sub=%q pub=%q", subReason, pubReason)
	}

	// Resolving ONLY the subscriber session must NOT clear the path quarantine while publisher kick is unresolved.
	ctrl.kickErr = nil
	if err := auth.RevokeByBFFSession(context.Background(), "sess-6"); err != nil {
		t.Fatalf("RevokeByBFFSession: %v", err)
	}
	if !auth.IsQuarantined(gSub.Path) {
		t.Fatalf("expected path %q to remain quarantined until publisher kick succeeds", gSub.Path)
	}
	auth.mu.Lock()
	if _, subStill := auth.quarantineReasons[gSub.Path][subSID]; subStill {
		auth.mu.Unlock()
		t.Fatalf("expected subscriber quarantine entry cleared")
	}
	if auth.quarantineReasons[gSub.Path][pubSID] != "kick_failed" {
		got := auth.quarantineReasons[gSub.Path][pubSID]
		auth.mu.Unlock()
		t.Fatalf("expected publisher kick_failed entry preserved, got %q", got)
	}
	auth.mu.Unlock()

	// Resolving the publisher session now clears the path quarantine completely.
	if err := auth.RevokeChildMedia(context.Background(), "gw-1", "child-6"); err != nil {
		t.Fatalf("RevokeChildMedia retry: %v", err)
	}
	if auth.IsQuarantined(gSub.Path) {
		t.Fatalf("expected path %q quarantine cleared once all failed kicks resolved", gSub.Path)
	}
}

func TestPreExpiryRevocationDeniesRedemptionAsRevoked(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	g, tok, err := auth.IssueSubscriberReadGrant("gw-1", "child-7", 1, "main", "st-7", "sub-7", "tenant-a", "child-7", "sess-7", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.RevokeByPrincipalCamera(context.Background(), "sub-7", "tenant-a", "child-7"); err != nil {
		t.Fatalf("RevokeByPrincipalCamera: %v", err)
	}
	// Still well before ExpiresAt, redemption must fail with grant_revoked.
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g.Path, Protocol: "webrtc",
		ID: "33333333-3333-3333-3333-333333333333", Query: "jwt=" + tok,
	}); ok || reason != "grant_revoked" {
		t.Fatalf("expected grant_revoked before expiry, got ok=%v reason=%q", ok, reason)
	}
}

func TestDelayedKickFailureDoesNotLeaveStaleQuarantine(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	g, tok, err := auth.IssueSubscriberReadGrant("gw-1", "child-8", 1, "main", "st-8", "sub-8", "tenant-a", "child-8", "sess-8", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	sid := "44444444-4444-4444-4444-444444444444"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g.Path, Protocol: "webrtc", ID: sid, Query: "jwt=" + tok,
	}); !ok {
		t.Fatalf("expected tok authorized, got %q", reason)
	}
	// First revocation succeeds and removes sid from g.mediaSessionIDs.
	if err := auth.RevokeByBFFSession(context.Background(), "sess-8"); err != nil {
		t.Fatalf("RevokeByBFFSession: %v", err)
	}
	// Delayed failure reported for the already-removed session must NOT quarantine the path.
	auth.quarantineIfSessionActive(g.GrantID, g.Path, sid, "expiry_kick_failed")
	if auth.IsQuarantined(g.Path) {
		t.Fatalf("expected delayed failure for inactive session not to quarantine path %q", g.Path)
	}
}

func TestBindingIdentityRejectsReplacementAtSameRevision(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	activeBindingID := "binding-orig"
	auth.SetBindingIdentityValidator(func(gw, child, bindingID string, rev int64) bool {
		return gw == "gw-1" && child == "child-r1" && bindingID == activeBindingID && rev == 1
	})

	g, tok, err := auth.IssueSubscriberReadGrantWithBinding(
		"gw-1", "child-r1", "binding-orig", 1, "main", "st-r1",
		"sub-1", "tenant-a", "child-r1", "sess-r1", 60*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	// While original binding is active, redemption succeeds.
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g.Path, Protocol: "webrtc",
		ID: "11111111-1111-1111-1111-111111111111", Query: "jwt=" + tok,
	}); !ok {
		t.Fatalf("expected original binding grant authorized, got %q", reason)
	}
	// Replace binding with a new BindingID reusing revision 1 -> old grant MUST be denied.
	activeBindingID = "binding-replacement"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: g.Path, Protocol: "webrtc",
		ID: "11111111-1111-1111-1111-111111111111", Query: "jwt=" + tok,
	}); ok || reason != "binding_revoked_or_stale" {
		t.Fatalf("expected binding_revoked_or_stale after replacement reusing revision 1, got ok=%v reason=%q", ok, reason)
	}
}

func TestSubscriberGrantRevokedWhenBFFSessionExpiresWithoutBrowserRequest(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	validSessions := map[string]bool{"sess-live": true, "sess-unredeemed": true}
	auth.SetSessionValidator(func(_ context.Context, bffSessionID string, _ time.Time) bool {
		return validSessions[bffSessionID]
	})

	gLive, tokLive, err := auth.IssueSubscriberReadGrant(
		"gw-1", "child-r2", 1, "main", "st-r2",
		"sub-1", "tenant-a", "child-r2", "sess-live", 300*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	gUnred, tokUnred, err := auth.IssueSubscriberReadGrant(
		"gw-1", "child-r2", 1, "main", "st-r2",
		"sub-2", "tenant-a", "child-r2", "sess-unredeemed", 300*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	liveSID := "55555555-5555-5555-5555-555555555555"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: gLive.Path, Protocol: "webrtc", ID: liveSID, Query: "jwt=" + tokLive,
	}); !ok {
		t.Fatalf("expected tokLive authorized while BFF session active, got %q", reason)
	}

	// Expire both BFF sessions well before grant.ExpiresAt.
	validSessions["sess-live"] = false
	validSessions["sess-unredeemed"] = false

	// Unredeemed grant must be denied immediately with session_expired.
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: gUnred.Path, Protocol: "webrtc",
		ID: "66666666-6666-6666-6666-666666666666", Query: "jwt=" + tokUnred,
	}); ok || reason != "session_expired" {
		t.Fatalf("expected session_expired for invalid BFF session, got ok=%v reason=%q", ok, reason)
	}

	// SweepExpired must revoke and actively kick liveSID with NO browser request.
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if len(ctrl.kicked) != 1 || ctrl.kicked[0] != liveSID {
		t.Fatalf("expected SweepExpired to kick %s on BFF session expiry, got %v", liveSID, ctrl.kicked)
	}
	// Before original grant expiry, revoked records and hashes remain for grant_revoked evidence.
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "read", Path: gLive.Path, Protocol: "webrtc", ID: liveSID, Query: "jwt=" + tokLive,
	}); ok || reason != "grant_revoked" {
		t.Fatalf("expected grant_revoked before expiry, got ok=%v reason=%q", ok, reason)
	}
	// Once past original expiry, SweepExpired prunes BOTH grants and grantByHash.
	now = now.Add(301 * time.Second)
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("post-expiry SweepExpired: %v", err)
	}
	auth.mu.Lock()
	_, liveStillPresent := auth.grants[gLive.GrantID]
	_, unredStillPresent := auth.grants[gUnred.GrantID]
	remainingHashes := len(auth.grantByHash)
	auth.mu.Unlock()
	if liveStillPresent || unredStillPresent || remainingHashes != 0 {
		t.Fatalf("expected both grants and hashes pruned after expiry sweep, got live=%v unred=%v hashes=%d", liveStillPresent, unredStillPresent, remainingHashes)
	}
}

func TestPreExpirySubscriberKickRetryClearsQuarantineAndCollectsAtExpiry(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{kickErr: errors.New("temporary outage")}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	validSessions := map[string]bool{"sess-retry": true}
	auth.SetSessionValidator(func(_ context.Context, id string, _ time.Time) bool { return validSessions[id] })

	g, tok, err := auth.IssueSubscriberReadGrant("gw-1", "child-r2x", 1, "main", "st-r2x", "sub-1", "tenant-a", "child-r2x", "sess-retry", 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	sid := "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: g.Path, Protocol: "webrtc", ID: sid, Query: "jwt=" + tok}); !ok {
		t.Fatalf("authorize: %q", reason)
	}
	validSessions["sess-retry"] = false
	if err := auth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected error on failed pre-expiry kick")
	}
	if !auth.IsQuarantined(g.Path) {
		t.Fatalf("expected path quarantined after failed pre-expiry kick")
	}
	// Retry succeeds -> quarantine cleared, replay still returns grant_revoked until expiry.
	ctrl.kickErr = nil
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("retry SweepExpired: %v", err)
	}
	if auth.IsQuarantined(g.Path) {
		t.Fatalf("expected quarantine cleared after successful retry kick")
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: g.Path, Protocol: "webrtc", ID: sid, Query: "jwt=" + tok}); ok || reason != "grant_revoked" {
		t.Fatalf("expected grant_revoked after pre-expiry retry kick, got ok=%v reason=%q", ok, reason)
	}
	// After original expiry, BOTH grant and token hash are collected.
	now = now.Add(301 * time.Second)
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("expiry SweepExpired: %v", err)
	}
	auth.mu.Lock()
	remainingGrants, remainingHashes := len(auth.grants), len(auth.grantByHash)
	auth.mu.Unlock()
	if remainingGrants != 0 || remainingHashes != 0 {
		t.Fatalf("expected 0 grants and 0 hashes after expiry, got grants=%d hashes=%d", remainingGrants, remainingHashes)
	}
}

func TestSweepExpiredReconcilesDisconnectedPublisherSessions(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	gAlive, tokAlive, err := auth.IssuePublishGrant("gw-1", "fp-a", "gw-a", "child-r3a", 1, "main", "st-a", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	gGone, tokGone, err := auth.IssuePublishGrant("gw-1", "fp-g", "gw-g", "child-r3g", 1, "main", "st-g", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	aliveSID := "77777777-7777-7777-7777-777777777777"
	goneSID := "88888888-8888-8888-8888-888888888888"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "publish", Path: gAlive.Path, Protocol: "webrtc", ID: aliveSID, Query: "jwt=" + tokAlive}); !ok {
		t.Fatalf("tokAlive: %q", reason)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "publish", Path: gGone.Path, Protocol: "webrtc", ID: goneSID, Query: "jwt=" + tokGone}); !ok {
		t.Fatalf("tokGone: %q", reason)
	}

	// Only aliveSID remains active in MediaMTX; goneSID disconnected normally.
	ctrl.sessions = []MediaMTXWebRTCSession{{ID: aliveSID, Path: gAlive.Path, State: "publish"}}
	now = now.Add(60 * time.Second)
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if len(ctrl.kicked) != 0 {
		t.Fatalf("expected no kicks on expired publisher grants, got %v", ctrl.kicked)
	}
	auth.mu.Lock()
	_, aliveKept := auth.grants[gAlive.GrantID]
	_, goneKept := auth.grants[gGone.GrantID]
	auth.mu.Unlock()
	if !aliveKept || goneKept {
		t.Fatalf("expected alive publisher kept (%v) and disconnected publisher pruned (%v)", aliveKept, goneKept)
	}
}

func TestHTTPControlClientPaginationAndIncompletePreservesTracking(t *testing.T) {
	page2SID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	var (
		mu       sync.Mutex
		kicked   []string
		mode     = "paginated"
		itemJSON = func(id, path, state string) MediaMTXWebRTCSession {
			return MediaMTXWebRTCSession{ID: id, Path: path, State: state}
		}
	)
	intPtr := func(v int) *int { return &v }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v3/webrtcsessions/kick/"+page2SID {
			mu.Lock()
			kicked = append(kicked, page2SID)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/v3/webrtcsessions/list" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		curMode := mode
		mu.Unlock()
		switch curMode {
		case "missing_items":
			_, _ = w.Write([]byte(`{"itemCount":0,"pageCount":0}`))
		case "missing_counts":
			_, _ = w.Write([]byte(`{"items":[]}`))
		case "null_counts":
			_, _ = w.Write([]byte(`{"itemCount":null,"pageCount":null,"items":[]}`))
		case "bad_count":
			_, _ = w.Write([]byte(`{"itemCount":2,"pageCount":1,"items":[]}`))
		case "paginated":
			page := r.URL.Query().Get("page")
			if page == "0" {
				items := make([]MediaMTXWebRTCSession, 0, mediaMTXListPageSize)
				for i := 0; i < mediaMTXListPageSize; i++ {
					items = append(items, itemJSON(fmt.Sprintf("00000000-0000-0000-0000-%012d", i+1), "gw/other/child/c/main", "read"))
				}
				_ = json.NewEncoder(w).Encode(mediaMTXWebRTCSessionPage{ItemCount: intPtr(101), PageCount: intPtr(2), Items: items})
				return
			}
			if page == "1" {
				_ = json.NewEncoder(w).Encode(mediaMTXWebRTCSessionPage{
					ItemCount: intPtr(101),
					PageCount: intPtr(2),
					Items:     []MediaMTXWebRTCSession{itemJSON(page2SID, "gw/gw-1/child/child-p2/main", "publish")},
				})
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	ctrl, err := NewHTTPControlClient(srv.URL, "api", "secret")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	g, tok, err := auth.IssuePublishGrant("gw-1", "fp-p2", "gw-p2", "child-p2", 1, "main", "st-p2", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "publish", Path: g.Path, Protocol: "webrtc", ID: page2SID, Query: "jwt=" + tok}); !ok {
		t.Fatalf("publish authorize: %q", reason)
	}
	now = now.Add(60 * time.Second)

	// 1. Live publisher on page 2 remains tracked after SweepExpired.
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("paginated SweepExpired: %v", err)
	}
	auth.mu.Lock()
	_, stillTracked := auth.grants[g.GrantID]
	auth.mu.Unlock()
	if !stillTracked {
		t.Fatalf("expected page-2 live publisher grant to remain tracked")
	}

	// 2. Incomplete responses (including missing/null counts) fail and preserve both tracking and quarantine.
	auth.quarantineIfSessionActive(g.GrantID, g.Path, page2SID, "kick_failed")
	for _, badMode := range []string{"missing_items", "missing_counts", "null_counts", "bad_count"} {
		mu.Lock()
		mode = badMode
		mu.Unlock()
		if err := auth.SweepExpired(context.Background()); err == nil {
			t.Fatalf("expected SweepExpired error for mode %q", badMode)
		}
		if !auth.IsQuarantined(g.Path) {
			t.Fatalf("expected quarantine preserved after incomplete list (%s)", badMode)
		}
		auth.mu.Lock()
		_, kept := auth.grants[g.GrantID]
		auth.mu.Unlock()
		if !kept {
			t.Fatalf("expected grant preserved after incomplete list (%s)", badMode)
		}
	}

	// 3. Explicit revocation still terminates the live page-2 publisher.
	if err := auth.RevokeChildMedia(context.Background(), "gw-1", "child-p2"); err != nil {
		t.Fatalf("RevokeChildMedia: %v", err)
	}
	mu.Lock()
	gotKicked := append([]string(nil), kicked...)
	mu.Unlock()
	if len(gotKicked) != 1 || gotKicked[0] != page2SID {
		t.Fatalf("expected page-2 publisher %s kicked, got %v", page2SID, gotKicked)
	}
}

func TestSweepExpiredDoesNotStarveExpiredKickUnderSlowValidation(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	var kickObservedBeforeValidation bool
	var validationCalled bool
	auth.SetSessionValidator(func(ctx context.Context, _ string, _ time.Time) bool {
		validationCalled = true
		ctrl.mu.Lock()
		kickObservedBeforeValidation = len(ctrl.kicked) == 1
		ctrl.mu.Unlock()
		<-ctx.Done()
		return true
	})

	gExp, tokExp, err := auth.IssueSubscriberReadGrant("gw-1", "child-s1", 1, "main", "st-s1", "sub-1", "tenant-a", "child-s1", "sess-exp", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	gAct, tokAct, err := auth.IssueSubscriberReadGrant("gw-1", "child-s1", 1, "main", "st-s1", "sub-2", "tenant-a", "child-s1", "sess-act", 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	expSID := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	actSID := "dddddddd-dddd-dddd-dddd-dddddddddddd"
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: gExp.Path, Protocol: "webrtc", ID: expSID, Query: "jwt=" + tokExp}); !ok {
		t.Fatalf("tokExp: %q", reason)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: gAct.Path, Protocol: "webrtc", ID: actSID, Query: "jwt=" + tokAct}); !ok {
		t.Fatalf("tokAct: %q", reason)
	}

	now = now.Add(20 * time.Second)
	err = auth.SweepExpired(context.Background())
	if err == nil {
		t.Fatalf("expected SweepExpired error when BFF validation budget expires")
	}
	if !validationCalled || !kickObservedBeforeValidation {
		t.Fatalf("expected expired subscriber kicked before slow BFF validation (called=%v, kickedFirst=%v)", validationCalled, kickObservedBeforeValidation)
	}
	ctrl.mu.Lock()
	defer ctrl.mu.Unlock()
	if len(ctrl.kicked) != 1 || ctrl.kicked[0] != expSID {
		t.Fatalf("expected expired session %s kicked, got %v", expSID, ctrl.kicked)
	}
}

func TestExplicitlyRevokedUnexpiredGrantPreservesRevokedReasonAcrossSweep(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	g, tok, err := auth.IssuePublishGrant("gw-1", "fp-r4", "gw-r4", "child-r4", 1, "main", "st-r4", 120*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.RevokeGrant(context.Background(), g.GrantID); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}
	// Run sweep while grant is still unexpired -> must preserve grant_revoked evidence.
	if err := auth.SweepExpired(context.Background()); err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if ok, reason := auth.evaluate(MediaMTXAuthRequest{
		Action: "publish", Path: g.Path, Protocol: "webrtc",
		ID: "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee", Query: "jwt=" + tok,
	}); ok || reason != "grant_revoked" {
		t.Fatalf("expected grant_revoked after sweep of unexpired revoked grant, got ok=%v reason=%q", ok, reason)
	}
}

func TestSweepExpiredValidationCursorAdvancesPastTimeout(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, tc := range []struct {
		sess string
		sid  string
	}{
		{"sess-c", "33333333-3333-3333-3333-333333333333"},
		{"sess-a", "11111111-1111-1111-1111-111111111111"},
		{"sess-b", "22222222-2222-2222-2222-222222222222"},
	} {
		g, tok, err := auth.IssueSubscriberReadGrant("gw-1", "child-cur", 1, "main", "st-cur", "sub", "tenant-a", "child-cur", tc.sess, 300*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: g.Path, Protocol: "webrtc", ID: tc.sid, Query: "jwt=" + tok}); !ok {
			t.Fatalf("authorize %s: %q", tc.sess, reason)
		}
	}
	auth.SetSessionValidator(func(ctx context.Context, id string, _ time.Time) bool {
		order = append(order, id)
		if id == "sess-a" {
			<-ctx.Done()
			return true
		}
		return id != "sess-b"
	})

	// Sweep 1: starts at sorted first entry (sess-a), times out, advances cursor to sess-b.
	if err := auth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected timeout error on sweep 1")
	}
	if len(order) != 1 || order[0] != "sess-a" {
		t.Fatalf("expected sweep 1 to stall on sess-a, got %v", order)
	}

	// Sweep 2: resumes at sess-b, kicks expired sess-b, checks valid sess-c, stalls on sess-a.
	order = nil
	if err := auth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected timeout error when sweep 2 wraps to sess-a")
	}
	if len(order) != 3 || order[0] != "sess-b" || order[1] != "sess-c" || order[2] != "sess-a" {
		t.Fatalf("expected deterministic wrapped order [sess-b sess-c sess-a], got %v", order)
	}
	ctrl.mu.Lock()
	defer ctrl.mu.Unlock()
	if len(ctrl.kicked) != 1 || ctrl.kicked[0] != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("expected sess-b kicked on sweep 2, got %v", ctrl.kicked)
	}
}

func TestSweepExpiredValidationCursorResumesPartialBudgetTimeout(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ctrl := &fakeSubscriberControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: "0123456789abcdef0123456789abcdef",
		APIUsername:    "api",
		APIPassword:    "api-secret",
		ControlClient:  ctrl,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		sess string
		sid  string
	}{
		{"sess-a", "11111111-1111-1111-1111-111111111111"},
		{"sess-b", "22222222-2222-2222-2222-222222222222"},
	} {
		g, tok, err := auth.IssueSubscriberReadGrant("gw-1", "child-pb", 1, "main", "st-pb", "sub", "tenant-a", "child-pb", tc.sess, 300*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if ok, reason := auth.evaluate(MediaMTXAuthRequest{Action: "read", Path: g.Path, Protocol: "webrtc", ID: tc.sid, Query: "jwt=" + tok}); !ok {
			t.Fatalf("authorize %s: %q", tc.sess, reason)
		}
	}
	var order []string
	auth.SetSessionValidator(func(ctx context.Context, id string, _ time.Time) bool {
		order = append(order, id)
		d := 1200 * time.Millisecond
		if id == "sess-b" {
			d = 1000 * time.Millisecond
		}
		select {
		case <-time.After(d):
			return id != "sess-b"
		case <-ctx.Done():
			return true
		}
	})

	// Sweep 1: sess-a finishes (1.2s), sess-b times out on remaining 0.8s budget.
	// Cursor MUST land on sess-b (index 1), NOT wrap back to sess-a (index 0).
	if err := auth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected partial-budget timeout error on sweep 1")
	}
	if len(order) != 2 || order[0] != "sess-a" || order[1] != "sess-b" {
		t.Fatalf("expected sweep 1 order [sess-a sess-b], got %v", order)
	}

	// Sweep 2: resumes directly at sess-b with a fresh 2s budget, detects expiry, kicks sess-b.
	order = nil
	if err := auth.SweepExpired(context.Background()); err == nil {
		t.Fatalf("expected timeout error when sweep 2 wraps to sess-a")
	}
	if len(order) != 2 || order[0] != "sess-b" || order[1] != "sess-a" {
		t.Fatalf("expected sweep 2 to resume at sess-b [sess-b sess-a], got %v", order)
	}
	ctrl.mu.Lock()
	defer ctrl.mu.Unlock()
	if len(ctrl.kicked) != 1 || ctrl.kicked[0] != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("expected expired sess-b kicked on sweep 2, got %v", ctrl.kicked)
	}
}
