package cameraconnectivity

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type memoryCredentialStore struct {
	mu      sync.Mutex
	records map[string]CredentialRecord
	events  []CredentialAuditEvent
	err     error
}

type blockingCredentialLookupStore struct {
	CredentialStore
	block   atomic.Bool
	entered chan struct{}
	once    sync.Once
}

func (s *blockingCredentialLookupStore) Get(ctx context.Context, deviceID string) (CredentialRecord, bool, error) {
	if s.block.Load() {
		s.once.Do(func() { close(s.entered) })
		<-ctx.Done()
		return CredentialRecord{}, false, ctx.Err()
	}
	return s.CredentialStore.Get(ctx, deviceID)
}

func newMemoryCredentialStore(records ...CredentialRecord) *memoryCredentialStore {
	store := &memoryCredentialStore{records: map[string]CredentialRecord{}}
	for _, record := range records {
		store.records[record.DeviceID] = cloneCredentialRecord(record)
	}
	return store
}

func (s *memoryCredentialStore) List(context.Context) ([]CredentialRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	result := make([]CredentialRecord, 0, len(s.records))
	for _, record := range s.records {
		result = append(result, cloneCredentialRecord(record))
	}
	return result, nil
}

func (s *memoryCredentialStore) Get(_ context.Context, id string) (CredentialRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return CredentialRecord{}, false, s.err
	}
	record, ok := s.records[id]
	return cloneCredentialRecord(record), ok, nil
}

func (s *memoryCredentialStore) Create(_ context.Context, record CredentialRecord, event CredentialAuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if _, exists := s.records[record.DeviceID]; exists {
		return ErrCredentialConflict
	}
	for _, existing := range s.records {
		if existing.CredentialHash == record.CredentialHash {
			return ErrCredentialConflict
		}
	}
	s.records[record.DeviceID] = cloneCredentialRecord(record)
	s.events = append(s.events, event)
	return nil
}

func (s *memoryCredentialStore) Rotate(_ context.Context, id string, version uint64, hash [32]byte, expiry time.Time, event CredentialAuditEvent) (CredentialRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return CredentialRecord{}, s.err
	}
	record, exists := s.records[id]
	if !exists {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	if record.Version != version {
		return CredentialRecord{}, ErrCredentialConflict
	}
	for otherID, existing := range s.records {
		if otherID != id && existing.CredentialHash == hash {
			return CredentialRecord{}, ErrCredentialConflict
		}
	}
	record.CredentialHash = hash
	record.ExpiresAt = expiry
	record.RevokedAt = nil
	record.Version++
	s.records[id] = cloneCredentialRecord(record)
	s.events = append(s.events, event)
	return cloneCredentialRecord(record), nil
}

func (s *memoryCredentialStore) Revoke(_ context.Context, id string, version uint64, event CredentialAuditEvent) (CredentialRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return CredentialRecord{}, s.err
	}
	record, exists := s.records[id]
	if !exists {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	if record.Version != version {
		return CredentialRecord{}, ErrCredentialConflict
	}
	now := time.Now().UTC()
	record.RevokedAt = &now
	record.Version++
	s.records[id] = cloneCredentialRecord(record)
	s.events = append(s.events, event)
	return cloneCredentialRecord(record), nil
}

func cloneCredentialRecord(record CredentialRecord) CredentialRecord {
	record.AllowedCommands = append([]string(nil), record.AllowedCommands...)
	if record.RevokedAt != nil {
		revoked := *record.RevokedAt
		record.RevokedAt = &revoked
	}
	return record
}

type allowCredentialAdmin struct{ actor string }

func (a allowCredentialAdmin) AuthorizeDeviceCredentialAdmin(context.Context, *http.Request) (string, error) {
	return a.actor, nil
}

type denyCredentialAdmin struct{}

func (denyCredentialAdmin) AuthorizeDeviceCredentialAdmin(context.Context, *http.Request) (string, error) {
	return "", errors.New("denied")
}

type testClaimSecretProvisioner struct {
	secret   string
	cameraID string
	tenantID string
	actorID  string
	reason   string
	request  string
	err      error
}

