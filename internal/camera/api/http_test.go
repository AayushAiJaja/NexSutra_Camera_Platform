package cameraapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"isp_management_abstraction/internal/camera/catalog"
	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/camera/media"
	"isp_management_abstraction/internal/camera/ownership"
	"isp_management_abstraction/internal/camera/virtualcamera"
	"isp_management_abstraction/internal/domain"
)

type fakeControl struct{}

type recordingControl struct {
	requestIDs []string
	cameras    []string
	err        error
}

func (c *recordingControl) Status(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"state":"online"}`), nil
}
func (c *recordingControl) Command(_ context.Context, cameraID, _ string, requestID string) (json.RawMessage, error) {
	c.requestIDs = append(c.requestIDs, requestID)
	c.cameras = append(c.cameras, cameraID)
	if c.err != nil {
		return nil, c.err
	}
	return json.RawMessage(`{"request_id":"` + requestID + `","success":true}`), nil
}

type fakeSessionKicker struct {
	ids []string
	err error
}

func (f *fakeSessionKicker) KickWebRTCSession(_ context.Context, id string) error {
	f.ids = append(f.ids, id)
	return f.err
}

type claimOIDCProvider struct{ state, nonce string }

func (p *claimOIDCProvider) AuthorizationURL(state, nonce, _ string) (string, error) {
	p.state, p.nonce = state, nonce
	return "https://idp.example.invalid/authorize", nil
}
func (p *claimOIDCProvider) Exchange(_ context.Context, code, _, nonce string) (identity.VerifiedIdentity, error) {
	if code != "verified-code" || nonce != p.nonce {
		return identity.VerifiedIdentity{}, errors.New("invalid synthetic OIDC exchange")
	}
	return identity.VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "oidc-subject"}, nil
}

type memoryOwnership struct {
	mu             sync.Mutex
	secret         []byte
	eligibleTenant string
	owner          *ownership.Owner
	policyErr      error
}

func (m *memoryOwnership) Claim(_ context.Context, cameraID string, secret []byte, tenantID, subscriberID, actorID, _ string) (ownership.Owner, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner != nil || tenantID != m.eligibleTenant || !bytes.Equal(secret, m.secret) {
		return ownership.Owner{}, ownership.ErrClaimUnavailable
	}
	m.owner = &ownership.Owner{CameraID: cameraID, TenantID: tenantID, SubscriberID: subscriberID, ClaimedAt: time.Now()}
	return *m.owner, nil
}

func (m *memoryOwnership) Revoke(_ context.Context, cameraID, tenantID, subscriberID, _, _, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner == nil || m.owner.CameraID != cameraID || m.owner.TenantID != tenantID || m.owner.SubscriberID != subscriberID {
		return ownership.ErrNotOwned
	}
	m.owner = nil
	return nil
}

func (m *memoryOwnership) AllowsCamera(_ context.Context, principal identity.Principal, cameraID domain.CameraID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.policyErr != nil {
		return false, m.policyErr
	}
	return m.owner != nil && m.owner.CameraID == string(cameraID) && m.owner.TenantID == principal.Tenant && m.owner.SubscriberID == principal.ID, nil
}

func (fakeControl) Status(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"camera_id":"TM-CAM-0004","state":"online"}`), nil
}
func (fakeControl) Command(context.Context, string, string, string) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"command_response","success":true}`), nil
}

func TestCameraPlatformCanonicalRoutesAndDemoIsolation(t *testing.T) {
	catalog := virtualcamera.NewCatalog("TM-CAM-0004", "Virtual Wi-Fi Camera", "camprof_tm_virtual_main")
	service, err := cameras.NewService(catalog)
	if err != nil {
		t.Fatal(err)
	}
	mediaService, err := media.NewService(service, "http://localhost:8889", 15*time.Minute, []media.Mapping{{CameraID: domain.CameraID("TM-CAM-0004"), ProfileID: domain.CameraProfileID("camprof_tm_virtual_main"), Path: "tmcam-virtual", AllowedDemoSubscribers: []string{"TM-SUB-0003"}}})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewConfiguredAccessPolicy([]AccessGrant{
		{PrincipalID: "TM-SUB-0003", TenantID: "tenant-a", CameraID: "TM-CAM-0004"},
		{PrincipalID: "TM-SUB-0006", TenantID: "tenant-a", CameraID: "TM-CAM-0004"},
	})
	if err != nil {
		t.Fatal(err)
	}
	apiHandler := NewHandlerWithMediaMTXAuthConfig(service, mediaService, fakeControl{}, policy, MediaMTXAuthConfig{CallbackSecret: "callback-shared-secret", APIUsername: "mtx-api", APIPassword: "api-pass", PublisherUsername: "camera-publisher", PublisherPassword: "publish-pass"})
	var handler http.Handler = apiHandler
	kicker := &fakeSessionKicker{}
	mediaService.SetSessionTerminator(kicker)
	fixtures, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"TM-SUB-0003": {ID: "TM-SUB-0003", Tenant: "tenant-a", Subject: "TM-SUB-0003"},
		"TM-SUB-0004": {ID: "TM-SUB-0004", Tenant: "tenant-a", Subject: "TM-SUB-0004"},
		"TM-SUB-0005": {ID: "TM-SUB-0003", Tenant: "tenant-b", Subject: "TM-SUB-0003"},
		"TM-SUB-0006": {ID: "TM-SUB-0006", Tenant: "tenant-a", Subject: "TM-SUB-0006"},
	}, apiHandler)
	if err != nil {
		t.Fatal(err)
	}
	handler = fixtures
	unauth := httptest.NewRecorder()
	handler.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/api/v1/cameras", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list returned %d", unauth.Code)
	}
	for _, path := range []string{"/api/v1/cameras", "/api/v1/cameras/TM-CAM-0004", "/api/v1/cameras/TM-CAM-0004/profiles", "/api/v1/cameras/TM-CAM-0004/capabilities", "/api/v1/demo-subscribers/TM-SUB-0003/cameras/TM-CAM-0004/runtime"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0003")
		handler.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("GET %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/demo-subscribers/TM-SUB-0003/cameras/TM-CAM-0004/commands", strings.NewReader(`{"command":"start_stream"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0003")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != 200 {
		t.Fatalf("assigned command returned %d: %s", rec.Code, rec.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/demo-subscribers/TM-SUB-0004/cameras/TM-CAM-0004/runtime", nil)
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0004")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != 403 {
		t.Fatalf("unassigned demo subscriber got %d", rec.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/demo-subscribers/TM-SUB-0003/cameras/TM-CAM-0004/runtime", nil)
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0005")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant fixture got %d", rec.Code)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/cameras/TM-CAM-0004/media-sessions", strings.NewReader(`{"demo_subscriber_id":"TM-SUB-9999","profile_id":"camprof_tm_virtual_main"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0003")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forged subscriber ID was accepted: %d", rec.Code)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/cameras/TM-CAM-0004/media-sessions", strings.NewReader(`{"demo_subscriber_id":"TM-SUB-0003","profile_id":"camprof_tm_virtual_main"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != http.StatusCreated {
		t.Fatalf("authorized media request returned %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("media credential response cache policy = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
	var created media.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.MediaCredential == "" || strings.Contains(created.PlaybackURL, created.MediaCredential) {
		t.Fatal("playback credential must be returned separately from the WHEP URL")
	}
	callback := func(body, secret string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/internal/media/authorize?secret="+secret, strings.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	authBody := `{"action":"read","path":"tmcam-virtual","protocol":"webrtc","id":"00000000-0000-4000-8000-000000000001","token":"` + created.MediaCredential + `","user":"ignored-extra"}`
	if response := callback(authBody, "wrong-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("callback accepted without shared secret: %d", response.Code)
	}
	if response := callback(strings.Replace(authBody, `"action":"read"`, `"action":"publish"`, 1), "callback-shared-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("callback accepted publish action: %d", response.Code)
	}
	if response := callback(strings.Replace(authBody, `"path":"tmcam-virtual"`, `"path":"other-camera"`, 1), "callback-shared-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("callback accepted another path: %d", response.Code)
	}
	if response := callback(authBody, "callback-shared-secret"); response.Code != http.StatusOK {
		t.Fatalf("authorized WHEP callback returned %d: %s", response.Code, response.Body.String())
	}
	if response := callback(`{"action":"api","user":"mtx-api","password":"api-pass"}`, "callback-shared-secret"); response.Code != http.StatusOK {
		t.Fatalf("MediaMTX API service auth failed: %d", response.Code)
	}
	if response := callback(`{"action":"api","user":"mtx-api","password":"wrong"}`, "callback-shared-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("forged MediaMTX API credential accepted: %d", response.Code)
	}
	if response := callback(`{"action":"publish","path":"tmcam-virtual","user":"camera-publisher","password":"publish-pass"}`, "callback-shared-secret"); response.Code != http.StatusOK {
		t.Fatalf("configured publisher was denied: %d %s", response.Code, response.Body.String())
	}
	if response := callback(`{"action":"publish","path":"unmapped","user":"camera-publisher","password":"publish-pass"}`, "callback-shared-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("publisher was allowed on unmapped path: %d", response.Code)
	}
	if response := callback(`{"action":"publish","path":"tmcam-virtual","token":"`+created.MediaCredential+`"}`, "callback-shared-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("subscriber bearer authorized publishing: %d", response.Code)
	}
	if err := apiHandler.RevokeCameraAccess(context.Background(), "TM-SUB-0003", "tenant-a", "TM-CAM-0004"); err != nil {
		t.Fatalf("ownership revocation failed: %v", err)
	}
	if len(kicker.ids) != 1 || kicker.ids[0] != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("ownership revocation did not kick scoped session: %v", kicker.ids)
	}
	if response := callback(authBody, "callback-shared-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked ownership allowed new playback: %d", response.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/media-sessions/"+created.ID, nil)
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0006")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("another authorized principal read session playback URL: %d", rec.Code)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/demo-subscribers/TM-SUB-0004/cameras/TM-CAM-0004/commands", strings.NewReader(`{"command":"start_stream"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0003")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forged command subscriber ID returned %d", rec.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/cpes", nil)
	request.Header.Set("X-Camera-Dev-Fixture", "TM-SUB-0003")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != 404 {
		t.Fatalf("camera-only router unexpectedly registered ISP API: %d", rec.Code)
	}
}

func TestAuthenticatedSubscriberClaimsOwnsAndReleasesCamera(t *testing.T) {
	cameraID := domain.CameraID("TM-CAM-0004")
	catalog := virtualcamera.NewCatalog(string(cameraID), "Virtual Camera", "camprof_tm_virtual_main")
	cameraService, err := cameras.NewService(catalog)
	if err != nil {
		t.Fatal(err)
	}
	mediaService, err := media.NewService(cameraService, "http://localhost:8889", 15*time.Minute, []media.Mapping{{CameraID: cameraID, ProfileID: domain.CameraProfileID("camprof_tm_virtual_main"), Path: "tmcam-virtual"}})
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	secretBytes, err := ownership.ParseClaimSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	ownershipStore := &memoryOwnership{secret: secretBytes, eligibleTenant: "tenant-a"}
	apiHandler := NewHandlerWithOwnership(cameraService, mediaService, fakeControl{}, ownershipStore, MediaMTXAuthConfig{}, ownershipStore)
	kicker := &fakeSessionKicker{}
	mediaService.SetSessionTerminator(kicker)
	fixtures, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"subscriber-a":        {ID: "principal-a", Tenant: "tenant-a", Subject: "subject-a"},
		"subscriber-a-second": {ID: "principal-a", Tenant: "tenant-a", Subject: "subject-a"},
		"subscriber-b":        {ID: "principal-b", Tenant: "tenant-b", Subject: "subject-b"},
	}, apiHandler)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/cameras/"+string(cameraID)+"/claim", strings.NewReader(`{"claim_secret":"`+secret+`","subscriber_id":"forged"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recorder := httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("forged subscriber claim returned %d: %s", recorder.Code, recorder.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/cameras/"+string(cameraID)+"/claim", strings.NewReader(`{"claim_secret":"`+secret+`"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("first authenticated claim returned %d: %s", recorder.Code, recorder.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+string(cameraID), nil)
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-b")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant owner detail returned %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/cameras/"+string(cameraID)+"/media-sessions", strings.NewReader(`{"profile_id":"camprof_tm_virtual_main"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("owner media session returned %d: %s", recorder.Code, recorder.Body.String())
	}
	var session media.Session
	if err := json.Unmarshal(recorder.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	getSession := httptest.NewRequest(http.MethodGet, "/api/v1/media-sessions/"+session.ID, nil)
	getSession.Header.Set("X-Camera-Dev-Fixture", "subscriber-a-second")
	getRecorder := httptest.NewRecorder()
	fixtures.ServeHTTP(getRecorder, getSession)
	if getRecorder.Code != http.StatusNotFound {
		t.Fatalf("another BFF session for the same subscriber read a media session: %d", getRecorder.Code)
	}
	getSession = httptest.NewRequest(http.MethodGet, "/api/v1/media-sessions/"+session.ID, nil)
	getSession.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	getRecorder = httptest.NewRecorder()
	fixtures.ServeHTTP(getRecorder, getSession)
	var metadata media.Session
	if err := json.Unmarshal(getRecorder.Body.Bytes(), &metadata); err != nil || getRecorder.Code != http.StatusOK || metadata.MediaCredential != "" || getRecorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("session metadata exposed a bearer or was not no-store: status=%d body=%s err=%v", getRecorder.Code, getRecorder.Body.String(), err)
	}
	mediaRequest := media.MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "tmcam-virtual", ID: "00000000-0000-4000-8000-000000000001", Token: session.MediaCredential}
	if _, err := mediaService.AuthorizeMediaMTXRead(context.Background(), mediaRequest); err != nil {
		t.Fatal("authorize owner playback before release:", err)
	}
	renewal := httptest.NewRequest(http.MethodPost, "/api/v1/media-sessions/"+session.ID+"/renew", nil)
	renewal.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	renewalRecorder := httptest.NewRecorder()
	fixtures.ServeHTTP(renewalRecorder, renewal)
	if renewalRecorder.Code != http.StatusOK || renewalRecorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authorized media renewal returned %d: %s", renewalRecorder.Code, renewalRecorder.Body.String())
	}
	var rotated struct {
		Credential string    `json:"media_credential"`
		ExpiresAt  time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(renewalRecorder.Body.Bytes(), &rotated); err != nil || rotated.Credential == "" || rotated.Credential == mediaRequest.Token || rotated.ExpiresAt.IsZero() {
		t.Fatalf("renewal response did not safely rotate the credential: credential_present=%t expires_at_present=%t error=%v", rotated.Credential != "", !rotated.ExpiresAt.IsZero(), err)
	}
	if _, err := mediaService.AuthorizeMediaMTXRead(context.Background(), mediaRequest); err == nil {
		t.Fatal("old media credential remained valid after renewal")
	}
	mediaRequest.Token = rotated.Credential
	if _, err := mediaService.AuthorizeMediaMTXRead(context.Background(), mediaRequest); err != nil {
		t.Fatal("renewed credential did not authorize the existing viewer:", err)
	}
	ownershipStore.mu.Lock()
	ownershipStore.policyErr = errors.New("synthetic ownership database outage")
	ownershipStore.mu.Unlock()
	transientRenewal := httptest.NewRequest(http.MethodPost, "/api/v1/media-sessions/"+session.ID+"/renew", nil)
	transientRenewal.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	transientRecorder := httptest.NewRecorder()
	fixtures.ServeHTTP(transientRecorder, transientRenewal)
	if transientRecorder.Code != http.StatusServiceUnavailable || !strings.Contains(transientRecorder.Body.String(), "AUTHORIZATION_UNAVAILABLE") {
		t.Fatalf("authorization dependency failure returned %d: %s", transientRecorder.Code, transientRecorder.Body.String())
	}
	if _, err := mediaService.AuthorizeMediaMTXRead(context.Background(), mediaRequest); err != nil {
		t.Fatal("transient policy failure revoked the existing playback grant:", err)
	}
	ownershipStore.mu.Lock()
	ownershipStore.policyErr = nil
	ownershipStore.mu.Unlock()
	recoveredRenewal := httptest.NewRequest(http.MethodPost, "/api/v1/media-sessions/"+session.ID+"/renew", nil)
	recoveredRenewal.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recoveredRecorder := httptest.NewRecorder()
	fixtures.ServeHTTP(recoveredRecorder, recoveredRenewal)
	if recoveredRecorder.Code != http.StatusOK {
		t.Fatalf("playback renewal did not recover after policy restored: %d: %s", recoveredRecorder.Code, recoveredRecorder.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/demo-subscribers/subject-a/cameras/"+string(cameraID)+"/commands", strings.NewReader(`{"command":"ping"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("owner command returned %d: %s", recorder.Code, recorder.Body.String())
	}
	request = httptest.NewRequest(http.MethodDelete, "/api/v1/cameras/"+string(cameraID)+"/ownership", nil)
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	kicker.err = errors.New("synthetic MediaMTX kick failure")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "MEDIA_TERMINATION_PENDING") {
		t.Fatalf("owner release termination failure returned %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(kicker.ids) != 1 || kicker.ids[0] != mediaRequest.ID {
		t.Fatalf("ownership release did not attempt to terminate only the active viewer: %v", kicker.ids)
	}
	kicker.err = nil
	if err := mediaService.RetryPendingKicks(context.Background()); err != nil {
		t.Fatal("retry pending ownership-release kick:", err)
	}
	if len(kicker.ids) != 2 || kicker.ids[1] != mediaRequest.ID || len(mediaService.PendingTerminationIDs()) != 0 {
		t.Fatalf("pending viewer termination did not retry selectively: kicked=%v pending=%v", kicker.ids, mediaService.PendingTerminationIDs())
	}
	if _, err := mediaService.AuthorizeMediaMTXRead(context.Background(), mediaRequest); err == nil {
		t.Fatal("previous playback grant remained authorized after ownership release")
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/cameras/"+string(cameraID)+"/media-sessions", strings.NewReader(`{"profile_id":"camprof_tm_virtual_main"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("media access after ownership release returned %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/demo-subscribers/subject-a/cameras/"+string(cameraID)+"/commands", strings.NewReader(`{"command":"ping"}`))
	request.Header.Set("X-Camera-Dev-Fixture", "subscriber-a")
	recorder = httptest.NewRecorder()
	fixtures.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("command after ownership release returned %d", recorder.Code)
	}
}

func TestClaimUsesVerifiedBFFPrincipalAndRejectsUnauthenticatedRequest(t *testing.T) {
	cameraID := domain.CameraID("TM-CAM-0004")
	catalog := virtualcamera.NewCatalog(string(cameraID), "Virtual Camera", "camprof_tm_virtual_main")
	cameraService, err := cameras.NewService(catalog)
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	secretBytes, _ := ownership.ParseClaimSecret(secret)
	ownershipStore := &memoryOwnership{secret: secretBytes, eligibleTenant: "wrong-tenant"}
	apiHandler := NewHandlerWithOwnership(cameraService, nil, nil, ownershipStore, MediaMTXAuthConfig{}, ownershipStore)
	provider := &claimOIDCProvider{}
	identityConfig := identity.Config{Profile: identity.ProfileSecure, Issuer: "https://idp.example.invalid", ClientID: "claim-test-client", ClientSecret: "synthetic-only", RedirectURI: "https://camera.example.invalid/oidc/callback", PublicOrigin: "https://camera.example.invalid", Mappings: []identity.PrincipalMapping{{Issuer: "https://idp.example.invalid", Subject: "oidc-subject", Principal: "verified-principal", Tenant: "verified-tenant"}}}
	handler, err := identity.NewHandlerWithAPI(identityConfig, provider, nil, apiHandler)
	if err != nil {
		t.Fatal(err)
	}
	claimPath := "/api/v1/cameras/" + string(cameraID) + "/claim"
	unauthenticated := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodPost, claimPath, strings.NewReader(`{"claim_secret":"`+secret+`"}`)))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated claim returned %d", unauthenticated.Code)
	}

	beginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/sessions", strings.NewReader(`{"return_uri":"https://camera.example.invalid/cameras"}`))
	beginRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	begin := httptest.NewRecorder()
	handler.ServeHTTP(begin, beginRequest)
	if begin.Code != http.StatusCreated {
		t.Fatalf("OIDC login start returned %d: %s", begin.Code, begin.Body.String())
	}
	var flow struct {
		ID string `json:"flow_id"`
	}
	if err := json.Unmarshal(begin.Body.Bytes(), &flow); err != nil || flow.ID == "" {
		t.Fatalf("OIDC flow response invalid: %+v, %v", flow, err)
	}
	var flowCookie *http.Cookie
	for _, cookie := range begin.Result().Cookies() {
		if cookie.Name == "__Host-camera-flow" {
			flowCookie = cookie
		}
	}
	if flowCookie == nil {
		t.Fatal("OIDC flow cookie missing")
	}
	completeRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/sessions/"+flow.ID+"/complete", strings.NewReader(`{"authorization_code":"verified-code","state":"`+provider.state+`"}`))
	completeRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	completeRequest.AddCookie(flowCookie)
	complete := httptest.NewRecorder()
	handler.ServeHTTP(complete, completeRequest)
	if complete.Code != http.StatusNoContent {
		t.Fatalf("OIDC flow completion returned %d: %s", complete.Code, complete.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, cookie := range complete.Result().Cookies() {
		if cookie.Name == "__Host-camera-session" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("BFF session cookie missing")
	}
	currentRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	currentRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	currentRequest.AddCookie(sessionCookie)
	current := httptest.NewRecorder()
	handler.ServeHTTP(current, currentRequest)
	var currentSession struct {
		CSRF string `json:"csrf_token"`
	}
	if current.Code != http.StatusOK || json.Unmarshal(current.Body.Bytes(), &currentSession) != nil || currentSession.CSRF == "" {
		t.Fatalf("BFF session lookup returned %d: %s", current.Code, current.Body.String())
	}
	claimRequest := httptest.NewRequest(http.MethodPost, claimPath, strings.NewReader(`{"claim_secret":"`+secret+`","subscriber_id":"attacker"}`))
	claimRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	claimRequest.Header.Set("X-CSRF-Token", currentSession.CSRF)
	claimRequest.AddCookie(sessionCookie)
	claim := httptest.NewRecorder()
	handler.ServeHTTP(claim, claimRequest)
	if claim.Code != http.StatusNotFound {
		t.Fatalf("claim with forged body identity returned %d: %s", claim.Code, claim.Body.String())
	}
	claimRequest = httptest.NewRequest(http.MethodPost, claimPath, strings.NewReader(`{"claim_secret":"`+secret+`"}`))
	claimRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	claimRequest.Header.Set("X-CSRF-Token", currentSession.CSRF)
	claimRequest.AddCookie(sessionCookie)
	claim = httptest.NewRecorder()
	handler.ServeHTTP(claim, claimRequest)
	if claim.Code != http.StatusNotFound || ownershipStore.owner != nil || !bytes.Equal(ownershipStore.secret, secretBytes) {
		t.Fatalf("cross-tenant BFF claim was not rejected without consuming proof: status=%d owner=%+v", claim.Code, ownershipStore.owner)
	}
	ownershipStore.mu.Lock()
	ownershipStore.eligibleTenant = "verified-tenant"
	ownershipStore.mu.Unlock()
	claimRequest = httptest.NewRequest(http.MethodPost, claimPath, strings.NewReader(`{"claim_secret":"`+secret+`"}`))
	claimRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	claimRequest.Header.Set("X-CSRF-Token", currentSession.CSRF)
	claimRequest.AddCookie(sessionCookie)
	claim = httptest.NewRecorder()
	handler.ServeHTTP(claim, claimRequest)
	if claim.Code != http.StatusCreated {
		t.Fatalf("verified BFF claim returned %d: %s", claim.Code, claim.Body.String())
	}
	ownedList := httptest.NewRequest(http.MethodGet, "/api/v1/cameras", nil)
	ownedList.Header.Set("Origin", identityConfig.PublicOrigin)
	ownedList.AddCookie(sessionCookie)
	ownedListResponse := httptest.NewRecorder()
	handler.ServeHTTP(ownedListResponse, ownedList)
	var cameraList struct {
		Items []json.RawMessage `json:"items"`
	}
	if ownedListResponse.Code != http.StatusOK || json.Unmarshal(ownedListResponse.Body.Bytes(), &cameraList) != nil || len(cameraList.Items) != 1 {
		t.Fatalf("verified BFF principal did not list its claimed camera: status=%d body=%s", ownedListResponse.Code, ownedListResponse.Body.String())
	}
	ownedDetail := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+string(cameraID), nil)
	ownedDetail.Header.Set("Origin", identityConfig.PublicOrigin)
	ownedDetail.AddCookie(sessionCookie)
	ownedDetailResponse := httptest.NewRecorder()
	handler.ServeHTTP(ownedDetailResponse, ownedDetail)
	if ownedDetailResponse.Code != http.StatusOK {
		t.Fatalf("verified BFF principal could not read claimed camera detail: status=%d body=%s", ownedDetailResponse.Code, ownedDetailResponse.Body.String())
	}
	wrongSecret, _, err := ownership.NewClaimSecret()
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		limitedRequest := httptest.NewRequest(http.MethodPost, claimPath, strings.NewReader(`{"claim_secret":"`+wrongSecret+`"}`))
		limitedRequest.Header.Set("Origin", identityConfig.PublicOrigin)
		limitedRequest.Header.Set("X-CSRF-Token", currentSession.CSRF)
		limitedRequest.AddCookie(sessionCookie)
		limited := httptest.NewRecorder()
		handler.ServeHTTP(limited, limitedRequest)
		if limited.Code != http.StatusNotFound {
			t.Fatalf("claim attempt %d returned %d before configured limit", attempt+1, limited.Code)
		}
	}
	limitedRequest := httptest.NewRequest(http.MethodPost, claimPath, strings.NewReader(`{"claim_secret":"`+wrongSecret+`"}`))
	limitedRequest.Header.Set("Origin", identityConfig.PublicOrigin)
	limitedRequest.Header.Set("X-CSRF-Token", currentSession.CSRF)
	limitedRequest.AddCookie(sessionCookie)
	limited := httptest.NewRecorder()
	handler.ServeHTTP(limited, limitedRequest)
	if limited.Code != http.StatusTooManyRequests {
		t.Fatalf("claim attempt beyond bounded retry limit returned %d", limited.Code)
	}
	ownershipStore.mu.Lock()
	defer ownershipStore.mu.Unlock()
	if ownershipStore.owner == nil || ownershipStore.owner.TenantID != "verified-tenant" || ownershipStore.owner.SubscriberID != "verified-principal" {
		t.Fatalf("ownership did not use verified BFF context: %+v", ownershipStore.owner)
	}
}

