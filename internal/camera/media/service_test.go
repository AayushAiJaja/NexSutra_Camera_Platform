package media

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"isp_management_abstraction/internal/domain"
)

type fakeCatalog struct {
	cameras  []domain.Camera
	profiles []domain.CameraProfile
	listErr  error
}

func (f fakeCatalog) List(context.Context) ([]domain.Camera, error) { return f.cameras, f.listErr }
func (f fakeCatalog) Get(_ context.Context, id domain.CameraID) (domain.Camera, error) {
	for _, camera := range f.cameras {
		if camera.ID == id {
			return camera, nil
		}
	}
	return domain.Camera{}, domain.NewError(domain.ErrorNotFound, "test", "camera", nil)
}

func TestDemoCameraListReadsOnlyExplicitlyAssignedCameras(t *testing.T) {
	cameraID := domain.CameraID("TM-CAM-0003")
	catalog := fakeCatalog{
		cameras: []domain.Camera{{ID: cameraID}},
		listErr: errors.New("unrelated configured camera is unavailable"),
	}
	service, err := NewService(catalog, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, Path: "dlink-cam", AllowedDemoSubscribers: []string{"TM-SUB-0003"}}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := service.ListForDemoSubscriber(context.Background(), "TM-SUB-0003")
	if err != nil {
		t.Fatalf("unrelated camera list failure blocked assigned camera: %v", err)
	}
	if len(items) != 1 || items[0].Camera.ID != cameraID || items[0].AssignmentType != "DEMO_CONFIGURED" {
		t.Fatalf("unexpected explicit camera assignment: %+v", items)
	}
}
func (f fakeCatalog) Profiles(_ context.Context, id domain.CameraID) ([]domain.CameraProfile, error) {
	result := make([]domain.CameraProfile, 0)
	for _, profile := range f.profiles {
		if profile.CameraID == id {
			result = append(result, profile)
		}
	}
	return result, nil
}