func (p *testClaimSecretProvisioner) IssueCameraClaimSecret(_ context.Context, cameraID, tenantID, actorID, reason, correlation string) (string, error) {
	p.cameraID, p.actorID, p.reason, p.request = cameraID, actorID, reason, correlation
	p.tenantID = tenantID
	return p.secret, p.err
}

func durableRecord(deviceID, cameraID, secret string) CredentialRecord {
	return CredentialRecord{DeviceID: deviceID, CameraID: cameraID, CredentialHash: sha256.Sum256([]byte(secret)), AllowedCommands: []string{CommandPing}, Version: 1}
}

func durableTestServer(t *testing.T, store CredentialStore, authorizer DeviceCredentialAdminAuthorizer) (*Server, *httptest.Server) {
	t.Helper()
	options := Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: time.Second, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 8}
	server, err := NewServerWithCredentialStore(options, store, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(func() { server.Close(); httpServer.Close() })
	return server, httpServer
}

func lifecycleRequest(t *testing.T, client *http.Client, method, url, reason, body string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Reason-Code", reason)
	request.Header.Set("X-Correlation-ID", "test-correlation-01")
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func responseCredential(t *testing.T, response *http.Response) string {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(response.Body)
		t.Fatalf("credential response status=%d body=%s", response.StatusCode, raw)
	}
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("one-time credential response was cacheable")
	}
	var result struct {
		Credential string `json:"credential"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil || result.Credential == "" {
		t.Fatalf("one-time credential missing: %v", err)
	}
	return result.Credential
}

func TestCredentialIssueRotationAndRestartPersistence(t *testing.T) {
	store := newMemoryCredentialStore()
	server, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator-7"})
	_ = server
	url := ts.URL + "/device/admin/v1/devices/device-1/credentials"
	issued := responseCredential(t, lifecycleRequest(t, ts.Client(), http.MethodPost, url, "ADMINISTRATIVE", `{"camera_id":"camera-1","allowed_commands":["ping"]}`))
	if _, found, _ := store.Get(context.Background(), "device-1"); !found {
		t.Fatal("issued credential was not persisted")
	}
	resp, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-1","enrollment_credential":"`+issued+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issued credential failed enrollment: %d", resp.StatusCode)
	}
	rotated := responseCredential(t, lifecycleRequest(t, ts.Client(), http.MethodPut, url, "ADMINISTRATIVE", `{}`))
	for _, secret := range []string{issued, "forged-device-secret"} {
		resp, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-1","enrollment_credential":"`+secret+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("old/forged credential status=%d", resp.StatusCode)
		}
	}
	server.Close()
	restarted, restartedHTTP := durableTestServer(t, store, allowCredentialAdmin{actor: "operator-7"})
	defer restarted.Close()
	for _, tc := range []struct {
		secret string
		want   int
	}{{issued, http.StatusUnauthorized}, {rotated, http.StatusCreated}} {
		resp, err := restartedHTTP.Client().Post(restartedHTTP.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-1","enrollment_credential":"`+tc.secret+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("post-restart credential status=%d want=%d", resp.StatusCode, tc.want)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.events) != 2 || store.events[0].Action != "ISSUED" || store.events[1].Action != "ROTATED" || store.events[1].ActorID != "operator-7" || store.events[1].CorrelationID != "test-correlation-01" {
		t.Fatalf("lifecycle audit metadata invalid: %+v", store.events)
	}
	encoded, _ := json.Marshal(store.events)
	if strings.Contains(string(encoded), issued) || strings.Contains(string(encoded), rotated) {
		t.Fatal("credential secret appeared in audit event")
	}
}

