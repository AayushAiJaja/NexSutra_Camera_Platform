package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	connectivity "isp_management_abstraction/internal/camera/connectivity"
)

func TestBuildCameraControlRouterSelectsConfiguredSources(t *testing.T) {
	virtualLab := controlRouteStub("virtual-lab")
	device := controlRouteStub("device-wss")
	fallback := controlRouteStub("signaling-fallback")
	provisions := []connectivity.Provision{{CameraID: "TM-CAM-CTRL-01"}}

	t.Run("device provision takes precedence over development lab route", func(t *testing.T) {
		router, err := buildCameraControlRouter("development", fallback, virtualLab, []string{"TM-CAM-CTRL-01"}, device, provisions)
		if err != nil {
			t.Fatal(err)
		}
		assertRoute(t, router, "TM-CAM-CTRL-01", "device-wss")
	})

	t.Run("secure mode routes provisioned devices and preserves fallback", func(t *testing.T) {
		router, err := buildCameraControlRouter("production", fallback, virtualLab, []string{"TM-CAM-CTRL-02"}, device, provisions)
		if err != nil {
			t.Fatal(err)
		}
		assertRoute(t, router, "TM-CAM-CTRL-01", "device-wss")
		assertRoute(t, router, "TM-CAM-CTRL-02", "signaling-fallback")
	})

	t.Run("lab routes are isolated to development", func(t *testing.T) {
		router, err := buildCameraControlRouter("production", nil, virtualLab, []string{"TM-CAM-CTRL-02"}, device, provisions)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := router.Command(context.Background(), "TM-CAM-CTRL-02", "ping", "corr"); err == nil || err.Error() != "camera control service unavailable" {
			t.Fatalf("secure mode exposed a development lab route: err=%v", err)
		}
	})

	t.Run("device cannot silently fall back when offline", func(t *testing.T) {
		router, err := buildCameraControlRouter("production", fallback, nil, nil, controlRouteErrorStub{err: errors.New("device offline")}, provisions)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := router.Command(context.Background(), "TM-CAM-CTRL-01", "ping", "corr"); err == nil || err.Error() != "device offline" {
			t.Fatalf("device route did not preserve offline failure: err=%v", err)
		}
	})

	t.Run("independent camera routes remain separate", func(t *testing.T) {
		router, err := buildCameraControlRouter("production", fallback, nil, nil, device, []connectivity.Provision{{CameraID: "TM-CAM-CTRL-01"}, {CameraID: "TM-CAM-CTRL-02"}})
		if err != nil {
			t.Fatal(err)
		}
		assertRoute(t, router, "TM-CAM-CTRL-01", "device-wss")
		assertRoute(t, router, "TM-CAM-CTRL-02", "device-wss")
	})
}

type controlRouteErrorStub struct{ err error }

func (s controlRouteErrorStub) Status(context.Context, string) (json.RawMessage, error) {
	return nil, s.err
}
func (s controlRouteErrorStub) Command(context.Context, string, string, string) (json.RawMessage, error) {
	return nil, s.err
}

func assertRoute(t *testing.T, router interface {
	Command(context.Context, string, string, string) (json.RawMessage, error)
}, cameraID, want string) {
	t.Helper()
	got, err := router.Command(context.Background(), cameraID, "ping", "corr")
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Route string `json:"route"`
	}
	if err := json.Unmarshal(got, &result); err != nil {
		t.Fatal(err)
	}
	if result.Route != want {
		t.Fatalf("camera %s routed to %q, want %q", cameraID, result.Route, want)
	}
}
