package main

import (
	"strings"
	"testing"

	cameralink "isp_management_abstraction/internal/camera/signaling"
)

func TestUnifiedMediaAgentPropagatesCodecConfiguration(t *testing.T) {
	t.Setenv("CAMERA_AUTH_TOKEN", "synthetic-signaling-token")
	t.Setenv("SIGNALING_URL", "wss://signaling.test/session")
	t.Setenv("VIRTUAL_CAMERA_MEDIA_SOURCE", "synthetic")
	t.Setenv("CAMERA_MOCK_SDK_PROFILE", "generic-linux")
	t.Setenv("CAMERA_VIDEO_CODEC", "")

	newAgent := func(environment string) (*cameralink.Agent, error) {
		config := unifiedMediaAgentConfig("camera-a", "wss://signaling.test/session", environment, false)
		return cameralink.NewAgent(config)
	}
	defaultConfig := unifiedMediaAgentConfig("camera-a", "wss://signaling.test/session", "development", false)
	if defaultConfig.VideoCodec != "" {
		t.Fatalf("unset unified codec = %q, want empty to preserve NewAgent VP8 default", defaultConfig.VideoCodec)
	}
	if _, err := newAgent("development"); err != nil {
		t.Fatalf("unset codec should retain the VP8 synthetic default: %v", err)
	}

	t.Setenv("CAMERA_VIDEO_CODEC", "vp8")
	if got := unifiedMediaAgentConfig("camera-a", "wss://signaling.test/session", "development", false).VideoCodec; got != "vp8" {
		t.Fatalf("explicit unified codec = %q, want vp8", got)
	}
	if _, err := newAgent("development"); err != nil {
		t.Fatalf("explicit VP8 should be accepted: %v", err)
	}

	t.Setenv("CAMERA_VIDEO_CODEC", "h264")
	if got := unifiedMediaAgentConfig("camera-a", "wss://signaling.test/session", "development", false).VideoCodec; got != "h264" {
		t.Fatalf("explicit unified codec = %q, want h264", got)
	}
	if _, err := newAgent("development"); err != nil {
		t.Fatalf("development H.264 synthetic opt-in should be accepted: %v", err)
	}

	if _, err := newAgent("production"); err == nil || !strings.Contains(err.Error(), "only in development") {
		t.Fatalf("production H.264 should remain forbidden, got %v", err)
	}

	t.Setenv("CAMERA_VIDEO_CODEC", "h265")
	if _, err := newAgent("development"); err == nil || !strings.Contains(err.Error(), "must be vp8 or h264") {
		t.Fatalf("unsupported codec should retain existing validation, got %v", err)
	}

	t.Setenv("CAMERA_VIDEO_CODEC", "h264")
	t.Setenv("VIRTUAL_CAMERA_MEDIA_SOURCE", "file")
	t.Setenv("VIRTUAL_CAMERA_VIDEO_FILE", "/tmp/synthetic.mp4")
	if _, err := newAgent("development"); err == nil || !strings.Contains(err.Error(), "only by the synthetic experiment source") {
		t.Fatalf("H.264 file source should remain forbidden, got %v", err)
	}

	t.Setenv("VIRTUAL_CAMERA_MEDIA_SOURCE", "mock-sdk")
	if _, err := newAgent("development"); err != nil {
		t.Fatalf("explicit development H.264 mock SDK opt-in should be accepted: %v", err)
	}
	t.Setenv("CAMERA_VIDEO_CODEC", "vp8")
	if _, err := newAgent("development"); err == nil || !strings.Contains(err.Error(), "mock SDK source requires") {
		t.Fatalf("mock SDK should continue to require explicit H.264, got %v", err)
	}
}

func TestProvisionForCameraRequiresOneMatchingActiveDevice(t *testing.T) {
	valid := `{"device_id":"device-a","camera_id":"camera-a","enrollment_credential":"a-long-generated-device-secret-0001","allowed_commands":["ping"]}`
	provision, err := provisionForCamera("camera-a", valid)
	if err != nil {
		t.Fatal(err)
	}
	if provision.DeviceID != "device-a" || provision.CameraID != "camera-a" {
		t.Fatalf("unexpected provision mapping: device=%q camera=%q", provision.DeviceID, provision.CameraID)
	}
	invalid := []string{
		"",
		`{"device_id":"device-a","camera_id":"camera-b","enrollment_credential":"a-long-generated-device-secret-0001","allowed_commands":["ping"]}`,
		`{"device_id":"device-a","camera_id":"camera-a","enrollment_credential":"a-long-generated-device-secret-0001","allowed_commands":["ping"],"revoked":true}`,
		`{"device_id":"device-a","camera_id":"camera-a","enrollment_credential":"replace_with_random_credential_camera_0005","allowed_commands":["ping"]}`,
	}
	for index, raw := range invalid {
		if _, err := provisionForCamera("camera-a", raw); err == nil {
			t.Fatalf("invalid process provision %d was accepted", index)
		}
	}
}
