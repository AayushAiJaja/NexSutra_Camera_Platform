package cameralink

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func testTracks(t *testing.T) (*webrtc.TrackLocalStaticSample, *webrtc.TrackLocalStaticSample) {
	t.Helper()
	video, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, "video", "camera")
	if err != nil {
		t.Fatal(err)
	}
	audio, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, "audio", "camera")
	if err != nil {
		t.Fatal(err)
	}
	return video, audio
}

func TestMediaControllerRepeatedStartStop(t *testing.T) {
	video, audio := testTracks(t)
	var starts atomic.Int32
	runner := func(ctx context.Context, _ *webrtc.TrackLocalStaticSample, _ *webrtc.TrackLocalStaticSample, ready func(error)) error {
		starts.Add(1)
		ready(nil)
		<-ctx.Done()
		return nil
	}
	controller := newMediaController(runner, video, audio, nil)
	ctx := context.Background()
	for range 3 {
		if err := controller.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if err := controller.Start(ctx); err != nil {
			t.Fatalf("repeated start should be idempotent: %v", err)
		}
		if state := controller.Snapshot(); !state.Streaming || state.State != "STREAMING" {
			t.Fatalf("unexpected running state: %+v", state)
		}
		if err := controller.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := controller.Stop(context.Background()); err != nil {
			t.Fatalf("repeated stop should be idempotent: %v", err)
		}
		if state := controller.Snapshot(); state.Streaming || state.State != "STOPPED" {
			t.Fatalf("unexpected stopped state: %+v", state)
		}
	}
	if got := starts.Load(); got != 3 {
		t.Fatalf("producer starts=%d, want 3", got)
	}
}

func TestMediaControllerConcurrentStartStop(t *testing.T) {
	video, audio := testTracks(t)
	var starts atomic.Int32
	runner := func(ctx context.Context, _ *webrtc.TrackLocalStaticSample, _ *webrtc.TrackLocalStaticSample, ready func(error)) error {
		starts.Add(1)
		ready(nil)
		<-ctx.Done()
		return nil
	}
	controller := newMediaController(runner, video, audio, nil)
	if err := controller.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = controller.Stop(context.Background())
		}()
	}
	wg.Wait()
	if starts.Load() != 1 {
		t.Fatalf("concurrent stop caused duplicate producer: %d", starts.Load())
	}
	if state := controller.Snapshot(); state.State != "STOPPED" || state.Streaming {
		t.Fatalf("unexpected state after concurrent stops: %+v", state)
	}
}

func TestMediaControllerSerializesConcurrentStartAndStop(t *testing.T) {
	video, audio := testTracks(t)
	var starts atomic.Int32
	var active, maxActive atomic.Int32
	runner := func(ctx context.Context, _ *webrtc.TrackLocalStaticSample, _ *webrtc.TrackLocalStaticSample, ready func(error)) error {
		starts.Add(1)
		current := active.Add(1)
		for previous := maxActive.Load(); current > previous && !maxActive.CompareAndSwap(previous, current); previous = maxActive.Load() {
		}
		defer active.Add(-1)
		ready(nil)
		<-ctx.Done()
		return nil
	}
	controller := newMediaController(runner, video, audio, nil)
	gate := make(chan struct{})
	errs := make(chan error, 3)
	for range 2 {
		go func() { <-gate; errs <- controller.Start(context.Background()) }()
	}
	go func() { <-gate; errs <- controller.Stop(context.Background()) }()
	close(gate)
	for range 3 {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatalf("concurrent operation failed: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("concurrent media operation exceeded bound")
		}
	}
	if maxActive.Load() > 1 {
		t.Fatalf("concurrent operations had %d simultaneous producers (total starts=%d)", maxActive.Load(), starts.Load())
	}
	if err := controller.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := controller.Snapshot(); state.State != "STOPPED" || state.Streaming {
		t.Fatalf("producer remained active after cleanup: %+v", state)
	}
}

