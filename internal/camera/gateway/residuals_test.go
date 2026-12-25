package gateway

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestResidualFixes(t *testing.T) {
	// 1. Non-loopback http:// Control API URL MUST be rejected.
	if _, err := NewHTTPControlClient("http://mediamtx.internal:9997", "u", "p"); err == nil {
		t.Fatal("expected error for non-loopback http:// control API URL")
	}
	if _, err := NewHTTPControlClient("https://mediamtx.internal:9997", "u", "p"); err != nil {
		t.Fatalf("expected https:// non-loopback control API URL to pass: %v", err)
	}
	if _, err := NewHTTPControlClient("http://127.0.0.1:9997", "u", "p"); err != nil {
		t.Fatalf("expected loopback http:// control API URL to pass: %v", err)
	}

	// 2. Fingerprint-scoped media revocation preserves grants for rotated cert.
	ctrl := newFakeControlClient()
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true,
		APIUsername:                  "u",
		APIPassword:                  "p",
		ControlClient:                ctrl,
	})
	if err != nil {
		t.Fatal(err)
	}
	gOld, _, err := auth.IssuePublishGrant("gw-1", "fp-old", "s1", "child-1", 1, "main", "st-1", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	gNew, _, err := auth.IssuePublishGrant("gw-1", "fp-new", "s2", "child-1", 1, "main", "st-2", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.RevokeCredentialMedia(context.Background(), "gw-1", "fp-old"); err != nil {
		t.Fatal(err)
	}
	auth.mu.Lock()
	oldRevoked := auth.grants[gOld.GrantID].revoked
	newRevoked := auth.grants[gNew.GrantID].revoked
	auth.mu.Unlock()
	if !oldRevoked || newRevoked {
		t.Fatalf("expected only old-fp grant revoked (old=%v new=%v)", oldRevoked, newRevoked)
	}

	// 3. Cross-tenant reprovision IssueCredential and CreateBinding rejected with ErrNotFound.
	store := NewMemoryStore()
	now := time.Now().UTC()
	if _, err := store.IssueCredential(context.Background(), CredentialRecord{
		GatewayID:             "gw-tenant-a",
		TenantID:              "tenant-a",
		SiteID:                "site-a",
		CertFingerprintSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SerialNumber:          "01",
		SANURI:                ExpectedSANURI("gw-tenant-a"),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
	}, AuditEvent{EventID: "e1", EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now), ActorID: "a", ActorRole: "platform_admin", TenantID: "tenant-a", SiteID: "site-a", GatewayID: "gw-tenant-a", Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueCredential(context.Background(), CredentialRecord{
		GatewayID:             "gw-tenant-a",
		TenantID:              "tenant-b",
		SiteID:                "site-b",
		CertFingerprintSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		SerialNumber:          "02",
		SANURI:                ExpectedSANURI("gw-tenant-a"),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
	}, AuditEvent{EventID: "e2", EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now), ActorID: "b", ActorRole: "platform_admin", TenantID: "tenant-b", SiteID: "site-b", GatewayID: "gw-tenant-a", Outcome: "succeeded"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant reprovision, got %v", err)
	}
	if _, err := store.CreateBinding(context.Background(), BindingRecord{
		BindingID:               "bind-xt",
		GatewayID:               "gw-tenant-a",
		TenantID:                "tenant-b",
		SiteID:                  "site-b",
		LocalSourceID:           "cam-1",
		ChildID:                 "child-xt",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "ok",
	}, AuditEvent{EventID: "e3", EventType: "binding.approved", OccurredAt: FormatUTC(now), ActorID: "b", ActorRole: "platform_admin", TenantID: "tenant-b", SiteID: "site-b", GatewayID: "gw-tenant-a", Outcome: "succeeded"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant CreateBinding, got %v", err)
	}
}