func TestCreateRequiresConfiguredDemoAssignmentAndValidProfile(t *testing.T) {
	cameraID := domain.CameraID("cam_alpha")
	profileID := domain.CameraProfileID("camprof_main")
	catalog := fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}
	service, err := NewService(catalog, "http://localhost:8889", 2*time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "cam001", AllowedDemoSubscribers: []string{"TM-SUB-0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	session, err := service.Create(context.Background(), "TM-SUB-0001", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	if session.CameraID != cameraID || session.ProfileID != profileID || session.Protocol != PlaybackWebRTC || session.Status != "ISSUED" || !session.ExpiresAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("unexpected session metadata: camera=%s profile=%s protocol=%s status=%s expiry_valid=%t", session.CameraID, session.ProfileID, session.Protocol, session.Status, session.ExpiresAt.Equal(now.Add(2*time.Minute)))
	}
	parsed, err := url.Parse(session.PlaybackURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "http" || parsed.Host != "localhost:8889" || parsed.Path != "/cam001" || strings.Contains(session.PlaybackURL, "rtsp://") || parsed.Query().Get("token") != "" {
		t.Fatalf("unsafe or incorrect playback URL: %s", session.PlaybackURL)
	}
	if session.MediaCredential == "" || len(session.MediaCredential) < 40 {
		t.Fatal("unguessable playback credential missing")
	}
	if stored, err := service.Get(session.ID); err != nil || stored.MediaCredential != "" {
		t.Fatalf("credential persisted in session record: credential_present=%t error=%v", stored.MediaCredential != "", err)
	}
	_, err = service.Create(context.Background(), "TM-SUB-0002", cameraID, profileID, PlaybackWebRTC)
	var domainErr *domain.DomainError
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrorPermission {
		t.Fatalf("unassigned demo subscriber should be forbidden, got %v", err)
	}
	_, err = service.Create(context.Background(), "TM-SUB-0001", cameraID, "camprof_wrong", PlaybackWebRTC)
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrorInvalid {
		t.Fatalf("invalid profile should be rejected, got %v", err)
	}
	if _, err := service.Create(context.Background(), "TM-SUB-0001", cameraID, profileID, "HLS"); err == nil {
		t.Fatal("unconfigured HLS protocol accepted")
	}
}

func TestCreateAuthorizedDoesNotRequireDemoSubscriberAssignment(t *testing.T) {
	cameraID := domain.CameraID("cam_secure")
	profileID := domain.CameraProfileID("camprof_main")
	catalog := fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}
	service, err := NewService(catalog, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "cam-secure"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(context.Background(), "principal-1", cameraID, profileID, PlaybackWebRTC); err == nil {
		t.Fatal("legacy demo creation unexpectedly bypassed its explicit fixture assignment")
	}
	session, err := service.CreateAuthorized(context.Background(), "principal-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatalf("policy-authorized media source creation required demo assignment: %v", err)
	}
	if session.CameraID != cameraID || session.ProfileID != profileID {
		t.Fatalf("unexpected authorized media session metadata: camera=%s profile=%s", session.CameraID, session.ProfileID)
	}
}

func TestProtectedPathsReturnsUniqueConfiguredPaths(t *testing.T) {
	camA := domain.CameraID("cam_alpha")
	main, sub := domain.CameraProfileID("camprof_main"), domain.CameraProfileID("camprof_sub")
	service, err := NewService(fakeCatalog{}, "http://localhost:8889", time.Minute, []Mapping{
		{CameraID: camA, ProfileID: main, Path: "z-path"},
		{CameraID: camA, ProfileID: sub, Path: "a-path"},
		{CameraID: camA, ProfileID: "camprof_low", Path: "z-path"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(service.ProtectedPaths()); got != "[a-path z-path]" {
		t.Fatalf("unexpected protected MediaMTX paths: %s", got)
	}
}

func TestPlaybackGrantValidatesScopeExpiryAndRevocation(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	service.SetSessionTerminator(&recordingTerminator{})
	session, err := service.CreateAuthorized(context.Background(), "subscriber-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	request := MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: "00000000-0000-4000-8000-000000000001", Token: session.MediaCredential}
	grant, err := service.AuthorizeMediaMTXRead(context.Background(), request)
	if err != nil || grant.PrincipalID != "subscriber-a" || grant.TenantID != "tenant-a" || grant.CameraID != cameraID || grant.ProfileID != profileID {
		t.Fatalf("authorized playback failed: %+v %v", grant, err)
	}
	for _, forged := range []MediaMTXAuthRequest{
		{Action: "read", Protocol: "webrtc", Path: "other", Token: session.MediaCredential},
		{Action: "publish", Protocol: "webrtc", Path: "main", Token: session.MediaCredential},
		{Action: "read", Protocol: "rtsp", Path: "main", Token: session.MediaCredential},
		{Action: "read", Protocol: "webrtc", Path: "main", Token: "forged"},
		{Action: "read", Protocol: "webrtc", Path: "main", ID: "", Token: session.MediaCredential},
		{Action: "read", Protocol: "webrtc", Path: "main", ID: "not-a-uuid", Token: session.MediaCredential},
	} {
		if _, err := service.AuthorizeMediaMTXRead(context.Background(), forged); err == nil {
			t.Fatalf("accepted forged callback: action=%s protocol=%s path=%s", forged.Action, forged.Protocol, forged.Path)
		}
	}
	if err := service.RevokeCredential(context.Background(), session.MediaCredential); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), request); err == nil {
		t.Fatal("revoked credential accepted")
	}
	second, err := service.CreateAuthorized(context.Background(), "subscriber-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	now = second.ExpiresAt
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: "00000000-0000-4000-8000-000000000002", Token: second.MediaCredential}); err == nil {
		t.Fatal("expired credential accepted")
	}
}

func TestSessionBoundRenewalRotatesCredentialWithoutCreatingAnotherReader(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	service.SetSessionTerminator(&recordingTerminator{})
	issued, err := service.CreateForSession(context.Background(), "bff-session-a", "principal-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	readerID := "00000000-0000-4000-8000-000000000001"
	first := MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: readerID, Token: issued.MediaCredential}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	renewed, err := service.RenewForSession(context.Background(), issued.ID, "bff-session-a", "principal-a", "tenant-a", cameraID)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Credential == "" || renewed.Credential == issued.MediaCredential || !renewed.ExpiresAt.After(issued.ExpiresAt) {
		t.Fatalf("renewal did not rotate and extend the lease: credential_present=%t expiry_extended=%t", renewed.Credential != "", renewed.ExpiresAt.After(issued.ExpiresAt))
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), first); err == nil {
		t.Fatal("previous bearer remained valid after rotation")
	}
	first.Token = renewed.Credential
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), first); err != nil {
		t.Fatalf("rotated bearer did not preserve existing WHEP reader: %v", err)
	}
	second := first
	second.ID = "00000000-0000-4000-8000-000000000002"
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), second); err == nil {
		t.Fatal("one media grant authorized a second simultaneous WHEP reader")
	}
	if _, err := service.RenewForSession(context.Background(), issued.ID, "other-bff-session", "principal-a", "tenant-a", cameraID); err == nil {
		t.Fatal("another BFF session renewed this viewer")
	}
	if err := service.RevokeBFFSession(context.Background(), "bff-session-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), first); err == nil {
		t.Fatal("session-revoked rotated credential remained valid")
	}
}