func TestMediaControllerUnexpectedProcessExitAndRecovery(t *testing.T) {
	video, audio := testTracks(t)
	var runs atomic.Int32
	runner := func(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error)) error {
		mode := "short"
		if runs.Add(1) > 1 {
			mode = "block"
		}
		return runTestMediaWithCommand(ctx, video, audio, ready, func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMediaProcessHelper$")
			cmd.Env = append(os.Environ(), "TECHMIND_MEDIA_HELPER=1", "TECHMIND_MEDIA_HELPER_MODE="+mode)
			return cmd
		})
	}
	controller := newMediaController(runner, video, audio, nil)
	if err := controller.Start(context.Background()); err != nil {
		t.Fatalf("first media start: %v", err)
	}
	waitForMediaState(t, controller, "FAILED")
	if state := controller.Snapshot(); state.Streaming || state.Error == "" {
		t.Fatalf("unexpected producer failure was not reflected: %+v", state)
	}
	if err := controller.Start(context.Background()); err != nil {
		t.Fatalf("recovery start: %v", err)
	}
	if state := controller.Snapshot(); state.State != "STREAMING" || !state.Streaming {
		t.Fatalf("recovery did not become streaming: %+v", state)
	}
	if err := controller.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestMediaControllerStartupFailure(t *testing.T) {
	video, audio := testTracks(t)
	controller := newMediaController(func(context.Context, *webrtc.TrackLocalStaticSample, *webrtc.TrackLocalStaticSample, func(error)) error {
		return errors.New("untrusted process output containing secret")
	}, video, audio, nil)
	if err := controller.Start(context.Background()); err == nil {
		t.Fatal("expected startup failure")
	}
	state := controller.Snapshot()
	if state.State != "FAILED" || state.Streaming || state.Error != "media source failed" {
		t.Fatalf("unsafe or inaccurate failure state: %+v", state)
	}
	if err := controller.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := controller.Snapshot(); state.State != "STOPPED" {
		t.Fatalf("failed producer did not recover to stopped: %+v", state)
	}
}

func TestMediaControllerReportsSanitizedFileConfigurationError(t *testing.T) {
	video, audio := testTracks(t)
	runner := func(_ context.Context, _, _ *webrtc.TrackLocalStaticSample, ready func(error)) error {
		err := safeMediaError("video file is unavailable; check VIRTUAL_CAMERA_VIDEO_FILE")
		ready(err)
		return err
	}
	controller := newMediaController(runner, video, audio, nil)
	if err := controller.Start(context.Background()); err == nil || err.Error() != "video file is unavailable; check VIRTUAL_CAMERA_VIDEO_FILE" {
		t.Fatalf("unexpected startup error: %v", err)
	}
	if got := controller.Snapshot().Error; got != "video file is unavailable; check VIRTUAL_CAMERA_VIDEO_FILE" {
		t.Fatalf("safe actionable error not retained: %q", got)
	}
}

func waitForMediaState(t *testing.T, controller *mediaController, expected string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if controller.Snapshot().State == expected {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("media state never became %s: %+v", expected, controller.Snapshot())
}

func TestMediaProcessHelper(t *testing.T) {
	if os.Getenv("TECHMIND_MEDIA_HELPER") != "1" {
		return
	}
	header := make([]byte, 32)
	copy(header[:4], "DKIF")
	copy(header[8:12], "VP80")
	binary.LittleEndian.PutUint32(header[16:20], 15)
	binary.LittleEndian.PutUint32(header[20:24], 1)
	frameHeader := make([]byte, 12)
	binary.LittleEndian.PutUint32(frameHeader[:4], 1)
	_, _ = os.Stdout.Write(header)
	_, _ = os.Stdout.Write(frameHeader)
	_, _ = os.Stdout.Write([]byte{0})
	if os.Getenv("TECHMIND_MEDIA_HELPER_MODE") == "block" {
		select {}
	}
	time.Sleep(400 * time.Millisecond)
	os.Exit(0)
}