func TestCredentialRevocationClosesActiveSessionAndRejectsReconnect(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0001"
	store := newMemoryCredentialStore(durableRecord("device-2", "camera-2", secret))
	_, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator-8"})
	token := enroll(t, ts.URL, "device-2", secret)
	connection := dialDevice(t, ts.URL, "device-2", token)
	heartbeat(t, connection, "device-2", "camera-2")
	response := lifecycleRequest(t, ts.Client(), http.MethodDelete, ts.URL+"/device/admin/v1/devices/device-2/credentials", "COMPROMISED", "")
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke response status=%d", response.StatusCode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, _, err := connection.Read(ctx); err == nil {
		t.Fatal("active WSS device session survived credential revocation")
	}
	response, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-2","enrollment_credential":"`+secret+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked credential reconnect status=%d", response.StatusCode)
	}
}

func TestDeviceAgentReturnsTerminalCredentialErrorOnActiveRevocation(t *testing.T) {
	const secret = "unique-device-enrollment-secret-agent-revoke"
	store := newMemoryCredentialStore(durableRecord("device-agent-revoke", "camera-agent-revoke", secret))
	deviceServer, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator-agent-revoke"})
	agent, err := NewAgent(AgentConfig{
		DeviceID: "device-agent-revoke", CameraID: "camera-agent-revoke", EnrollmentCredential: secret,
		ServerBaseURL: ts.URL, Environment: "development", AllowInsecureDevelopment: true,
		HeartbeatInterval: 10 * time.Millisecond, ReconnectMin: 10 * time.Millisecond, ReconnectMax: 20 * time.Millisecond,
	}, func(context.Context, string, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}, func() json.RawMessage { return json.RawMessage(`{}`) })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- agent.Run(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	connected := false
	for time.Now().Before(deadline) {
		status, statusErr := deviceServer.Status(context.Background(), "camera-agent-revoke")
		if statusErr == nil && strings.Contains(string(status), `"device_connectivity":"ONLINE"`) {
			connected = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !connected {
		t.Fatal("device agent did not establish its authenticated session")
	}
	response := lifecycleRequest(t, ts.Client(), http.MethodDelete, ts.URL+"/device/admin/v1/devices/device-agent-revoke/credentials", "COMPROMISED", "")
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke response status=%d", response.StatusCode)
	}
	select {
	case runErr := <-done:
		if !errors.Is(runErr, ErrDeviceCredentialRejected) {
			t.Fatalf("agent exit error=%v, want terminal credential denial", runErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not stop promptly after active credential revocation")
	}
}

func TestRevokedCredentialCanOnlyRecoverThroughExplicitRotation(t *testing.T) {
	const original = "unique-device-enrollment-secret-0002"
	store := newMemoryCredentialStore(durableRecord("device-3", "camera-3", original))
	_, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator-9"})
	credentialURL := ts.URL + "/device/admin/v1/devices/device-3/credentials"
	response := lifecycleRequest(t, ts.Client(), http.MethodDelete, credentialURL, "COMPROMISED", "")
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke response status=%d", response.StatusCode)
	}
	newSecret := responseCredential(t, lifecycleRequest(t, ts.Client(), http.MethodPut, credentialURL, "ADMINISTRATIVE", `{}`))
	for _, item := range []struct {
		secret string
		want   int
	}{{original, http.StatusUnauthorized}, {newSecret, http.StatusCreated}} {
		response, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-3","enrollment_credential":"`+item.secret+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != item.want {
			t.Errorf("recovery credential status=%d want=%d", response.StatusCode, item.want)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if got := store.events[len(store.events)-1].Action; got != "REACTIVATED" {
		t.Fatalf("recovery audit action=%q", got)
	}
}

func TestExpiredCredentialAndUnavailableStoreFailClosed(t *testing.T) {
	expired := durableRecord("device-expired", "camera-expired", "unique-expired-device-secret-0001")
	expired.ExpiresAt = time.Now().Add(-time.Second)
	store := newMemoryCredentialStore(expired)
	_, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator"})
	response, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-expired","enrollment_credential":"unique-expired-device-secret-0001"}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired credential status=%d", response.StatusCode)
	}
	store.mu.Lock()
	store.err = errors.New("database unavailable")
	store.mu.Unlock()
	response, err = ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-expired","enrollment_credential":"unique-expired-device-secret-0001"}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unavailable store enrollment status=%d", response.StatusCode)
	}
}

