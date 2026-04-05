// Package memory provides in-memory and shared memory implementations for agents.
package memory

import (
	"strings"
	"sync"
	"time"

	openmultiagent "open-multi-agent"
)

// InMemoryStore is a synchronous key/value store that exposes the MemoryStore
// interface. All data lives in a plain map and is never persisted to disk.
// Safe for concurrent use.
type InMemoryStore struct {
	mu   sync.RWMutex
	data map[string]*openmultiagent.MemoryEntry
}

// NewInMemoryStore creates a new empty InMemoryStore.
func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{data: make(map[string]*openmultiagent.MemoryEntry)}
}

// Get returns the entry for key, or nil if not present.
func (s *InMemoryStore) Get(key string) (*openmultiagent.MemoryEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if e, ok := s.data[key]; ok {
		return e, nil
	}
	return nil, nil
}

// Set upserts key with value and optional metadata.
// If the key already exists its CreatedAt is preserved.
func (s *InMemoryStore) Set(key, value string, metadata map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	createdAt := time.Now()
	if existing, ok := s.data[key]; ok {
		createdAt = existing.CreatedAt
	}

	var meta map[string]any
	if metadata != nil {
		meta = make(map[string]any, len(metadata))
		for k, v := range metadata {
			meta[k] = v
		}
	}

	s.data[key] = &openmultiagent.MemoryEntry{
		Key:       key,
		Value:     value,
		Metadata:  meta,
		CreatedAt: createdAt,
	}
	return nil
}

// List returns a snapshot of all entries in insertion order.
func (s *InMemoryStore) List() ([]*openmultiagent.MemoryEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*openmultiagent.MemoryEntry, 0, len(s.data))
	for _, e := range s.data {
		result = append(result, e)
	}
	return result, nil
}

// Delete removes the entry for key. Deleting a non-existent key is a no-op.
func (s *InMemoryStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

// Clear removes all entries from the store.
func (s *InMemoryStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = make(map[string]*openmultiagent.MemoryEntry)
	return nil
}

// Search returns entries whose key or value contains query (case-insensitive).
func (s *InMemoryStore) Search(query string) ([]*openmultiagent.MemoryEntry, error) {
	if query == "" {
		return s.List()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	lower := strings.ToLower(query)
	var results []*openmultiagent.MemoryEntry
	for _, e := range s.data {
		if strings.Contains(strings.ToLower(e.Key), lower) ||
			strings.Contains(strings.ToLower(e.Value), lower) {
			results = append(results, e)
		}
	}
	return results, nil
}

// Size returns the number of entries currently held.
func (s *InMemoryStore) Size() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data)
}

// Has returns true if key exists in the store.
func (s *InMemoryStore) Has(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.data[key]
	return ok
}
