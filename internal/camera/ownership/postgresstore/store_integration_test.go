package postgresstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"isp_management_abstraction/internal/camera/ownership"
	"isp_management_abstraction/internal/repository/postgres"
)

func TestOwnershipClaimLifecyclePersistsAndRevokesAtomically(t *testing.T) {
	pool := openOwnershipTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	cameraID, cleanup := createProvisionedCamera(t, ctx, pool)
	defer cleanup()
	secret, digest, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	rawSecret, err := ownership.ParseClaimSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-a", ClaimSecretHash: digest, ActorID: "factory-service", ReasonCode: "FACTORY_PROVISION", CorrelationID: "provision-1"}); err != nil {
		t.Fatal("provision claim proof:", err)
	}
	var storedDigest []byte
	if err := pool.QueryRow(ctx, `SELECT claim_secret_hash FROM camera_ownership WHERE camera_id=$1`, cameraID).Scan(&storedDigest); err != nil {
		t.Fatal(err)
	}
	if len(storedDigest) != 32 || string(storedDigest) == string(rawSecret) {
		t.Fatal("database did not store only the 32-byte claim digest")
	}

	if _, err := store.Claim(ctx, cameraID, rawSecret, "tenant-b", "subscriber-wrong-tenant", "subscriber-wrong-tenant", "cross-tenant-claim"); !errors.Is(err, ownership.ErrClaimUnavailable) {
		t.Fatalf("claim from wrong tenant returned %v, want generic unavailable", err)
	}
	var eligibleState ownership.State
	var proofStillPresent bool
	if err := pool.QueryRow(ctx, `SELECT state,claim_secret_hash IS NOT NULL FROM camera_ownership WHERE camera_id=$1`, cameraID).Scan(&eligibleState, &proofStillPresent); err != nil || eligibleState != ownership.StateEligible || !proofStillPresent {
		t.Fatalf("wrong-tenant attempt consumed proof: state=%s proof_present=%t err=%v", eligibleState, proofStillPresent, err)
	}
	owner, err := store.Claim(ctx, cameraID, rawSecret, "tenant-a", "subscriber-a", "subscriber-a", "claim-1")
	if err != nil || owner.CameraID != cameraID || owner.TenantID != "tenant-a" || owner.SubscriberID != "subscriber-a" {
		t.Fatalf("claim result=%+v error=%v", owner, err)
	}
	if _, err := store.Claim(ctx, cameraID, rawSecret, "tenant-b", "subscriber-b", "subscriber-b", "claim-replay"); !errors.Is(err, ownership.ErrClaimUnavailable) {
		t.Fatalf("replayed claim error=%v, want generic unavailable", err)
	}
	allowed, err := store.AllowsCamera(ctx, "tenant-a", "subscriber-a", cameraID)
	if err != nil || !allowed {
		t.Fatalf("owner access allowed=%t err=%v", allowed, err)
	}
	for _, pair := range [][2]string{{"tenant-b", "subscriber-a"}, {"tenant-a", "subscriber-b"}} {
		allowed, err = store.AllowsCamera(ctx, pair[0], pair[1], cameraID)
		if err != nil || allowed {
			t.Fatalf("cross-owner access %v allowed=%t err=%v", pair, allowed, err)
		}
	}
	listed, err := store.ListOwned(ctx, "tenant-a", "subscriber-a")
	if err != nil || len(listed) != 1 || listed[0] != cameraID {
		t.Fatalf("owner camera list=%v err=%v", listed, err)
	}
	restartedStore, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	record, found, err := restartedStore.Get(ctx, cameraID)
	if err != nil || !found || record.State != ownership.StateClaimed || record.Owner == nil || record.Owner.SubscriberID != "subscriber-a" {
		t.Fatalf("persisted ownership record=%+v found=%t err=%v", record, found, err)
	}
	if err := restartedStore.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-a", ClaimSecretHash: digest, ActorID: "factory-service", ReasonCode: "REISSUE", CorrelationID: "while-claimed"}); !errors.Is(err, ownership.ErrOwnershipConflict) {
		t.Fatalf("provision while owned error=%v, want conflict", err)
	}
	if err := restartedStore.Revoke(ctx, cameraID, "tenant-b", "subscriber-a", "subscriber-a", "OWNER_RELEASE", "wrong-owner"); !errors.Is(err, ownership.ErrNotOwned) {
		t.Fatalf("cross-tenant revoke error=%v, want not owned", err)
	}
	if err := restartedStore.Revoke(ctx, cameraID, "tenant-a", "subscriber-a", "subscriber-a", "OWNER_RELEASE", "revoke-1"); err != nil {
		t.Fatal("revoke ownership:", err)
	}
	allowed, err = restartedStore.AllowsCamera(ctx, "tenant-a", "subscriber-a", cameraID)
	if err != nil || allowed {
		t.Fatalf("revoked owner access allowed=%t err=%v", allowed, err)
	}
	if _, err := restartedStore.Claim(ctx, cameraID, rawSecret, "tenant-a", "subscriber-a", "subscriber-a", "old-proof"); !errors.Is(err, ownership.ErrClaimUnavailable) {
		t.Fatalf("old proof after revocation error=%v, want unavailable", err)
	}
	newSecret, newDigest, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	newRawSecret, _ := ownership.ParseClaimSecret(newSecret)
	if err := restartedStore.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-b", ClaimSecretHash: newDigest, ActorID: "factory-service", ReasonCode: "FACTORY_RECOVERY", CorrelationID: "rearm-1"}); err != nil {
		t.Fatal("rearm revoked camera:", err)
	}
	if _, err := restartedStore.Claim(ctx, cameraID, rawSecret, "tenant-a", "subscriber-a", "subscriber-a", "old-proof-after-rearm"); !errors.Is(err, ownership.ErrClaimUnavailable) {
		t.Fatalf("consumed proof after rearm error=%v, want unavailable", err)
	}
	if _, err := restartedStore.Claim(ctx, cameraID, newRawSecret, "tenant-b", "subscriber-b", "subscriber-b", "claim-2"); err != nil {
		t.Fatal("claim with freshly issued recovery proof:", err)
	}
	var credentialCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM camera_device_credentials WHERE camera_id=$1`, cameraID).Scan(&credentialCount); err != nil || credentialCount != 1 {
		t.Fatalf("ownership operations changed device credential lifecycle count=%d err=%v", credentialCount, err)
	}
	var eventCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM camera_ownership_events WHERE camera_id=$1`, cameraID).Scan(&eventCount); err != nil || eventCount != 5 {
		t.Fatalf("ownership event count=%d err=%v, want 5", eventCount, err)
	}
}