func TestActiveSessionExpiresAtCredentialDeadline(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0004"
	record := durableRecord("device-expiry", "camera-expiry", secret)
	record.ExpiresAt = time.Now().Add(500 * time.Millisecond)
	server, ts := durableTestServer(t, newMemoryCredentialStore(record), allowCredentialAdmin{actor: "operator"})
	connection := dialDevice(t, ts.URL, record.DeviceID, enroll(t, ts.URL, record.DeviceID, secret))
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, _, err := connection.Read(ctx); err == nil {
		t.Fatal("WSS session remained open after credential expiry")
	}
	if _, err := server.Command(context.Background(), record.CameraID, CommandPing, "expired-command-1"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("command after credential expiry error=%v", err)
	}
}

func TestCommandFailsClosedWhenPersistentCredentialStoreUnavailable(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0005"
	record := durableRecord("device-store-down", "camera-store-down", secret)
	store := newMemoryCredentialStore(record)
	server, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator"})
	connection := dialDevice(t, ts.URL, record.DeviceID, enroll(t, ts.URL, record.DeviceID, secret))
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	deviceSession := server.sessionForCamera(record.CameraID)
	store.mu.Lock()
	store.err = errors.New("database unavailable")
	store.mu.Unlock()
	if _, err := server.Command(context.Background(), record.CameraID, CommandPing, "store-down-command"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("command during credential store outage error=%v", err)
	}
	if server.sessionForCamera(record.CameraID) != deviceSession {
		t.Fatal("operational credential-store error invalidated the authenticated device session")
	}
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	deviceSession.mu.Lock()
	defer deviceSession.mu.Unlock()
	if len(deviceSession.pending) != 0 {
		t.Fatalf("command was dispatched while credential store was unavailable; pending=%d", len(deviceSession.pending))
	}
}

func TestEnrollmentFailsClosedWhenCredentialStoreUnavailable(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0007"
	record := durableRecord("device-enroll-store-down", "camera-enroll-store-down", secret)
	store := newMemoryCredentialStore(record)
	server, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator"})

	store.mu.Lock()
	store.err = errors.New("database unavailable")
	store.mu.Unlock()
	response, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(
		`{"device_id":"`+record.DeviceID+`","enrollment_credential":"`+secret+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("enrollment during credential-store outage status=%d, want 503", response.StatusCode)
	}
	if server.sessionForCamera(record.CameraID) != nil {
		t.Fatal("credential-store outage created an authenticated device session")
	}
}

func TestCommandCancellationDuringPersistentCredentialLookupPreservesSession(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0006"
	record := durableRecord("device-cancel-store", "camera-cancel-store", secret)
	base := newMemoryCredentialStore(record)
	store := &blockingCredentialLookupStore{CredentialStore: base, entered: make(chan struct{})}
	server, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator"})
	connection := dialDevice(t, ts.URL, record.DeviceID, enroll(t, ts.URL, record.DeviceID, secret))
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	deviceSession := server.sessionForCamera(record.CameraID)
	store.block.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := server.Command(ctx, record.CameraID, CommandPing, "cancel-store-read")
		result <- err
	}()
	select {
	case <-store.entered:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("credential lookup did not reach the controlled blocking point")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled credential lookup error=%v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled command did not finish promptly")
	}
	if server.sessionForCamera(record.CameraID) != deviceSession {
		t.Fatal("caller cancellation during credential lookup invalidated the authenticated device session")
	}
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	deviceSession.mu.Lock()
	defer deviceSession.mu.Unlock()
	if len(deviceSession.pending) != 0 {
		t.Fatalf("canceled lookup left a pending command: %d", len(deviceSession.pending))
	}
}

