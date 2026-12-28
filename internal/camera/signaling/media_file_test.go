package cameralink

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateMediaFileConfinesReadableRegularFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "video with spaces.mov")
	if err := os.WriteFile(inside, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := validateMediaFile(root, inside)
	if err != nil || got != inside {
		t.Fatalf("valid file: got %q, err %v", got, err)
	}

	outside := filepath.Join(t.TempDir(), "outside.mov")
	if err := os.WriteFile(outside, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := validateMediaFile(root, outside); err == nil {
		t.Fatal("accepted file outside approved directory")
	}
	if _, err := validateMediaFile(root, filepath.Join(root, "missing.mov")); err == nil {
		t.Fatal("accepted missing file")
	}
	if _, err := validateMediaFile(root, root); err == nil {
		t.Fatal("accepted directory as media")
	}
	if _, err := validateMediaFile(root, "relative.mov"); err == nil {
		t.Fatal("accepted relative path")
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.mov")); err != nil {
		t.Fatal(err)
	}
	if _, err := validateMediaFile(root, filepath.Join(root, "escape.mov")); err == nil {
		t.Fatal("accepted symlink escaping approved directory")
	}
}

func TestNewAgentMediaSourceConfiguration(t *testing.T) {
	base := AgentConfig{CameraID: "TM-CAM-TEST", Token: "token", SignalingURL: "ws://localhost/session", Environment: "development", AllowInsecureDevelopment: true}
	agent, err := NewAgent(base)
	if err != nil {
		t.Fatal(err)
	}
	if agent.config.VideoSource != "synthetic" {
		t.Fatalf("default source=%q", agent.config.VideoSource)
	}

	legacy := base
	legacy.VideoSource = "test"
	if _, err = NewAgent(legacy); err != nil {
		t.Fatalf("legacy synthetic source: %v", err)
	}

	file := base
	file.VideoSource = "file"
	if _, err = NewAgent(file); err == nil {
		t.Fatal("file mode without file path was accepted")
	}
	file.VideoFile = "/sim_videos/not-present.mov"
	if _, err = NewAgent(file); err != nil {
		t.Fatalf("file path is validated when starting, not agent construction: %v", err)
	}

	bad := base
	bad.VideoSource = "network"
	if _, err = NewAgent(bad); err == nil {
		t.Fatal("unsupported source was accepted")
	}
}

func TestH264IsExplicitSyntheticOnlyOptIn(t *testing.T) {
	base := AgentConfig{CameraID: "TM-CAM-H264-TEST", Token: "token", SignalingURL: "ws://localhost/session", Environment: "development", AllowInsecureDevelopment: true}
	defaultAgent, err := NewAgent(base)
	if err != nil {
		t.Fatal(err)
	}
	if defaultAgent.videoFormat.Codec != videoCodecVP8 {
		t.Fatalf("default codec = %q, want VP8", defaultAgent.videoFormat.Codec)
	}

	h264 := base
	h264.VideoCodec = "h264"
	h264Agent, err := NewAgent(h264)
	if err != nil {
		t.Fatal("construct opt-in H.264 agent:", err)
	}
	if h264Agent.videoFormat.Codec != videoCodecH264 || h264Agent.videoFormat.SDPFmtpLine != h264SDPFmtpLine {
		t.Fatalf("H.264 format = %#v", h264Agent.videoFormat)
	}
	production := h264
	production.Environment = "production"
	production.AllowInsecureDevelopment = false
	production.SignalingURL = "wss://camera.example/session"
	if _, err = NewAgent(production); err == nil {
		t.Fatal("experimental H.264 was accepted outside development")
	}

	file := h264
	file.VideoSource = "file"
	file.VideoFile = "/tmp/unused.mp4"
	if _, err = NewAgent(file); err == nil {
		t.Fatal("H.264 file mode unexpectedly accepted")
	}
	bad := base
	bad.VideoCodec = "h265"
	if _, err = NewAgent(bad); err == nil {
		t.Fatal("unknown codec unexpectedly accepted")
	}
}

func TestOptimizedAssetDetection(t *testing.T) {
	if !hasNormalizedVideo([]string{"vp8", "640", "360", "15/1"}, 640, 360, 15) {
		t.Fatal("normalized VP8 asset was not selected for stream copy")
	}
	if hasNormalizedVideo([]string{"hevc", "1920", "1080", "30/1"}, 640, 360, 15) {
		t.Fatal("source MOV was incorrectly selected for stream copy")
	}
	if !hasNormalizedAudio([]string{"pcm_mulaw", "8000", "1"}) {
		t.Fatal("normalized PCMU asset was not selected for stream copy")
	}
	if hasNormalizedAudio([]string{"aac", "44100", "2"}) {
		t.Fatal("AAC source was incorrectly selected for stream copy")
	}
	if !rateMatches("30000/2000", 15) || rateMatches("24/1", 15) {
		t.Fatal("frame-rate matching is incorrect")
	}
}
