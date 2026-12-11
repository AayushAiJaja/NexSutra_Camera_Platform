package cameratalkback

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCoordinatorRejectsDuplicateCameraOwner(t *testing.T) {
	coordinator := NewCoordinator()
	coordinator.active["camera-1"] = &Session{cameraID: "camera-1"}
	config := Config{CameraID: "camera-1", Path: "talkback/camera-1", BaseURL: "http://localhost:8889", Username: "pub", Password: "pub-pass", ReaderUsername: "reader", ReaderPassword: "read-pass"}
	if _, err := coordinator.Start(context.Background(), config, NewMemorySpeaker(8000)); !errors.Is(err, ErrTalkbackActive) {
		t.Fatalf("duplicate start error=%v", err)
	}
}

func TestReceiveBoundsCaptureDuration(t *testing.T) {
	for _, duration := range []time.Duration{0, -time.Second, time.Minute + time.Nanosecond} {
		if _, err := Receive(context.Background(), Config{}, NewMemorySpeaker(8000), duration); err == nil || !strings.Contains(err.Error(), "capture duration") {
			t.Fatalf("Receive(duration=%s) error=%v, want bounded-duration error", duration, err)
		}
	}
}

func TestMediaMTXTalkbackEndToEnd(t *testing.T) {
	config := Config{
		CameraID: "TM-CAM-0004", Path: "lab-talkback/TM-CAM-0004",
		BaseURL:  getenv("CAMERA_TALKBACK_MEDIAMTX_URL"),
		Username: getenv("CAMERA_TALKBACK_PUBLISH_USERNAME"), Password: getenv("CAMERA_TALKBACK_PUBLISH_PASSWORD"),
		ReaderUsername: getenv("CAMERA_TALKBACK_READER_USERNAME"), ReaderPassword: getenv("CAMERA_TALKBACK_READER_PASSWORD"),
	}
	if config.BaseURL == "" {
		t.Skip("set CAMERA_TALKBACK_MEDIAMTX_URL to run the real MediaMTX integration")
	}
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	coordinator := NewCoordinator()
	sink := NewMemorySpeaker(sampleRate * 10)
	cycles := 1
	if getenv("CAMERA_TALKBACK_CYCLES") != "" {
		cycles = 5
	}
	for cycle := 0; cycle < cycles; cycle++ {
		session, err := coordinator.Start(context.Background(), config, sink)
		if err != nil {
			t.Fatalf("cycle %d start: %v", cycle, err)
		}
		if _, err := coordinator.Start(context.Background(), config, NewMemorySpeaker(8000)); !errors.Is(err, ErrTalkbackActive) {
			t.Fatalf("cycle %d duplicate start error=%v", cycle, err)
		}
		before := session.Stats()
		if before.PublisherPackets < 20 || before.ReceiverPackets < 20 {
			t.Fatalf("cycle %d insufficient packets: %+v", cycle, before)
		}
		if before.MalformedPackets != 0 || before.SequenceLoss != 0 {
			t.Fatalf("cycle %d invalid/lost RTP: %+v", cycle, before)
		}
		if before.Speaker.Samples < 3200 || before.Speaker.RMS < 2500 || before.Speaker.ToneFrequency < 432 || before.Speaker.ToneFrequency > 448 {
			t.Fatalf("cycle %d speaker signal not verified: %+v", cycle, before.Speaker)
		}
		if cycle == 0 {
			if err := session.receiver.stop(context.Background()); err != nil {
				t.Fatalf("receiver interruption: %v", err)
			}
		} else if cycle == 1 {
			if err := session.publisher.stop(context.Background()); err != nil {
				t.Fatalf("publisher interruption: %v", err)
			}
		}
		if cycle < 2 {
			select {
			case failure, open := <-session.Done():
				if !open || failure == nil {
					t.Fatal("interrupted session did not report media failure")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("interrupted session was not detected within 3 seconds")
			}
		}
		if err := session.Stop(context.Background()); err != nil {
			t.Fatalf("cycle %d stop: %v", cycle, err)
		}
		stopped := session.Stats()
		time.Sleep(100 * time.Millisecond)
		after := session.Stats()
		if after.Speaker.Samples != stopped.Speaker.Samples {
			t.Fatalf("cycle %d samples advanced after stop", cycle)
		}
		probeCtx, cancel := context.WithTimeout(context.Background(), config.timeout())
		probeErr := TryReceiver(probeCtx, config)
		cancel()
		if probeErr == nil {
			t.Fatalf("cycle %d stale MediaMTX path remained readable after publisher cleanup", cycle)
		}
	}

	badPassword := config
	badPassword.Password = "invalid-lab-password"
	if err := TryPublisher(context.Background(), badPassword); !IsAuthorizationRejected(err) {
		t.Fatalf("invalid publisher credential response=%v, want HTTP 401/403", err)
	}
	wrongPath := config
	wrongPath.Path += "/wrong"
	if err := TryReceiver(context.Background(), wrongPath); !IsPathAccessRejected(err) {
		t.Fatalf("wrong-path read was not rejected: %v", err)
	}
}

func getenv(name string) string { return strings.TrimSpace(os.Getenv(name)) }