func TestCommandDeadlineDuringPersistentCredentialLookupPreservesSession(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0008"
	record := durableRecord("device-deadline-store", "camera-deadline-store", secret)
	base := newMemoryCredentialStore(record)
	store := &blockingCredentialLookupStore{CredentialStore: base, entered: make(chan struct{})}
	server, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator"})
	connection := dialDevice(t, ts.URL, record.DeviceID, enroll(t, ts.URL, record.DeviceID, secret))
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	deviceSession := server.sessionForCamera(record.CameraID)
	store.block.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := server.Command(ctx, record.CameraID, CommandPing, "deadline-store-read")
		result <- err
	}()
	select {
	case <-store.entered:
	case <-time.After(time.Second):
		t.Fatal("credential lookup did not reach the controlled blocking point")
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline-expired credential lookup error=%v, want context.DeadlineExceeded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("deadline-expired command did not finish promptly")
	}
	if server.sessionForCamera(record.CameraID) != deviceSession {
		t.Fatal("caller deadline during credential lookup invalidated the authenticated device session")
	}
	heartbeat(t, connection, record.DeviceID, record.CameraID)
	deviceSession.mu.Lock()
	defer deviceSession.mu.Unlock()
	if len(deviceSession.pending) != 0 {
		t.Fatalf("deadline-expired lookup left a pending command: %d", len(deviceSession.pending))
	}
}

