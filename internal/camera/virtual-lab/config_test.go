package virtualcameralab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigValidatesThreeIndependentSourcesAndPathsWithSpaces(t *testing.T) {
	root := t.TempDir()
	cameras := []CameraConfig{}
	for i := 1; i <= 3; i++ {
		name := "clip " + string(rune('0'+i)) + ".mov"
		if err := os.WriteFile(filepath.Join(root, name), []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
		cameras = append(cameras, CameraConfig{ID: "TM-CAM-000" + string(rune('0'+4+i)), DisplayName: "Camera " + string(rune('0'+i)), Manufacturer: "Lab", Model: "Model", ProfileID: "profile_00" + string(rune('0'+i)), ProfileName: "main", VideoFile: name, RTSPPath: "path-00" + string(rune('0'+i))})
	}
	raw, err := json.Marshal(cameras)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cameras.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path, root, "rtsp://mediamtx:8554", "http://mediamtx:9997", "token", "development", false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Cameras) != 3 || cfg.Cameras[0].Width != 640 || cfg.Cameras[0].Height != 360 || cfg.Cameras[0].FPS != 15 {
		t.Fatalf("unexpected parsed configuration: %+v", cfg)
	}
}

func TestLoadConfigRejectsCredentialBearingRTSPBaseURL(t *testing.T) {
	for _, raw := range []string{
		"rtsp://synthetic-user:synthetic-password@mediamtx:8554",
		"rtsp://mediamtx:8554/camera?token=synthetic-password",
		"rtsp://mediamtx:8554/camera#synthetic-password",
	} {
		_, err := LoadConfig("unused-config.json", t.TempDir(), raw, "http://mediamtx:9997", "control-token", "development", false, "", "")
		if err == nil {
			t.Errorf("credential-bearing RTSP base URL was accepted: %q", raw)
		}
	}
}

func TestLoadConfigRejectsMissingAndEscapingFiles(t *testing.T) {
	root := t.TempDir()
	path := writeConfig(t, root, []string{"missing.mov", "ok.mov", "ok.mov"})
	if _, err := LoadConfig(path, root, "rtsp://mediamtx:8554", "http://mediamtx:9997", "token", "development", false, "", ""); err == nil {
		t.Fatal("missing source file accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "ok.mov"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.mov")
	if err := os.WriteFile(outside, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.mov")); err != nil {
		t.Fatal(err)
	}
	path = writeConfig(t, root, []string{"escape.mov", "ok.mov", "ok.mov"})
	if _, err := LoadConfig(path, root, "rtsp://mediamtx:8554", "http://mediamtx:9997", "token", "development", false, "", ""); err == nil {
		t.Fatal("source symlink escaping media root accepted")
	}
}

func TestLoadConfigRejectsDuplicateIDsPathsAndUnsafeHookMode(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"a.mov", "b.mov", "c.mov"} {
		_ = os.WriteFile(filepath.Join(root, n), []byte("video"), 0600)
	}
	path := writeConfig(t, root, []string{"a.mov", "b.mov", "c.mov"})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cameras []CameraConfig
	if json.Unmarshal(raw, &cameras) != nil {
		t.Fatal("decode fixture")
	}
	cameras[1].ID = cameras[0].ID
	raw, _ = json.Marshal(cameras)
	_ = os.WriteFile(path, raw, 0600)
	if _, err = LoadConfig(path, root, "rtsp://mediamtx:8554", "http://mediamtx:9997", "token", "development", false, "", ""); err == nil {
		t.Fatal("duplicate identity accepted")
	}
	path = writeConfig(t, root, []string{"a.mov", "b.mov", "c.mov"})
	if _, err = LoadConfig(path, root, "rtsp://mediamtx:8554", "http://mediamtx:9997", "token", "production", true, "", ""); err == nil {
		t.Fatal("test hooks accepted outside development")
	}
}

func writeConfig(t *testing.T, root string, files []string) string {
	t.Helper()
	items := make([]CameraConfig, 3)
	for i := range items {
		num := string(rune('0' + i + 1))
		items[i] = CameraConfig{ID: "TM-CAM-000" + string(rune('0'+i+5)), DisplayName: "Camera " + num, Manufacturer: "Lab", Model: "Model", ProfileID: "profile_00" + num, ProfileName: "main", VideoFile: files[i], RTSPPath: "camera-00" + num}
	}
	raw, _ := json.Marshal(items)
	path := filepath.Join(t.TempDir(), "camera-config.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSafeIDsRejectSeparators(t *testing.T) {
	for _, value := range []string{"", "../x", "a/b", "bad name"} {
		if safeID(value) {
			t.Errorf("unsafe path accepted: %s", strings.ReplaceAll(value, "\n", ""))
		}
	}
}
