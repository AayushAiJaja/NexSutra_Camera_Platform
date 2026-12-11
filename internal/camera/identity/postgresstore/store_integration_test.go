package postgresstore

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"testing"
	"time"

	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/repository/postgres"
)

func TestPersistentSessionSurvivesStoreReplacementAndExpires(t *testing.T) {
	dsn := os.Getenv("CAMERA_BFF_SESSION_TEST_DATABASE_URL")
	migrations := os.Getenv("CAMERA_BFF_SESSION_TEST_MIGRATIONS_DIR")
	if dsn == "" || migrations == "" {
		t.Skip("set isolated BFF session PostgreSQL test settings to run persistence integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal("open isolated BFF session database failed")
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, migrations); err != nil {
		t.Fatal("migrate isolated BFF session database failed")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal("generate test encryption key failed")
	}
	first, err := New(pool, key)
	if err != nil {
		t.Fatal("construct first BFF session store failed")
	}
	idBytes := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		t.Fatal("generate test session ID failed")
	}
	id := base64.RawURLEncoding.EncodeToString(idBytes)
	now := time.Now().UTC().Truncate(time.Microsecond)
	want := identity.Session{Principal: identity.Principal{ID: "principal-test", Tenant: "tenant-test", Subject: "subject-test", CameraIDs: []string{"TM-CAM-0005"}}, CSRF: "test-csrf-secret", IDToken: "test-id-token-secret", Created: now, LastSeen: now}
	if err := first.Create(ctx, id, want); err != nil {
		t.Fatal("persist BFF session failed")
	}
	var storedHash, csrfCiphertext, idTokenCiphertext []byte
	if err := pool.QueryRow(ctx, `SELECT session_id_hash,csrf_ciphertext,id_token_ciphertext FROM camera_bff_sessions WHERE session_id_hash=$1`, sessionHash(id)).Scan(&storedHash, &csrfCiphertext, &idTokenCiphertext); err != nil {
		t.Fatal("inspect persisted BFF session representation failed")
	}
	if string(storedHash) == id || string(csrfCiphertext) == want.CSRF || string(idTokenCiphertext) == want.IDToken {
		t.Fatal("plaintext session identifier or protected token appeared in database representation")
	}
	second, err := New(pool, key)
	if err != nil {
		t.Fatal("construct replacement BFF session store failed")
	}
	got, ok, err := second.Get(ctx, id, now.Add(time.Second))
	if err != nil || !ok || got.Principal.ID != want.Principal.ID || got.Principal.Tenant != want.Principal.Tenant || got.CSRF != want.CSRF || got.IDToken != want.IDToken {
		t.Fatal("BFF session did not survive store replacement")
	}
	if err := second.Delete(ctx, id); err != nil {
		t.Fatal("delete BFF session failed")
	}
	if _, ok, err := first.Get(ctx, id, now.Add(2*time.Second)); err != nil || ok {
		t.Fatal("deleted BFF session remained valid across stores")
	}

	idleID := id + "-idle"
	idle := want
	idle.Created = now.Add(-2 * time.Hour)
	idle.LastSeen = now.Add(-identity.SessionIdleLifetime)
	if err := first.Create(ctx, idleID, idle); err != nil {
		t.Fatal("create idle-expiration fixture failed")
	}
	if _, ok, err := second.Get(ctx, idleID, now); err != nil || ok {
		t.Fatal("idle-expired persistent session remained valid")
	}

	absoluteID := id + "-absolute"
	absolute := want
	absolute.Created = now.Add(-identity.SessionAbsoluteLifetime)
	absolute.LastSeen = now
	if err := first.Create(ctx, absoluteID, absolute); err != nil {
		t.Fatal("create absolute-expiration fixture failed")
	}
	if _, ok, err := second.Get(ctx, absoluteID, now); err != nil || ok {
		t.Fatal("absolute-expired persistent session remained valid")
	}
}