func TestSessionBoundRenewalRejectsExpiredGrantWithoutResurrection(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	issued, err := service.CreateForSession(context.Background(), "bff-session-a", "principal-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: "00000000-0000-4000-8000-000000000001", Token: issued.MediaCredential})
	if err != nil {
		t.Fatal(err)
	}
	now = issued.ExpiresAt
	if _, err := service.RenewForSession(context.Background(), issued.ID, "bff-session-a", "principal-a", "tenant-a", cameraID); err == nil {
		t.Fatal("expired grant was revived")
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: "00000000-0000-4000-8000-000000000001", Token: issued.MediaCredential}); err == nil {
		t.Fatal("expired bearer remained valid")
	}
}

func TestEarlyGrantExpiryCallbackReschedulesTimer(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := service.CreateForSession(context.Background(), "bff-session-a", "principal-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	service.mu.Lock()
	oldTimer := service.expiryTimers[issued.ID]
	service.mu.Unlock()
	if oldTimer == nil {
		t.Fatal("grant expiry timer was not scheduled")
	}

	// Simulate an early callback, such as one caused by a wall-clock rollback.
	service.expireGrantGeneration(issued.ID, 0)

	service.mu.Lock()
	newTimer := service.expiryTimers[issued.ID]
	_, grantExists := service.grants[issued.ID]
	service.mu.Unlock()
	if !grantExists {
		t.Fatal("early callback revoked a still-valid grant")
	}
	if newTimer == nil || newTimer == oldTimer {
		t.Fatal("early callback did not replace the expiry timer")
	}
}

type recordingTerminator struct{ ids []string }

type failingTerminator struct{}

func (failingTerminator) KickWebRTCSession(context.Context, string) error {
	return errors.New("test kick failure")
}

func (r *recordingTerminator) KickWebRTCSession(_ context.Context, id string) error {
	r.ids = append(r.ids, id)
	return nil
}

func TestRevokePrincipalAndCameraTerminatesOnlyMatchingViewerSessions(t *testing.T) {
	camA, camB := domain.CameraID("cam_alpha"), domain.CameraID("cam_beta")
	profile := domain.CameraProfileID("camprof_main")
	catalog := fakeCatalog{cameras: []domain.Camera{{ID: camA}, {ID: camB}}, profiles: []domain.CameraProfile{{ID: profile, CameraID: camA}, {ID: profile, CameraID: camB}}}
	service, err := NewService(catalog, "http://localhost:8889", time.Minute, []Mapping{{CameraID: camA, ProfileID: profile, Path: "a"}, {CameraID: camB, ProfileID: profile, Path: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	kicker := &recordingTerminator{}
	service.SetSessionTerminator(kicker)
	a, _ := service.CreateAuthorized(context.Background(), "sub-a", "tenant-a", camA, profile, PlaybackWebRTC)
	b, _ := service.CreateAuthorized(context.Background(), "sub-b", "tenant-b", camB, profile, PlaybackWebRTC)
	_, err = service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "a", ID: "00000000-0000-4000-8000-00000000000a", Token: a.MediaCredential})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "b", ID: "00000000-0000-4000-8000-00000000000b", Token: b.MediaCredential})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RevokePrincipal(context.Background(), "sub-a", "tenant-a"); err != nil {
		t.Fatal(err)
	}
	if len(kicker.ids) != 1 || kicker.ids[0] != "00000000-0000-4000-8000-00000000000a" {
		t.Fatalf("revocation crossed viewers: %v", kicker.ids)
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "a", ID: "00000000-0000-4000-8000-00000000000a", Token: a.MediaCredential}); err == nil {
		t.Fatal("logout-revoked token accepted")
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "b", ID: "00000000-0000-4000-8000-00000000000b", Token: b.MediaCredential}); err != nil {
		t.Fatalf("other viewer was affected: %v", err)
	}
	if err := service.RevokeCamera(context.Background(), camB); err != nil {
		t.Fatal(err)
	}
	if len(kicker.ids) != 2 || kicker.ids[1] != "00000000-0000-4000-8000-00000000000b" {
		t.Fatalf("camera revocation failed: %v", kicker.ids)
	}
}

