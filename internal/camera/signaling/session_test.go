package cameralink

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestNewServerRejectsSharedMediaPathAcrossCameras(t *testing.T) {
	_, err := NewServer(
		map[string]string{"cam-alpha": "token-a", "cam-beta": "token-b"},
		"control-token", "",
		map[string]string{"cam-alpha": "shared", "cam-beta": "shared"},
	)
	if err == nil {
		t.Fatal("MediaMTX path reuse across cameras must be rejected")
	}
}

func TestWebRTCDataChannelCommandRoundTripAndAuth(t *testing.T) {
	server, err := NewServer(map[string]string{"TM-CAM-TEST": "camera-secret"}, "control-secret", "", map[string]string{"TM-CAM-TEST": "test-path"})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	client, err := NewClient(httpServer.URL, "control-secret")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := NewClient(httpServer.URL, "wrong"); err != nil {
		t.Fatal(err)
	}
	// A request with a bad camera token is rejected before upgrading.
	u, _ := url.Parse(httpServer.URL)
	u.Scheme = "ws"
	u.Path = "/v1/camera/session"
	q := u.Query()
	q.Set("camera_id", "TM-CAM-TEST")
	u.RawQuery = q.Encode()
	request := httptest.NewRequest("GET", u.String(), nil)
	request.Header.Set("Authorization", "Bearer wrong")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != 401 {
		t.Fatalf("bad auth status=%d", recorder.Code)
	}
	agent, err := NewAgent(AgentConfig{CameraID: "TM-CAM-TEST", Token: "camera-secret", SignalingURL: "ws" + httpServer.URL[len("http"):] + "/v1/camera/session", Environment: "development", AllowInsecureDevelopment: true, ReconnectInterval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	agentCtx, stopAgent := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = agent.Run(agentCtx) }()
	defer func() { stopAgent(); <-done }()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		status, e := client.Status(ctx, "TM-CAM-TEST")
		if e == nil && status.State == "online" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for DataChannel")
		case <-time.After(100 * time.Millisecond):
		}
	}
	status, err := client.Status(ctx, "TM-CAM-TEST")
	if err != nil || status.State != "online" {
		t.Fatalf("camera did not become online: status=%+v err=%v", status, err)
	}
	firstConnected := status.ConnectedAt
	duplicate := httptest.NewRequest(http.MethodGet, "/v1/camera/session?camera_id=TM-CAM-TEST", nil)
	duplicate.Header.Set("Authorization", "Bearer camera-secret")
	duplicateRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(duplicateRecorder, duplicate)
	if duplicateRecorder.Code != http.StatusConflict {
		t.Fatalf("duplicate session status=%d", duplicateRecorder.Code)
	}
	response, err := client.Command(ctx, "TM-CAM-TEST", CommandGetCapabilities, "test-request-1")
	if err != nil {
		t.Fatal(err)
	}
	if response.Type != TypeCommandResponse || response.RequestID != "test-request-1" || !response.Success {
		t.Fatalf("unexpected correlated response: %+v", response)
	}
	var capabilities struct {
		Video bool `json:"video"`
		Audio bool `json:"audio"`
	}
	if err := json.Unmarshal(response.Payload, &capabilities); err != nil || !capabilities.Video || !capabilities.Audio {
		t.Fatalf("unexpected capabilities: %s err=%v", response.Payload, err)
	}
	if _, err := client.Command(ctx, "TM-CAM-TEST", "not-supported", "bad"); err == nil {
		t.Fatal("unsupported command accepted")
	}
	if !server.Disconnect("TM-CAM-TEST") {
		t.Fatal("active camera session was not disconnected")
	}
	reconnected := false
	for time.Now().Before(deadline.Add(5 * time.Second)) {
		status, e := client.Status(ctx, "TM-CAM-TEST")
		if e == nil && status.State == "online" && !status.ConnectedAt.Equal(firstConnected) {
			reconnected = true
			break
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			break
		}
	}
	if !reconnected {
		t.Fatal("camera agent did not reconnect after session disconnect")
	}
}

func TestWebRTCSessionReconnectsTwentyTimesWithoutGoroutineGrowth(t *testing.T) {
	server, err := NewServer(map[string]string{"TM-CAM-CHURN": "camera-secret"}, "control-secret", "", map[string]string{"TM-CAM-CHURN": "churn-path"})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	client, err := NewClient(httpServer.URL, "control-secret")
	if err != nil {
		httpServer.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	agent, err := NewAgent(AgentConfig{CameraID: "TM-CAM-CHURN", Token: "camera-secret", SignalingURL: "ws" + httpServer.URL[len("http"):] + "/v1/camera/session", Environment: "development", AllowInsecureDevelopment: true, ReconnectInterval: 20 * time.Millisecond})
	if err != nil {
		httpServer.Close()
		t.Fatal(err)
	}
	baseline := runtime.NumGoroutine()
	agentDone := make(chan struct{})
	go func() { defer close(agentDone); _ = agent.Run(ctx) }()
	defer func() {
		cancel()
		<-agentDone
		httpServer.Close()
	}()

	status := waitForConnectedStatus(t, client, ctx, "TM-CAM-CHURN", time.Time{})
	for cycle := 0; cycle < 20; cycle++ {
		previous := status.ConnectedAt
		if !server.Disconnect("TM-CAM-CHURN") {
			t.Fatalf("cycle %d: active session not found", cycle+1)
		}
		status = waitForConnectedStatus(t, client, ctx, "TM-CAM-CHURN", previous)
		response, commandErr := client.Command(ctx, "TM-CAM-CHURN", CommandPing, "cycle-"+strconv.Itoa(cycle))
		if commandErr != nil || !response.Success {
			t.Fatalf("cycle %d: command failed after reconnect: response=%+v err=%v", cycle+1, response, commandErr)
		}
	}
	server.mu.RLock()
	got := len(server.sessions)
	server.mu.RUnlock()
	if got != 1 {
		t.Fatalf("active session count=%d after reconnect cycles, want 1", got)
	}
	cancel()
	<-agentDone
	httpServer.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && runtime.NumGoroutine() > baseline+8 {
		time.Sleep(25 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline+8 {
		t.Fatalf("goroutines after 20 reconnect cycles=%d, baseline=%d", got, baseline)
	}
}

func waitForConnectedStatus(t *testing.T, client *Client, ctx context.Context, cameraID string, after time.Time) CameraStatus {
	t.Helper()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := client.Status(ctx, cameraID)
		if err == nil && status.State == "online" && !status.ConnectedAt.IsZero() && (after.IsZero() || status.ConnectedAt.After(after)) {
			return status
		}
		select {
		case <-ctx.Done():
			t.Fatalf("camera did not reconnect: %v", ctx.Err())
			return CameraStatus{}
		case <-ticker.C:
		}
	}
}
