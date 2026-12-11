package cameraconnectivity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testCredential = "local-test-enrollment-credential-0001"

func testProvision(device, camera string) Provision {
	return Provision{DeviceID: device, CameraID: camera, Credential: testCredential + device, AllowedCommands: []string{CommandGetStatus, CommandPing}}
}

func testServer(t *testing.T, provisions []Provision, options Options) (*Server, *httptest.Server) {
	t.Helper()
	if options.Environment == "" {
		options = Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: time.Second, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 8}
	}
	s, err := NewServer(provisions, options)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { s.Close(); ts.Close() })
	return s, ts
}

func enroll(t *testing.T, base, device, credential string) string {
	t.Helper()
	body := `{"device_id":"` + device + `","enrollment_credential":"` + credential + `"}`
	resp, err := http.Post(base+"/device/v1/enroll", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("enrollment status=%d body=%s", resp.StatusCode, raw)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("one-time connection token response was cacheable")
	}
	var result struct {
		Token string `json:"connection_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.Token == "" {
		t.Fatalf("invalid enrollment response: %v", err)
	}
	return result.Token
}

func dialDevice(t *testing.T, base, device, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/device/v1/connect?device_id="+device, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(websocket.StatusNormalClosure, "test complete") })
	return c
}

func sendEnvelope(t *testing.T, c *websocket.Conn, msg Envelope) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, mustJSON(msg)); err != nil {
		t.Fatal(err)
	}
}

func readEnvelope(t *testing.T, c *websocket.Conn) Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, raw, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var msg Envelope
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatal(err)
	}
	return msg
}

func heartbeat(t *testing.T, c *websocket.Conn, device, camera string) {
	t.Helper()
	sendEnvelope(t, c, Envelope{Version: ProtocolVersion, Type: TypeHeartbeat, DeviceID: device, CameraID: camera, Timestamp: time.Now().UTC(), Payload: json.RawMessage(`{"state":"simulated"}`)})
	if got := readEnvelope(t, c); got.Type != TypeHeartbeatAck {
		t.Fatalf("expected heartbeat ack, got %s", got.Type)
	}
}

func TestEnrollmentAndAuthenticatedCommandCorrelation(t *testing.T) {
	p := testProvision("dev-1", "TM-CAM-0005")
	s, ts := testServer(t, []Provision{p}, Options{})
	if s.provisions[p.DeviceID].Credential != "" {
		t.Fatal("middleware retained the enrollment credential in plaintext")
	}
	got, err := s.Handler(), error(nil)
	if got == nil || err != nil {
		t.Fatal("handler unavailable")
	}
	token := enroll(t, ts.URL, p.DeviceID, p.Credential)
	c := dialDevice(t, ts.URL, p.DeviceID, token)
	heartbeat(t, c, p.DeviceID, p.CameraID)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	resultCh := make(chan json.RawMessage, 1)
	errCh := make(chan error, 1)
	go func() {
		raw, commandErr := s.Command(ctx, p.CameraID, CommandPing, "corr-001")
		resultCh <- raw
		errCh <- commandErr
	}()
	command := readEnvelope(t, c)
	if command.Type != TypeCommand || command.RequestID != "corr-001" || command.Command != CommandPing || command.DeviceID != p.DeviceID || command.CameraID != p.CameraID {
		t.Fatalf("unexpected command envelope: %+v", command)
	}
	accepted := true
	sendEnvelope(t, c, Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)})
	sendEnvelope(t, c, Envelope{Version: ProtocolVersion, Type: TypeResult, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"state":"pong"}`)})
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(<-resultCh, &response); err != nil || response["request_id"] != "corr-001" || response["accepted"] != true {
		t.Fatalf("command correlation missing: %v %v", response, err)
	}
	if _, err := s.Command(ctx, p.CameraID, CommandPing, "corr-001"); err == nil {
		t.Fatal("replayed command ID was accepted")
	}
}

func TestEnrollmentRejectsUnknownExpiredRevokedAndWrongCredentials(t *testing.T) {
	expired := testProvision("expired", "CAM-EXPIRED")
	expired.ExpiresAt = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	revoked := testProvision("revoked", "CAM-REVOKED")
	revoked.Revoked = true
	s, ts := testServer(t, []Provision{testProvision("active", "CAM-ACTIVE"), expired, revoked}, Options{})
	for _, tc := range []struct{ device, credential string }{{"unknown", testCredential}, {"active", "incorrect credential value"}, {"expired", expired.Credential}, {"revoked", revoked.Credential}} {
		body := `{"device_id":"` + tc.device + `","enrollment_credential":"` + tc.credential + `"}`
		resp, err := http.Post(ts.URL+"/device/v1/enroll", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("device %s got status %d", tc.device, resp.StatusCode)
		}
	}
	_ = s
}

func TestThreeDevicesRemainIndependentAndDuplicateConnectionRejected(t *testing.T) {
	ps := []Provision{testProvision("dev-5", "TM-CAM-0005"), testProvision("dev-6", "TM-CAM-0006"), testProvision("dev-7", "TM-CAM-0007")}
	s, ts := testServer(t, ps, Options{})
	connections := make([]*websocket.Conn, 0, len(ps))
	for _, p := range ps {
		connections = append(connections, dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential)))
		heartbeat(t, connections[len(connections)-1], p.DeviceID, p.CameraID)
	}
	for _, p := range ps {
		status, err := s.Status(context.Background(), p.CameraID)
		if err != nil || !strings.Contains(string(status), `"device_connectivity":"ONLINE"`) {
			t.Fatalf("camera %s not online: %s %v", p.CameraID, status, err)
		}
	}
	p := ps[0]
	token := enroll(t, ts.URL, p.DeviceID, p.Credential)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	second, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/device/v1/connect?device_id="+p.DeviceID, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = second.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("duplicate session was not rejected: %v", err)
	}
	_ = second.Close(websocket.StatusNormalClosure, "done")
	_ = connections[0].Close(websocket.StatusNormalClosure, "simulated disconnect")
	time.Sleep(20 * time.Millisecond)
	for _, p := range ps[1:] {
		status, _ := s.Status(context.Background(), p.CameraID)
		if !strings.Contains(string(status), `"device_connectivity":"ONLINE"`) {
			t.Fatalf("other camera %s was affected: %s", p.CameraID, status)
		}
	}
}