func TestFailedKickLeavesRevokedGrantAndRetryableSessionID(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := service.CreateAuthorized(context.Background(), "sub-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	request := MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: "00000000-0000-4000-8000-000000000001", Token: session.MediaCredential}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	service.SetSessionTerminator(failingTerminator{})
	if err := service.RevokePrincipal(context.Background(), "sub-a", "tenant-a"); err == nil {
		t.Fatal("kick failure was not surfaced")
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), request); err == nil {
		t.Fatal("failed kick restored revoked grant")
	}
	if got := service.PendingTerminationIDs(); len(got) != 1 || got[0] != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("failed session ID not retained for retry: %v", got)
	}
	kicker := &recordingTerminator{}
	service.SetSessionTerminator(kicker)
	if err := service.RetryPendingKicks(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(kicker.ids) != 1 || len(service.PendingTerminationIDs()) != 0 {
		t.Fatalf("pending kick retry did not clear state: kicked=%v pending=%v", kicker.ids, service.PendingTerminationIDs())
	}
}

func TestGrantExpiryTerminatesActiveWebRTCSession(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", 30*time.Millisecond, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	ids := make(chan string, 1)
	service.SetSessionTerminator(kickerFunc(func(_ context.Context, id string) error { ids <- id; return nil }))
	issued, err := service.CreateAuthorized(context.Background(), "sub-a", "tenant-a", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: "00000000-0000-4000-8000-000000000002", Token: issued.MediaCredential}); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-ids:
		if id != "00000000-0000-4000-8000-000000000002" {
			t.Fatalf("unexpected terminated MediaMTX session %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("grant expiry did not terminate active MediaMTX playback")
	}
	if _, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", Token: issued.MediaCredential}); err == nil {
		t.Fatal("expired playback grant remained valid")
	}
}

type kickerFunc func(context.Context, string) error

func (f kickerFunc) KickWebRTCSession(ctx context.Context, id string) error { return f(ctx, id) }

func TestConcurrentViewerCredentialsRemainIsolated(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	const viewers = 24
	credentials := make([]string, viewers)
	var wg sync.WaitGroup
	errs := make(chan error, viewers)
	for i := range credentials {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			session, err := service.CreateAuthorized(context.Background(), fmt.Sprintf("sub-%d", i), "tenant-a", cameraID, profileID, PlaybackWebRTC)
			if err != nil {
				errs <- err
				return
			}
			credentials[i] = session.MediaCredential
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	viewerErrs := make(chan error, viewers)
	for i, credential := range credentials {
		wg.Add(1)
		go func(i int, credential string) {
			defer wg.Done()
			grant, err := service.AuthorizeMediaMTXRead(context.Background(), MediaMTXAuthRequest{Action: "read", Protocol: "webrtc", Path: "main", ID: fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1), Token: credential})
			if err != nil || grant.PrincipalID != fmt.Sprintf("sub-%d", i) {
				viewerErrs <- fmt.Errorf("viewer %d got another grant: %+v %v", i, grant, err)
			}
		}(i, credential)
	}
	wg.Wait()
	close(viewerErrs)
	for err := range viewerErrs {
		t.Error(err)
	}
}

