package virtualcameralab

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const maxConfigBytes = 1 << 20

type CameraConfig struct {
	ID           string `json:"camera_id"`
	DisplayName  string `json:"display_name"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	ProfileID    string `json:"profile_id"`
	ProfileName  string `json:"profile_name"`
	VideoFile    string `json:"video_file"`
	RTSPPath     string `json:"rtsp_path"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FPS          int    `json:"fps"`
}

type Config struct {
	Cameras                   []CameraConfig
	MediaRoot                 string
	RTSPBaseURL               string
	MediaMTXAPI               string
	MediaMTXAPIUsername       string
	MediaMTXAPIPassword       string
	MediaMTXPublisherUsername string
	MediaMTXPublisherPassword string
	ControlToken              string
	Environment               string
	TestHooks                 bool
}

func LoadConfig(path, mediaRoot, rtspBase, mediaAPI, token, environment string, testHooks bool, credentials ...string) (Config, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(mediaRoot) == "" || strings.TrimSpace(token) == "" {
		return Config{}, errors.New("camera lab config, media root, and control token are required")
	}
	if testHooks && environment != "development" {
		return Config{}, errors.New("virtual camera test hooks are allowed only in development")
	}
	if err := validBaseURL(rtspBase, "rtsp"); err != nil {
		return Config{}, errors.New("RTSP base URL must be a valid rtsp:// URL")
	}
	if err := validBaseURL(mediaAPI, "http", "https"); err != nil {
		return Config{}, errors.New("MediaMTX API URL must be a valid HTTP(S) URL")
	}
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open virtual camera lab configuration: %w", err)
	}
	defer file.Close()
	if info, statErr := file.Stat(); statErr != nil || info.Size() > maxConfigBytes {
		return Config{}, errors.New("virtual camera lab configuration exceeds the size limit")
	}
	var cameras []CameraConfig
	decoder := json.NewDecoder(io.LimitReader(file, maxConfigBytes+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cameras); err != nil {
		return Config{}, errors.New("virtual camera lab configuration must be a JSON array")
	}
	var extra any
	if decodeErr := decoder.Decode(&extra); decodeErr != io.EOF {
		return Config{}, errors.New("virtual camera lab configuration must contain one JSON value")
	}
	if len(cameras) == 0 {
		return Config{}, errors.New("virtual camera lab configuration must not be empty")
	}
	if len(cameras) < 3 || len(cameras) > 32 {
		return Config{}, errors.New("virtual camera lab must configure between 3 and 32 cameras")
	}
	root, err := filepath.Abs(mediaRoot)
	if err != nil {
		return Config{}, errors.New("virtual camera media root is invalid")
	}
	seenIDs, seenPaths := map[string]bool{}, map[string]bool{}
	for i := range cameras {
		c := &cameras[i]
		c.ID = strings.TrimSpace(c.ID)
		c.DisplayName = strings.TrimSpace(c.DisplayName)
		c.Manufacturer = strings.TrimSpace(c.Manufacturer)
		c.Model = strings.TrimSpace(c.Model)
		c.ProfileID = strings.TrimSpace(c.ProfileID)
		c.ProfileName = strings.TrimSpace(c.ProfileName)
		c.VideoFile = strings.TrimSpace(c.VideoFile)
		c.RTSPPath = strings.TrimSpace(c.RTSPPath)
		if !safeID(c.ID) || c.DisplayName == "" || c.Manufacturer == "" || c.Model == "" || !safeID(c.ProfileID) || c.ProfileName == "" {
			return Config{}, fmt.Errorf("camera %d requires safe identity, display name, manufacturer, model, and profile fields", i)
		}
		if seenIDs[c.ID] || seenPaths[c.RTSPPath] || !safeID(c.RTSPPath) {
			return Config{}, errors.New("camera IDs and RTSP paths must be safe and unique")
		}
		seenIDs[c.ID], seenPaths[c.RTSPPath] = true, true
		if c.Width == 0 {
			c.Width = 640
		}
		if c.Height == 0 {
			c.Height = 360
		}
		if c.FPS == 0 {
			c.FPS = 15
		}
		if c.Width < 160 || c.Width > 1920 || c.Height < 120 || c.Height > 1080 || c.FPS < 1 || c.FPS > 30 {
			return Config{}, fmt.Errorf("camera %s has unsupported output dimensions or frame rate", c.ID)
		}
		if c.VideoFile == "" || filepath.IsAbs(c.VideoFile) || filepath.Clean(c.VideoFile) != c.VideoFile || strings.HasPrefix(c.VideoFile, "..") {
			return Config{}, fmt.Errorf("camera %s video_file must be a relative path inside the configured media directory", c.ID)
		}
		candidate := filepath.Join(root, c.VideoFile)
		resolved, resolveErr := filepath.EvalSymlinks(candidate)
		if resolveErr != nil {
			return Config{}, fmt.Errorf("camera %s video file is unavailable", c.ID)
		}
		resolved, _ = filepath.Abs(resolved)
		rel, relErr := filepath.Rel(root, resolved)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return Config{}, fmt.Errorf("camera %s video file resolves outside the configured media directory", c.ID)
		}
		info, statErr := os.Stat(resolved)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Mode().Perm()&0444 == 0 {
			return Config{}, fmt.Errorf("camera %s video file must be a non-empty regular file", c.ID)
		}
		f, openErr := os.Open(resolved)
		if openErr != nil {
			return Config{}, fmt.Errorf("camera %s video file is unreadable", c.ID)
		}
		_ = f.Close()
	}
	if len(credentials) != 4 {
		credentials = []string{"", "", "", ""}
	}
	return Config{Cameras: cameras, MediaRoot: root, RTSPBaseURL: strings.TrimRight(rtspBase, "/"), MediaMTXAPI: strings.TrimRight(mediaAPI, "/"), MediaMTXAPIUsername: credentials[0], MediaMTXAPIPassword: credentials[1], MediaMTXPublisherUsername: credentials[2], MediaMTXPublisherPassword: credentials[3], ControlToken: token, Environment: environment, TestHooks: testHooks}, nil
}

func validBaseURL(raw string, schemes ...string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid URL")
	}
	for _, scheme := range schemes {
		if u.Scheme == scheme {
			return nil
		}
	}
	return errors.New("unsupported URL scheme")
}

func safeID(value string) bool {
	if value == "" || len(value) > 96 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return value != "." && value != ".."
}
