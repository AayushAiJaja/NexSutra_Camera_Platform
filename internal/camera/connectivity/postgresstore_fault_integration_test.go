package cameraconnectivity_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	connectivity "isp_management_abstraction/internal/camera/connectivity"
	"isp_management_abstraction/internal/camera/connectivity/postgresstore"
	"isp_management_abstraction/internal/repository/postgres"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// postgresFaultStore decorates the real PostgreSQL connectivity.CredentialStore. Faults
// alter only availability or ordering; credential decisions still use rows
// returned by the real store.
type postgresFaultStore struct {
	connectivity.CredentialStore
	mu        sync.Mutex
	device    string
	mode      string
	entered   chan struct{}
	release   chan struct{}
	released  bool
	mutations []string
}

func (s *postgresFaultStore) setFault(device, mode string) (chan struct{}, chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.device, s.mode = device, mode
	s.entered, s.release, s.released = make(chan struct{}), make(chan struct{}), false
	return s.entered, s.release
}

func (s *postgresFaultStore) releaseBarrier() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.release != nil && !s.released {
		close(s.release)
		s.released = true
	}
}

func (s *postgresFaultStore) clearFault() {
	s.mu.Lock()
	s.device, s.mode, s.entered, s.release, s.released = "", "", nil, nil, false
	s.mu.Unlock()
}

func (s *postgresFaultStore) noteMutation(operation, deviceID string) {
	s.mu.Lock()
	s.mutations = append(s.mutations, operation+":"+deviceID)
	s.mu.Unlock()
}

func (s *postgresFaultStore) Create(ctx context.Context, record connectivity.CredentialRecord, event connectivity.CredentialAuditEvent) error {
	s.noteMutation("create", record.DeviceID)
	return s.CredentialStore.Create(ctx, record, event)
}

func (s *postgresFaultStore) Rotate(ctx context.Context, deviceID string, version uint64, hash [32]byte, expiry time.Time, event connectivity.CredentialAuditEvent) (connectivity.CredentialRecord, error) {
	s.noteMutation("rotate", deviceID)
	return s.CredentialStore.Rotate(ctx, deviceID, version, hash, expiry, event)
}

func (s *postgresFaultStore) Revoke(ctx context.Context, deviceID string, version uint64, event connectivity.CredentialAuditEvent) (connectivity.CredentialRecord, error) {
	s.noteMutation("revoke", deviceID)
	return s.CredentialStore.Revoke(ctx, deviceID, version, event)
}

func (s *postgresFaultStore) Get(ctx context.Context, deviceID string) (connectivity.CredentialRecord, bool, error) {
	s.mu.Lock()
	device, mode, entered, release := s.device, s.mode, s.entered, s.release
	s.mu.Unlock()
	if deviceID == device && mode == "barrier-before-read" {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		if err := ctx.Err(); err != nil {
			return connectivity.CredentialRecord{}, false, err
		}
	}
	record, found, err := s.CredentialStore.Get(ctx, deviceID)
	if err != nil {
		return record, found, err
	}
	s.mu.Lock()
	device, mode, entered, release = s.device, s.mode, s.entered, s.release
	s.mu.Unlock()
	if deviceID != device || mode == "" {
		return record, found, nil
	}
	switch mode {
	case "operational-error":
		return connectivity.CredentialRecord{}, false, errors.New("controlled credential store operational failure")
	case "barrier":
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		if err := ctx.Err(); err != nil {
			return connectivity.CredentialRecord{}, false, err
		}
		return record, found, nil
	case "barrier-before-read":
		return record, found, nil
	default:
		return connectivity.CredentialRecord{}, false, fmt.Errorf("unknown test store mode %q", mode)
	}
}

type postgresFaultFixture struct {
	store                     *postgresFaultStore
	base                      *postgresstore.Store
	pool                      *pgxpool.Pool
	server                    *connectivity.Server
	http                      *httptest.Server
	deviceA, cameraA, secretA string
	deviceB, cameraB, secretB string
	admin                     *postgresFixtureAdmin
}

type postgresFixtureAdmin struct {
	mu             sync.Mutex
	authorizedHook func()
}

