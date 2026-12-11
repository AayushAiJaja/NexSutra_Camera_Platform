package cameraapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	cameras "isp_management_abstraction/internal/camera/catalog"
	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/camera/media"
	"isp_management_abstraction/internal/camera/ownership"
	"isp_management_abstraction/internal/camera/virtualcamera"
	"isp_management_abstraction/internal/domain"
)

// TestMediaMTXExternalAuthAndRevocation is run by scripts/test-mediamtx-auth-integration.sh
// against the repository-pinned MediaMTX image. It negotiates a real WHEP
// session and verifies that grant revocation terminates that session.
func TestMediaMTXExternalAuthAndRevocation(t *testing.T) {
	if testing.Short() || !strings.EqualFold(strings.TrimSpace(os.Getenv("MEDIAMTX_INTEGRATION")), "1") {
		t.Skip("set MEDIAMTX_INTEGRATION=1 to run against the pinned MediaMTX image")
	}
	const callbackSecret = "integration-callback-secret-32-bytes-minimum"
	const apiUsername, apiPassword = "integration-api", "integration-api-password"
	const publisherUsername, publisherPassword = "integration-publisher", "integration-publisher-password"
	baseURL := strings.TrimSpace(os.Getenv("MEDIAMTX_INTEGRATION_URL"))
	apiURL := strings.TrimSpace(os.Getenv("MEDIAMTX_INTEGRATION_API_URL"))
	if baseURL == "" || apiURL == "" {
		t.Fatal("MEDIAMTX_INTEGRATION_URL and MEDIAMTX_INTEGRATION_API_URL are required")
	}

	cameraID, profileID := domain.CameraID("TM-CAM-0004"), domain.CameraProfileID("camprof_tm_virtual_main")
	cameraService, err := cameras.NewService(virtualcamera.NewCatalog(string(cameraID), "Integration camera", string(profileID)))
	if err != nil {
		t.Fatal(err)
	}
	mediaService, err := media.NewService(cameraService, baseURL, time.Minute, []media.Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "integration", AudioEnabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewConfiguredAccessPolicy([]AccessGrant{{PrincipalID: "integration-subscriber", TenantID: "integration-tenant", CameraID: cameraID}})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandlerWithMediaMTXAuthConfig(cameraService, mediaService, nil, policy, MediaMTXAuthConfig{CallbackSecret: callbackSecret, APIUsername: apiUsername, APIPassword: apiPassword, PublisherUsername: publisherUsername, PublisherPassword: publisherPassword})
	var handlerMu sync.RWMutex
	activeHandler := http.Handler(handler)
	callback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This explicitly pre-authorized reader represents a separate, non-camera
		// MediaMTX path. Recovery must leave it and its path alone.
		if r.URL.Path == "/internal/media/authorize" && r.Method == http.MethodPost {
			body, readErr := io.ReadAll(io.LimitReader(r.Body, 16<<10))
			if readErr != nil {
				http.Error(w, "invalid callback fixture request", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			var auth media.MediaMTXAuthRequest
			if json.Unmarshal(body, &auth) == nil && auth.Path == "unrelated" {
				if (auth.Action == "read" && auth.Token == "isolated-unrelated-reader") || (auth.Action == "publish" && auth.User == "isolated-publisher" && auth.Password == "isolated-publisher-password") {
					w.WriteHeader(http.StatusOK)
					return
				}
			}
		}
		handlerMu.RLock()
		current := activeHandler
		handlerMu.RUnlock()
		current.ServeHTTP(w, r)
	})
	callbackServer := &http.Server{Addr: ":18090", Handler: callback, ReadHeaderTimeout: 3 * time.Second}
	go func() { _ = callbackServer.ListenAndServe() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = callbackServer.Shutdown(ctx)
	})

	client := &http.Client{Timeout: 5 * time.Second}
	kicker, err := media.NewHTTPWebRTCSessionKicker(apiURL, apiUsername, apiPassword, client)
	if err != nil {
		t.Fatal(err)
	}
	mediaService.SetSessionTerminator(kicker)
	waitForMediaMTX(t, client, apiURL, apiUsername, apiPassword)
	waitForMediaMTXPath(t, client, apiURL, apiUsername, apiPassword, "unrelated")

	issued, err := mediaService.CreateAuthorized(context.Background(), "integration-subscriber", "integration-tenant", cameraID, profileID, media.PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := postWHEP(client, baseURL+"/integration/whep", "", "v=0\r\n")
	if unauthorized != http.StatusUnauthorized {
		t.Fatalf("direct WHEP playback without authorization returned HTTP %d", unauthorized)
	}
	assertRTSPDenied(t, baseURL)

	peerA, _ := startWHEPViewer(t, client, baseURL+"/integration/whep", issued.MediaCredential)
	t.Cleanup(func() { _ = peerA.Close() })
	issuedB, err := mediaService.CreateAuthorized(context.Background(), "integration-subscriber", "integration-tenant", cameraID, profileID, media.PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	peerB, _ := startWHEPViewer(t, client, baseURL+"/integration/whep", issuedB.MediaCredential)
	t.Cleanup(func() { _ = peerB.Close() })
	unrelatedPeer, _ := startWHEPViewer(t, client, baseURL+"/unrelated/whep", "isolated-unrelated-reader")
	t.Cleanup(func() { _ = unrelatedPeer.Close() })
	for _, peer := range []*webrtc.PeerConnection{peerA, peerB, unrelatedPeer} {
		select {
		case <-peerConnected(peer):
		case <-time.After(20 * time.Second):
			t.Fatal("authorized subscriber did not establish a real WebRTC session")
		}
	}
	if err := mediaService.RevokeCredential(context.Background(), issued.MediaCredential); err != nil {
		t.Fatalf("revoke first viewer: %v", err)
	}
	select {
	case <-peerDisconnected(peerA):
	case <-time.After(10 * time.Second):
		t.Fatal("MediaMTX kick did not terminate the revoked viewer")
	}
	if peerB.ConnectionState() != webrtc.PeerConnectionStateConnected {
		t.Fatalf("revoking one viewer affected a concurrent viewer: state=%s", peerB.ConnectionState())
	}
	if unrelatedPeer.ConnectionState() != webrtc.PeerConnectionStateConnected {
		t.Fatalf("pre-authorized unrelated viewer was affected by camera grant revocation: state=%s", unrelatedPeer.ConnectionState())
	}
	if status := postWHEP(client, baseURL+"/integration/whep", issued.MediaCredential, "v=0\r\n"); status != http.StatusUnauthorized {
		t.Fatalf("revoked credential was not denied: HTTP %d", status)
	}
	// Model a camera-platform process restart: all grants and callback session
	// mappings are lost, but MediaMTX and its viewers remain running. New state
	// starts empty, so old credentials stay invalid. Startup reconciliation
	// terminates all readers on configured camera paths before serving again.
	restartedMedia, err := media.NewService(cameraService, baseURL, time.Minute, []media.Mapping{{CameraID: cameraID, ProfileID: profileID, Path: "integration", AudioEnabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	restartedMedia.SetSessionTerminator(kicker)
	restartedHandler := NewHandlerWithMediaMTXAuthConfig(cameraService, restartedMedia, nil, policy, MediaMTXAuthConfig{CallbackSecret: callbackSecret, APIUsername: apiUsername, APIPassword: apiPassword, PublisherUsername: publisherUsername, PublisherPassword: publisherPassword})
	if err := kicker.ReconcileProtectedWebRTCSessions(context.Background(), restartedMedia.ProtectedPaths()); err != nil {
		t.Fatalf("startup MediaMTX reconciliation failed: %v", err)
	}
	handlerMu.Lock()
	activeHandler = restartedHandler
	handlerMu.Unlock()
	select {
	case <-peerDisconnected(peerB):
	case <-time.After(10 * time.Second):
		t.Fatal("restart recovery did not terminate a protected reader with an unknown grant association")
	}
	if unrelatedPeer.ConnectionState() != webrtc.PeerConnectionStateConnected {
		t.Fatalf("restart recovery affected a reader on an unrelated path: state=%s", unrelatedPeer.ConnectionState())
	}
	assertMediaMTXPathRemainsReady(t, client, apiURL, apiUsername, apiPassword, "integration")
	if status := postWHEP(client, baseURL+"/integration/whep", issued.MediaCredential, "v=0\r\n"); status != http.StatusUnauthorized {
		t.Fatalf("pre-restart credential became valid after process restart: HTTP %d", status)
	}
	newGrant, err := restartedMedia.CreateAuthorized(context.Background(), "integration-subscriber", "integration-tenant", cameraID, profileID, media.PlaybackWebRTC)
	if err != nil {
		t.Fatal(err)
	}
	peerAfterRestart, _ := startWHEPViewer(t, client, baseURL+"/integration/whep", newGrant.MediaCredential)
	t.Cleanup(func() { _ = peerAfterRestart.Close() })
	select {
	case <-peerConnected(peerAfterRestart):
	case <-time.After(20 * time.Second):
		t.Fatal("new authorized playback did not recover after startup reconciliation")
	}
	owned := &memoryOwnership{owner: &ownership.Owner{CameraID: string(cameraID), TenantID: "integration-tenant", SubscriberID: "integration-subscriber", ClaimedAt: time.Now().UTC()}}
	ownershipAPI := NewHandlerWithOwnership(cameraService, restartedMedia, nil, owned, MediaMTXAuthConfig{}, owned)
	provider := &claimOIDCProvider{}
	identityConfig := identity.Config{Profile: identity.ProfileSecure, Issuer: "https://idp.example.invalid", ClientID: "mediamtx-ownership-test", ClientSecret: "synthetic-only", RedirectURI: "https://camera.example.invalid/oidc/callback", PublicOrigin: "https://camera.example.invalid", Mappings: []identity.PrincipalMapping{{Issuer: "https://idp.example.invalid", Subject: "oidc-subject", Principal: "integration-subscriber", Tenant: "integration-tenant"}}}
	ownerAPI, err := identity.NewHandlerWithAPI(identityConfig, provider, nil, ownershipAPI)
	if err != nil {
		t.Fatal("create subscriber BFF for ownership release:", err)
	}
	ownerSession, csrf := beginIntegrationBFFSession(t, ownerAPI, identityConfig, provider)
	release := httptest.NewRequest(http.MethodDelete, "/api/v1/cameras/"+string(cameraID)+"/ownership", nil)
	release.Header.Set("Origin", identityConfig.PublicOrigin)
	release.Header.Set("X-CSRF-Token", csrf)
	release.AddCookie(ownerSession)
	releaseResponse := httptest.NewRecorder()
	ownerAPI.ServeHTTP(releaseResponse, release)
	if releaseResponse.Code != http.StatusNoContent {
		t.Fatalf("BFF ownership release returned %d: %s", releaseResponse.Code, releaseResponse.Body.String())
	}
	select {
	case <-peerDisconnected(peerAfterRestart):
	case <-time.After(10 * time.Second):
		t.Fatal("ownership release did not terminate the active viewer")
	}
	if status := postWHEP(client, baseURL+"/integration/whep", newGrant.MediaCredential, "v=0\r\n"); status != http.StatusUnauthorized {
		t.Fatalf("ownership release left the old playback credential valid: HTTP %d", status)
	}
	if unrelatedPeer.ConnectionState() != webrtc.PeerConnectionStateConnected {
		t.Fatalf("ownership release affected an unrelated viewer: state=%s", unrelatedPeer.ConnectionState())
	}
}

func beginIntegrationBFFSession(t *testing.T, handler http.Handler, config identity.Config, provider *claimOIDCProvider) (*http.Cookie, string) {
	t.Helper()
	beginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/sessions", strings.NewReader(`{"return_uri":"https://camera.example.invalid/cameras"}`))
	beginRequest.Header.Set("Origin", config.PublicOrigin)
	begin := httptest.NewRecorder()
	handler.ServeHTTP(begin, beginRequest)
	if begin.Code != http.StatusCreated {
		t.Fatalf("BFF login start returned %d: %s", begin.Code, begin.Body.String())
	}
	var flow struct {
		ID string `json:"flow_id"`
	}
	if err := json.Unmarshal(begin.Body.Bytes(), &flow); err != nil || flow.ID == "" {
		t.Fatalf("BFF login flow is invalid: %+v, %v", flow, err)
	}
	var flowCookie *http.Cookie
	for _, cookie := range begin.Result().Cookies() {
		if cookie.Name == "__Host-camera-flow" {
			flowCookie = cookie
		}
	}
	if flowCookie == nil {
		t.Fatal("BFF flow cookie missing")
	}
	completeRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/sessions/"+flow.ID+"/complete", strings.NewReader(`{"authorization_code":"verified-code","state":"`+provider.state+`"}`))
	completeRequest.Header.Set("Origin", config.PublicOrigin)
	completeRequest.AddCookie(flowCookie)
	complete := httptest.NewRecorder()
	handler.ServeHTTP(complete, completeRequest)
	if complete.Code != http.StatusNoContent {
		t.Fatalf("BFF login completion returned %d: %s", complete.Code, complete.Body.String())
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
	currentRequest.Header.Set("Origin", config.PublicOrigin)
	currentRequest.AddCookie(sessionCookie)
	current := httptest.NewRecorder()
	handler.ServeHTTP(current, currentRequest)
	var session struct {
		CSRF string `json:"csrf_token"`
	}
	if current.Code != http.StatusOK || json.Unmarshal(current.Body.Bytes(), &session) != nil || session.CSRF == "" {
		t.Fatalf("BFF session lookup returned %d: %s", current.Code, current.Body.String())
	}
	return sessionCookie, session.CSRF
}

func assertMediaMTXPathRemainsReady(t *testing.T, client *http.Client, apiURL, username, password, path string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(apiURL, "/")+"/v3/paths/get/"+url.PathEscape(path), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(username, password)
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		Ready bool `json:"ready"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload) != nil {
		t.Fatalf("MediaMTX session list failed during recovery verification: HTTP %d", response.StatusCode)
	}
	if !payload.Ready {
		t.Fatalf("reconciliation terminated the camera publisher on protected path %q", path)
	}
}

func waitForMediaMTX(t *testing.T, client *http.Client, apiURL, username, password string) {
	waitForMediaMTXPath(t, client, apiURL, username, password, "integration")
}

func waitForMediaMTXPath(t *testing.T, client *http.Client, apiURL, username, password, path string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		req, err := http.NewRequest(http.MethodGet, strings.TrimRight(apiURL, "/")+"/v3/paths/get/"+url.PathEscape(path), nil)
		if err == nil {
			req.SetBasicAuth(username, password)
			response, doErr := client.Do(req)
			if doErr == nil {
				var payload struct {
					Ready bool `json:"ready"`
				}
				if response.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&payload) == nil && payload.Ready {
					_ = response.Body.Close()
					return
				}
				_ = response.Body.Close()
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("pinned MediaMTX path %q did not become ready", path)
}

func startWHEPViewer(t *testing.T, client *http.Client, endpoint, credential string) (*webrtc.PeerConnection, string) {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeVideo, webrtc.RTPCodecTypeAudio} {
		if _, err := pc.AddTransceiverFromKind(kind, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
			_ = pc.Close()
			t.Fatal(err)
		}
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		_ = pc.Close()
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		_ = pc.Close()
		t.Fatal(err)
	}
	<-webrtc.GatheringCompletePromise(pc)
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(pc.LocalDescription().SDP))
	if err != nil {
		_ = pc.Close()
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/sdp")
	req.Header.Set("Authorization", "Bearer "+credential)
	response, err := client.Do(req)
	if err != nil {
		_ = pc.Close()
		t.Fatal(err)
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil || response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = pc.Close()
		t.Fatalf("MediaMTX WHEP request failed: status=%d err=%v body=%s", response.StatusCode, err, string(answer))
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(answer)}); err != nil {
		_ = pc.Close()
		t.Fatal(err)
	}
	return pc, response.Header.Get("Location")
}

func postWHEP(client *http.Client, endpoint, credential, sdp string) int {
	req, _ := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(sdp))
	req.Header.Set("Content-Type", "application/sdp")
	req.Header.Set("Authorization", "Bearer "+credential)
	response, err := client.Do(req)
	if err != nil {
		return http.StatusServiceUnavailable
	}
	defer response.Body.Close()
	return response.StatusCode
}

func assertRTSPDenied(t *testing.T, baseURL string) {
	t.Helper()
	address := strings.TrimPrefix(strings.TrimPrefix(baseURL, "http://"), "https://")
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = strings.Split(address, ":")[0]
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, "8554"), 2*time.Second)
	if err != nil {
		t.Fatalf("connect to real MediaMTX RTSP listener: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = io.WriteString(conn, "DESCRIBE rtsp://"+net.JoinHostPort(host, "8554")+"/integration RTSP/1.0\r\nCSeq: 1\r\nAccept: application/sdp\r\n\r\n")
	response, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("read MediaMTX RTSP denial: %v", err)
	}
	if !strings.Contains(response, "401") {
		t.Fatalf("anonymous RTSP read was not denied: %q", response)
	}
}

func peerConnected(pc *webrtc.PeerConnection) <-chan struct{} {
	result := make(chan struct{})
	go func() {
		for pc.ConnectionState() != webrtc.PeerConnectionStateConnected && pc.ConnectionState() != webrtc.PeerConnectionStateFailed && pc.ConnectionState() != webrtc.PeerConnectionStateClosed {
			time.Sleep(50 * time.Millisecond)
		}
		if pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
			close(result)
		}
	}()
	return result
}

func peerDisconnected(pc *webrtc.PeerConnection) <-chan struct{} {
	result := make(chan struct{})
	go func() {
		for pc.ConnectionState() != webrtc.PeerConnectionStateDisconnected && pc.ConnectionState() != webrtc.PeerConnectionStateFailed && pc.ConnectionState() != webrtc.PeerConnectionStateClosed {
			time.Sleep(50 * time.Millisecond)
		}
		close(result)
	}()
	return result
}
