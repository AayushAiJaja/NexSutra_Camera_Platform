package gateway

import (
	"context"
	"errors"
	"sync"
)

// ErrSnapshotExists is returned when attempting to overwrite an immutable staging/final key.
var ErrSnapshotExists = errors.New("snapshot object already exists")

// EventSnapshotStore abstracts immutable staging and final JPEG object storage.
// Objects written to staging keys are strictly invisible to subscribers and inference
// workers until the database state transitions to AVAILABLE (TX2).
type EventSnapshotStore interface {
	PutImmutable(ctx context.Context, key string, data []byte) error
	CopyImmutable(ctx context.Context, srcKey, dstKey string) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// MemorySnapshotStore is a thread-safe in-memory EventSnapshotStore for tests and dev.
type MemorySnapshotStore struct {
	mu      sync.RWMutex
	objects map[string][]byte
}

func NewMemorySnapshotStore() *MemorySnapshotStore {
	return &MemorySnapshotStore{objects: make(map[string][]byte)}
}

var _ EventSnapshotStore = (*MemorySnapshotStore)(nil)

func (s *MemorySnapshotStore) PutImmutable(_ context.Context, key string, data []byte) error {
	if !validObjectKey(key) {
		return errors.New("invalid snapshot object key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.objects[key]; exists {
		return ErrSnapshotExists
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	s.objects[key] = cp
	return nil
}

func (s *MemorySnapshotStore) CopyImmutable(_ context.Context, srcKey, dstKey string) error {
	if !validObjectKey(srcKey) || !validObjectKey(dstKey) {
		return errors.New("invalid snapshot object key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.objects[srcKey]
	if !ok {
		return ErrNotFound
	}
	if _, exists := s.objects[dstKey]; exists {
		// Idempotent copy-then-delete retry support (Step 3).
		return nil
	}
	cp := make([]byte, len(src))
	copy(cp, src)
	s.objects[dstKey] = cp
	return nil
}

func (s *MemorySnapshotStore) Get(_ context.Context, key string) ([]byte, error) {
	if !validObjectKey(key) {
		return nil, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, ok := s.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return cp, nil
}

func (s *MemorySnapshotStore) Delete(_ context.Context, key string) error {
	if !validObjectKey(key) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}

// Count returns the number of stored objects (test inspection helper).
func (s *MemorySnapshotStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.objects)
}
