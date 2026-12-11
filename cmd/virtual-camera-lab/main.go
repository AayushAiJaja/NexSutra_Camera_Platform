package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"isp_management_abstraction/internal/camera/virtual-lab"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://127.0.0.1:8096/healthz")
		if err != nil {
			os.Exit(1)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("virtual camera lab stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	hooks := os.Getenv("VIRTUAL_CAMERA_TEST_HOOKS") == "true"
	cfg, err := virtualcameralab.LoadConfig(os.Getenv("VIRTUAL_CAMERA_LAB_CONFIG"), os.Getenv("VIRTUAL_CAMERA_MEDIA_ROOT"), os.Getenv("MEDIAMTX_RTSP_BASE_URL"), os.Getenv("MEDIAMTX_API_BASE_URL"), os.Getenv("CAMERA_CONTROL_TOKEN"), os.Getenv("APP_ENV"), hooks, os.Getenv("MEDIAMTX_API_USERNAME"), os.Getenv("MEDIAMTX_API_PASSWORD"), os.Getenv("MEDIAMTX_PUBLISHER_USERNAME"), os.Getenv("MEDIAMTX_PUBLISHER_PASSWORD"))
	if err != nil {
		return err
	}
	manager, err := virtualcameralab.NewManager(cfg)
	if err != nil {
		return err
	}
	server, err := virtualcameralab.NewServer(manager, cfg.ControlToken, cfg.TestHooks)
	if err != nil {
		return err
	}
	addr := os.Getenv("VIRTUAL_CAMERA_LAB_ADDR")
	if addr == "" {
		addr = ":8096"
	}
	httpServer := &http.Server{Addr: addr, Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		if e := httpServer.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			errCh <- e
		}
	}()
	slog.Info("virtual camera lab listening", "address", addr, "camera_count", len(cfg.Cameras), "test_hooks", cfg.TestHooks)
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		for _, camera := range manager.Configured() {
			_, _ = manager.Stop(camera.ID)
		}
		return httpServer.Shutdown(shutdown)
	}
}
