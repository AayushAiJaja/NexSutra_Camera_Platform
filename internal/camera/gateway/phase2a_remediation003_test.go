package gateway

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type spyControlClient struct {
	mu       sync.Mutex
	sessions []MediaMTXWebRTCSession
	kicked   []string
}

func (c *spyControlClient) ListWebRTCSessions(_ context.Context) ([]MediaMTXWebRTCSession, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]MediaMTXWebRTCSession, len(c.sessions))
	copy(out, c.sessions)
	return out, nil
}

func (c *spyControlClient) KickWebRTCSession(_ context.Context, sessionID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kicked = append(c.kicked, sessionID)
	return nil
}

func (c *spyControlClient) kickedIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.kicked))
	copy(out, c.kicked)
	return out
}

// F01: ValidateSession enforces ALL credential and session predicates without
// extending the session lease.
func TestPhase2AValidateSessionPredicatesAndNoLeaseExtension(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	gwID := "gw-val-1"
	fp1 := testHexFP("val-fp-1")
	h1 := seedTestCredAndToken(t, st, gwID, fp1, 1, "tok-val-111111111111111111111111111")
	if err := st.ReserveConnectionToken(ctx, h1, gwID, fp1, 1, "sess-1", 10*time.Second); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	s1, err := st.ActivateSession(ctx, h1, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-1", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil {
		t.Fatalf("activate: %v", err)
	}

	// Valid credential + valid session succeeds and does NOT extend lease.
	got, err := st.ValidateSession(ctx, gwID, "sess-1", fp1, s1.AuthEpoch)
	if err != nil {
		t.Fatalf("ValidateSession valid: %v", err)
	}
	if !got.LeaseUntil.Equal(s1.LeaseUntil) {
		t.Fatalf("ValidateSession modified lease: %v -> %v", s1.LeaseUntil, got.LeaseUntil)
	}

	// Wrong epoch rejected.
	if _, err := st.ValidateSession(ctx, gwID, "sess-1", fp1, s1.AuthEpoch+1); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on wrong epoch, got %v", err)
	}
	// Wrong session ID rejected.
	if _, err := st.ValidateSession(ctx, gwID, "sess-other", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on wrong session, got %v", err)
	}
	// Expired certificate with otherwise valid lease rejected.
	st.mu.Lock()
	cred := st.credentials[fp1]
	origAfter := cred.NotAfter
	cred.NotAfter = time.Now().UTC().Add(-time.Minute)
	st.credentials[fp1] = cred
	st.mu.Unlock()
	if _, err := st.ValidateSession(ctx, gwID, "sess-1", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on expired cert with active lease, got %v", err)
	}
	// Not-yet-valid certificate rejected.
	st.mu.Lock()
	cred.NotAfter = origAfter
	cred.NotBefore = time.Now().UTC().Add(time.Hour)
	st.credentials[fp1] = cred
	st.mu.Unlock()
	if _, err := st.ValidateSession(ctx, gwID, "sess-1", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on not-yet-valid cert, got %v", err)
	}
	// Restore cert, expire lease -> rejected.
	st.mu.Lock()
	cred.NotBefore = time.Now().UTC().Add(-time.Hour)
	st.credentials[fp1] = cred
	sess := st.sessions[gwID]
	sess.LeaseUntil = time.Now().UTC().Add(-time.Second)
	st.sessions[gwID] = sess
	st.mu.Unlock()
	if _, err := st.ValidateSession(ctx, gwID, "sess-1", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on expired lease, got %v", err)
	}
}