func (a *postgresFixtureAdmin) AuthorizeDeviceCredentialAdmin(_ context.Context, r *http.Request) (string, error) {
	if r.Header.Get("X-Test-Admin") != "authorized" {
		return "", errors.New("test administrator denied")
	}
	a.mu.Lock()
	hook := a.authorizedHook
	a.mu.Unlock()
	if hook != nil {
		hook()
	}
	return "isolated-test-admin", nil
}

func newPostgresFaultFixture(t *testing.T) *postgresFaultFixture {
	return newPostgresFaultFixtureWithAExpiry(t, 0)
}

func newPostgresFaultFixtureWithAExpiry(t *testing.T, expiryAfter time.Duration) *postgresFaultFixture {
	t.Helper()
	dsn := os.Getenv("CAMERA_CREDENTIAL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAMERA_CREDENTIAL_TEST_DATABASE_URL to run PostgreSQL canonical-handler fault integration cases")
	}
	migrations := os.Getenv("CAMERA_CREDENTIAL_TEST_MIGRATIONS_DIR")
	if migrations == "" {
		t.Fatal("CAMERA_CREDENTIAL_TEST_MIGRATIONS_DIR is required with the isolated test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal("open configured isolated PostgreSQL test database")
	}
	t.Cleanup(func() { pool.Close() })
	if err := postgres.Migrate(ctx, pool, migrations); err != nil {
		t.Fatal("apply camera credential migrations to configured test database")
	}
	base, err := postgresstore.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	var id [9]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	suffix := base64.RawURLEncoding.EncodeToString(id[:])
	deviceA, cameraA, secretA := "fault-device-a-"+suffix, "fault-camera-a-"+suffix, "device-secret-a-"+suffix+"-0123456789"
	deviceB, cameraB, secretB := "fault-device-b-"+suffix, "fault-camera-b-"+suffix, "device-secret-b-"+suffix+"-0123456789"
	create := func(deviceID, cameraID, secret string) {
		record := connectivity.CredentialRecord{DeviceID: deviceID, CameraID: cameraID, CredentialHash: sha256.Sum256([]byte(secret)), AllowedCommands: []string{connectivity.CommandPing}, Version: 1}
		if deviceID == deviceA && expiryAfter > 0 {
			record.ExpiresAt = time.Now().Add(expiryAfter).UTC()
		}
		if err := base.Create(ctx, record, connectivity.CredentialAuditEvent{ActorID: "test-fixture", Action: "ISSUED", ReasonCode: "TEST", CorrelationID: "fixture-" + suffix, OccurredAt: time.Now().UTC()}); err != nil {
			t.Fatal("create synthetic device record in test PostgreSQL store")
		}
	}
	create(deviceA, cameraA, secretA)
	create(deviceB, cameraB, secretB)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		devices := []string{deviceA, deviceB}
		_, err := pool.Exec(cleanupCtx, `DELETE FROM camera_device_credential_events WHERE device_id = ANY($1)`, devices)
		if err != nil {
			t.Errorf("delete task-scoped credential audit rows: %v", err)
		}
		deleted, err := pool.Exec(cleanupCtx, `DELETE FROM camera_device_credentials WHERE device_id = ANY($1)`, devices)
		if err != nil {
			t.Errorf("delete task-scoped credential rows: %v", err)
		} else if got := deleted.RowsAffected(); got != int64(len(devices)) {
			t.Errorf("deleted task-scoped credentials=%d, want %d", got, len(devices))
		}
		var remaining int
		if err := pool.QueryRow(cleanupCtx, `SELECT count(*) FROM camera_device_credentials WHERE device_id = ANY($1)`, devices).Scan(&remaining); err != nil {
			t.Errorf("verify task-scoped credential cleanup: %v", err)
		} else if remaining != 0 {
			t.Errorf("task-scoped credential rows remain after cleanup: %d", remaining)
		}
		var remainingAudit int
		if err := pool.QueryRow(cleanupCtx, `SELECT count(*) FROM camera_device_credential_events WHERE device_id = ANY($1)`, devices).Scan(&remainingAudit); err != nil {
			t.Errorf("verify task-owned audit cleanup: %v", err)
		} else if remainingAudit != 0 {
			t.Errorf("task-owned credential audit rows remain after cleanup: %d", remainingAudit)
		}
	})
	decorator := &postgresFaultStore{CredentialStore: base}
	admin := &postgresFixtureAdmin{}
	server, err := connectivity.NewServerWithCredentialStore(connectivity.Options{
		Environment: "development", AllowInsecureDevelopment: true,
		HeartbeatTimeout: 10 * time.Second, TicketTTL: 5 * time.Second,
		CommandTimeout: 3 * time.Second, MaxDevices: 8,
	}, decorator, admin)
	if err != nil {
		t.Fatal("construct canonical connectivity server backed by PostgreSQL credential store")
	}
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(func() { server.Close(); httpServer.Close() })
	fixture := &postgresFaultFixture{store: decorator, base: base, pool: pool, server: server, http: httpServer, deviceA: deviceA, cameraA: cameraA, secretA: secretA, deviceB: deviceB, cameraB: cameraB, secretB: secretB, admin: admin}
	return fixture
}