func TestHeartbeatTimeoutDisconnectsAndCommandAuthorization(t *testing.T) {
	p := testProvision("dev-timeout", "CAM-TIMEOUT")
	p.AllowedCommands = []string{CommandGetStatus}
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 120 * time.Millisecond, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 2})
	c := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, c, p.DeviceID, p.CameraID)
	if _, err := s.Command(context.Background(), p.CameraID, CommandPing, "unauthorized-command"); err != ErrForbidden {
		t.Fatalf("disallowed command error=%v", err)
	}
	time.Sleep(250 * time.Millisecond)
	status, _ := s.Status(context.Background(), p.CameraID)
	if strings.Contains(string(status), `"device_connectivity":"ONLINE"`) {
		t.Fatalf("session remained online after missing heartbeat: %s", status)
	}
	_ = c
}

func TestCommandTimeoutAndDisconnectFailPendingWork(t *testing.T) {
	p := testProvision("command-device", "CAM-COMMAND")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: time.Second, TicketTTL: time.Second, CommandTimeout: 100 * time.Millisecond, MaxDevices: 2})
	c := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, c, p.DeviceID, p.CameraID)
	result := make(chan error, 1)
	go func() { _, err := s.Command(context.Background(), p.CameraID, CommandPing, "timeout-1"); result <- err }()
	command := readEnvelope(t, c)
	if command.Type != TypeCommand {
		t.Fatalf("expected command, got %s", command.Type)
	}
	if err := <-result; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("command timeout error=%v", err)
	}
	accepted := true
	// A late response after the timeout has no pending request to satisfy.
	sendEnvelope(t, c, Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)})

	go func() {
		_, err := s.Command(context.Background(), p.CameraID, CommandPing, "disconnect-1")
		result <- err
	}()
	_ = readEnvelope(t, c)
	_ = c.Close(websocket.StatusNormalClosure, "test disconnect during command")
	select {
	case err := <-result:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("disconnect command error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pending command did not fail promptly after disconnect")
	}
}

func TestCommandWritePreservesCallerCancellation(t *testing.T) {
	p := testProvision("cancel-device", "CAM-CANCEL")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: time.Second, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 2})
	c := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, c, p.DeviceID, p.CameraID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Command(ctx, p.CameraID, CommandPing, "cancel-write-1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled command write error=%v, want context.Canceled", err)
	}
}

func TestCommandCanceledBeforeSessionLookupReturnsCallerCancellation(t *testing.T) {
	s, _ := testServer(t, nil, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Command(ctx, "missing-camera", "unsupported-command", "cancel-before-lookup-unsupported"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("canceled unsupported command error=%v, want static ErrForbidden", err)
	}
	if _, err := s.Command(ctx, "missing-camera", CommandPing, "cancel-before-lookup"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled command error=%v, want context.Canceled", err)
	}
}

func TestCommandDeadlineBoundsLifecycleLockWait(t *testing.T) {
	s, _ := testServer(t, nil, Options{Environment: "development", AllowInsecureDevelopment: true, CommandTimeout: time.Second})
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := s.Command(ctx, "missing-camera", CommandPing, "lifecycle-lock-timeout")
		result <- err
	}()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("command blocked on lifecycle lock returned %v, want deadline exceeded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("command did not honor its deadline while waiting for lifecycle lock")
	}
}

func TestCommandCallerDeadlineWhileAwaitingAckAndResult(t *testing.T) {
	for _, stage := range []string{"ack", "result"} {
		t.Run(stage, func(t *testing.T) {
			p := testProvision("caller-deadline-"+stage, "CAM-CALLER-DEADLINE-"+stage)
			s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
			connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
			heartbeat(t, connection, p.DeviceID, p.CameraID)
			ds := s.sessionForCamera(p.CameraID)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
			defer cancel()
			result := make(chan error, 1)
			go func() { _, err := s.Command(ctx, p.CameraID, CommandPing, "caller-deadline-"+stage); result <- err }()
			command := readEnvelope(t, connection)
			if command.Type != TypeCommand {
				t.Fatalf("expected command, received %s", command.Type)
			}
			if stage == "result" {
				accepted := true
				sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)})
			}
			select {
			case err := <-result:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("caller deadline at %s returned %v", stage, err)
				}
			case <-time.After(time.Second):
				t.Fatalf("caller deadline while awaiting %s did not terminate", stage)
			}
			ds.mu.Lock()
			remaining := len(ds.pending)
			ds.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("caller deadline at %s left %d pending commands", stage, remaining)
			}
		})
	}
}

func TestCommandContextErrorPreservesFirstTerminationCause(t *testing.T) {
	callerCtx, cancelCaller := context.WithCancel(context.Background())
	commandCtx, cancelCommand := context.WithTimeout(callerCtx, 20*time.Millisecond)
	defer cancelCommand()
	<-commandCtx.Done()
	cancelCaller()
	if got := commandContextError(callerCtx, commandCtx); !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("internal deadline followed by caller cancellation returned %v, want context.DeadlineExceeded", got)
	}

	callerCtx2, cancelCaller2 := context.WithCancel(context.Background())
	commandCtx2, cancelCommand2 := context.WithTimeout(callerCtx2, time.Hour)
	defer cancelCommand2()
	cancelCaller2()
	<-commandCtx2.Done()
	if got := commandContextError(callerCtx2, commandCtx2); !errors.Is(got, context.Canceled) {
		t.Fatalf("caller cancellation returned %v, want context.Canceled", got)
	}
}

