package cameralink

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func newLifecycleSession(t *testing.T, server *Server, id string) *session {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	active := &session{cameraID: id, pc: pc, ctx: ctx, cancel: cancel, outbound: make(chan sendRequest, 8), pending: make(map[string]pendingCommand), completed: make(map[string]Message), status: CameraStatus{CameraID: id, State: "online", Streaming: true, StreamState: "STREAMING"}}
	server.mu.Lock()
	server.sessions[id] = active
	server.mu.Unlock()
	t.Cleanup(func() { server.removeSession(active) })
	return active
}

func lifecycleServer(t *testing.T, factory publisherFactory) *Server {
	t.Helper()
	server, err := NewServer(map[string]string{"camera": "camera-token"}, "control-token", "http://mediamtx.invalid", map[string]string{"camera": "test-path"})
	if err != nil {
		t.Fatal(err)
	}
	server.newPublisher = factory
	return server
}

func fakePublisher(closed *atomic.Int32) *whipPublisher {
	return &whipPublisher{closeFn: func() { closed.Add(1) }}
}

func TestStopDuringPublisherCreationClosesLatePublisher(t *testing.T) {
	started := make(chan struct{})
	var closes atomic.Int32
	server := lifecycleServer(t, func(ctx context.Context, _, _ string) (*whipPublisher, error) {
		close(started)
		<-ctx.Done()
		return fakePublisher(&closes), nil // emulate a factory that completes after cancellation
	})
	active := newLifecycleSession(t, server, "camera")
	result := make(chan error, 1)
	go func() { _, err := server.ensurePublisher(active); result <- err }()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.stopPublisher(ctx, active); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("publisher was installed after stop")
	}
	if closes.Load() != 1 {
		t.Fatalf("late publisher cleanup count=%d, want 1", closes.Load())
	}
	active.mu.Lock()
	defer active.mu.Unlock()
	if active.pub != nil || active.pubCreating {
		t.Fatalf("publisher lifecycle remained active: pub=%v creating=%v", active.pub != nil, active.pubCreating)
	}
}

func TestDisconnectDuringPublisherCreationClosesLatePublisher(t *testing.T) {
	started := make(chan struct{})
	var closes atomic.Int32
	server := lifecycleServer(t, func(ctx context.Context, _, _ string) (*whipPublisher, error) {
		close(started)
		<-ctx.Done()
		return fakePublisher(&closes), nil
	})
	active := newLifecycleSession(t, server, "camera")
	result := make(chan error, 1)
	go func() { _, err := server.ensurePublisher(active); result <- err }()
	<-started
	server.removeSession(active)
	if err := <-result; err == nil {
		t.Fatal("publisher installed for disconnected session")
	}
	if closes.Load() != 1 {
		t.Fatalf("late publisher cleanup count=%d, want 1", closes.Load())
	}
}

func TestDisconnectCancelsSessionAndFailsPendingCommands(t *testing.T) {
	server := lifecycleServer(t, func(context.Context, string, string) (*whipPublisher, error) {
		return nil, errors.New("unused")
	})
	active := newLifecycleSession(t, server, "camera")
	result := make(chan commandResult, 1)
	active.mu.Lock()
	active.pending["pending-request"] = pendingCommand{command: CommandPing, result: result}
	active.mu.Unlock()
	server.removeSession(active)
	select {
	case <-active.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("disconnect did not cancel session-owned work")
	}
	select {
	case response := <-result:
		if response.err == nil {
			t.Fatal("pending command did not receive disconnect failure")
		}
	case <-time.After(time.Second):
		t.Fatal("pending command was not failed promptly")
	}
}

func TestPublisherFailureBackoffAndRetry(t *testing.T) {
	var calls, closes atomic.Int32
	server := lifecycleServer(t, func(context.Context, string, string) (*whipPublisher, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("private endpoint diagnostics")
		}
		return fakePublisher(&closes), nil
	})
	active := newLifecycleSession(t, server, "camera")
	if _, err := server.ensurePublisher(active); err == nil {
		t.Fatal("expected publisher creation failure")
	}
	if _, err := server.ensurePublisher(active); err == nil || calls.Load() != 1 {
		t.Fatal("publisher retry was not bounded")
	}
	active.mu.Lock()
	active.pubRetryAt = time.Time{}
	active.mu.Unlock()
	if _, err := server.ensurePublisher(active); err != nil {
		t.Fatal(err)
	}
	server.removeSession(active)
	if closes.Load() != 1 {
		t.Fatalf("installed publisher cleanup count=%d", closes.Load())
	}
}

func TestRepeatedPublisherStartStopAndExactlyOnceCleanup(t *testing.T) {
	var creates, closes atomic.Int32
	server := lifecycleServer(t, func(context.Context, string, string) (*whipPublisher, error) {
		creates.Add(1)
		return fakePublisher(&closes), nil
	})
	active := newLifecycleSession(t, server, "camera")
	ctx := context.Background()
	for range 2 {
		if _, err := server.ensurePublisher(active); err != nil {
			t.Fatal(err)
		}
		if err := server.stopPublisher(ctx, active); err != nil {
			t.Fatal(err)
		}
		if err := server.stopPublisher(ctx, active); err != nil {
			t.Fatal(err)
		}
		active.mu.Lock()
		active.status.Streaming = true
		active.mu.Unlock()
	}
	if creates.Load() != 2 || closes.Load() != 2 {
		t.Fatalf("creates=%d closes=%d, want 2 each", creates.Load(), closes.Load())
	}
}

func TestPublisherCompletionAfterSessionReplacementCannotInstall(t *testing.T) {
	started := make(chan struct{})
	var oldCloses atomic.Int32
	server := lifecycleServer(t, func(ctx context.Context, _, _ string) (*whipPublisher, error) {
		close(started)
		<-ctx.Done()
		return fakePublisher(&oldCloses), nil
	})
	old := newLifecycleSession(t, server, "camera")
	oldResult := make(chan error, 1)
	go func() { _, err := server.ensurePublisher(old); oldResult <- err }()
	<-started
	server.removeSession(old)
	newFactoryPublisher := fakePublisher(&atomic.Int32{})
	server.newPublisher = func(context.Context, string, string) (*whipPublisher, error) { return newFactoryPublisher, nil }
	newActive := newLifecycleSession(t, server, "camera")
	if _, err := server.ensurePublisher(newActive); err != nil {
		t.Fatal(err)
	}
	if err := <-oldResult; err == nil {
		t.Fatal("old session publisher unexpectedly installed")
	}
	newActive.mu.Lock()
	installed := newActive.pub == newFactoryPublisher
	newActive.mu.Unlock()
	if !installed || oldCloses.Load() != 1 {
		t.Fatalf("replacement publisher overwritten or old publisher leaked: installed=%v closes=%d", installed, oldCloses.Load())
	}
	server.removeSession(newActive)
}

func TestConcurrentEnsureAndStopAreSafe(t *testing.T) {
	started := make(chan struct{})
	var calls, closes atomic.Int32
	server := lifecycleServer(t, func(ctx context.Context, _, _ string) (*whipPublisher, error) {
		calls.Add(1)
		close(started)
		<-ctx.Done()
		return fakePublisher(&closes), nil
	})
	active := newLifecycleSession(t, server, "camera")
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = server.ensurePublisher(active) }()
	}
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.stopPublisher(ctx, active); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if calls.Load() != 1 || closes.Load() != 1 {
		t.Fatalf("publisher creations=%d cleanup=%d, want 1 each", calls.Load(), closes.Load())
	}
}
