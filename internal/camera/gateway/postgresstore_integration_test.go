package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"
)

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func TestPostgresStoreLiveIntegration(t *testing.T) {
	dsn := os.Getenv("GATEWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GATEWAY_TEST_DATABASE_URL to run live PostgreSQL gateway integration test")
	}
	migrationsDir := os.Getenv("GATEWAY_TEST_MIGRATIONS_DIR")
	if migrationsDir == "" {
		t.Fatal("GATEWAY_TEST_MIGRATIONS_DIR is required with GATEWAY_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, migrationsDir); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}

	store, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatal(err)
	}

	suffix := randomHex(t, 4)
	gw1 := "pg-gw1-" + suffix
	gw2 := "pg-gw2-" + suffix
	childID := "pg-child-" + suffix
	bindID := "pg-bind-" + suffix
	bindID2 := "pg-bind2-" + suffix
	bindIDFail := "pg-bindfail-" + suffix
	fp1 := randomHex(t, 32)
	fp2 := randomHex(t, 32)
	now := time.Now().UTC().Truncate(time.Microsecond)

	t.Cleanup(func() {
		c := context.Background()
		_, _ = pool.Exec(c, `DELETE FROM gateway_audit_events WHERE gateway_id IN ($1,$2)`, gw1, gw2)
		_, _ = pool.Exec(c, `DELETE FROM gateway_bindings WHERE gateway_id IN ($1,$2)`, gw1, gw2)
		_, _ = pool.Exec(c, `DELETE FROM gateway_connection_tokens WHERE gateway_id IN ($1,$2)`, gw1, gw2)
		_, _ = pool.Exec(c, `DELETE FROM gateway_credentials WHERE gateway_id IN ($1,$2)`, gw1, gw2)
	})

	// 1. Issue credential v1
	c1, err := store.IssueCredential(ctx, CredentialRecord{
		GatewayID:             gw1,
		TenantID:              "tenant-a",
		SiteID:                "site-real-1",
		CertFingerprintSHA256: fp1,
		SerialNumber:          "aa01",
		SANURI:                ExpectedSANURI(gw1),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID:               "evt-issue-" + suffix,
		EventType:             "gateway_credential.issued",
		OccurredAt:            FormatUTC(now),
		ActorID:               "admin-a",
		ActorRole:             "platform_admin",
		TenantID:              "tenant-a",
		SiteID:                "site-real-1",
		GatewayID:             gw1,
		CertFingerprintSHA256: fp1,
		Outcome:               "succeeded",
		ReasonCode:            "initial_provision",
	})
	if err != nil || c1.CredentialVersion != 1 {
		t.Fatalf("issue credential v1 failed: rec=%+v err=%v", c1, err)
	}

	// 2. Cross-tenant rotate must return ErrNotFound
	if _, err := store.RotateCredential(ctx, gw1, 1, CredentialRecord{
		CertFingerprintSHA256: fp2,
		SerialNumber:          "aa02",
		SANURI:                ExpectedSANURI(gw1),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(24 * time.Hour),
	}, true, AuditEvent{
		EventID:               "evt-xtenant-rot-" + suffix,
		EventType:             "gateway_credential.rotated",
		OccurredAt:            FormatUTC(now),
		ActorID:               "admin-b",
		ActorRole:             "platform_admin",
		TenantID:              "tenant-b",
		SiteID:                "site-b",
		GatewayID:             gw1,
		CertFingerprintSHA256: fp2,
		Outcome:               "succeeded",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant rotate, got %v", err)
	}

	// 3. Stale rotate must return ErrStaleRevision
	if _, err := store.RotateCredential(ctx, gw1, 99, CredentialRecord{
		CertFingerprintSHA256: fp2,
		SerialNumber:          "aa02",
		SANURI:                ExpectedSANURI(gw1),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(24 * time.Hour),
	}, true, AuditEvent{
		EventID:               "evt-stale-rot-" + suffix,
		EventType:             "gateway_credential.rotated",
		OccurredAt:            FormatUTC(now),
		ActorID:               "admin-a",
		ActorRole:             "platform_admin",
		TenantID:              "tenant-a",
		SiteID:                "site-ignored",
		GatewayID:             gw1,
		CertFingerprintSHA256: fp2,
		Outcome:               "succeeded",
	}); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("expected ErrStaleRevision, got %v", err)
	}

	// 4. Valid rotate carries forward locked site_id ("site-real-1") and revokes v1
	c2, err := store.RotateCredential(ctx, gw1, 1, CredentialRecord{
		CertFingerprintSHA256: fp2,
		SerialNumber:          "aa02",
		SANURI:                ExpectedSANURI(gw1),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(24 * time.Hour),
	}, true, AuditEvent{
		EventID:               "evt-rot-" + suffix,
		EventType:             "gateway_credential.rotated",
		OccurredAt:            FormatUTC(now),
		ActorID:               "admin-a",
		ActorRole:             "platform_admin",
		TenantID:              "tenant-a",
		SiteID:                "site-default",
		GatewayID:             gw1,
		CertFingerprintSHA256: fp2,
		Outcome:               "succeeded",
		ReasonCode:            "scheduled_rotation",
	})
	if err != nil || c2.CredentialVersion != 2 || c2.SiteID != "site-real-1" {
		t.Fatalf("rotate failed: rec=%+v err=%v", c2, err)
	}

	// 5. Connection token: single-use + fingerprint + version binding
	tokHash := sha256.Sum256([]byte("tok-" + suffix))
	if err := store.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash:             tokHash,
		GatewayID:             gw1,
		CertFingerprintSHA256: fp2,
		CredentialVersion:     2,
		ExpiresAt:             now.Add(60 * time.Second),
	}); err != nil {
		t.Fatalf("save token: %v", err)
	}
	if err := store.ConsumeConnectionToken(ctx, tokHash, gw1, fp1, 2, now); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for wrong fingerprint, got %v", err)
	}
	if err := store.ConsumeConnectionToken(ctx, tokHash, gw1, fp2, 2, now); err != nil {
		t.Fatalf("first consume should succeed: %v", err)
	}
	if err := store.ConsumeConnectionToken(ctx, tokHash, gw1, fp2, 2, now); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on replay, got %v", err)
	}

	// 6. Binding creation + global partial unique index on active child_id
	b1, err := store.CreateBinding(ctx, BindingRecord{
		BindingID:               bindID,
		GatewayID:               gw1,
		TenantID:                "tenant-a",
		SiteID:                  "site-real-1",
		LocalSourceID:           "cam-1",
		ChildID:                 childID,
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "prof-main"}},
		OperatorConfirmationRef: "ok-1",
	}, AuditEvent{
		EventID:    "evt-bind1-" + suffix,
		EventType:  "binding.approved",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-a",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-a",
		SiteID:     "site-real-1",
		GatewayID:  gw1,
		ChildID:    childID,
		BindingID:  bindID,
		Outcome:    "succeeded",
	})
	if err != nil || b1.BindingRevision != 1 {
		t.Fatalf("create binding failed: rec=%+v err=%v", b1, err)
	}

	// Duplicate active child_id on gw2 -> ErrDuplicateBinding from PG partial unique index
	if _, err := store.CreateBinding(ctx, BindingRecord{
		BindingID:               bindID2,
		GatewayID:               gw2,
		TenantID:                "tenant-a",
		SiteID:                  "site-real-2",
		LocalSourceID:           "cam-2",
		ChildID:                 childID,
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "prof-main"}},
		OperatorConfirmationRef: "ok-2",
	}, AuditEvent{
		EventID:    "evt-binddup-" + suffix,
		EventType:  "binding.approved",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-a",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-a",
		SiteID:     "site-real-2",
		GatewayID:  gw2,
		ChildID:    childID,
		BindingID:  bindID2,
		Outcome:    "succeeded",
	}); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("expected ErrDuplicateBinding from PG unique index, got %v", err)
	}

	// 7. Atomic audit rollback: invalid event_type violates CHECK constraint -> rolls back binding insert
	if _, err := store.CreateBinding(ctx, BindingRecord{
		BindingID:               bindIDFail,
		GatewayID:               gw1,
		TenantID:                "tenant-a",
		SiteID:                  "site-real-1",
		LocalSourceID:           "cam-fail",
		ChildID:                 "child-fail-" + suffix,
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "prof-main"}},
		OperatorConfirmationRef: "ok-fail",
	}, AuditEvent{
		EventID:    "evt-bindfail-" + suffix,
		EventType:  "invalid.event_type",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-a",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-a",
		SiteID:     "site-real-1",
		GatewayID:  gw1,
		ChildID:    "child-fail-" + suffix,
		BindingID:  bindIDFail,
		Outcome:    "succeeded",
	}); !errors.Is(err, ErrAuditUnavailable) {
		t.Fatalf("expected ErrAuditUnavailable on audit CHECK failure, got %v", err)
	}
	var rolledBackCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gateway_bindings WHERE binding_id = $1`, bindIDFail).Scan(&rolledBackCount); err != nil {
		t.Fatal(err)
	}
	if rolledBackCount != 0 {
		t.Fatalf("expected binding rollback on audit failure, found %d rows", rolledBackCount)
	}

	// 8. UpdateBinding populates real locked-row site_id/gateway_id/child_id in audit (zero "pending")
	if _, err := store.UpdateBinding(ctx, bindID, 1, []ProfileBinding{{LocalProfileID: "sub", ProfileID: "prof-sub"}}, "ok-upd", AuditEvent{
		EventID:    "evt-upd-" + suffix,
		EventType:  "binding.rebound",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-a",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-a",
		BindingID:  bindID,
		Outcome:    "succeeded",
	}); err != nil {
		t.Fatalf("update binding failed: %v", err)
	}
	var audSite, audGW, audChild string
	if err := pool.QueryRow(ctx, `SELECT site_id, gateway_id, child_id FROM gateway_audit_events WHERE event_id = $1`, "evt-upd-"+suffix).Scan(&audSite, &audGW, &audChild); err != nil {
		t.Fatal(err)
	}
	if audSite != "site-real-1" || audGW != gw1 || audChild != childID {
		t.Fatalf("unexpected audit attribution: site=%q gw=%q child=%q", audSite, audGW, audChild)
	}

	// 9. Cross-tenant UpdateBinding denied
	if _, err := store.UpdateBinding(ctx, bindID, 2, []ProfileBinding{{LocalProfileID: "sub", ProfileID: "prof-sub"}}, "bad", AuditEvent{
		EventID:    "evt-upd-xtenant-" + suffix,
		EventType:  "binding.rebound",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-b",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-b",
		BindingID:  bindID,
		Outcome:    "succeeded",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant update, got %v", err)
	}

	// 10. RevokeBinding allows rebinding child_id to gw2
	if _, err := store.RevokeBinding(ctx, bindID, 2, "rebound", AuditEvent{
		EventID:    "evt-rev-" + suffix,
		EventType:  "binding.revoked",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-a",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-a",
		BindingID:  bindID,
		Outcome:    "succeeded",
	}); err != nil {
		t.Fatalf("revoke binding failed: %v", err)
	}
	if _, err := store.CreateBinding(ctx, BindingRecord{
		BindingID:               bindID2,
		GatewayID:               gw2,
		TenantID:                "tenant-a",
		SiteID:                  "site-real-2",
		LocalSourceID:           "cam-2",
		ChildID:                 childID,
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "prof-main"}},
		OperatorConfirmationRef: "ok-rebind",
	}, AuditEvent{
		EventID:    "evt-rebind-" + suffix,
		EventType:  "binding.approved",
		OccurredAt: FormatUTC(now),
		ActorID:    "admin-a",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-a",
		SiteID:     "site-real-2",
		GatewayID:  gw2,
		ChildID:    childID,
		BindingID:  bindID2,
		Outcome:    "succeeded",
	}); err != nil {
		t.Fatalf("rebind child_id after revoke should succeed: %v", err)
	}
}