func TestConcurrentSubscribersCannotBothClaimCamera(t *testing.T) {
	pool := openOwnershipTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	cameraID, cleanup := createProvisionedCamera(t, ctx, pool)
	defer cleanup()
	secret, digest, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	rawSecret, err := ownership.ParseClaimSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-race", ClaimSecretHash: digest, ActorID: "factory-service", ReasonCode: "FACTORY_PROVISION", CorrelationID: "race-provision"}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type result struct {
		owner ownership.Owner
		err   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, subscriber := range []string{"subscriber-one", "subscriber-two"} {
		wg.Add(1)
		go func(subscriber string) {
			defer wg.Done()
			<-start
			owner, err := store.Claim(ctx, cameraID, rawSecret, "tenant-race", subscriber, subscriber, "race-"+subscriber)
			results <- result{owner: owner, err: err}
		}(subscriber)
	}
	close(start)
	wg.Wait()
	close(results)
	successes, denials := 0, 0
	for result := range results {
		if result.err == nil {
			successes++
		} else if errors.Is(result.err, ownership.ErrClaimUnavailable) {
			denials++
		} else {
			t.Fatalf("unexpected concurrent claim error: %v", result.err)
		}
	}
	if successes != 1 || denials != 1 {
		t.Fatalf("claim race yielded successes=%d denials=%d, want 1 each", successes, denials)
	}
}

func TestProvisionRequiresUnrevokedUnexpiredDeviceCredential(t *testing.T) {
	pool := openOwnershipTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	cameraID, cleanup := createProvisionedCamera(t, ctx, pool)
	defer cleanup()
	_, digest, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	request := ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-a", ClaimSecretHash: digest, ActorID: "factory-service", ReasonCode: "FACTORY_PROVISION", CorrelationID: "eligibility"}
	if _, err := pool.Exec(ctx, `UPDATE camera_device_credentials SET revoked_at=now() WHERE camera_id=$1`, cameraID); err != nil {
		t.Fatal(err)
	}
	if err := store.Provision(ctx, request); !errors.Is(err, ErrCameraNotEligible) {
		t.Fatalf("revoked-device provisioning error=%v, want not eligible", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE camera_device_credentials SET revoked_at=NULL,expires_at=now()-interval '1 second' WHERE camera_id=$1`, cameraID); err != nil {
		t.Fatal(err)
	}
	if err := store.Provision(ctx, request); !errors.Is(err, ErrCameraNotEligible) {
		t.Fatalf("expired-device provisioning error=%v, want not eligible", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE camera_device_credentials SET expires_at=now()+interval '1 hour' WHERE camera_id=$1`, cameraID); err != nil {
		t.Fatal(err)
	}
	if err := store.Provision(ctx, request); err != nil {
		t.Fatalf("active-device provisioning error=%v", err)
	}
}

func TestClaimRequiresDeviceCredentialStillActive(t *testing.T) {
	pool := openOwnershipTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	cameraID, cleanup := createProvisionedCamera(t, ctx, pool)
	defer cleanup()
	secret, digest, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	rawSecret, _ := ownership.ParseClaimSecret(secret)
	if err := store.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-a", ClaimSecretHash: digest, ActorID: "factory-service", ReasonCode: "FACTORY_PROVISION", CorrelationID: "active-check"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE camera_device_credentials SET revoked_at=now() WHERE camera_id=$1`, cameraID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(ctx, cameraID, rawSecret, "tenant-a", "subscriber-a", "subscriber-a", "claim-revoked-device"); !errors.Is(err, ownership.ErrClaimUnavailable) {
		t.Fatalf("claim with revoked device credential error=%v, want generic unavailable", err)
	}
}