func (f *postgresFaultFixture) connect(t *testing.T, deviceID, cameraID, secret string) *websocket.Conn {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"device_id": deviceID, "enrollment_credential": secret})
	request, err := http.NewRequest(http.MethodPost, f.http.URL+"/device/v1/enroll", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := f.http.Client().Do(request)
	if err != nil {
		t.Fatal("call canonical device enrollment handler", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("canonical enrollment status=%d, want 201", response.StatusCode)
	}
	var enrollment struct {
		DeviceID        string `json:"device_id"`
		CameraID        string `json:"camera_id"`
		ConnectionToken string `json:"connection_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&enrollment); err != nil {
		t.Fatal("decode canonical enrollment response", err)
	}
	if enrollment.DeviceID != deviceID || enrollment.CameraID != cameraID || enrollment.ConnectionToken == "" {
		t.Fatal("canonical enrollment response identity binding is invalid")
	}
	endpoint := "ws" + strings.TrimPrefix(f.http.URL, "http") + "/device/v1/connect?device_id=" + url.QueryEscape(deviceID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + enrollment.ConnectionToken}}})
	if err != nil {
		t.Fatal("connect test device through canonical authenticated WSS handler", err)
	}
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "test cleanup") })
	f.heartbeat(t, conn, deviceID, cameraID)
	return conn
}

func (f *postgresFaultFixture) heartbeat(t *testing.T, conn *websocket.Conn, deviceID, cameraID string) {
	t.Helper()
	message := connectivity.Envelope{Version: connectivity.ProtocolVersion, Type: connectivity.TypeHeartbeat, DeviceID: deviceID, CameraID: cameraID, Timestamp: time.Now().UTC(), Payload: json.RawMessage(`{"status":"online"}`)}
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, encoded); err != nil {
		t.Fatal("write device heartbeat", err)
	}
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal("read device heartbeat response", err)
	}
	ack, err := connectivity.DecodeEnvelope(raw)
	if err != nil || ack.Type != connectivity.TypeHeartbeatAck {
		t.Fatalf("first device response was not heartbeat acknowledgement (possible unexpected command): type=%q err=%v", ack.Type, err)
	}
}

func (f *postgresFaultFixture) connectivityState(t *testing.T, cameraID string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, err := f.server.Status(ctx, cameraID)
	if err != nil {
		t.Fatal("read canonical device status", err)
	}
	var status struct {
		State string `json:"device_connectivity"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		t.Fatal("decode canonical device status", err)
	}
	return status.State
}

func (f *postgresFaultFixture) waitConnectivityState(t *testing.T, cameraID, expected string, timeout time.Duration) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if state := f.connectivityState(t, cameraID); state == expected {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("device connectivity did not reach %q within %s", expected, timeout)
		case <-ticker.C:
		}
	}
}

