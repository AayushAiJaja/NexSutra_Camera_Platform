package main

import (
	"context"
	"encoding/json"
	"errors"

	"isp_management_abstraction/internal/camera/api"
	cameras "isp_management_abstraction/internal/camera/catalog"
	cameraconnectivity "isp_management_abstraction/internal/camera/connectivity"
	"isp_management_abstraction/internal/domain"
)

// buildCameraControlRouter binds configured camera IDs to their control source.
// Explicit device provisions select the authenticated WSS device connection;
// development lab routes are available only in development. The existing
// signaling control remains the fallback for cameras without a more specific
// route, preserving the existing virtual-camera control path.
func buildCameraControlRouter(environment string, fallback, virtualLab cameraapi.ControlService, virtualLabIDs []string, device cameraapi.ControlService, provisions []cameraconnectivity.Provision) (cameraapi.ControlService, error) {
	routes := make(map[string]cameras.ControlService, len(virtualLabIDs)+len(provisions))
	if environment == "development" && virtualLab != nil {
		for _, cameraID := range virtualLabIDs {
			if cameraID == "" {
				return nil, errors.New("virtual camera lab control route requires a camera ID")
			}
			routes[cameraID] = virtualLab
		}
	}
	if len(provisions) > 0 && device == nil {
		return nil, errors.New("device command provisions require an authenticated device control service")
	}
	for _, provision := range provisions {
		if domain.CameraID(provision.CameraID).Validate() != nil {
			return nil, errors.New("device command provision requires a canonical camera ID")
		}
		// Device provisioning is the explicit source assignment for this camera.
		// It intentionally takes precedence over a development lab route with the
		// same ID; an offline WSS device must fail unavailable, never fall through.
		routes[provision.CameraID] = device
	}
	if fallback == nil && len(routes) == 0 {
		return nil, nil
	}
	router, err := cameras.NewControlRouter(fallback, routes)
	if err != nil {
		return nil, err
	}
	return router, nil
}

type controlRouteStub string

func (s controlRouteStub) Status(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"route":"` + string(s) + `"}`), nil
}

func (s controlRouteStub) Command(context.Context, string, string, string) (json.RawMessage, error) {
	return json.RawMessage(`{"route":"` + string(s) + `"}`), nil
}