// F02 Scenarios A, B, C, D: Deterministic barrier tests for stale registration
// with notification (A), completely missed notification (B), delayed older
// notification (C), and old disconnect cleanup (D).
func TestPhase2ADeterministicStaleRegistrationScenarios(t *testing.T) {
	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 200)
	gwID := "gw-det-1"
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 201)

	dialRaw := func(ctx context.Context, baseURL, tok string) (*websocket.Conn, error) {
		wsURL := "wss" + strings.TrimPrefix(baseURL, "https") + "/gateway/v1/connect"
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			Subprotocols: []string{Subprotocol},
			HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
			HTTPClient: &http.Client{
				Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}},
			},
		})
		return conn, err
	}

	sendHeartbeat := func(ctx context.Context, conn *websocket.Conn, sessID string, seq int64) error {
		payload, _ := json.Marshal(map[string]any{"boot_id": "boot-1", "seq": seq})
		raw, _ := json.Marshal(MessageEnvelope{
			Version: ProtocolVersion, Type: "heartbeat",
			GatewayID: gwID, SessionID: sessID,
			Timestamp: FormatUTC(time.Now().UTC()), Payload: payload,
		})
		if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
			return err
		}
		_, resp, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var env MessageEnvelope
		if err := json.Unmarshal(resp, &env); err != nil {
			return err
		}
		if env.Type != "heartbeat_ack" {
			return errors.New("expected heartbeat_ack, got " + env.Type)
		}
		return nil
	}

	for _, tc := range []struct {
		name           string
		deliverFenceTo bool
	}{
		{name: "ScenarioA_NotificationBeforeLocalInstall", deliverFenceTo: true},
		{name: "ScenarioB_NotificationMissedBeforeLocalInstall", deliverFenceTo: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st := NewMemoryStore()
			tok1 := gwID + "-tok-a-111111111111111111111111"
			tok2 := gwID + "-tok-b-222222222222222222222222"
			seedTestCredAndToken(t, st, gwID, clientFP, 1, tok1)
			_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{
				TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP,
				CredentialVersion: 1, ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
			})

			enteredBarrier := make(chan int64, 1)
			releaseBarrier := make(chan struct{})
			srvA, _ := NewServer(Config{Store: st})
			srvA.beforeLocalInstall = func(_ string, epoch int64) {
				if epoch == 1 {
					enteredBarrier <- epoch
					<-releaseBarrier
				}
			}
			srvB, _ := NewServer(Config{Store: st})

			tsA := httptest.NewUnstartedServer(srvA.Handler())
			tsA.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
			tsA.StartTLS()
			defer tsA.Close()
			tsB := httptest.NewUnstartedServer(srvB.Handler())
			tsB.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
			tsB.StartTLS()
			defer tsB.Close()

			// Start A (epoch 1); it pauses inside beforeLocalInstall.
			var wg sync.WaitGroup
			wg.Add(1)
			var connA *websocket.Conn
			var errA error
			go func() {
				defer wg.Done()
				connA, errA = dialRaw(ctx, tsA.URL, tok1)
				if errA == nil {
					_, _, errA = connA.Read(ctx) // MUST fail with CloseCodeFenced, NEVER hello!
				}
			}()

			select {
			case ep := <-enteredBarrier:
				if ep != 1 {
					t.Fatalf("expected epoch 1 at barrier, got %d", ep)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("timed out waiting for A barrier")
			}

			// Connect B -> activates epoch 2.
			connB, err := dialRaw(ctx, tsB.URL, tok2)
			if err != nil {
				t.Fatalf("dial B: %v", err)
			}
			defer connB.CloseNow()
			_, helloRaw, err := connB.Read(ctx)
			if err != nil {
				t.Fatalf("read B hello: %v", err)
			}
			var helloEnv MessageEnvelope
			_ = json.Unmarshal(helloRaw, &helloEnv)
			if _, _, err := connB.Read(ctx); err != nil {
				t.Fatalf("read B snapshot: %v", err)
			}

			if tc.deliverFenceTo {
				srvA.HandleSessionFence(gwID, 2)
			}
			close(releaseBarrier)
			wg.Wait()
			if connA != nil {
				defer connA.CloseNow()
			}
			if status := websocket.CloseStatus(errA); status != websocket.StatusCode(CloseCodeFenced) {
				t.Fatalf("expected stale conn A to close with %d (FENCED) before hello, got status=%d err=%v", CloseCodeFenced, status, errA)
			}

			// Scenario C: Delayed older notification MUST NOT drop winning session B.
			srvB.HandleSessionFence(gwID, 1)
			if err := sendHeartbeat(ctx, connB, helloEnv.SessionID, 1); err != nil {
				t.Fatalf("Scenario C: winning B failed heartbeat after delayed old fence: %v", err)
			}

			// Scenario D: Stale disconnect cleanup for old session MUST preserve winning B.
			if err := st.FenceSession(ctx, gwID, "sess-stale-old"); err != nil {
				t.Fatalf("FenceSession stale: %v", err)
			}
			if err := sendHeartbeat(ctx, connB, helloEnv.SessionID, 2); err != nil {
				t.Fatalf("Scenario D: winning B failed heartbeat after stale cleanup: %v", err)
			}
		})
	}
}