func waitForPendingCommand(t *testing.T, ds *deviceSession, requestID string) *pending {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ds.mu.Lock()
		p := ds.pending[requestID]
		ds.mu.Unlock()
		if p != nil {
			return p
		}
		runtime.Gosched()
	}
	t.Fatalf("command %q was not registered before the deadline", requestID)
	return nil
}

func TestCommandCancellationWhileWaitingForWriteGate(t *testing.T) {
	p := testProvision("gate-cancel-device", "CAM-GATE-CANCEL")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 2})
	connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, connection, p.DeviceID, p.CameraID)
	ds := s.sessionForCamera(p.CameraID)
	ds.writeGate <- struct{}{}
	called := make(chan struct{}, 1)
	s.commandWrite = func(context.Context, *deviceSession, []byte) error {
		called <- struct{}{}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := s.Command(ctx, p.CameraID, CommandPing, "gate-cancel-1")
		result <- err
	}()
	waitForPendingCommand(t, ds, "gate-cancel-1")
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("command waiting on write gate returned %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("command did not leave write-gate wait after cancellation")
	}
	releaseDeviceWrite(ds)
	select {
	case <-called:
		t.Fatal("command was written after cancellation while waiting for write gate")
	default:
	}
	ds.mu.Lock()
	remaining := len(ds.pending)
	ds.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("pending command remained after cancellation: %d", remaining)
	}
}

func TestCommandTerminalOutcomeIsStableDuringBlockedWrite(t *testing.T) {
	for _, first := range []string{"cancel", "disconnect"} {
		t.Run(first+"_first", func(t *testing.T) {
			p := testProvision("blocked-"+first, "CAM-BLOCKED-"+first)
			s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
			connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
			heartbeat(t, connection, p.DeviceID, p.CameraID)
			ds := s.sessionForCamera(p.CameraID)
			writeStarted := make(chan struct{})
			writeCanceled := make(chan struct{})
			releaseWrite := make(chan struct{})
			s.commandWrite = func(ctx context.Context, _ *deviceSession, _ []byte) error {
				close(writeStarted)
				<-ctx.Done()
				close(writeCanceled)
				<-releaseWrite
				return nil // a late successful write models uncertain peer delivery.
			}
			ctx, cancel := context.WithCancel(context.Background())
			result := make(chan error, 1)
			go func() {
				_, err := s.Command(ctx, p.CameraID, CommandPing, "blocked-write-1")
				result <- err
			}()
			pendingCommand := waitForPendingCommand(t, ds, "blocked-write-1")
			select {
			case <-writeStarted:
			case <-time.After(time.Second):
				t.Fatal("command did not enter the controlled write")
			}
			if first == "cancel" {
				cancel()
				select {
				case <-pendingCommand.done:
				case <-time.After(time.Second):
					t.Fatal("cancellation did not commit while write was blocked")
				}
				s.remove(ds)
			} else {
				s.remove(ds)
				select {
				case <-pendingCommand.done:
				case <-time.After(time.Second):
					t.Fatal("disconnect did not commit while write was blocked")
				}
				select {
				case <-writeCanceled:
				case <-time.After(time.Second):
					t.Fatal("device disconnection did not cancel the blocked write context")
				}
				cancel()
			}
			close(releaseWrite)
			select {
			case <-writeCanceled:
			case <-time.After(time.Second):
				t.Fatal("terminal event did not cancel the blocked transport write")
			}
			select {
			case err := <-result:
				want := ErrUnavailable
				if first == "cancel" {
					want = context.Canceled
				}
				if !errors.Is(err, want) {
					t.Fatalf("command result=%v, want first committed outcome %v", err, want)
				}
			case <-time.After(time.Second):
				t.Fatal("command did not finish after write was released")
			}
			if pendingCommand.outcome.err == nil {
				t.Fatal("late successful write overwrote the committed terminal error")
			}
		})
	}
}

