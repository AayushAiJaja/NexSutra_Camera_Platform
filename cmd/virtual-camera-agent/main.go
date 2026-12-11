package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"isp_management_abstraction/internal/camera/signaling"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		id := url.PathEscape(os.Getenv("CAMERA_ID"))
		token := os.Getenv("CAMERA_CONTROL_TOKEN")
		if id == "" || token == "" {
			os.Exit(1)
		}
		req, _ := http.NewRequest(http.MethodGet, "http://camera-webrtc-server:8095/v1/cameras/"+id+"/status", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		client := &http.Client{Timeout: 2 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			os.Exit(1)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		var status struct {
			State string `json:"state"`
		}
		if json.NewDecoder(resp.Body).Decode(&status) != nil || status.State != "online" {
			os.Exit(1)
		}
		return
	}
	urls := strings.FieldsFunc(os.Getenv("WEBRTC_ICE_SERVERS"), func(r rune) bool { return r == ',' || r == ';' })
	interval := time.Duration(cameralink.ParsePositiveSeconds(os.Getenv("CAMERA_RECONNECT_INTERVAL"), 3)) * time.Second
	source := os.Getenv("VIRTUAL_CAMERA_MEDIA_SOURCE")
	if source == "" {
		source = os.Getenv("CAMERA_VIDEO_SOURCE")
	}
	agent, err := cameralink.NewAgent(cameralink.AgentConfig{CameraID: os.Getenv("CAMERA_ID"), Token: os.Getenv("CAMERA_AUTH_TOKEN"), SignalingURL: os.Getenv("SIGNALING_URL"), ICEURLs: urls, ReconnectInterval: interval, VideoSource: source, AudioSource: os.Getenv("CAMERA_AUDIO_SOURCE"), VideoFile: os.Getenv("VIRTUAL_CAMERA_VIDEO_FILE"), OutputWidth: cameralink.ParsePositiveSeconds(os.Getenv("VIRTUAL_CAMERA_OUTPUT_WIDTH"), 640), OutputHeight: cameralink.ParsePositiveSeconds(os.Getenv("VIRTUAL_CAMERA_OUTPUT_HEIGHT"), 360), OutputFPS: cameralink.ParsePositiveSeconds(os.Getenv("VIRTUAL_CAMERA_OUTPUT_FPS"), 15)})
	if err != nil {
		slog.Error("virtual camera configuration failed", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sourceLabel := source
	if sourceLabel == "" || sourceLabel == "test" {
		sourceLabel = "synthetic"
	}
	slog.Info("virtual camera agent starting", "camera_id", os.Getenv("CAMERA_ID"), "media_source", sourceLabel, "output_width", cameralink.ParsePositiveSeconds(os.Getenv("VIRTUAL_CAMERA_OUTPUT_WIDTH"), 640), "output_height", cameralink.ParsePositiveSeconds(os.Getenv("VIRTUAL_CAMERA_OUTPUT_HEIGHT"), 360), "output_fps", cameralink.ParsePositiveSeconds(os.Getenv("VIRTUAL_CAMERA_OUTPUT_FPS"), 15))
	_ = agent.Run(ctx)
}