func TestHTTPWebRTCSessionKickerUsesAuthenticatedV3KickEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/prefix/v3/webrtcsessions/kick/00000000-0000-4000-8000-000000000123" {
			t.Errorf("unexpected kick request %s %s", r.Method, r.URL.Path)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("mtx-api:secret"))
		if r.Header.Get("Authorization") != want {
			t.Errorf("unexpected MTX API authorization header: %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	kicker, err := NewHTTPWebRTCSessionKicker(server.URL+"/prefix", "mtx-api", "secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := kicker.KickWebRTCSession(context.Background(), "00000000-0000-4000-8000-000000000123"); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPWebRTCSessionKickerTreatsNotFoundAsAlreadyTerminated(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	kicker, err := NewHTTPWebRTCSessionKicker(server.URL, "mtx-api", "secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := kicker.KickWebRTCSession(context.Background(), "00000000-0000-4000-8000-000000000123"); err != nil {
		t.Fatalf("404 should mean the MediaMTX session already ended: %v", err)
	}
}

func TestReconcileProtectedWebRTCSessionsEnumeratesAndSelectivelyKicks(t *testing.T) {
	const (
		publishID   = "00000000-0000-4000-8000-000000000001"
		unrelatedID = "00000000-0000-4000-8000-000000000002"
		readID      = "00000000-0000-4000-8000-000000000003"
		unknownID   = "00000000-0000-4000-8000-000000000004"
	)
	var mu sync.Mutex
	var requests []int
	listRound := 0
	var kicks []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v3/webrtcsessions/list" {
			page, err := strconv.Atoi(r.URL.Query().Get("page"))
			if err != nil {
				t.Errorf("invalid page query: %v", err)
			}
			mu.Lock()
			requests = append(requests, page)
			if page == 0 {
				listRound++
			}
			round := listRound
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if round > 1 {
				_, _ = io.WriteString(w, `{"itemCount":0,"pageCount":0,"items":[]}`)
				return
			}
			items := make([]mediaMTXWebRTCSession, 0, 100)
			switch page {
			case 0:
				items = append(items,
					mediaMTXWebRTCSession{ID: publishID, Path: "protected-a", State: "publish"},
					mediaMTXWebRTCSession{ID: unrelatedID, Path: "other", State: "read"},
				)
				for i := 0; i < 98; i++ {
					items = append(items, mediaMTXWebRTCSession{ID: fmt.Sprintf("00000000-0000-4000-8000-%012x", i+100), Path: "other", State: "read"})
				}
			case 1:
				items = append(items,
					mediaMTXWebRTCSession{ID: readID, Path: "protected-a", State: "read"},
					mediaMTXWebRTCSession{ID: unknownID, Path: "protected-b", State: "unknown-new-state"},
				)
			default:
				t.Errorf("unexpected page %d", page)
				http.Error(w, "unexpected page", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(mediaMTXWebRTCSessionPage{ItemCount: 102, PageCount: 2, Items: items})
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v3/webrtcsessions/kick/") {
			mu.Lock()
			kicks = append(kicks, strings.TrimPrefix(r.URL.Path, "/v3/webrtcsessions/kick/"))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	kicker, err := NewHTTPWebRTCSessionKicker(server.URL, "mtx-api", "secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := kicker.ReconcileProtectedWebRTCSessions(context.Background(), []string{"protected-a", "protected-b"}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(requests) != "[0 1 0]" {
		t.Fatalf("did not enumerate every MediaMTX page: %v", requests)
	}
	if fmt.Sprint(kicks) != fmt.Sprint([]string{readID, unknownID}) {
		t.Fatalf("unexpected selective kicks: %v", kicks)
	}
}

func TestReconcileProtectedWebRTCSessionsFailsClosedOnInvalidList(t *testing.T) {
	testCases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http failure", status: http.StatusServiceUnavailable, body: `unavailable`},
		{name: "malformed json", status: http.StatusOK, body: `{`},
		{name: "missing items", status: http.StatusOK, body: `{"itemCount":0,"pageCount":1}`},
		{name: "invalid pagination", status: http.StatusOK, body: `{"itemCount":0,"pageCount":2,"items":[]}`},
		{name: "aggregate count mismatch", status: http.StatusOK, body: `{"itemCount":2,"pageCount":1,"items":[{"id":"00000000-0000-4000-8000-000000000001","path":"protected","state":"read"}]}`},
		{name: "invalid id", status: http.StatusOK, body: `{"itemCount":1,"pageCount":1,"items":[{"id":"not-uuid","path":"protected","state":"read"}]}`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var kickCount int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/kick/") {
					kickCount++
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			kicker, err := NewHTTPWebRTCSessionKicker(server.URL, "mtx-api", "secret", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			if err := kicker.ReconcileProtectedWebRTCSessions(context.Background(), []string{"protected"}); err == nil {
				t.Fatal("invalid MediaMTX list response did not fail closed")
			}
			if kickCount != 0 {
				t.Fatalf("reconciliation mutated sessions before list validation: kicked=%d", kickCount)
			}
		})
	}
}

func TestReconcileRequiresSessionsToDisappearAfterKick(t *testing.T) {
	const sessionID = "00000000-0000-4000-8000-000000000001"
	var listCount, kickCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			listCount++
			_, _ = fmt.Fprintf(w, `{"itemCount":1,"pageCount":1,"items":[{"id":%q,"path":"protected","state":"read"}]}`, sessionID)
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v3/webrtcsessions/kick/") {
			kickCount++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	kicker, err := NewHTTPWebRTCSessionKicker(server.URL, "mtx-api", "secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := kicker.ReconcileProtectedWebRTCSessions(context.Background(), []string{"protected"}); err == nil {
		t.Fatal("successful kick response was treated as proof that the session terminated")
	}
	if listCount != 4 || kickCount != 3 {
		t.Fatalf("unexpected bounded recovery attempts: lists=%d kicks=%d", listCount, kickCount)
	}
}

func TestMissingMediaMappingIsExplicit(t *testing.T) {
	cameraID := domain.CameraID("cam_alpha")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}}, "http://localhost:8889", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Create(context.Background(), "TM-SUB-0001", cameraID, "camprof_main", PlaybackWebRTC)
	var domainErr *domain.DomainError
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrorUnavailable {
		t.Fatalf("expected explicit unavailable mapping, got %v", err)
	}
}

func TestProfileScopedMappingDoesNotAuthorizeOtherProfiles(t *testing.T) {
	cameraID := domain.CameraID("cam_alpha")
	mainID, subID := domain.CameraProfileID("camprof_main"), domain.CameraProfileID("camprof_sub")
	catalog := fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: mainID, CameraID: cameraID}, {ID: subID, CameraID: cameraID}}}
	service, err := NewService(catalog, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: mainID, Path: "main", AllowedDemoSubscribers: []string{"TM-SUB-0001"}}, {CameraID: cameraID, ProfileID: subID, Path: "sub", AllowedDemoSubscribers: []string{"TM-SUB-0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	main, err := service.Create(context.Background(), "TM-SUB-0001", cameraID, mainID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := service.Create(context.Background(), "TM-SUB-0001", cameraID, subID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(main.PlaybackURL, "/main?") || !strings.Contains(sub.PlaybackURL, "/sub?") {
		t.Fatalf("profile-specific paths were not resolved: %s %s", main.PlaybackURL, sub.PlaybackURL)
	}
}

