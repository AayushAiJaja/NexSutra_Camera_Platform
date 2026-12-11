package cameras

import (
	"context"
	"encoding/json"
	"errors"
)

// ControlService is the transport-neutral camera runtime/command boundary.
type ControlService interface {
	Status(context.Context, string) (json.RawMessage, error)
	Command(context.Context, string, string, string) (json.RawMessage, error)
}

// ControlRouter keeps existing camera controls intact while routing explicitly
// configured camera IDs to independent lab control sources.
type ControlRouter struct {
	fallback ControlService
	routes   map[string]ControlService
}

func NewControlRouter(fallback ControlService, routes map[string]ControlService) (*ControlRouter, error) {
	if fallback == nil && len(routes) == 0 {
		return nil, errors.New("at least one camera control service is required")
	}
	out := make(map[string]ControlService, len(routes))
	for id, service := range routes {
		if id == "" || service == nil {
			return nil, errors.New("camera control routes require an ID and service")
		}
		out[id] = service
	}
	return &ControlRouter{fallback: fallback, routes: out}, nil
}
func (r *ControlRouter) service(id string) ControlService {
	if service := r.routes[id]; service != nil {
		return service
	}
	return r.fallback
}
func (r *ControlRouter) Status(ctx context.Context, id string) (json.RawMessage, error) {
	service := r.service(id)
	if service == nil {
		return nil, errors.New("camera control service unavailable")
	}
	return service.Status(ctx, id)
}
func (r *ControlRouter) Command(ctx context.Context, id, command, requestID string) (json.RawMessage, error) {
	service := r.service(id)
	if service == nil {
		return nil, errors.New("camera control service unavailable")
	}
	return service.Command(ctx, id, command, requestID)
}