func (f *postgresFaultFixture) durableInventory(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	records, err := f.base.List(ctx)
	if err != nil {
		t.Fatal("read complete credential inventory", err)
	}
	var b strings.Builder
	for _, record := range records {
		revoked := ""
		if record.RevokedAt != nil {
			revoked = record.RevokedAt.UTC().Format(time.RFC3339Nano)
		}
		fmt.Fprintf(&b, "C|%s|%s|%x|%d|%s|%s|%v\n", record.DeviceID, record.CameraID, record.CredentialHash, record.Version, record.ExpiresAt.UTC().Format(time.RFC3339Nano), revoked, record.AllowedCommands)
	}
	rows, err := f.pool.Query(ctx, `SELECT event_id,actor_id,device_id,action,credential_version,reason_code,correlation_id,occurred_at FROM camera_device_credential_events ORDER BY event_id`)
	if err != nil {
		t.Fatal("read complete credential audit inventory", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, version int64
		var actor, device, action, reason, correlation string
		var occurred time.Time
		if err := rows.Scan(&id, &actor, &device, &action, &version, &reason, &correlation, &occurred); err != nil {
			t.Fatal("scan complete credential audit inventory", err)
		}
		fmt.Fprintf(&b, "A|%d|%s|%s|%s|%d|%s|%s|%s\n", id, actor, device, action, version, reason, correlation, occurred.UTC().Format(time.RFC3339Nano))
	}
	if err := rows.Err(); err != nil {
		t.Fatal("read complete credential audit inventory", err)
	}
	return b.String()
}

func (f *postgresFaultFixture) memoryInventory(t *testing.T) string {
	t.Helper()
	// The public canonical status endpoint observes active A/B session state.
	// Ticket hashes are intentionally not exposed by the production API. Full
	// in-memory ticket-map observation is unavailable from this external test
	// package without adding a production hook, so ticket checks also require
	// rejected status and no returned enrollment token.
	return fmt.Sprintf("A|%s\nB|%s\n", f.connectivityState(t, f.cameraA), f.connectivityState(t, f.cameraB))
}

func (f *postgresFaultFixture) mutationInventory() string {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	return strings.Join(append([]string(nil), f.store.mutations...), "\n")
}

func (f *postgresFaultFixture) request(t *testing.T, method, path, body string, headers http.Header) int {
	t.Helper()
	request, err := http.NewRequest(method, f.http.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	for key, values := range headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	response, err := f.http.Client().Do(request)
	if err != nil {
		t.Fatal("canonical handler request", err)
	}
	defer response.Body.Close()
	return response.StatusCode
}

func (f *postgresFaultFixture) adminHeaders(correlation string) http.Header {
	return http.Header{
		"X-Test-Admin": {"authorized"}, "X-Reason-Code": {"ADMINISTRATIVE"},
		"X-Correlation-ID": {correlation},
	}
}

func assertNoUnauthorizedStateDelta(t *testing.T, f *postgresFaultFixture, operation func() int, wantStatus int) {
	t.Helper()
	beforeDB, beforeMemory, beforeMutations := f.durableInventory(t), f.memoryInventory(t), f.mutationInventory()
	if status := operation(); status != wantStatus {
		t.Fatalf("denied canonical request status=%d, want %d", status, wantStatus)
	}
	if got := f.durableInventory(t); got != beforeDB {
		t.Fatalf("denied request changed complete durable credential/audit inventory\nbefore:\n%s\nafter:\n%s", beforeDB, got)
	}
	if got := f.memoryInventory(t); got != beforeMemory {
		t.Fatalf("denied request changed in-memory ticket/session inventory\nbefore:\n%s\nafter:\n%s", beforeMemory, got)
	}
	if got := f.mutationInventory(); got != beforeMutations {
		t.Fatalf("denied request invoked credential mutation methods\nbefore=%q after=%q", beforeMutations, got)
	}
}

func TestODM3ID02ID03ID05ID07PostgresEnrollmentDenialsHaveNoSideEffects(t *testing.T) {
	f := newPostgresFaultFixture(t)
	cases := []struct {
		name, device, secret, body string
		status                     int
	}{
		{name: "unknown identity", device: "unknown-device-" + f.deviceA, secret: f.secretA, status: http.StatusUnauthorized},
		{name: "wrong credential", device: f.deviceA, secret: "wrong-secret-not-in-store", status: http.StatusUnauthorized},
		{name: "A credential claimed as B", device: f.deviceB, secret: f.secretA, status: http.StatusUnauthorized},
		{name: "B credential claimed as A", device: f.deviceA, secret: f.secretB, status: http.StatusUnauthorized},
		{name: "malformed JSON", body: `{"device_id":`, status: http.StatusBadRequest},
		{name: "empty identity", body: `{"device_id":"","enrollment_credential":"x"}`, status: http.StatusBadRequest},
		{name: "unknown field", body: `{"device_id":"` + f.deviceA + `","enrollment_credential":"` + f.secretA + `","camera_id":"` + f.cameraB + `"}`, status: http.StatusBadRequest},
		{name: "trailing JSON", body: `{"device_id":"` + f.deviceA + `","enrollment_credential":"` + f.secretA + `"}{}`, status: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.body
			if body == "" {
				body = fmt.Sprintf(`{"device_id":%q,"enrollment_credential":%q}`, tc.device, tc.secret)
			}
			assertNoUnauthorizedStateDelta(t, f, func() int {
				return f.request(t, http.MethodPost, "/device/v1/enroll", body, nil)
			}, tc.status)
		})
	}
}

func TestODM3ID08PostgresUnauthorizedAdminCannotMutateAnyIdentity(t *testing.T) {
	f := newPostgresFaultFixture(t)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/device/admin/v1/devices/unauthorized-" + f.deviceA + "/credentials", fmt.Sprintf(`{"camera_id":%q,"allowed_commands":["ping"]}`, "unauthorized-camera-"+f.cameraA)},
		{http.MethodPut, "/device/admin/v1/devices/" + f.deviceA + "/credentials", `{}`},
		{http.MethodDelete, "/device/admin/v1/devices/" + f.deviceB + "/credentials", ""},
	} {
		assertNoUnauthorizedStateDelta(t, f, func() int {
			return f.request(t, tc.method, tc.path, tc.body, http.Header{"X-Reason-Code": []string{"ADMINISTRATIVE"}})
		}, http.StatusForbidden)
	}
}

