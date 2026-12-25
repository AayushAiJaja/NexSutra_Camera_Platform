package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestEnvelopeAndBindingSnapshotRegression(t *testing.T) {
	// Positive: exact WP1-C v0.4 envelope keys accepted.
	validRaw := []byte(`{"version":1,"type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","timestamp":"2026-12-25T12:00:00Z","payload":{"boot_id":"boot-1","seq":0}}`)
	var env MessageEnvelope
	if err := DecodeStrictJSON(validRaw, MaxMessageBytes, &env); err != nil {
		t.Fatalf("expected valid WP1-C v0.4 envelope to decode: %v", err)
	}
	if !env.ValidateCommon() {
		t.Fatal("expected valid envelope ValidateCommon() == true")
	}

	// Negative: legacy keys (protocol, message_id, sent_at), wrong version, non-UTC timestamp, missing timestamp.
	negatives := []struct {
		name string
		raw  string
	}{
		{"legacy_protocol_key", `{"protocol":"nexsutra.gateway.v1","type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","timestamp":"2026-12-25T12:00:00Z","payload":{}}`},
		{"legacy_message_id_key", `{"version":1,"type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","message_id":"msg-1","timestamp":"2026-12-25T12:00:00Z","payload":{}}`},
		{"legacy_sent_at_key", `{"version":1,"type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","sent_at":"2026-12-25T12:00:00Z","payload":{}}`},
		{"version_zero", `{"version":0,"type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","timestamp":"2026-12-25T12:00:00Z","payload":{}}`},
		{"version_string", `{"version":"1","type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","timestamp":"2026-12-25T12:00:00Z","payload":{}}`},
		{"non_utc_timestamp", `{"version":1,"type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","timestamp":"2026-12-25T12:00:00+02:00","payload":{}}`},
		{"missing_timestamp", `{"version":1,"type":"heartbeat","gateway_id":"gw-01","session_id":"sess-01","payload":{}}`},
	}
	for _, tc := range negatives {
		t.Run(tc.name, func(t *testing.T) {
			var e MessageEnvelope
			err := DecodeStrictJSON([]byte(tc.raw), MaxMessageBytes, &e)
			if err == nil && e.ValidateCommon() {
				t.Fatalf("expected %s to fail decode or ValidateCommon", tc.name)
			}
		})
	}
}

