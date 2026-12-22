// Package cache defines the caching port for sealed Merkle snapshots and
// provides in-memory and no-op implementations.
//
// Snapshots are immutable, so a cached copy can never be stale. Production
// deployments back this port with Redis; the in-memory store mirrors the same
// contract for tests and local runs.
package cache

import (
	"sync"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// Cache stores sealed snapshots by chat and index. It is an optimisation only:
// a miss, including one caused by an unreachable backend, is never an error.
type Cache interface {
	SetSnapshot(snap models.MerkleSnapshot)
	Snapshot(chatID string, index uint64) (models.MerkleSnapshot, bool)
}

// Noop is a Cache that stores nothing. It is the default when no cache is wired.
type Noop struct{}

func (Noop) SetSnapshot(models.MerkleSnapshot) {}

func (Noop) Snapshot(string, uint64) (models.MerkleSnapshot, bool) {
	return models.MerkleSnapshot{}, false
}

type snapshotKey struct {
	chatID string
	index  uint64
}

// InMemory is a concurrency-safe in-memory Cache.
type InMemory struct {
	mu        sync.RWMutex
	snapshots map[snapshotKey]models.MerkleSnapshot
}

// NewInMemory returns an empty in-memory cache.
func NewInMemory() *InMemory {
	return &InMemory{snapshots: make(map[snapshotKey]models.MerkleSnapshot)}
}

func (c *InMemory) SetSnapshot(snap models.MerkleSnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snapshots[snapshotKey{snap.ChatID, snap.SnapshotIndex}] = snap
}

func (c *InMemory) Snapshot(chatID string, index uint64) (models.MerkleSnapshot, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snap, ok := c.snapshots[snapshotKey{chatID, index}]
	return snap, ok
}