func TestCommandStagesDuplicateAckAndEarlyResultUntilWriteSuccess(t *testing.T) {
	p := testProvision("early-response-device", "CAM-EARLY-RESPONSE")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
	connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, connection, p.DeviceID, p.CameraID)
	ds := s.sessionForCamera(p.CameraID)
	s.commandWrite = func(ctx context.Context, session *deviceSession, payload []byte) error {
		var command Envelope
		if err := json.Unmarshal(payload, &command); err != nil {
			return err
		}
		accepted := true
		ack := Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)}
		result := Envelope{Version: ProtocolVersion, Type: TypeResult, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"state":"pong"}`)}
		sendEnvelope(t, connection, ack)
		sendEnvelope(t, connection, ack)
		sendEnvelope(t, connection, result)
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			ds.mu.Lock()
			current := ds.pending[command.RequestID]
			stagedAck, stagedResult := false, false
			if current != nil {
				for _, staged := range current.early {
					stagedAck = stagedAck || staged.Type == TypeCommandAck
					stagedResult = stagedResult || staged.Type == TypeResult
				}
			}
			ds.mu.Unlock()
			if stagedAck && stagedResult {
				return nil
			}
			runtime.Gosched()
		}
		return errors.New("device responses were not staged before write completion")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result, err := s.Command(ctx, p.CameraID, CommandPing, "early-response-1")
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(result, &response); err != nil || response["accepted"] != true {
		t.Fatalf("staged device response was not applied after write success: response=%s err=%v", result, err)
	}
	if execution, ok := response["execution"].(map[string]any); !ok || execution["state"] != "COMPLETED" {
		t.Fatalf("staged result was not correlated: %#v", response)
	}
}

func TestCommandWriteFailureAndInternalDeadlineAreClassifiedAndCleaned(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		write       func(context.Context, *deviceSession, []byte) error
		want        error
		commandTime time.Duration
	}{
		{name: "transport_failure", write: func(context.Context, *deviceSession, []byte) error { return errors.New("synthetic write failure") }, want: ErrUnavailable, commandTime: time.Second},
		{name: "command_deadline_during_write", write: func(ctx context.Context, _ *deviceSession, _ []byte) error { <-ctx.Done(); return ctx.Err() }, want: context.DeadlineExceeded, commandTime: 30 * time.Millisecond},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			p := testProvision("write-error-"+testCase.name, "CAM-WRITE-ERROR-"+testCase.name)
			s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: testCase.commandTime, MaxDevices: 2})
			connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
			heartbeat(t, connection, p.DeviceID, p.CameraID)
			ds := s.sessionForCamera(p.CameraID)
			s.commandWrite = testCase.write
			result := make(chan error, 1)
			go func() {
				_, err := s.Command(context.Background(), p.CameraID, CommandPing, "write-error-1")
				result <- err
			}()
			var err error
			select {
			case err = <-result:
			case <-time.After(time.Second):
				t.Fatal("command did not terminate after write failure/deadline")
			}
			if !errors.Is(err, testCase.want) {
				t.Fatalf("write outcome error=%v, want %v", err, testCase.want)
			}
			ds.mu.Lock()
			remaining := len(ds.pending)
			ds.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("write failure left %d pending commands", remaining)
			}
		})
	}
}

func TestCommandSimultaneousCancellationAndDisconnectCompletesExactlyOnce(t *testing.T) {
	p := testProvision("simultaneous-terminal-device", "CAM-SIMULTANEOUS-TERMINAL")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
	connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, connection, p.DeviceID, p.CameraID)
	ds := s.sessionForCamera(p.CameraID)
	writeStarted := make(chan struct{})
	releaseWrite := make(chan struct{})
	s.commandWrite = func(ctx context.Context, _ *deviceSession, _ []byte) error {
		close(writeStarted)
		<-ctx.Done()
		<-releaseWrite
		return ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := s.Command(ctx, p.CameraID, CommandPing, "simultaneous-terminal-1")
		result <- err
	}()
	pendingCommand := waitForPendingCommand(t, ds, "simultaneous-terminal-1")
	select {
	case <-writeStarted:
	case <-time.After(time.Second):
		t.Fatal("command did not enter the controlled write")
	}
	start := make(chan struct{})
	cancelDone := make(chan struct{})
	disconnectDone := make(chan struct{})
	go func() { <-start; cancel(); close(cancelDone) }()
	go func() { <-start; s.remove(ds); close(disconnectDone) }()
	close(start)
	select {
	case <-pendingCommand.done:
	case <-time.After(time.Second):
		t.Fatal("competing terminal events did not complete the command")
	}
	close(releaseWrite)
	<-cancelDone
	<-disconnectDone
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) && !errors.Is(err, ErrUnavailable) {
			t.Fatalf("simultaneous terminal outcome was not one of the committed events: %v", err)
		}
		if !errors.Is(err, pendingCommand.outcome.err) {
			t.Fatalf("returned error %v differs from immutable terminal result %v", err, pendingCommand.outcome.err)
		}
	case <-time.After(time.Second):
		t.Fatal("command did not finish after simultaneous terminal events")
	}
}

func TestCommandTerminalOrderingAfterDispatch(t *testing.T) {
	for _, first := range []string{"cancel", "disconnect"} {
		t.Run(first+"_first", func(t *testing.T) {
			p := testProvision("dispatched-"+first, "CAM-DISPATCHED-"+first)
			s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
			connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
			heartbeat(t, connection, p.DeviceID, p.CameraID)
			ds := s.sessionForCamera(p.CameraID)
			result := make(chan error, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() { _, err := s.Command(ctx, p.CameraID, CommandPing, "dispatched-terminal-1"); result <- err }()
			if command := readEnvelope(t, connection); command.RequestID != "dispatched-terminal-1" {
				t.Fatalf("unexpected command: %+v", command)
			}
			pendingCommand := waitForPendingCommand(t, ds, "dispatched-terminal-1")
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				ds.mu.Lock()
				dispatched := pendingCommand.state == commandDispatched
				ds.mu.Unlock()
				if dispatched {
					break
				}
				runtime.Gosched()
			}
			ds.mu.Lock()
			if pendingCommand.state != commandDispatched {
				ds.mu.Unlock()
				t.Fatal("command did not cross the dispatch boundary")
			}
			ds.mu.Unlock()
			if first == "cancel" {
				cancel()
			} else {
				s.remove(ds)
			}
			select {
			case <-pendingCommand.done:
			case <-time.After(time.Second):
				t.Fatal("first terminal event did not complete dispatched command")
			}
			// The later terminal event must be inert once completion is committed.
			if first == "cancel" {
				s.remove(ds)
			} else {
				cancel()
			}
			for range 3 {
				if first == "cancel" {
					s.remove(ds)
				} else {
					cancel()
				}
			}
			want := error(context.Canceled)
			if first == "disconnect" {
				want = ErrUnavailable
			}
			select {
			case err := <-result:
				if !errors.Is(err, want) {
					t.Fatalf("result=%v want first terminal %v", err, want)
				}
			case <-time.After(time.Second):
				t.Fatal("command result did not return")
			}
			if pendingCommand.outcome.err == nil || !errors.Is(pendingCommand.outcome.err, want) {
				t.Fatalf("terminal outcome changed: %v", pendingCommand.outcome.err)
			}
			ds.mu.Lock()
			remaining := len(ds.pending)
			ds.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("terminal cleanup left %d pending commands", remaining)
			}
		})
	}
}

func TestCommandCancellationOrDisconnectWinsOverFailedBlockedWrite(t *testing.T) {
	for _, first := range []string{"cancel", "disconnect"} {
		t.Run(first+"_before_write_error", func(t *testing.T) {
			p := testProvision("failed-blocked-"+first, "CAM-FAILED-BLOCKED-"+first)
			s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
			connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
			heartbeat(t, connection, p.DeviceID, p.CameraID)
			ds := s.sessionForCamera(p.CameraID)
			writeStarted, releaseWrite := make(chan struct{}), make(chan struct{})
			s.commandWrite = func(ctx context.Context, _ *deviceSession, _ []byte) error {
				close(writeStarted)
				<-ctx.Done()
				<-releaseWrite
				return errors.New("synthetic late transport failure")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() { _, err := s.Command(ctx, p.CameraID, CommandPing, "failed-blocked-1"); result <- err }()
			pendingCommand := waitForPendingCommand(t, ds, "failed-blocked-1")
			select {
			case <-writeStarted:
			case <-time.After(time.Second):
				t.Fatal("write did not start")
			}
			if first == "cancel" {
				cancel()
			} else {
				s.remove(ds)
			}
			select {
			case <-pendingCommand.done:
			case <-time.After(time.Second):
				t.Fatal("terminal event did not commit")
			}
			close(releaseWrite)
			want := error(context.Canceled)
			if first == "disconnect" {
				want = ErrUnavailable
			}
			select {
			case err := <-result:
				if !errors.Is(err, want) {
					t.Fatalf("result=%v want=%v", err, want)
				}
			case <-time.After(time.Second):
				t.Fatal("command did not return")
			}
			if !errors.Is(pendingCommand.outcome.err, want) {
				t.Fatalf("late write error overwrote committed result: %v", pendingCommand.outcome.err)
			}
			ds.mu.Lock()
			remaining := len(ds.pending)
			ds.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("pending cleanup left %d entries", remaining)
			}
		})
	}
}

func TestStagedResponsesAreDiscardedWhenWriteFails(t *testing.T) {
	p := testProvision("staged-write-failure", "CAM-STAGED-WRITE-FAILURE")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
	connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, connection, p.DeviceID, p.CameraID)
	ds := s.sessionForCamera(p.CameraID)
	staged := make(chan struct{})
	writeRelease := make(chan struct{})
	s.commandWrite = func(ctx context.Context, session *deviceSession, payload []byte) error {
		var command Envelope
		if err := json.Unmarshal(payload, &command); err != nil {
			return err
		}
		if command.RequestID != "staged-failure-1" {
			return session.conn.Write(ctx, websocket.MessageText, payload)
		}
		accepted := true
		for _, kind := range []string{TypeCommandAck, TypeResult} {
			sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: kind, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"value":true}`)})
		}
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			ds.mu.Lock()
			current := ds.pending[command.RequestID]
			ready := current != nil && len(current.early) == 2
			ds.mu.Unlock()
			if ready {
				close(staged)
				<-writeRelease
				return errors.New("synthetic write failed after peer response")
			}
			runtime.Gosched()
		}
		return errors.New("response staging did not complete")
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.Command(context.Background(), p.CameraID, CommandPing, "staged-failure-1")
		result <- err
	}()
	select {
	case <-staged:
	case <-time.After(time.Second):
		t.Fatal("early responses were not staged")
	}
	close(writeRelease)
	select {
	case err := <-result:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("write failure result=%v want unavailable", err)
		}
	case <-time.After(time.Second):
		t.Fatal("failed staged command did not finish")
	}
	ds.mu.Lock()
	remaining := len(ds.pending)
	ds.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("failed write left %d pending entries", remaining)
	}
	// Late duplicate responses for the retired request must not affect a later command.
	newResult := make(chan json.RawMessage, 1)
	newErr := make(chan error, 1)
	go func() {
		raw, err := s.Command(context.Background(), p.CameraID, CommandPing, "staged-failure-next")
		newResult <- raw
		newErr <- err
	}()
	newCommand := readEnvelope(t, connection)
	if newCommand.RequestID != "staged-failure-next" {
		t.Fatalf("unexpected subsequent command: %+v", newCommand)
	}
	accepted := true
	for _, kind := range []string{TypeCommandAck, TypeResult} {
		sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: kind, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: "staged-failure-1", Command: CommandPing, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"stale":true}`)})
	}
	heartbeat(t, connection, p.DeviceID, p.CameraID) // its ack proves the reader processed the stale frames first.
	select {
	case err := <-newErr:
		t.Fatalf("stale responses completed later command: %v", err)
	default:
	}
	ds.mu.Lock()
	remaining = len(ds.pending)
	ds.mu.Unlock()
	if remaining != 1 {
		t.Fatalf("later command pending count=%d, want 1", remaining)
	}
	for _, kind := range []string{TypeCommandAck, TypeResult} {
		sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: kind, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: newCommand.RequestID, Command: newCommand.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"current":true}`)})
	}
	if err := <-newErr; err != nil {
		t.Fatalf("matching responses did not complete later command: %v", err)
	}
	if !strings.Contains(string(<-newResult), `"current":true`) {
		t.Fatal("later command returned stale response content")
	}
}

