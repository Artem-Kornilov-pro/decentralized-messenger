// Package storage defines the persistence port for log entries and Merkle
// snapshots and provides an in-memory implementation for tests and local runs.
//
// Production deployments back this port with ScyllaDB configured for immutable
// critical data; the in-memory store mirrors the same contract.
package storage

import (
	"errors"
	"sync"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// ErrNotFound is returned when a requested entry or snapshot does not exist.
var ErrNotFound = errors.New("storage: not found")

// ErrSequenceConflict is returned when an appended entry does not directly
// follow the current tip, e.g. because another node appended first.
var ErrSequenceConflict = errors.New("storage: sequence does not follow the log tip")

// Tip identifies the last entry of a chat's log without its content.
type Tip struct {
	Sequence  uint64
	EntryHash string
}

// Storage is the append-only persistence port for a node.
type Storage interface {
	// AppendEntry persists a new log entry. It returns ErrSequenceConflict if
	// the entry's sequence is already taken or would leave a gap.
	AppendEntry(chatID string, entry models.LogEntry) error
	// HasMessage reports whether the chat already contains a message ID.
	HasMessage(chatID, messageID string) (bool, error)
	// Tip returns the position of the chat's last entry, or ErrNotFound if the
	// chat is empty.
	Tip(chatID string) (Tip, error)
	// Entry returns a single entry by sequence, or ErrNotFound.
	Entry(chatID string, sequence uint64) (models.LogEntry, error)
	// ScanEntries calls visit for each entry with sequence >= from, in order,
	// until visit returns false or the log ends. Entries are loaded lazily, so
	// a long history with large attachments is never held in memory at once.
	ScanEntries(chatID string, from uint64, visit func(models.LogEntry) bool) error
	// EntryHashes returns the hashes of entries from..to inclusive, in order.
	EntryHashes(chatID string, from, to uint64) ([]string, error)
	// SaveSnapshot persists a Merkle snapshot. Saving an index that already
	// exists is a no-op: snapshots are immutable.
	SaveSnapshot(snap models.MerkleSnapshot) error
	// LatestSnapshot returns the most recent snapshot, or ErrNotFound.
	LatestSnapshot(chatID string) (models.MerkleSnapshot, error)
	// SnapshotAt returns the snapshot with the given index, or ErrNotFound.
	SnapshotAt(chatID string, index uint64) (models.MerkleSnapshot, error)
	// Close releases the underlying resources.
	Close()
}

// InMemoryStorage is a concurrency-safe in-memory Storage implementation.
type InMemoryStorage struct {
	mu         sync.RWMutex
	entries    map[string][]models.LogEntry
	messageIDs map[string]map[string]struct{}
	snapshots  map[string][]models.MerkleSnapshot
}

// compile-time assertion that InMemoryStorage satisfies the Storage port.
var _ Storage = (*InMemoryStorage)(nil)

// NewInMemoryStorage returns an empty in-memory store.
func NewInMemoryStorage() *InMemoryStorage {
	return &InMemoryStorage{
		entries:    make(map[string][]models.LogEntry),
		messageIDs: make(map[string]map[string]struct{}),
		snapshots:  make(map[string][]models.MerkleSnapshot),
	}
}

// Close is a no-op: the data lives and dies with the process.
func (s *InMemoryStorage) Close() {}

func (s *InMemoryStorage) AppendEntry(chatID string, entry models.LogEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing := s.entries[chatID]
	if uint64(len(existing)) != entry.Sequence {
		return ErrSequenceConflict
	}
	s.entries[chatID] = append(existing, entry)
	if s.messageIDs[chatID] == nil {
		s.messageIDs[chatID] = make(map[string]struct{})
	}
	s.messageIDs[chatID][entry.Message.MessageID] = struct{}{}
	return nil
}

func (s *InMemoryStorage) HasMessage(chatID, messageID string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.messageIDs[chatID][messageID]
	return ok, nil
}

// log returns the chat's entries. Entries are never modified once appended, so
// the returned slice is safe to read without holding the lock.
func (s *InMemoryStorage) log(chatID string) []models.LogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.entries[chatID]
}

func (s *InMemoryStorage) Tip(chatID string) (Tip, error) {
	entries := s.log(chatID)
	if len(entries) == 0 {
		return Tip{}, ErrNotFound
	}
	last := entries[len(entries)-1]
	return Tip{Sequence: last.Sequence, EntryHash: last.EntryHash}, nil
}

func (s *InMemoryStorage) Entry(chatID string, sequence uint64) (models.LogEntry, error) {
	entries := s.log(chatID)
	if sequence >= uint64(len(entries)) {
		return models.LogEntry{}, ErrNotFound
	}
	return entries[sequence], nil
}

func (s *InMemoryStorage) ScanEntries(chatID string, from uint64, visit func(models.LogEntry) bool) error {
	entries := s.log(chatID)
	if from >= uint64(len(entries)) {
		return nil
	}
	for _, e := range entries[from:] {
		if !visit(e) {
			return nil
		}
	}
	return nil
}

func (s *InMemoryStorage) EntryHashes(chatID string, from, to uint64) ([]string, error) {
	var hashes []string
	err := s.ScanEntries(chatID, from, func(e models.LogEntry) bool {
		if e.Sequence > to {
			return false
		}
		hashes = append(hashes, e.EntryHash)
		return true
	})
	return hashes, err
}

func (s *InMemoryStorage) SaveSnapshot(snap models.MerkleSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing := s.snapshots[snap.ChatID]
	switch next := uint64(len(existing)); {
	case snap.SnapshotIndex < next:
		return nil
	case snap.SnapshotIndex > next:
		return errors.New("storage: snapshot index leaves a gap")
	}
	s.snapshots[snap.ChatID] = append(existing, snap)
	return nil
}

func (s *InMemoryStorage) LatestSnapshot(chatID string) (models.MerkleSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snaps := s.snapshots[chatID]
	if len(snaps) == 0 {
		return models.MerkleSnapshot{}, ErrNotFound
	}
	return snaps[len(snaps)-1], nil
}

func (s *InMemoryStorage) SnapshotAt(chatID string, index uint64) (models.MerkleSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snaps := s.snapshots[chatID]
	if index >= uint64(len(snaps)) {
		return models.MerkleSnapshot{}, ErrNotFound
	}
	return snaps[index], nil
}