func TestBindingSnapshotWireKeysAndPaging(t *testing.T) {
	pki := newTestPKI(t)
	store := NewMemoryStore()
	srv, err := NewServer(Config{
		Store:             store,
		CertSigner:        pki.signer,
		AdminAuthorizer:   testAdminAuth{},
		HeartbeatInterval: 1 * time.Second,
		SessionLease:      5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := BuildServerTLSConfig(pki.srvCert, pki.caPool)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = tlsCfg
	ts.StartTLS()
	defer ts.Close()

	csrPEM, gwKey := makeECDSACSR(t, "gw-snap")
	now := time.Now().UTC()
	signed, err := pki.signer.SignGatewayCSR("gw-snap", csrPEM, 30, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueCredential(context.Background(), CredentialRecord{
		GatewayID:             "gw-snap",
		TenantID:              "tenant-1",
		SiteID:                "site-1",
		CertFingerprintSHA256: signed.CertFingerprintSHA256,
		SerialNumber:          signed.SerialNumber,
		SANURI:                signed.SANURI,
		State:                 "active",
		NotBefore:             signed.NotBefore,
		NotAfter:              signed.NotAfter,
	}, AuditEvent{EventID: "e-cred", EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now), ActorID: "a", ActorRole: "platform_admin", TenantID: "tenant-1", SiteID: "site-1", GatewayID: "gw-snap", CertFingerprintSHA256: signed.CertFingerprintSHA256, Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}

	// Create 5 active bindings to force 2 snapshot pages (MaxBindingsPerPage == 4).
	for i := 1; i <= 5; i++ {
		id := "c" + string(rune('0'+i))
		if _, err := store.CreateBinding(context.Background(), BindingRecord{
			BindingID:               "bind-" + id,
			GatewayID:               "gw-snap",
			TenantID:                "tenant-1",
			SiteID:                  "site-1",
			LocalSourceID:           "src-" + id,
			ChildID:                 "child-" + id,
			Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
			OperatorConfirmationRef: "ok",
		}, AuditEvent{EventID: "e-b-" + id, EventType: "binding.approved", OccurredAt: FormatUTC(now), ActorID: "a", ActorRole: "platform_admin", TenantID: "tenant-1", SiteID: "site-1", GatewayID: "gw-snap", ChildID: "child-" + id, BindingID: "bind-" + id, Outcome: "succeeded"}); err != nil {
			t.Fatal(err)
		}
	}

	// Enroll & connect
	client := newMTLSHTTPClient(t, pki, makeClientTLSCert(t, signed.CertPEM, gwKey))
	reqBody := `{"gateway_id":"gw-snap","credential_version":1,"supported_versions":["nexsutra.gateway.v1"]}`
	resp, err := client.Post(ts.URL+"/gateway/v1/enroll", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	var enr EnrollmentSuccess
	if err := json.NewDecoder(resp.Body).Decode(&enr); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "wss" + strings.TrimPrefix(ts.URL, "https") + "/gateway/v1/connect"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient:   client,
		Subprotocols: []string{Subprotocol},
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + enr.ConnectionToken}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")

	// 1. Verify exact wire keys on hello (no legacy protocol/message_id/sent_at).
	_, helloRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var helloMap map[string]any
	if err := json.Unmarshal(helloRaw, &helloMap); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"version", "type", "gateway_id", "session_id", "timestamp", "payload"} {
		if _, ok := helloMap[want]; !ok {
			t.Fatalf("hello missing required key %q: %s", want, helloRaw)
		}
	}
	for _, bad := range []string{"protocol", "message_id", "sent_at"} {
		if _, ok := helloMap[bad]; ok {
			t.Fatalf("hello contains forbidden legacy key %q: %s", bad, helloRaw)
		}
	}

	// 2. Verify exact wire keys and paging invariants across both binding_snapshot pages.
	totalEntries := 0
	for p := 0; p < 2; p++ {
		_, snapRaw, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var snap struct {
			Version int `json:"version"`
			Type    string `json:"type"`
			Payload struct {
				Page      int `json:"page"`
				PageCount int `json:"page_count"`
				Final     bool `json:"final"`
				Entries   []map[string]any `json:"entries"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(snapRaw, &snap); err != nil {
			t.Fatal(err)
		}
		if snap.Version != 1 || snap.Type != "binding_snapshot" {
			t.Fatalf("unexpected snapshot header: %s", snapRaw)
		}
		if snap.Payload.Page != p || snap.Payload.PageCount != 2 || snap.Payload.Final != (p == 1) {
			t.Fatalf("paging invariant violated on page %d: %+v", p, snap.Payload)
		}
		for _, entry := range snap.Payload.Entries {
			for _, want := range []string{"local_source_id", "child_id", "binding_revision", "profiles"} {
				v, ok := entry[want]
				if !ok || v == "" {
					t.Fatalf("binding_snapshot entry missing/empty required key %q: %v", want, entry)
				}
			}
			totalEntries++
		}
	}
	if totalEntries != 5 {
		t.Fatalf("expected 5 total binding entries across 2 pages, got %d", totalEntries)
	}

	// 3. Deterministic heartbeat -> heartbeat_ack exchange using WP1-C v0.4 envelope keys.
	sessID, _ := helloMap["session_id"].(string)
	hb := map[string]any{
		"version":    1,
		"type":       "heartbeat",
		"gateway_id": "gw-snap",
		"session_id": sessID,
		"timestamp":  FormatUTC(time.Now()),
		"payload":    map[string]any{"boot_id": "boot-1", "seq": 7},
	}
	hbRaw, err := json.Marshal(hb)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageText, hbRaw); err != nil {
		t.Fatal(err)
	}
	_, ackRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ack struct {
		Version   int    `json:"version"`
		Type      string `json:"type"`
		GatewayID string `json:"gateway_id"`
		SessionID string `json:"session_id"`
		Timestamp string `json:"timestamp"`
		Payload   struct {
			Seq              int64 `json:"seq"`
			LeaseRemainingMS int64 `json:"lease_remaining_ms"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(ackRaw, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Version != 1 || ack.Type != "heartbeat_ack" || ack.GatewayID != "gw-snap" || ack.SessionID != sessID || ack.Payload.Seq != 7 || ack.Payload.LeaseRemainingMS <= 0 {
		t.Fatalf("unexpected heartbeat_ack: %s", ackRaw)
	}
}