func TestUnknownCameraIsNotFound(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "main", AllowedDemoSubscribers: []string{"TM-SUB-0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Create(context.Background(), "TM-SUB-0001", cameraID, profileID, PlaybackWebRTC)
	var domainErr *domain.DomainError
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrorNotFound {
		t.Fatalf("unknown camera should be not found, got %v", err)
	}
}

func TestNewServiceRejectsSharedMediaPathAcrossCameras(t *testing.T) {
	first, second := domain.CameraID("cam_alpha"), domain.CameraID("cam_beta")
	_, err := NewService(fakeCatalog{}, "http://localhost:8889", time.Minute, []Mapping{
		{CameraID: first, Path: "shared", AllowedDemoSubscribers: []string{"TM-SUB-0001"}},
		{CameraID: second, Path: "shared", AllowedDemoSubscribers: []string{"TM-SUB-0002"}},
	})
	if err == nil {
		t.Fatal("MediaMTX path reuse across cameras must be rejected")
	}
}

func TestSessionExpiresAndIsRemoved(t *testing.T) {
	cameraID, profileID := domain.CameraID("cam_alpha"), domain.CameraProfileID("camprof_main")
	service, err := NewService(fakeCatalog{cameras: []domain.Camera{{ID: cameraID}}, profiles: []domain.CameraProfile{{ID: profileID, CameraID: cameraID}}}, "http://localhost:8889", time.Minute, []Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "cam001", AllowedDemoSubscribers: []string{"TM-SUB-0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	session, err := service.Create(context.Background(), "TM-SUB-0001", cameraID, profileID, PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(session.ID); err != nil {
		t.Fatalf("active session rejected: %v", err)
	}
	now = session.ExpiresAt
	_, err = service.Get(session.ID)
	var domainErr *domain.DomainError
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrorStale {
		t.Fatalf("expected expired session, got %v", err)
	}
	if _, err := service.Get(session.ID); err == nil {
		t.Fatal("expired session was retained")
	}
}
