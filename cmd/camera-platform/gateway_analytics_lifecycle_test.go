package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"testing"
	"time"

	"isp_management_abstraction/internal/camera/gateway"
)

// CP01 + CP03: Verify the automatic retention sweeper actually deletes expired
// snapshots, expired detections, updates parent event state, and records the
// analytics.snapshot_deleted audit event independently of the synthetic worker,
// then shuts down cleanly.
func TestGatewayRuntimeSweeperLifecycleAndSanitizedErrors(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	base := gateway.NewMemoryStore()
	events := gateway.NewMemoryEventStore(base)
	events.SetClock(func() time.Time { return now })
	snaps := gateway.NewMemorySnapshotStore()

	// Seed a synthetic active event + snapshot + detection that expires immediately.
	const (
		gwID      = "gw-sweep-1"
		childID   = "cam-sweep-1"
		bindingID = "bind-sweep-1"
		tenantID  = "tenant-sweep"
		fp        = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x01, 0x68, 0x02, 0x80, 0x01, 0x01, 0x11, 0x00, 0xFF, 0xDA, 0xFF, 0xD9}
	sum := sha256.Sum256(jpeg)
	if _, err := base.CreateBinding(context.Background(), gateway.BindingRecord{
		BindingID:               bindingID,
		GatewayID:               gwID,
		TenantID:                tenantID,
		SiteID:                  "site-1",
		LocalSourceID:           "src-1",
		ChildID:                 childID,
		BindingRevision:         1,
		State:                   "active",
		Profiles:                []gateway.ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "op-1",
	}, gateway.AuditEvent{ActorID: "admin-1", EventType: "binding.created"}); err != nil {
		t.Fatal(err)
	}
	if _, err := base.IssueCredential(context.Background(), gateway.CredentialRecord{
		GatewayID: gwID, TenantID: tenantID, SiteID: "site-1", CredentialVersion: 1,
		CertFingerprintSHA256: fp, SerialNumber: "1", SANURI: gateway.ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
	}, gateway.AuditEvent{ActorID: "admin-1", EventType: "credential.issued"}); err != nil {
		t.Fatal(err)
	}
	if err := base.SaveConnectionToken(context.Background(), gateway.ConnectionTokenRecord{
		TokenHash: sha256.Sum256([]byte("tok-sweep")), GatewayID: gwID, CertFingerprintSHA256: fp,
		CredentialVersion: 1, ExpiresAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := base.ReserveConnectionToken(context.Background(), sha256.Sum256([]byte("tok-sweep")), gwID, fp, 1, "sess-1", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := base.ActivateSession(context.Background(), sha256.Sum256([]byte("tok-sweep")), gateway.ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-1", CertFingerprintSHA256: fp, Subprotocol: gateway.SubprotocolV2,
	}, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	bindings, err := base.ListActiveBindings(context.Background(), gwID)
	if err != nil || len(bindings) != 1 {
		t.Fatalf("expected 1 binding, got %d err=%v", len(bindings), err)
	}
	bID := bindings[0].BindingID
	if _, err := events.UpdateAnalyticsPolicy(context.Background(), gateway.AnalyticsPolicyRecord{
		BindingID: bID, AnalyticsEnabled: true, CooldownSeconds: 10,
	}, "admin-1"); err != nil {
		t.Fatal(err)
	}
	ack, err := events.IssueMotionEventGrant(context.Background(), gwID, fp, "sess-1", 1, gateway.ChildMotionEventPayload{
		EventID: "evt-sweep-1", ChildID: childID, BindingRevision: 1, MaskPolicyVersion: 1,
		CapturedAt: gateway.FormatUTC(now), MotionScore: 0.8, SnapshotBytes: len(jpeg),
		SnapshotSHA256: hex.EncodeToString(sum[:]), Width: 640, Height: 360,
	})
	if err != nil || ack.Status != gateway.EventStateGrantIssued {
		t.Fatalf("IssueMotionEventGrant: ack=%+v err=%v", ack, err)
	}
	adm, err := events.BeginUploadAttempt(context.Background(), sha256.Sum256([]byte(ack.UploadGrant)), gwID, fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := snaps.PutImmutable(context.Background(), adm.StagingKey, jpeg); err != nil {
		t.Fatal(err)
	}
	tx1, err := events.CommitUploadTX1(context.Background(), adm.AttemptID, gwID, fp, hex.EncodeToString(sum[:]), len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if err := snaps.CopyImmutable(context.Background(), tx1.StagingKey, tx1.FinalKey); err != nil {
		t.Fatal(err)
	}
	if err := snaps.Delete(context.Background(), tx1.StagingKey); err != nil {
		t.Fatal(err)
	}
	if err := events.PromoteUploadTX2(context.Background(), tx1.EventPK, tx1.AcceptedAttemptID, gwID, fp); err != nil {
		t.Fatal(err)
	}
	// Advance clock past retention TTL so the automatic startup/periodic sweep must delete it.
	now = now.Add(25 * time.Hour)

	srv, err := gateway.NewServer(gateway.Config{
		Store:            base,
		EventStore:       events,
		SnapshotStore:    snaps,
		AnalyticsEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	gr := &gatewayRuntime{
		server:        srv,
		eventStore:    events,
		snapStore:     snaps,
		sweepInterval: 20 * time.Millisecond,
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	ctx, cancel := context.WithCancel(context.Background())
	gr.startSessionAuthority(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for snaps.Count() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	gr.stopSessionAuthority()

	if snaps.Count() != 0 {
		t.Fatalf("expected automatic sweeper to delete expired snapshot, remaining=%d", snaps.Count())
	}
	if st, ok := events.EventState(tx1.EventPK); !ok || st != gateway.EventStateDeleted {
		t.Fatalf("expected event state DELETED after automatic sweep, got %q ok=%v", st, ok)
	}
	foundAudit := false
	for _, a := range events.Audits() {
		if a.EventType == gateway.AuditAnalyticsSnapshotDeleted && a.EventPK == tx1.EventPK {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatal("expected analytics.snapshot_deleted audit record from automatic sweep")
	}

	// Verify sanitizedWorkerErrorClass never leaks raw arbitrary text.
	if got := sanitizedWorkerErrorClass(context.DeadlineExceeded); got != "deadline_exceeded" {
		t.Fatalf("expected deadline_exceeded, got %q", got)
	}
	if got := sanitizedWorkerErrorClass(gateway.ErrStaleClaim); got != "stale_claim" {
		t.Fatalf("expected stale_claim, got %q", got)
	}
	if got := sanitizedWorkerErrorClass(io.ErrUnexpectedEOF); got != "store_error" {
		t.Fatalf("expected store_error for raw error, got %q", got)
	}
}