func TestOwnershipPersistsAcrossFreshPostgresPool(t *testing.T) {
	pool := openOwnershipTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	cameraID, _ := createProvisionedCamera(t, ctx, pool)
	cleanupPool := pool
	t.Cleanup(func() {
		suffix := strings.TrimPrefix(cameraID, "ownership-test-camera-")
		deviceID := "ownership-test-device-" + suffix
		_, _ = cleanupPool.Exec(context.Background(), `DELETE FROM camera_ownership_events WHERE camera_id=$1`, cameraID)
		_, _ = cleanupPool.Exec(context.Background(), `DELETE FROM camera_ownership WHERE camera_id=$1`, cameraID)
		_, _ = cleanupPool.Exec(context.Background(), `DELETE FROM camera_device_credential_events WHERE device_id=$1`, deviceID)
		_, _ = cleanupPool.Exec(context.Background(), `DELETE FROM camera_device_credentials WHERE device_id=$1`, deviceID)
		if cleanupPool != pool {
			cleanupPool.Close()
		}
	})
	secret, digest, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	rawSecret, err := ownership.ParseClaimSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: "tenant-restart", ClaimSecretHash: digest, ActorID: "factory-service", ReasonCode: "FACTORY_PROVISION", CorrelationID: "restart-proof"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(ctx, cameraID, rawSecret, "tenant-restart", "subscriber-restart", "subscriber-restart", "restart-claim"); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	restartedPool, err := postgres.Open(ctx, os.Getenv("CAMERA_OWNERSHIP_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("reopen isolated PostgreSQL test database", err)
	}
	cleanupPool = restartedPool
	restartedStore, err := New(restartedPool)
	if err != nil {
		t.Fatal(err)
	}
	record, found, err := restartedStore.Get(ctx, cameraID)
	if err != nil || !found || record.Owner == nil || record.Owner.TenantID != "tenant-restart" || record.Owner.SubscriberID != "subscriber-restart" {
		t.Fatalf("ownership after fresh pool restart record=%+v found=%t err=%v", record, found, err)
	}
	if _, err := restartedStore.Claim(ctx, cameraID, rawSecret, "tenant-other", "subscriber-other", "subscriber-other", "restart-replay"); !errors.Is(err, ownership.ErrClaimUnavailable) {
		t.Fatalf("spent proof after fresh pool restart error=%v, want unavailable", err)
	}
}

func openOwnershipTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	// Keep the concrete pool return type to let tests exercise the migration and
	// fixture SQL without exposing PostgreSQL from the ownership contract.
	dsn := os.Getenv("CAMERA_OWNERSHIP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAMERA_OWNERSHIP_TEST_DATABASE_URL to run PostgreSQL ownership integration tests")
	}
	migrations := os.Getenv("CAMERA_OWNERSHIP_TEST_MIGRATIONS_DIR")
	if migrations == "" {
		t.Fatal("CAMERA_OWNERSHIP_TEST_MIGRATIONS_DIR is required with the test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal("open isolated PostgreSQL ownership test database")
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool, migrations); err != nil {
		t.Fatal("apply camera ownership migrations:", err)
	}
	return pool
}

func createProvisionedCamera(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (string, func()) {
	t.Helper()
	var suffixBytes [9]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil {
		t.Fatal(err)
	}
	suffix := base64.RawURLEncoding.EncodeToString(suffixBytes[:])
	cameraID := "ownership-test-camera-" + suffix
	deviceID := "ownership-test-device-" + suffix
	credentialHash := sha256.Sum256([]byte("device credential test " + suffix))
	if _, err := pool.Exec(ctx, `INSERT INTO camera_device_credentials(device_id,camera_id,credential_hash,credential_version,allowed_commands) VALUES($1,$2,$3,1,'[]'::jsonb)`, deviceID, cameraID, credentialHash[:]); err != nil {
		t.Fatal("create provisioned camera device credential:", err)
	}
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM camera_ownership_events WHERE camera_id=$1`, cameraID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM camera_ownership WHERE camera_id=$1`, cameraID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM camera_device_credential_events WHERE device_id=$1`, deviceID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM camera_device_credentials WHERE device_id=$1`, deviceID)
	}
	return cameraID, cleanup
}