func TestCredentialAdminRequiresExplicitAuthorizationAndReason(t *testing.T) {
	store := newMemoryCredentialStore()
	_, denied := durableTestServer(t, store, denyCredentialAdmin{})
	response, err := denied.Client().Post(denied.URL+"/device/admin/v1/devices/device-4/credentials", "application/json", strings.NewReader(`{"camera_id":"camera-4","allowed_commands":["ping"]}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthorized operator status=%d", response.StatusCode)
	}
	_, noAuthorizer := durableTestServer(t, newMemoryCredentialStore(), nil)
	request, _ := http.NewRequest(http.MethodPost, noAuthorizer.URL+"/device/admin/v1/devices/device-4/credentials", strings.NewReader(`{"camera_id":"camera-4","allowed_commands":["ping"]}`))
	response, err = noAuthorizer.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("missing operator authorizer status=%d", response.StatusCode)
	}
	_, allowed := durableTestServer(t, newMemoryCredentialStore(), allowCredentialAdmin{actor: "operator"})
	response = lifecycleRequest(t, allowed.Client(), http.MethodPost, allowed.URL+"/device/admin/v1/devices/device-4/credentials", "", `{"camera_id":"camera-4","allowed_commands":["ping"]}`)
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing reason code status=%d", response.StatusCode)
	}
}

func TestCredentialAdminRejectsBrowserOriginAndSecurePlainHTTP(t *testing.T) {
	store := newMemoryCredentialStore()
	_, development := durableTestServer(t, store, allowCredentialAdmin{actor: "operator"})
	request, _ := http.NewRequest(http.MethodPost, development.URL+"/device/admin/v1/devices/device-origin/credentials", strings.NewReader(`{"camera_id":"camera-origin","allowed_commands":["ping"]}`))
	request.Header.Set("Origin", "https://subscriber.example")
	request.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	response, err := development.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("admin request with browser Origin status=%d", response.StatusCode)
	}

	secureStore := newMemoryCredentialStore()
	secureOptions := Options{Environment: "production", TLSCertFile: "configured.crt", TLSKeyFile: "configured.key"}
	secure, err := NewServerWithCredentialStore(secureOptions, secureStore, allowCredentialAdmin{actor: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	plain := httptest.NewServer(secure.Handler())
	defer plain.Close()
	request, _ = http.NewRequest(http.MethodPost, plain.URL+"/device/admin/v1/devices/device-plain/credentials", strings.NewReader(`{"camera_id":"camera-plain","allowed_commands":["ping"]}`))
	request.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	response, err = plain.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("secure-mode plaintext admin issuance status=%d", response.StatusCode)
	}
	if _, err := NewServerWithCredentialStore(Options{Environment: "production"}, newMemoryCredentialStore(), nil); err == nil {
		t.Fatal("persistent secure server accepted configuration without TLS")
	}
}

func TestClaimSecretAdminEndpointRequiresOperatorAndReturnsSecretOnce(t *testing.T) {
	const secret = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if decoded, err := base64.RawURLEncoding.DecodeString(secret); err != nil || len(decoded) != 32 {
		t.Fatal("test claim secret must encode 256 bits")
	}
	record := durableRecord("claim-device", "claim-camera", "device-enrollment-secret-00000001")
	store := newMemoryCredentialStore(record)
	server, err := NewServerWithCredentialStore(Options{Environment: "development", AllowInsecureDevelopment: true}, store, allowCredentialAdmin{actor: "operator-service"})
	if err != nil {
		t.Fatal(err)
	}
	issuer := &testClaimSecretProvisioner{secret: secret}
	server.SetClaimSecretProvisioner(issuer)
	handler := server.Handler()
	unassigned := httptest.NewRequest(http.MethodPost, "/device/admin/v1/devices/claim-device/claim-secret", strings.NewReader(`{}`))
	unassigned.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	unassignedResponse := httptest.NewRecorder()
	handler.ServeHTTP(unassignedResponse, unassigned)
	if unassignedResponse.Code != http.StatusBadRequest || issuer.cameraID != "" {
		t.Fatalf("claim secret without tenant assignment status=%d issuer=%+v", unassignedResponse.Code, issuer)
	}
	req := httptest.NewRequest(http.MethodPost, "/device/admin/v1/devices/claim-device/claim-secret", strings.NewReader(`{"tenant_id":"tenant-a"}`))
	req.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	req.Header.Set("X-Correlation-ID", "claim-proof-01")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusCreated || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("claim secret issuance status=%d cache=%q body=%s", response.Code, response.Header().Get("Cache-Control"), response.Body.String())
	}
	var body struct {
		DeviceID    string `json:"device_id"`
		CameraID    string `json:"camera_id"`
		ClaimSecret string `json:"claim_secret"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.ClaimSecret != secret || body.DeviceID != record.DeviceID || body.CameraID != record.CameraID {
		t.Fatalf("claim proof response=%+v err=%v", body, err)
	}
	if issuer.cameraID != record.CameraID || issuer.tenantID != "tenant-a" || issuer.actorID != "operator-service" || issuer.reason != "ADMINISTRATIVE" || issuer.request != "claim-proof-01" {
		t.Fatalf("claim proof audit identity/metadata was not propagated: %+v", issuer)
	}

	deniedServer, err := NewServerWithCredentialStore(Options{Environment: "development", AllowInsecureDevelopment: true}, newMemoryCredentialStore(record), denyCredentialAdmin{})
	if err != nil {
		t.Fatal(err)
	}
	deniedIssuer := &testClaimSecretProvisioner{secret: secret}
	deniedServer.SetClaimSecretProvisioner(deniedIssuer)
	deniedRequest := httptest.NewRequest(http.MethodPost, "/device/admin/v1/devices/claim-device/claim-secret", strings.NewReader(`{"tenant_id":"tenant-a"}`))
	deniedRequest.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	deniedResponse := httptest.NewRecorder()
	deniedServer.Handler().ServeHTTP(deniedResponse, deniedRequest)
	if deniedResponse.Code != http.StatusForbidden || deniedIssuer.cameraID != "" {
		t.Fatalf("unauthorized claim-secret provisioning status=%d issuer=%+v", deniedResponse.Code, deniedIssuer)
	}

	originRequest := httptest.NewRequest(http.MethodPost, "/device/admin/v1/devices/claim-device/claim-secret", strings.NewReader(`{"tenant_id":"tenant-a"}`))
	originRequest.Header.Set("Origin", "https://subscriber.example")
	originRequest.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	originResponse := httptest.NewRecorder()
	handler.ServeHTTP(originResponse, originRequest)
	if originResponse.Code != http.StatusForbidden {
		t.Fatalf("browser-origin claim-secret request status=%d", originResponse.Code)
	}

	secureServer, err := NewServerWithCredentialStore(Options{Environment: "production", TLSCertFile: "configured.crt", TLSKeyFile: "configured.key"}, newMemoryCredentialStore(record), allowCredentialAdmin{actor: "operator-service"})
	if err != nil {
		t.Fatal(err)
	}
	secureServer.SetClaimSecretProvisioner(&testClaimSecretProvisioner{secret: secret})
	plainRequest := httptest.NewRequest(http.MethodPost, "/device/admin/v1/devices/claim-device/claim-secret", strings.NewReader(`{"tenant_id":"tenant-a"}`))
	plainRequest.Header.Set("X-Reason-Code", "ADMINISTRATIVE")
	plainResponse := httptest.NewRecorder()
	secureServer.Handler().ServeHTTP(plainResponse, plainRequest)
	if plainResponse.Code != http.StatusUpgradeRequired {
		t.Fatalf("secure-mode plaintext claim-secret request status=%d", plainResponse.Code)
	}
}

func TestEnrollmentTicketCannotRaceCredentialRevocation(t *testing.T) {
	const secret = "unique-device-enrollment-secret-0003"
	store := newMemoryCredentialStore(durableRecord("device-race", "camera-race", secret))
	_, ts := durableTestServer(t, store, allowCredentialAdmin{actor: "operator-race"})
	start := make(chan struct{})
	var wait sync.WaitGroup
	var token string
	var enrollmentStatus int
	wait.Add(2)
	go func() {
		defer wait.Done()
		<-start
		response, err := ts.Client().Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"device-race","enrollment_credential":"`+secret+`"}`))
		if err != nil {
			return
		}
		enrollmentStatus = response.StatusCode
		var body struct {
			Token string `json:"connection_token"`
		}
		_ = json.NewDecoder(response.Body).Decode(&body)
		response.Body.Close()
		token = body.Token
	}()
	go func() {
		defer wait.Done()
		<-start
		response := lifecycleRequest(t, ts.Client(), http.MethodDelete, ts.URL+"/device/admin/v1/devices/device-race/credentials", "ADMINISTRATIVE", "")
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Errorf("concurrent revoke status=%d", response.StatusCode)
		}
	}()
	close(start)
	wait.Wait()
	if enrollmentStatus != http.StatusCreated && enrollmentStatus != http.StatusUnauthorized {
		t.Fatalf("enrollment status during race=%d", enrollmentStatus)
	}
	if token != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		connection, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/device/v1/connect?device_id=device-race", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
		if err == nil {
			_, _, err = connection.Read(ctx)
			_ = connection.Close(websocket.StatusNormalClosure, "test complete")
		}
		if err == nil {
			t.Fatalf("ticket issued concurrently with revocation established a connection")
		}
	}
}

func TestNewServerWithCredentialStoreFailsClosedOnListError(t *testing.T) {
	store := newMemoryCredentialStore()
	store.err = errors.New("unavailable")
	if _, err := NewServerWithCredentialStore(Options{Environment: "development", AllowInsecureDevelopment: true}, store, nil); err == nil {
		t.Fatal("server started despite persistent credential store failure")
	}
}

func TestPersistentRegistryAndFakeStoreEnforceCredentialHashUniqueness(t *testing.T) {
	first := durableRecord("device-unique-1", "camera-unique-1", "shared-device-secret-0001")
	second := durableRecord("device-unique-2", "camera-unique-2", "shared-device-secret-0001")
	store := newMemoryCredentialStore(first, second)
	if _, err := NewServerWithCredentialStore(Options{Environment: "development", AllowInsecureDevelopment: true}, store, nil); err == nil {
		t.Fatal("persistent registry accepted duplicate credential hashes")
	}

	store = newMemoryCredentialStore(first)
	duplicate := second
	duplicate.Version = 1
	if err := store.Create(context.Background(), duplicate, CredentialAuditEvent{Action: "ISSUED"}); !errors.Is(err, ErrCredentialConflict) {
		t.Fatalf("fake store create duplicate hash error=%v", err)
	}
	other := durableRecord("device-unique-3", "camera-unique-3", "another-device-secret-0001")
	store = newMemoryCredentialStore(first, other)
	if _, err := store.Rotate(context.Background(), first.DeviceID, first.Version, other.CredentialHash, time.Time{}, CredentialAuditEvent{Action: "ROTATED"}); !errors.Is(err, ErrCredentialConflict) {
		t.Fatalf("fake store rotate duplicate hash error=%v", err)
	}
}