func TestConfiguredPolicyRejectsCrossTenantCameraGrants(t *testing.T) {
	_, err := NewConfiguredAccessPolicy([]AccessGrant{
		{PrincipalID: "principal-a", TenantID: "tenant-a", CameraID: "cam_shared"},
		{PrincipalID: "principal-b", TenantID: "tenant-b", CameraID: "cam_shared"},
	})
	if err == nil {
		t.Fatal("configured one camera across tenants")
	}
}

func TestCommandAuthorizationAndCorrelationBoundary(t *testing.T) {
	cameraID := domain.CameraID("TM-CAM-CTRL-01")
	catalog := virtualcamera.NewCatalog(string(cameraID), "Control Test Camera", "camprof_ctrl_test")
	cameraService, err := cameras.NewService(catalog)
	if err != nil {
		t.Fatal(err)
	}
	mediaService, err := media.NewService(cameraService, "http://localhost:8889", time.Minute, []media.Mapping{{CameraID: cameraID, ProfileID: "camprof_ctrl_test", Path: "control-test"}})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewConfiguredAccessPolicy([]AccessGrant{{PrincipalID: "subscriber-a", TenantID: "tenant-a", CameraID: cameraID}})
	if err != nil {
		t.Fatal(err)
	}
	control := &recordingControl{}
	apiHandler := NewHandlerWithAuthorization(cameraService, mediaService, control, policy)
	fixtures, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"subscriber-a": {ID: "subscriber-a", Tenant: "tenant-a", Subject: "subscriber-a"},
		"subscriber-b": {ID: "subscriber-b", Tenant: "tenant-a", Subject: "subscriber-b"},
		"tenant-b":     {ID: "subscriber-a", Tenant: "tenant-b", Subject: "subscriber-a"},
	}, apiHandler)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/demo-subscribers/subscriber-a/cameras/" + string(cameraID) + "/commands"
	request := func(fixture, requestID string) *httptest.ResponseRecorder {
		body := `{"command":"ping"}`
		if requestID != "" {
			body = `{"command":"ping","request_id":"` + requestID + `"}`
		}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("X-Camera-Dev-Fixture", fixture)
		response := httptest.NewRecorder()
		fixtures.ServeHTTP(response, req)
		return response
	}
	if got := request("subscriber-b", "").Code; got != http.StatusForbidden {
		t.Fatalf("cross-subscriber command returned %d", got)
	}
	if got := request("tenant-b", "").Code; got != http.StatusForbidden {
		t.Fatalf("cross-tenant command returned %d", got)
	}
	if len(control.requestIDs) != 0 {
		t.Fatalf("unauthorized requests reached command adapter: %v", control.requestIDs)
	}
	if got := request("subscriber-a", "corr-ctrl-01"); got.Code != http.StatusOK {
		t.Fatalf("authorized command returned %d: %s", got.Code, got.Body.String())
	}
	if len(control.requestIDs) != 1 || control.requestIDs[0] != "corr-ctrl-01" || control.cameras[0] != string(cameraID) {
		t.Fatalf("command correlation/camera not preserved: ids=%v cameras=%v", control.requestIDs, control.cameras)
	}
	if got := request("subscriber-a", ""); got.Code != http.StatusOK {
		t.Fatalf("command without optional request ID returned %d: %s", got.Code, got.Body.String())
	}
	if len(control.requestIDs) != 2 || control.requestIDs[1] == "" || control.requestIDs[1] == control.requestIDs[0] {
		t.Fatalf("server did not generate a unique fallback request ID: %v", control.requestIDs)
	}
	for _, test := range []struct {
		err  error
		want int
	}{{context.DeadlineExceeded, http.StatusGatewayTimeout}, {context.Canceled, http.StatusRequestTimeout}, {errors.New("device disconnected"), http.StatusServiceUnavailable}} {
		control.err = test.err
		if got := request("subscriber-a", "corr-error").Code; got != test.want {
			t.Errorf("command error %v returned %d, want %d", test.err, got, test.want)
		}
	}
}
