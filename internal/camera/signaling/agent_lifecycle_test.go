package cameralink

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestLocalAndSignalingCommandsShareOneMediaOwner(t *testing.T) {
	video, audio := testTracks(t)
	var starts int
	runner := func(ctx context.Context, _ *webrtc.TrackLocalStaticSample, _ *webrtc.TrackLocalStaticSample, ready func(error)) error {
		starts++
		ready(nil)
		<-ctx.Done()
		return nil
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	sessionCtx, cancelSession := context.WithCancel(context.Background())
	defer cancelSession()
	controller := newMediaController(runner, video, audio, nil)
	agent := &Agent{config: AgentConfig{CameraID: "camera"}, runner: runner, activePC: pc, activeMedia: controller, activeCtx: sessionCtx}

	rpcCtx, cancelRPC := context.WithTimeout(context.Background(), time.Second)
	if _, err := agent.ExecuteLocalCommand(rpcCtx, CommandStartStream); err != nil {
		t.Fatal(err)
	}
	cancelRPC()
	if state := controller.Snapshot(); state.State != "STREAMING" {
		t.Fatalf("device RPC cancellation ended session-owned stream: %+v", state)
	}

	response := agent.executeCommand(sessionCtx, pc, controller, Message{Version: ProtocolVersion, Type: TypeCommand, CameraID: "camera", Command: CommandStartStream, RequestID: "data-channel-start"})
	if !response.Success {
		t.Fatalf("signaling start failed: %+v", response)
	}
	if starts != 1 {
		t.Fatalf("protocols started %d producers, want one shared producer", starts)
	}
	if agent.activeMedia != controller {
		t.Fatal("local command replaced the session's media owner")
	}

	if _, err := agent.ExecuteLocalCommand(context.Background(), CommandStopStream); err != nil {
		t.Fatal(err)
	}
	if state := controller.Snapshot(); state.Streaming || state.State != "STOPPED" {
		t.Fatalf("shared producer did not stop: %+v", state)
	}
}

func TestRootCancellationStopsActiveSessionMedia(t *testing.T) {
	server, err := NewServer(map[string]string{"camera": "camera-token"}, "control-token", "", map[string]string{"camera": "test-path"})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	client, err := NewClient(httpServer.URL, "control-token")
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + "/v1/camera/session"
	agent, err := NewAgent(AgentConfig{CameraID: "camera", Token: "camera-token", SignalingURL: wsURL, Environment: "development", AllowInsecureDevelopment: true, ReconnectInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	started, stopped := make(chan struct{}), make(chan struct{})
	agent.runner = func(ctx context.Context, _, _ *webrtc.TrackLocalStaticSample, ready func(error)) error {
		close(started)
		ready(nil)
		<-ctx.Done()
		close(stopped)
		return nil
	}
	agent.videoSourceFactory = nil
	agent.audioRunner = nil
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	done := make(chan struct{})
	go func() { defer close(done); _ = agent.Run(root) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	waitForConnectedStatus(t, client, ctx, "camera", time.Time{})
	response, err := client.Command(ctx, "camera", CommandStartStream, "start-for-shutdown")
	if err != nil || !response.Success {
		t.Fatalf("start stream response=%+v err=%v", response, err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("media source did not start")
	}
	cancelRoot()
	select {
	case <-done:
	case <-time.After(mediaStopTimeout + time.Second):
		t.Fatal("agent exceeded bounded shutdown")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("media producer outlived root cancellation")
	}
	var status map[string]any
	if err := json.Unmarshal(agent.LocalStatus(), &status); err != nil {
		t.Fatal(err)
	}
	if status["state"] != "offline" {
		t.Fatalf("shutdown status=%v", status)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		server.mu.RLock()
		sessions := len(server.sessions)
		server.mu.RUnlock()
		if sessions == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("server retained signaling session after root cancellation")
}

func TestSignalingReconnectRestartsEncodedVideoSource(t *testing.T) {
	server, err := NewServer(map[string]string{"camera": "camera-token"}, "control-token", "", map[string]string{"camera": "test-path"})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	client, err := NewClient(httpServer.URL, "control-token")
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + "/v1/camera/session"
	agent, err := NewAgent(AgentConfig{CameraID: "camera", Token: "camera-token", SignalingURL: wsURL, Environment: "development", AllowInsecureDevelopment: true, ReconnectInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	format := videoFormat{Codec: videoCodecVP8, Profile: "0", ClockRate: 90000, Width: 640, Height: 360, NominalDuration: time.Second / 15}
	agent.videoFormat = format
	var mu sync.Mutex
	var sources []*scriptedVideoSource
	agent.videoSourceFactory = func() encodedVideoSource {
		source := newScriptedVideoSource(accessUnit(0, true, false, nil))
		source.blockUntilClose = true
		mu.Lock()
		sources = append(sources, source)
		mu.Unlock()
		return source
	}
	agent.audioRunner = nil
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	done := make(chan struct{})
	go func() { defer close(done); _ = agent.Run(root) }()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	firstStatus := waitForConnectedStatus(t, client, ctx, "camera", time.Time{})
	if response, err := client.Command(ctx, "camera", CommandStartStream, "stream-before-reconnect"); err != nil || !response.Success {
		t.Fatalf("initial stream start response=%+v err=%v", response, err)
	}
	waitSource := func(index int) *scriptedVideoSource {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			count := len(sources)
			var source *scriptedVideoSource
			if count > index {
				source = sources[index]
			}
			mu.Unlock()
			if source != nil {
				return source
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("source instance %d was not created", index+1)
		return nil
	}
	firstSource := waitSource(0)
	if !server.Disconnect("camera") {
		t.Fatal("active signaling session was not disconnected")
	}
	secondStatus := waitForConnectedStatus(t, client, ctx, "camera", firstStatus.ConnectedAt)
	if !secondStatus.ConnectedAt.After(firstStatus.ConnectedAt) {
		t.Fatal("signaling session did not reconnect")
	}
	deadline := time.Now().Add(time.Second)
	for firstSource.closed.Load() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if firstSource.closed.Load() != 1 {
		t.Fatalf("old source close count=%d", firstSource.closed.Load())
	}
	if response, err := client.Command(ctx, "camera", CommandStartStream, "stream-after-reconnect"); err != nil || !response.Success {
		t.Fatalf("reconnected stream start response=%+v err=%v", response, err)
	}
	secondSource := waitSource(1)
	cancelRoot()
	select {
	case <-done:
	case <-time.After(mediaStopTimeout + time.Second):
		t.Fatal("reconnected agent shutdown exceeded bound")
	}
	if secondSource.closed.Load() != 1 {
		t.Fatalf("reconnected source close count=%d", secondSource.closed.Load())
	}
}

func TestLocalStatusAndCommandsWithoutSession(t *testing.T) {
	agent, err := NewAgent(AgentConfig{CameraID: "camera", Token: "token", SignalingURL: "wss://camera.example/session"})
	if err != nil {
		t.Fatal(err)
	}
	var status map[string]any
	if err := json.Unmarshal(agent.LocalStatus(), &status); err != nil {
		t.Fatal(err)
	}
	if status["state"] != "offline" {
		t.Fatalf("status without session=%v", status)
	}
	if _, err := agent.ExecuteLocalCommand(context.Background(), CommandStartStream); err == nil {
		t.Fatal("command without signaling session was accepted")
	}
}