// R01 / IT17: Real MediaAuthAuthority + mock MediaMTXControlClient verifies
// immediate credential rotation invalidates old grant and kicks old MediaMTX
// session while preserving replacement credential's media grant and session.
func TestPhase2ARealMediaAuthAuthorityRotationRevocation(t *testing.T) {
	ctx := context.Background()
	ctrl := &spyControlClient{}
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true,
		APIUsername:                  "api",
		APIPassword:                  "secret",
		ControlClient:                ctrl,
	})
	if err != nil {
		t.Fatalf("NewMediaAuthAuthority: %v", err)
	}
	gwID := "gw-media-1"
	fp1 := testHexFP("media-fp-1")
	fp2 := testHexFP("media-fp-2")
	oldMediaSID := "11111111-1111-1111-1111-111111111111"
	newMediaSID := "22222222-2222-2222-2222-222222222222"

	gOld, _, err := auth.IssuePublishGrant(gwID, fp1, "sess-1", "cam-1", 1, "main", "str-1", 60*time.Second)
	if err != nil {
		t.Fatalf("IssuePublishGrant old: %v", err)
	}
	gNew, _, err := auth.IssuePublishGrant(gwID, fp2, "sess-2", "cam-1", 1, "main", "str-2", 60*time.Second)
	if err != nil {
		t.Fatalf("IssuePublishGrant new: %v", err)
	}
	auth.mu.Lock()
	auth.grants[gOld.GrantID].mediaSessionIDs = map[string]struct{}{oldMediaSID: {}}
	auth.grants[gNew.GrantID].mediaSessionIDs = map[string]struct{}{newMediaSID: {}}
	auth.mu.Unlock()

	st := NewMemoryStore()
	seedTestCredAndToken(t, st, gwID, fp1, 1, "tok-m-11111111111111111111111111111")
	now := time.Now().UTC()
	_, revokedFPs, err := st.RotateCredentialWithRevoked(ctx, gwID, 1, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-a", SiteID: "site-a",
		CertFingerprintSHA256: fp2, SerialNumber: "02", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, true, AuditEvent{EventID: "e-rot", EventType: "gateway_credential.rotated", ActorID: "admin", TenantID: "tenant-a", SiteID: "site-a", GatewayID: gwID})
	if err != nil || len(revokedFPs) != 1 || revokedFPs[0] != fp1 {
		t.Fatalf("RotateCredentialWithRevoked: revoked=%v err=%v", revokedFPs, err)
	}

	srv, _ := NewServer(Config{Store: st, MediaRevoker: auth})
	for _, rfp := range revokedFPs {
		srv.cleanupRevokedCredential(ctx, gwID, rfp, "rotated")
	}

	kicked := ctrl.kickedIDs()
	if len(kicked) != 1 || kicked[0] != oldMediaSID {
		t.Fatalf("expected only old media session %s kicked, got %v", oldMediaSID, kicked)
	}
	auth.mu.Lock()
	oldRevoked := auth.grants[gOld.GrantID].revoked
	newRevoked := auth.grants[gNew.GrantID].revoked
	auth.mu.Unlock()
	if !oldRevoked || newRevoked {
		t.Fatalf("expected oldRevoked=true newRevoked=false, got %v %v", oldRevoked, newRevoked)
	}
}