func TestODM3ID09PostgresExpiredCredentialCannotEnrollOrKeepSession(t *testing.T) {
	f := newPostgresFaultFixtureWithAExpiry(t, 8*time.Second)
	b := f.connect(t, f.deviceB, f.cameraB, f.secretB)
	peer := f.connect(t, f.deviceA, f.cameraA, f.secretA)
	readCtx, readCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer readCancel()
	if _, _, err := peer.Read(readCtx); err == nil {
		t.Fatal("active WSS session survived authoritative credential expiry")
	}
	// The expiry monitor sends the WebSocket close before readLoop's deferred
	// session removal commits. Wait for the observable state transition with a
	// short bounded deadline instead of assuming those goroutines are scheduled
	// in lockstep with the remote peer's close observation.
	f.waitConnectivityState(t, f.cameraA, "DISCONNECTED", 2*time.Second)
	if state := f.connectivityState(t, f.cameraB); state != "ONLINE" {
		t.Fatalf("A credential expiry affected unaffected B session: %q", state)
	}
	beforeDB, beforeMemory := f.durableInventory(t), f.memoryInventory(t)
	status := f.request(t, http.MethodPost, "/device/v1/enroll", fmt.Sprintf(`{"device_id":%q,"enrollment_credential":%q}`, f.deviceA, f.secretA), nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("expired credential enrollment status=%d, want 401", status)
	}
	if after := f.durableInventory(t); after != beforeDB {
		t.Fatalf("expired enrollment changed durable inventory\nbefore:\n%s\nafter:\n%s", beforeDB, after)
	}
	if after := f.memoryInventory(t); after != beforeMemory {
		t.Fatalf("expired enrollment changed ticket/session inventory\nbefore:\n%s\nafter:\n%s", beforeMemory, after)
	}
	f.heartbeat(t, b, f.deviceB, f.cameraB)
}

