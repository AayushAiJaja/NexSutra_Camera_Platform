package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"isp_management_abstraction/internal/camera/signaling"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		resp, err := http.Get("http://127.0.0.1:8095/healthz")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		return
	}
	paths := map[string]string{}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("CAMERA_VIDEO_CODEC")), "h264") && os.Getenv("APP_ENV") != "development" {
		slog.Error("experimental H.264 is available only in development")
		os.Exit(1)
	}
	for _, entry := range strings.Split(os.Getenv("CAMERA_MEDIA_PATHS"), ",") {
		parts := strings.SplitN(strings.TrimSpace(entry), "=", 2)
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			paths[parts[0]] = parts[1]
		}
	}
	tokens := map[string]string{}
	if raw := strings.TrimSpace(os.Getenv("CAMERA_AUTH_TOKENS_JSON")); raw != "" {
		if json.Unmarshal([]byte(raw), &tokens) != nil {
			slog.Error("invalid camera token configuration")
			os.Exit(1)
		}
	} else if id, token := os.Getenv("CAMERA_ID"), os.Getenv("CAMERA_AUTH_TOKEN"); id != "" && token != "" {
		tokens[id] = token
	}
	server, err := cameralink.NewServerWithVideoCodec(tokens, os.Getenv("CAMERA_CONTROL_TOKEN"), os.Getenv("MEDIAMTX_WHIP_BASE_URL"), paths, os.Getenv("CAMERA_VIDEO_CODEC"), os.Getenv("APP_ENV"), os.Getenv("MEDIAMTX_PUBLISHER_USERNAME"), os.Getenv("MEDIAMTX_PUBLISHER_PASSWORD"))
	if err != nil {
		slog.Error("camera WebRTC configuration failed", "error", err)
		os.Exit(1)
	}
	addr := os.Getenv("CAMERA_WEBRTC_ADDR")
	if addr == "" {
		addr = ":8095"
	}
	httpServer := &http.Server{Addr: addr, Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); _ = httpServer.Close() }()
	slog.Info("camera WebRTC receiver listening", "address", addr, "camera_media_mappings", len(paths))
	if err = httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("camera WebRTC receiver stopped", "error", err)
		os.Exit(1)
	}
}
