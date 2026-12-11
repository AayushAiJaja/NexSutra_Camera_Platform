package adapters

import (
	"errors"
	"sync"

	"isp_management_abstraction/internal/domain"
)

type Registry struct {
	mu       sync.RWMutex
	bySource map[domain.SourceType]AdapterIdentity
}

func NewRegistry() *Registry { return &Registry{bySource: make(map[domain.SourceType]AdapterIdentity)} }

func (r *Registry) Register(sourceType domain.SourceType, adapter AdapterIdentity) error {
	if sourceType == "" || adapter == nil {
		return errors.New("source type and adapter are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.bySource[sourceType]; exists {
		return errors.New("adapter already registered for source type")
	}
	r.bySource[sourceType] = adapter
	return nil
}

func (r *Registry) Lookup(sourceType domain.SourceType) (AdapterIdentity, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	adapter, ok := r.bySource[sourceType]
	return adapter, ok
}