func TestODM3ID11ID12ID13ID14PostgresRotationWinsBarrierHeldReconnect(t *testing.T) {
	f := newPostgresFaultFixture(t)
	b := f.connect(t, f.deviceB, f.cameraB, f.secretB)
	// Obtain a legitimate one-time token for A, then pause Connect before its
	// authoritative PostgreSQL Get. Rotation commits while lookup is held.
	body := fmt.Sprintf(`{"device_id":%q,"enrollment_credential":%q}`, f.deviceA, f.secretA)
	response, err := f.http.Client().Post(f.http.URL+"/device/v1/enroll", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal("enroll A before controlled rotation", err)
	}
	var enrollment struct {
		ConnectionToken string `json:"connection_token"`
	}
	if response.StatusCode != http.StatusCreated || json.NewDecoder(response.Body).Decode(&enrollment) != nil || enrollment.ConnectionToken == "" {
		response.Body.Close()
		t.Fatalf("pre-rotation enrollment status=%d or token missing", response.StatusCode)
	}
	response.Body.Close()
	entered, _ := f.store.setFault(f.deviceA, "barrier-before-read")
	defer func() { f.store.releaseBarrier(); f.store.clearFault() }()
	endpoint := "ws" + strings.TrimPrefix(f.http.URL, "http") + "/device/v1/connect?device_id=" + url.QueryEscape(f.deviceA)
	dialResult := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + enrollment.ConnectionToken}}})
		if conn != nil {
			_ = conn.Close(websocket.StatusNormalClosure, "unexpected connection")
		}
		dialResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("canonical Connect did not reach pre-read barrier")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	current, found, err := f.base.Get(ctx, f.deviceA)
	if err != nil || !found {
		t.Fatalf("read A credential before rotation: found=%v err=%v", found, err)
	}
	newSecret := "rotated-device-secret-" + f.deviceA
	if _, err := f.base.Rotate(ctx, f.deviceA, current.Version, sha256.Sum256([]byte(newSecret)), time.Time{}, connectivity.CredentialAuditEvent{ActorID: "test-rotation", Action: "ROTATED", ReasonCode: "TEST", CorrelationID: "rotate-" + f.deviceA, OccurredAt: time.Now().UTC()}); err != nil {
		t.Fatal("commit real PostgreSQL credential rotation", err)
	}
	f.store.releaseBarrier()
	select {
	case err := <-dialResult:
		if err == nil {
			t.Fatal("connection using a pre-rotation enrollment ticket succeeded after version rotation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("barrier-controlled reconnect did not reach one terminal outcome")
	}
	// The controlled ordering ends with the stale ticket decision. Disable the
	// barrier before testing the old credential and fresh rotated credential;
	// those subsequent reads must not re-enter an already-closed barrier.
	f.store.clearFault()
	if state := f.connectivityState(t, f.cameraA); state != "DISCONNECTED" {
		t.Fatalf("stale pre-rotation A reconnect changed session state to %q", state)
	}
	if state := f.connectivityState(t, f.cameraB); state != "ONLINE" {
		t.Fatalf("rotation of A affected B session state %q", state)
	}
	if status := f.request(t, http.MethodPost, "/device/v1/enroll", fmt.Sprintf(`{"device_id":%q,"enrollment_credential":%q}`, f.deviceA, f.secretA), nil); status != http.StatusUnauthorized {
		t.Fatalf("old rotated credential status=%d, want 401", status)
	}
	// The new store version is authoritative for fresh enrollment and reconnect.
	connA := f.connect(t, f.deviceA, f.cameraA, newSecret)
	if state := f.connectivityState(t, f.cameraA); state != "ONLINE" {
		t.Fatalf("fresh rotated credential did not establish A session: %q", state)
	}
	if state := f.connectivityState(t, f.cameraB); state != "ONLINE" {
		t.Fatalf("fresh A session affected B: %q", state)
	}
	f.heartbeat(t, connA, f.deviceA, f.cameraA)
	f.heartbeat(t, b, f.deviceB, f.cameraB)
}

func TestODM3TCID15PostgresEnrollmentStoreErrorFailsClosedWithPeer(t *testing.T) {
	f := newPostgresFaultFixture(t)
	peer := f.connect(t, f.deviceB, f.cameraB, f.secretB)
	if state := f.connectivityState(t, f.cameraA); state != "DISCONNECTED" {
		t.Fatalf("camera A state before failed enrollment=%q, want DISCONNECTED", state)
	}
	f.store.setFault(f.deviceA, "operational-error")
	defer f.store.clearFault()
	body := fmt.Sprintf(`{"device_id":%q,"enrollment_credential":%q}`, f.deviceA, f.secretA)
	response, err := f.http.Client().Post(f.http.URL+"/device/v1/enroll", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal("canonical enrollment request", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("store operational failure enrollment status=%d, want 503", response.StatusCode)
	}
	if state := f.connectivityState(t, f.cameraA); state != "DISCONNECTED" {
		t.Fatalf("failed enrollment changed camera A session state to %q", state)
	}
	f.store.clearFault()
	// Retrying with the backing record proves the transient fault did not turn
	// the stored credential into an authoritative invalid/revoked verdict.
	response, err = f.http.Client().Post(f.http.URL+"/device/v1/enroll", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal("retry canonical enrollment after store recovery", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("valid backing credential after store recovery status=%d, want 201", response.StatusCode)
	}
	f.heartbeat(t, peer, f.deviceB, f.cameraB)
}

func TestODM3TCID16PostgresCommandStoreErrorDoesNotDispatchOrInvalidate(t *testing.T) {
	f := newPostgresFaultFixture(t)
	a := f.connect(t, f.deviceA, f.cameraA, f.secretA)
	b := f.connect(t, f.deviceB, f.cameraB, f.secretB)
	f.store.setFault(f.deviceA, "operational-error")
	defer f.store.clearFault()
	if _, err := f.server.Command(context.Background(), f.cameraA, connectivity.CommandPing, "fault-command-id-16"); !errors.Is(err, connectivity.ErrUnavailable) {
		t.Fatalf("command with PostgreSQL operational fault error=%v, want unavailable", err)
	}
	f.store.clearFault()
	f.heartbeat(t, a, f.deviceA, f.cameraA)
	f.heartbeat(t, b, f.deviceB, f.cameraB)
}

func runPostgresCommandLookupContextCase(t *testing.T, caseID string, makeContext func() (context.Context, context.CancelFunc), want error) {
	t.Helper()
	f := newPostgresFaultFixture(t)
	a := f.connect(t, f.deviceA, f.cameraA, f.secretA)
	b := f.connect(t, f.deviceB, f.cameraB, f.secretB)
	entered, _ := f.store.setFault(f.deviceA, "barrier")
	ctx, cancel := makeContext()
	defer cancel()
	defer func() { f.store.releaseBarrier(); f.store.clearFault() }()
	result := make(chan error, 1)
	go func() {
		_, err := f.server.Command(ctx, f.cameraA, connectivity.CommandPing, caseID)
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("PostgreSQL connectivity.CredentialStore.Get did not reach controlled test barrier")
	}
	if want == context.Canceled {
		cancel()
	} else {
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("caller deadline did not expire while the PostgreSQL lookup was held")
		}
	}
	f.store.releaseBarrier()
	select {
	case err := <-result:
		if !errors.Is(err, want) {
			t.Fatalf("canonical connectivity.Server.Command error=%v, want errors.Is(_, %v)", err, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command did not terminate within the contract bound after context termination")
	}
	f.store.clearFault()
	f.heartbeat(t, a, f.deviceA, f.cameraA)
	f.heartbeat(t, b, f.deviceB, f.cameraB)
}

func TestODM3TCID17PostgresCommandLookupCallerCancellation(t *testing.T) {
	runPostgresCommandLookupContextCase(t, "fault-command-id-17", func() (context.Context, context.CancelFunc) {
		return context.WithCancel(context.Background())
	}, context.Canceled)
}

func TestODM3TCID18PostgresCommandLookupDeadline(t *testing.T) {
	runPostgresCommandLookupContextCase(t, "fault-command-id-18", func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), 250*time.Millisecond)
	}, context.DeadlineExceeded)
}