func TestDeviceReplacementBeforeWriteClaimDoesNotDispatchOnOldGeneration(t *testing.T) {
	p := testProvision("replace-before-claim", "CAM-REPLACE-BEFORE-CLAIM")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 2})
	oldConnection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, oldConnection, p.DeviceID, p.CameraID)
	oldSession := s.sessionForCamera(p.CameraID)
	oldSession.writeGate <- struct{}{}
	writeCalled := make(chan struct{}, 1)
	s.commandWrite = func(context.Context, *deviceSession, []byte) error { writeCalled <- struct{}{}; return nil }
	result := make(chan error, 1)
	go func() {
		_, err := s.Command(context.Background(), p.CameraID, CommandPing, "replace-before-claim-1")
		result <- err
	}()
	pendingCommand := waitForPendingCommand(t, oldSession, "replace-before-claim-1")
	// Model an already-detached old generation while retaining its blocked command.
	s.mu.Lock()
	delete(s.sessions, p.DeviceID)
	s.mu.Unlock()
	newConnection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, newConnection, p.DeviceID, p.CameraID)
	newSession := s.sessionForCamera(p.CameraID)
	if newSession == nil || newSession == oldSession {
		t.Fatal("replacement session was not installed")
	}
	s.remove(oldSession)
	releaseDeviceWrite(oldSession)
	select {
	case err := <-result:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("old-generation command returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("old-generation command did not terminate")
	}
	select {
	case <-writeCalled:
		t.Fatal("command dispatched after old generation lost ownership")
	default:
	}
	select {
	case <-pendingCommand.done:
	case <-time.After(time.Second):
		t.Fatal("pending command did not clean up")
	}
	if s.sessionForCamera(p.CameraID) != newSession {
		t.Fatal("old-generation cleanup removed replacement")
	}
}

