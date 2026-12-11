package cameraconnectivity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// identityStateStore is used only to expose durable mutation attempts while the
// real canonical HTTP handlers execute. It never grants an unknown identity.
type identityStateStore struct {
	mu        sync.Mutex
	records   map[string]CredentialRecord
	mutations int
}

func (s *identityStateStore) List(context.Context) ([]CredentialRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]CredentialRecord, 0, len(s.records))
	for _, record := range s.records {
		items = append(items, record)
	}
	return items, nil
}

func (s *identityStateStore) Get(_ context.Context, id string) (CredentialRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.records[id]
	return item, ok, nil
}

func (s *identityStateStore) Create(_ context.Context, record CredentialRecord, _ CredentialAuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mutations++
	if _, exists := s.records[record.DeviceID]; exists {
		return errors.New("duplicate")
	}
	s.records[record.DeviceID] = record
	return nil
}

func (s *identityStateStore) Rotate(context.Context, string, uint64, [32]byte, time.Time, CredentialAuditEvent) (CredentialRecord, error) {
	return CredentialRecord{}, errors.New("not used")
}

func (s *identityStateStore) Revoke(context.Context, string, uint64, CredentialAuditEvent) (CredentialRecord, error) {
	return CredentialRecord{}, errors.New("not used")
}

type denyIdentityAdmin struct{}

func (denyIdentityAdmin) AuthorizeDeviceCredentialAdmin(context.Context, *http.Request) (string, error) {
	return "", errors.New("denied")
}

func TestUnknownEnrollmentAndUnauthenticatedAdministrationLeaveNoTransientOrDurableState(t *testing.T) {
	store := &identityStateStore{records: map[string]CredentialRecord{}}
	var eventMu sync.Mutex
	var requestWindowEvents []string
	server, err := NewServerWithCredentialStore(Options{
		Environment: "development", AllowInsecureDevelopment: true,
		HeartbeatTimeout: time.Second, TicketTTL: time.Minute,
		CommandTimeout: time.Second, MaxDevices: 8,
	}, store, denyIdentityAdmin{})
	if err != nil {
		t.Fatal("construct canonical test server")
	}
	server.stateEventObserver = func(kind, deviceID string) {
		eventMu.Lock()
		requestWindowEvents = append(requestWindowEvents, kind+":"+deviceID)
		eventMu.Unlock()
	}
	defer server.Close()
	handler := server.Handler()

	body, _ := json.Marshal(map[string]string{
		"device_id":             "host-pinned-unknown-device",
		"enrollment_credential": "well-formed-but-unknown-credential-0001",
	})
	enroll := httptest.NewRequest(http.MethodPost, "/device/v1/enroll", bytesReader(body))
	enroll.Header.Set("Content-Type", "application/json")
	enrollResponse := httptest.NewRecorder()
	handler.ServeHTTP(enrollResponse, enroll)
	if enrollResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unknown device enrollment status=%d, want 401", enrollResponse.Code)
	}

	admin := httptest.NewRequest(http.MethodPost,
		"/device/admin/v1/devices/host-pinned-unauthorized-device/credentials",
		bytesReader([]byte(`{"camera_id":"host-pinned-unauthorized-camera","allowed_commands":["ping"]}`)))
	admin.Header.Set("Content-Type", "application/json")
	adminResponse := httptest.NewRecorder()
	handler.ServeHTTP(adminResponse, admin)
	if adminResponse.Code != http.StatusUnauthorized && adminResponse.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated administration status=%d, want denial", adminResponse.Code)
	}

	server.mu.Lock()
	ticketCount, sessionCount := len(server.tickets), len(server.sessions)
	server.mu.Unlock()
	store.mu.Lock()
	durableCount, mutationCount := len(store.records), store.mutations
	store.mu.Unlock()
	if ticketCount != 0 || sessionCount != 0 || durableCount != 0 || mutationCount != 0 {
		t.Fatalf("denied requests left state: tickets=%d sessions=%d durable=%d mutations=%d",
			ticketCount, sessionCount, durableCount, mutationCount)
	}
	eventMu.Lock()
	eventCount := len(requestWindowEvents)
	eventMu.Unlock()
	if eventCount != 0 {
		t.Fatalf("denied requests emitted transient ticket/session events: %v", requestWindowEvents)
	}
}

func bytesReader(value []byte) *bytes.Reader { return bytes.NewReader(value) }
