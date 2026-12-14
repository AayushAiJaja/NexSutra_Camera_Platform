package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"isp_management_abstraction/internal/camera/connectivity"
	"isp_management_abstraction/internal/camera/deviceagent"
	"isp_management_abstraction/internal/camera/signaling"
)

func main() {
	if err := run(); err != nil {
		slog.Error("camera device agent stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	mode := strings.TrimSpace(os.Getenv("CAMERA_AGENT_MODE"))
	if mode == "" || mode == "legacy" {
		return runLegacy()
	}
	if mode != "unified" {
		return errors.New("CAMERA_AGENT_MODE must be legacy or unified")
	}
	return runUnified()
}

// runUnified owns a single enrolled camera identity and its matching media
// signaling session. The default legacy mode below preserves the existing
// virtual-camera-lab integration until deployments opt into this agent path.
func runUnified() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cameraID := strings.TrimSpace(os.Getenv("CAMERA_ID"))
	if cameraID == "" {
		return errors.New("CAMERA_ID is required")
	}
	provision, err := provisionForCamera(cameraID, os.Getenv("CAMERA_DEVICE_PROVISION_JSON"))
	if err != nil {
		return err
	}
	if provision.ExpiresAt != "" {
		expiresAt, parseErr := time.Parse(time.RFC3339, provision.ExpiresAt)
		if parseErr != nil || !time.Now().Before(expiresAt) {
			return errors.New("camera enrollment credential is invalid or expired")
		}
	}

	environment := strings.TrimSpace(os.Getenv("APP_ENV"))
	deviceAllowInsecure, err := boolEnv("CAMERA_DEVICE_ALLOW_INSECURE", false)
	if err != nil {
		return err
	}
	signalingAllowInsecure, err := boolEnv("CAMERA_SIGNALING_ALLOW_INSECURE_DEVELOPMENT", false)
	if err != nil {
		return err
	}
	serverURL := strings.TrimSpace(os.Getenv("CAMERA_DEVICE_SERVER_URL"))
	if serverURL == "" {
		return errors.New("CAMERA_DEVICE_SERVER_URL is required")
	}
	signalingURL := strings.TrimSpace(os.Getenv("SIGNALING_URL"))
	if signalingURL == "" {
		return errors.New("SIGNALING_URL is required")
	}
	heartbeat, err := duration("CAMERA_DEVICE_HEARTBEAT_INTERVAL", 10*time.Second)
	if err != nil || heartbeat <= 0 {
		return errors.New("CAMERA_DEVICE_HEARTBEAT_INTERVAL must be a positive duration")
	}

	mediaAgent, err := cameralink.NewAgent(unifiedMediaAgentConfig(cameraID, signalingURL, environment, signalingAllowInsecure))
	if err != nil {
		return err
	}
	status := func() json.RawMessage { return mediaAgent.LocalStatus() }
	handler := func(commandCtx context.Context, commandCameraID, command, _ string) (json.RawMessage, error) {
		if commandCameraID != cameraID {
			return nil, errors.New("camera identity mismatch")
		}
		if command == cameraconnectivity.CommandGetCapabilities {
			return json.RawMessage(`{"device_management":true,"media":true,"ptz":false,"events":false,"imaging":false}`), nil
		}
		return mediaAgent.ExecuteLocalCommand(commandCtx, command)
	}
	deviceClient, err := cameraconnectivity.NewAgent(cameraconnectivity.AgentConfig{
		DeviceID: provision.DeviceID, CameraID: provision.CameraID, EnrollmentCredential: provision.Credential,
		ServerBaseURL: serverURL, Environment: environment, AllowInsecureDevelopment: deviceAllowInsecure,
		HeartbeatInterval: heartbeat,
	}, handler, status)
	if err != nil {
		return err
	}
	supervisor, err := deviceagent.NewSupervisor(deviceClient, mediaAgent)
	if err != nil {
		return err
	}
	slog.Info("unified camera agent starting", "camera_id", cameraID, "device_id", provision.DeviceID)
	err = supervisor.Run(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func unifiedMediaAgentConfig(cameraID, signalingURL, environment string, allowInsecure bool) cameralink.AgentConfig {
	return cameralink.AgentConfig{
		CameraID: cameraID, Token: os.Getenv("CAMERA_AUTH_TOKEN"), SignalingURL: signalingURL,
		Environment: environment, AllowInsecureDevelopment: allowInsecure,
		ICEURLs: splitURLs(os.Getenv("WEBRTC_ICE_SERVERS")), VideoSource: firstNonEmpty(os.Getenv("VIRTUAL_CAMERA_MEDIA_SOURCE"), "mock-sdk"),
		VideoCodec: os.Getenv("CAMERA_VIDEO_CODEC"), MockSDKProfile: os.Getenv("CAMERA_MOCK_SDK_PROFILE"),
		AudioSource: firstNonEmpty(os.Getenv("CAMERA_AUDIO_SOURCE"), "tone"), VideoFile: os.Getenv("VIRTUAL_CAMERA_VIDEO_FILE"),
		OutputWidth:  positiveInt(os.Getenv("VIRTUAL_CAMERA_OUTPUT_WIDTH"), 640),
		OutputHeight: positiveInt(os.Getenv("VIRTUAL_CAMERA_OUTPUT_HEIGHT"), 360),
		OutputFPS:    positiveInt(os.Getenv("VIRTUAL_CAMERA_OUTPUT_FPS"), 15),
	}
}

func runLegacy() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	provisions, err := cameraconnectivity.ParseProvisions(os.Getenv("CAMERA_DEVICE_PROVISIONING_JSON"))
	if err != nil {
		return err
	}
	if len(provisions) == 0 {
		slog.Info("camera device agent idle", "reason", "no development devices are provisioned")
		<-ctx.Done()
		return nil
	}
	allow, err := boolEnv("CAMERA_DEVICE_ALLOW_INSECURE", false)
	if err != nil {
		return err
	}
	serverURL := strings.TrimSpace(os.Getenv("CAMERA_DEVICE_SERVER_URL"))
	if serverURL == "" {
		return errors.New("CAMERA_DEVICE_SERVER_URL is required when devices are provisioned")
	}
	labURL := strings.TrimSpace(os.Getenv("VIRTUAL_CAMERA_LAB_AGENT_URL"))
	if labURL == "" {
		return errors.New("VIRTUAL_CAMERA_LAB_AGENT_URL is required when devices are provisioned")
	}
	lab, err := cameraconnectivity.NewLabClient(labURL, os.Getenv("CAMERA_CONTROL_TOKEN"), 6*time.Second)
	if err != nil {
		return err
	}
	heartbeat, err := duration("CAMERA_DEVICE_HEARTBEAT_INTERVAL", 10*time.Second)
	if err != nil || heartbeat <= 0 {
		return errors.New("CAMERA_DEVICE_HEARTBEAT_INTERVAL must be positive")
	}
	var wg sync.WaitGroup
	for _, provision := range provisions {
		if provision.Revoked {
			continue
		}
		if provision.ExpiresAt != "" {
			expiry, parseErr := time.Parse(time.RFC3339, provision.ExpiresAt)
			if parseErr != nil {
				return errors.New("camera enrollment credential expiry is invalid")
			}
			if !time.Now().Before(expiry) {
				continue
			}
		}
		p := provision
		handler := func(commandCtx context.Context, cameraID, command, requestID string) (json.RawMessage, error) {
			if command == cameraconnectivity.CommandGetCapabilities {
				return json.RawMessage(`{"device_management":true,"media":true,"ptz":false,"events":false,"imaging":false}`), nil
			}
			return lab.Command(commandCtx, cameraID, command, requestID)
		}
		status := func() json.RawMessage {
			raw, statusErr := lab.Status(ctx, p.CameraID)
			if statusErr != nil {
				return json.RawMessage(`{"simulator_state":"unavailable"}`)
			}
			return raw
		}
		client, clientErr := cameraconnectivity.NewAgent(cameraconnectivity.AgentConfig{DeviceID: p.DeviceID, CameraID: p.CameraID, EnrollmentCredential: p.Credential, ServerBaseURL: serverURL, Environment: os.Getenv("APP_ENV"), AllowInsecureDevelopment: allow, HeartbeatInterval: heartbeat}, handler, status)
		if clientErr != nil {
			return clientErr
		}
		wg.Add(1)
		go func() { defer wg.Done(); _ = client.Run(ctx) }()
	}
	<-ctx.Done()
	wg.Wait()
	return nil
}

func provisionForCamera(cameraID, raw string) (*cameraconnectivity.Provision, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("CAMERA_DEVICE_PROVISION_JSON must contain this process's device enrollment")
	}
	provisions, err := cameraconnectivity.ParseProvisions("[" + raw + "]")
	if err != nil {
		return nil, err
	}
	if len(provisions) != 1 || provisions[0].CameraID != cameraID || provisions[0].Revoked {
		return nil, errors.New("CAMERA_DEVICE_PROVISION_JSON must match CAMERA_ID and be active")
	}
	return &provisions[0], nil
}

func boolEnv(name string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, errors.New(name + " must be true or false")
	}
	return value, nil
}

func duration(name string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, err
	}
	return value, nil
}

func positiveInt(raw string, fallback int) int {
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return -1
	}
	return value
}

func splitURLs(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' })
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