func TestOldSessionCleanupCannotRemoveReplacementOrRedirectPendingCommand(t *testing.T) {
	p := testProvision("replacement-device", "CAM-REPLACEMENT")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: time.Second, MaxDevices: 2})
	oldConnection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, oldConnection, p.DeviceID, p.CameraID)
	oldSession := s.sessionForCamera(p.CameraID)
	oldResult := make(chan error, 1)
	go func() {
		_, err := s.Command(context.Background(), p.CameraID, CommandPing, "old-session-command")
		oldResult <- err
	}()
	oldCommand := readEnvelope(t, oldConnection)
	if oldCommand.RequestID != "old-session-command" {
		t.Fatalf("old command request ID=%q", oldCommand.RequestID)
	}
	s.mu.Lock()
	delete(s.sessions, p.DeviceID) // models an already-detached old generation.
	s.mu.Unlock()
	newConnection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, newConnection, p.DeviceID, p.CameraID)
	newSession := s.sessionForCamera(p.CameraID)
	if newSession == nil || newSession == oldSession {
		t.Fatal("replacement connection did not establish a distinct session generation")
	}
	s.remove(oldSession)
	if s.sessionForCamera(p.CameraID) != newSession {
		t.Fatal("cleanup of old session removed the authenticated replacement")
	}
	select {
	case err := <-oldResult:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("old pending command returned %v, want unavailable", err)
		}
	case <-time.After(time.Second):
		t.Fatal("old pending command did not terminate on old-session cleanup")
	}
	newResult := make(chan json.RawMessage, 1)
	newErr := make(chan error, 1)
	go func() {
		raw, err := s.Command(context.Background(), p.CameraID, CommandPing, "new-session-command")
		newResult <- raw
		newErr <- err
	}()
	newCommand := readEnvelope(t, newConnection)
	if newCommand.RequestID != "new-session-command" {
		t.Fatalf("command was not routed on replacement session: %+v", newCommand)
	}
	accepted := true
	sendEnvelope(t, newConnection, Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: newCommand.RequestID, Command: newCommand.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)})
	sendEnvelope(t, newConnection, Envelope{Version: ProtocolVersion, Type: TypeResult, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: newCommand.RequestID, Command: newCommand.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"state":"pong"}`)})
	if err := <-newErr; err != nil {
		t.Fatalf("replacement command failed: %v", err)
	}
	if len(<-newResult) == 0 {
		t.Fatal("replacement command returned no response")
	}
}

func TestConcurrentCommandsRemainCorrelatedOnSameDevice(t *testing.T) {
	p := testProvision("concurrent-command-device", "CAM-CONCURRENT-COMMAND")
	s, ts := testServer(t, []Provision{p}, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
	connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	heartbeat(t, connection, p.DeviceID, p.CameraID)
	type result struct {
		requestID string
		raw       json.RawMessage
		err       error
	}
	results := make(chan result, 2)
	for _, requestID := range []string{"concurrent-command-a", "concurrent-command-b"} {
		requestID := requestID
		go func() {
			raw, err := s.Command(context.Background(), p.CameraID, CommandPing, requestID)
			results <- result{requestID: requestID, raw: raw, err: err}
		}()
	}
	commands := make(map[string]Envelope, 2)
	for len(commands) < 2 {
		command := readEnvelope(t, connection)
		if command.Type != TypeCommand {
			t.Fatalf("unexpected device message while awaiting command: %s", command.Type)
		}
		commands[command.RequestID] = command
	}
	accepted := true
	for _, requestID := range []string{"concurrent-command-a", "concurrent-command-b"} {
		command := commands[requestID]
		sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: requestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)})
		sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: TypeResult, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: requestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"state":"pong"}`)})
	}
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Fatalf("concurrent command %s failed: %v", got.requestID, got.err)
		}
		var response struct {
			RequestID string `json:"request_id"`
		}
		if err := json.Unmarshal(got.raw, &response); err != nil || response.RequestID != got.requestID {
			t.Fatalf("response %s was miscorrelated: raw=%s err=%v", got.requestID, got.raw, err)
		}
	}
	ds := s.sessionForCamera(p.CameraID)
	ds.mu.Lock()
	remaining := len(ds.pending)
	ds.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("concurrent commands left %d pending entries", remaining)
	}
}

