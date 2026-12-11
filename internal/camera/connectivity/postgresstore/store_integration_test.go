package postgresstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"testing"
	"time"

	connectivity "isp_management_abstraction/internal/camera/connectivity"
	"isp_management_abstraction/internal/repository/postgres"
)

func TestPostgresCredentialLifecyclePersistsAtomicAudit(t *testing.T) {
	dsn := os.Getenv("CAMERA_CREDENTIAL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAMERA_CREDENTIAL_TEST_DATABASE_URL to run PostgreSQL credential lifecycle integration test")
	}
	migrations := os.Getenv("CAMERA_CREDENTIAL_TEST_MIGRATIONS_DIR")
	if migrations == "" {
		t.Fatal("CAMERA_CREDENTIAL_TEST_MIGRATIONS_DIR is required with the test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal("open isolated PostgreSQL test database")
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, migrations); err != nil {
		t.Fatal("apply camera credential migrations")
	}
	store, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	var suffixBytes [6]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil {
		t.Fatal(err)
	}
	suffix := base64.RawURLEncoding.EncodeToString(suffixBytes[:])
	deviceID, cameraID := "credential-test-device-"+suffix, "credential-test-camera-"+suffix
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM camera_device_credential_events WHERE device_id=$1`, deviceID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM camera_device_credentials WHERE device_id=$1`, deviceID)
	})
	newHash := func() [32]byte {
		var secret [32]byte
		if _, err := rand.Read(secret[:]); err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(secret[:])
	}
	firstHash, secondHash, thirdHash := newHash(), newHash(), newHash()
	now := time.Now().UTC()
	record := connectivity.CredentialRecord{DeviceID: deviceID, CameraID: cameraID, CredentialHash: firstHash, AllowedCommands: []string{connectivity.CommandPing}, Version: 1}
	if err := store.Create(ctx, record, connectivity.CredentialAuditEvent{ActorID: "integration-operator", Action: "ISSUED", ReasonCode: "ADMINISTRATIVE", CorrelationID: "issue-" + suffix, OccurredAt: now}); err != nil {
		t.Fatal("create credential with audit event", err)
	}
	duplicate := record
	duplicate.DeviceID += "-duplicate"
	duplicate.CameraID += "-duplicate"
	if err := store.Create(ctx, duplicate, connectivity.CredentialAuditEvent{ActorID: "integration-operator", Action: "ISSUED", ReasonCode: "ADMINISTRATIVE", CorrelationID: "duplicate-" + suffix, OccurredAt: now}); err != connectivity.ErrCredentialConflict {
		t.Fatalf("duplicate credential digest error=%v, want conflict", err)
	}
	rotated, err := store.Rotate(ctx, deviceID, 1, secondHash, time.Time{}, connectivity.CredentialAuditEvent{ActorID: "integration-operator", Action: "ROTATED", ReasonCode: "COMPROMISED", CorrelationID: "rotate-" + suffix, OccurredAt: now.Add(time.Second)})
	if err != nil || rotated.Version != 2 || rotated.CredentialHash != secondHash {
		t.Fatalf("rotate credential: record=%+v err=%v", rotated, err)
	}
	restartedStore, _ := New(pool)
	loaded, found, err := restartedStore.Get(ctx, deviceID)
	if err != nil || !found || loaded.Version != 2 || loaded.CredentialHash != secondHash || loaded.CredentialHash == firstHash {
		t.Fatalf("rotated credential did not survive store restart: record=%+v found=%t err=%v", loaded, found, err)
	}
	revoked, err := restartedStore.Revoke(ctx, deviceID, 2, connectivity.CredentialAuditEvent{ActorID: "integration-operator", Action: "REVOKED", ReasonCode: "COMPROMISED", CorrelationID: "revoke-" + suffix, OccurredAt: now.Add(2 * time.Second)})
	if err != nil || revoked.Version != 3 || revoked.RevokedAt == nil {
		t.Fatalf("revoke credential: record=%+v err=%v", revoked, err)
	}
	reactivated, err := restartedStore.Rotate(ctx, deviceID, 3, thirdHash, time.Time{}, connectivity.CredentialAuditEvent{ActorID: "integration-operator", Action: "REACTIVATED", ReasonCode: "ADMINISTRATIVE", CorrelationID: "recover-" + suffix, OccurredAt: now.Add(3 * time.Second)})
	if err != nil || reactivated.Version != 4 || reactivated.RevokedAt != nil || reactivated.CredentialHash != thirdHash {
		t.Fatalf("reactivate with replacement credential: record=%+v err=%v", reactivated, err)
	}
	var eventCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM camera_device_credential_events WHERE device_id=$1`, deviceID).Scan(&eventCount); err != nil || eventCount != 4 {
		t.Fatalf("expected 4 atomic lifecycle audit events, count=%d err=%v", eventCount, err)
	}
}