func TestCommandsOnDifferentDevicesProgressIndependently(t *testing.T) {
	provisions := []Provision{testProvision("independent-command-a", "CAM-INDEPENDENT-A"), testProvision("independent-command-b", "CAM-INDEPENDENT-B")}
	s, ts := testServer(t, provisions, Options{Environment: "development", AllowInsecureDevelopment: true, HeartbeatTimeout: 5 * time.Second, TicketTTL: time.Second, CommandTimeout: 2 * time.Second, MaxDevices: 2})
	connections := make(map[string]*websocket.Conn, 2)
	for _, p := range provisions {
		connection := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
		heartbeat(t, connection, p.DeviceID, p.CameraID)
		connections[p.CameraID] = connection
	}
	type result struct {
		cameraID string
		err      error
	}
	results := make(chan result, 2)
	for _, p := range provisions {
		p := p
		go func() {
			_, err := s.Command(context.Background(), p.CameraID, CommandPing, "independent-"+p.DeviceID)
			results <- result{cameraID: p.CameraID, err: err}
		}()
	}
	accepted := true
	for _, p := range provisions {
		connection := connections[p.CameraID]
		command := readEnvelope(t, connection)
		if command.Type != TypeCommand || command.DeviceID != p.DeviceID || command.CameraID != p.CameraID {
			t.Fatalf("command crossed device session boundary: %+v", command)
		}
		sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)})
		sendEnvelope(t, connection, Envelope{Version: ProtocolVersion, Type: TypeResult, DeviceID: p.DeviceID, CameraID: p.CameraID, RequestID: command.RequestID, Command: command.Command, Timestamp: time.Now().UTC(), Success: &accepted, Payload: json.RawMessage(`{"state":"pong"}`)})
	}
	for range 2 {
		if got := <-results; got.err != nil {
			t.Fatalf("command for %s failed: %v", got.cameraID, got.err)
		}
	}
}

func TestOversizedOrMalformedWebSocketMessageClosesSession(t *testing.T) {
	p := testProvision("bad-message", "CAM-BAD-MESSAGE")
	s, ts := testServer(t, []Provision{p}, Options{})
	c := dialDevice(t, ts.URL, p.DeviceID, enroll(t, ts.URL, p.DeviceID, p.Credential))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(strings.Repeat("x", MaxMessageBytes+1))); err != nil {
		t.Fatal(err)
	}
	_, _, err := c.Read(ctx)
	if err == nil {
		t.Fatal("oversized device message did not close the connection")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		status, _ := s.Status(context.Background(), p.CameraID)
		if strings.Contains(string(status), `"device_connectivity":"DISCONNECTED"`) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("invalid device message left the camera session active")
}

func TestProvisioningAndEnvelopeValidation(t *testing.T) {
	valid := `[{"device_id":"d-1","camera_id":"c-1","enrollment_credential":"123456789012345678901234","allowed_commands":["ping"]}]`
	provisions, err := ParseProvisions(valid)
	if err != nil || len(provisions) != 1 {
		t.Fatalf("valid provisioning failed: %v", err)
	}
	for _, invalid := range []string{
		`[{"device_id":"d-1","camera_id":"c-1","enrollment_credential":"123456789012345678901234","allowed_commands":["exec"]}]`,
		`[{"device_id":"d-1","camera_id":"c-1","enrollment_credential":"123456789012345678901234","allowed_commands":["ping"],"unexpected":1}]`,
		`[{"device_id":"d-1","camera_id":"c-1","enrollment_credential":"replace_with_random_credential_camera_0005","allowed_commands":["ping"]}]`,
	} {
		if _, err := ParseProvisions(invalid); err == nil {
			t.Fatalf("invalid provisioning accepted: %s", invalid)
		}
	}
	if err := (Envelope{Version: ProtocolVersion + 1, Type: TypeHeartbeat, DeviceID: "d", CameraID: "c", Timestamp: time.Now(), Payload: json.RawMessage(`{}`)}).Validate(); err == nil {
		t.Fatal("unsupported protocol version accepted")
	}
	if validJSONObject(json.RawMessage(`[]`)) || validJSONObject(json.RawMessage(strings.Repeat("x", MaxMessageBytes+1))) {
		t.Fatal("invalid or oversized payload accepted")
	}
	trailing := []byte(`{"version":1,"type":"heartbeat","device_id":"d","camera_id":"c","timestamp":"` + time.Now().UTC().Format(time.RFC3339Nano) + `","payload":{}} {}`)
	if _, err := DecodeEnvelope(trailing); err == nil {
		t.Fatal("trailing JSON object was accepted")
	}
	if _, err := NewServer([]Provision{testProvision("prod-device", "CAM-PROD")}, Options{Environment: "production"}); err == nil {
		t.Fatal("production server accepted missing TLS configuration")
	}
	placeholder := testProvision("placeholder-device", "CAM-PLACEHOLDER")
	placeholder.Credential = "replace_with_random_credential_camera_0005"
	if _, err := NewServer([]Provision{placeholder}, Options{Environment: "development", AllowInsecureDevelopment: true}); err == nil {
		t.Fatal("placeholder enrollment credential was accepted")
	}
	if _, err := NewServer([]Provision{testProvision("test-device", "CAM-TEST")}, Options{Environment: "production", AllowInsecureDevelopment: true, TLSCertFile: "server.crt", TLSKeyFile: "server.key"}); err == nil {
		t.Fatal("production server accepted development insecure mode")
	}
}

func TestDeviceAgentConnectsSendsHeartbeatAndReconnects(t *testing.T) {
	p := testProvision("agent-5", "TM-CAM-0005")
	s, ts := testServer(t, []Provision{p}, Options{})
	handler := func(context.Context, string, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{"pong":true}`), nil
	}
	statusProvider := func() json.RawMessage { return json.RawMessage(`{"producer_state":"stopped"}`) }
	agent, err := NewAgent(AgentConfig{DeviceID: p.DeviceID, CameraID: p.CameraID, EnrollmentCredential: p.Credential, ServerBaseURL: ts.URL, Environment: "development", AllowInsecureDevelopment: true, HeartbeatInterval: 20 * time.Millisecond, ReconnectMin: 200 * time.Millisecond, ReconnectMax: 250 * time.Millisecond}, handler, statusProvider)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- agent.Run(ctx) }()
	waitStatus := func(expected string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			status, _ := s.Status(context.Background(), p.CameraID)
			if strings.Contains(string(status), `"device_connectivity":"`+expected+`"`) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("camera never reached %s", expected)
	}
	waitStatus("ONLINE")
	result, err := s.Command(context.Background(), p.CameraID, CommandPing, "agent-ping-1")
	if err != nil || !strings.Contains(string(result), `"pong":true`) {
		t.Fatalf("agent command failed result=%s err=%v", result, err)
	}
	s.Close()
	waitStatus("DISCONNECTED")
	waitStatus("ONLINE")
	result, err = s.Command(context.Background(), p.CameraID, CommandPing, "agent-ping-after-reconnect")
	if err != nil || !strings.Contains(string(result), `"pong":true`) {
		t.Fatalf("command after reconnect failed result=%s err=%v", result, err)
	}
	if _, err := s.Command(context.Background(), p.CameraID, CommandPing, "agent-ping-1"); err == nil {
		t.Fatal("replayed request ID was accepted after reconnect")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("agent did not stop after cancellation")
	}
}

func TestLabOperatorRoutesRequireDevelopmentToken(t *testing.T) {
	p := testProvision("lab-1", "TM-CAM-0005")
	s, _ := testServer(t, []Provision{p}, Options{})
	mux := http.NewServeMux()
	if err := RegisterLabRoutes(mux, "development", "separate-lab-operator-token-with-good-entropy", s); err != nil {
		t.Fatal(err)
	}
	if err := RegisterLabRoutes(http.NewServeMux(), "production", "separate-lab-operator-token-with-good-entropy", s); err == nil {
		t.Fatal("lab route registration allowed outside development")
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", http.StatusUnauthorized}, {"wrong-token", http.StatusUnauthorized}, {"separate-lab-operator-token-with-good-entropy", http.StatusServiceUnavailable}} {
		req := httptest.NewRequest(http.MethodPost, "/internal/lab/cameras/TM-CAM-0005/commands", strings.NewReader(`{"command":"ping","request_id":"local-1"}`))
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		if response.Code != tc.want {
			t.Errorf("token=%q status=%d want=%d", tc.token, response.Code, tc.want)
		}
	}
}

func TestTransportRequiresTLSOutsideDevelopmentAndAgentVerifiesCertificates(t *testing.T) {
	p := testProvision("tls-device", "CAM-TLS")
	prodOptions := Options{Environment: "production", TLSCertFile: "configured.crt", TLSKeyFile: "configured.key", HeartbeatTimeout: time.Second, TicketTTL: time.Second, CommandTimeout: time.Second}
	store := newMemoryCredentialStore(durableRecord(p.DeviceID, p.CameraID, p.Credential))
	s, err := NewServerWithCredentialStore(prodOptions, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	plain := httptest.NewServer(s.Handler())
	defer plain.Close()
	resp, err := http.Post(plain.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"tls-device","enrollment_credential":"`+p.Credential+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("plain production enrollment status=%d", resp.StatusCode)
	}

	tlsServer := httptest.NewTLSServer(s.Handler())
	defer tlsServer.Close()
	resp, err = tlsServer.Client().Post(tlsServer.URL+"/device/v1/enroll", "application/json", strings.NewReader(`{"device_id":"tls-device","enrollment_credential":"`+p.Credential+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("trusted TLS enrollment status=%d", resp.StatusCode)
	}
	agent, err := NewAgent(AgentConfig{DeviceID: p.DeviceID, CameraID: p.CameraID, EnrollmentCredential: p.Credential, ServerBaseURL: tlsServer.URL, Environment: "production"}, func(context.Context, string, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}, func() json.RawMessage { return json.RawMessage(`{}`) })
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.runConnection(context.Background()); err == nil || !strings.Contains(strings.ToLower(err.Error()), "certificate") {
		t.Fatalf("agent did not reject untrusted server certificate: %v", err)
	}
	if _, err := NewAgent(AgentConfig{DeviceID: p.DeviceID, CameraID: p.CameraID, EnrollmentCredential: p.Credential, ServerBaseURL: "http://127.0.0.1:8080", Environment: "production", AllowInsecureDevelopment: true}, func(context.Context, string, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}, func() json.RawMessage { return json.RawMessage(`{}`) }); err == nil {
		t.Fatal("production agent accepted insecure transport configuration")
	}
}

func TestAgentRejectsCanonicalCameraMappingMismatch(t *testing.T) {
	p := testProvision("mapped-device", "CAM-CANONICAL")
	_, ts := testServer(t, []Provision{p}, Options{})
	agent, err := NewAgent(AgentConfig{DeviceID: p.DeviceID, CameraID: "CAM-OTHER", EnrollmentCredential: p.Credential, ServerBaseURL: ts.URL, Environment: "development", AllowInsecureDevelopment: true}, func(context.Context, string, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}, func() json.RawMessage { return json.RawMessage(`{}`) })
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.runConnection(context.Background()); err == nil || !strings.Contains(err.Error(), "ticket") {
		t.Fatalf("agent accepted mismatched canonical camera mapping: %v", err)
	}
}
