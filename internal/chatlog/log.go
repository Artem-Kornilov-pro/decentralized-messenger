// Package chatlog implements the append-only message log: it chains entries by
// hash, verifies Ed25519 signatures, and emits Merkle snapshots every
// models.SnapshotInterval messages.
package chatlog

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/broker"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/cache"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/merkle"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

// ErrInvalidSignature is returned when a message fails Ed25519 verification.
var ErrInvalidSignature = errors.New("chatlog: invalid message signature")

// ErrUnsupportedVersion is returned when a message carries a schema version this
// node does not understand, so it cannot validate the canonical signing format.
var ErrUnsupportedVersion = errors.New("chatlog: unsupported message schema version")

// ErrDuplicateMessage is returned when the chat already contains the message.
// Without this check anyone could replay a signed message they have seen.
var ErrDuplicateMessage = errors.New("chatlog: message is already in the log")

// ErrUnknownHistory is returned when the author of a message has seen an entry
// this node does not have: either the message is wrong or this node lost history.
var ErrUnknownHistory = errors.New("chatlog: message refers to history this node does not have")

// ErrConflictingEntry is returned by Replicate when an entry is damaged or
// contradicts the entries this node already has.
var ErrConflictingEntry = errors.New("chatlog: entry does not fit this node's copy of the log")

const (
	// maxAppendAttempts bounds retries when other nodes append to the same chat
	// concurrently and win the race for a sequence number.
	maxAppendAttempts = 10
	// maxPageBytes bounds the content returned in one History or Sync page, so
	// a page of videos does not turn into a multi-gigabyte response.
	maxPageBytes = 32 << 20
)

// supportedVersion reports whether this node can validate the given message
// schema version. Extend this when adding backward-compatible format versions.
func supportedVersion(v int) bool {
	return v == models.SchemaV1 || v == models.SchemaV2
}

// Log appends signed messages to per-chat append-only logs backed by a
// storage.Storage, maintaining the hash chain and Merkle snapshots. It caches
// sealed snapshots and publishes log events to a broker.
type Log struct {
	store  storage.Storage
	cache  cache.Cache
	broker broker.Broker
	locks  sync.Map // chatID -> *sync.Mutex
}

// Option configures a Log.
type Option func(*Log)

// WithCache wires a cache for sealed snapshots.
func WithCache(c cache.Cache) Option { return func(l *Log) { l.cache = c } }

// WithBroker wires a broker for log-event propagation.
func WithBroker(b broker.Broker) Option { return func(l *Log) { l.broker = b } }

// New returns a Log backed by the given storage. By default it uses no-op cache
// and broker; pass WithCache / WithBroker to attach real adapters.
func New(store storage.Storage, opts ...Option) *Log {
	l := &Log{store: store, cache: cache.Noop{}, broker: broker.Noop{}}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

func (l *Log) chatLock(chatID string) *sync.Mutex {
	m, _ := l.locks.LoadOrStore(chatID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// Append verifies the message, appends it to its chat's log with a chained
// hash, and seals a Merkle snapshot when the window fills. It returns the
// stored entry.
func (l *Log) Append(msg models.SignedMessage) (models.LogEntry, error) {
	// Entries never change, so this can be checked before taking the lock.
	if err := l.checkMessage(msg); err != nil {
		return models.LogEntry{}, err
	}

	lock := l.chatLock(msg.ChatID)
	lock.Lock()
	defer lock.Unlock()

	entry, err := l.appendToTip(msg)
	if err != nil {
		return models.LogEntry{}, err
	}

	l.entryAppended(entry)
	return entry, nil
}

// Replicate stores an entry copied from another node exactly as it is, after
// checking it like a new message and making sure that it continues this node's
// copy of the log. Entries that are already stored are skipped.
func (l *Log) Replicate(chatID string, entry models.LogEntry) error {
	msg := entry.Message
	if msg.ChatID != chatID {
		return fmt.Errorf("%w: it belongs to another chat", ErrConflictingEntry)
	}
	if err := l.checkMessage(msg); err != nil {
		return err
	}
	if entry.ComputeHash() != entry.EntryHash {
		return fmt.Errorf("%w: its hash does not match its content", ErrConflictingEntry)
	}

	lock := l.chatLock(chatID)
	lock.Lock()
	defer lock.Unlock()
	for attempt := 1; ; attempt++ {
		next, prevHash := uint64(0), models.GenesisHash
		tip, err := l.store.Tip(chatID)
		if err == nil {
			next, prevHash = tip.Sequence+1, tip.EntryHash
		} else if !errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("read tip: %w", err)
		}
		if entry.Sequence < next {
			hash, err := l.entryHash(chatID, entry.Sequence)
			if err == nil && hash != entry.EntryHash {
				err = fmt.Errorf("%w: its position is taken", ErrConflictingEntry)
			}
			return err
		}
		if entry.Sequence > next || entry.PrevHash != prevHash {
			return fmt.Errorf("%w: it does not follow the last entry", ErrConflictingEntry)
		}
		if exists, err := l.store.HasMessage(chatID, msg.MessageID); err != nil {
			return fmt.Errorf("look up message: %w", err)
		} else if exists {
			return ErrDuplicateMessage
		}

		err = l.store.AppendEntry(chatID, entry)
		if err == nil {
			l.entryAppended(entry)
			return nil
		}
		// Another process may be copying the same chat into this database.
		if !errors.Is(err, storage.ErrSequenceConflict) || attempt == maxAppendAttempts {
			return fmt.Errorf("append: %w", err)
		}
	}
}

// checkMessage reports why a message cannot be part of its chat's log, looking
// at everything except its position.
func (l *Log) checkMessage(msg models.SignedMessage) error {
	if !supportedVersion(msg.SchemaVersion) {
		return ErrUnsupportedVersion
	}
	if err := msg.Validate(); err != nil {
		return err
	}
	if !crypto.VerifyMessage(msg) {
		return ErrInvalidSignature
	}
	if seen := msg.Seen; seen != nil {
		hash, err := l.entryHash(msg.ChatID, seen.Sequence)
		if err != nil {
			return fmt.Errorf("look up seen entry: %w", err)
		}
		if hash != seen.EntryHash {
			return ErrUnknownHistory
		}
	}
	return nil
}

// entryAppended announces a stored entry and seals the snapshot it completes.
// Caller must hold the chat lock.
func (l *Log) entryAppended(entry models.LogEntry) {
	chatID := entry.Message.ChatID
	l.publish(broker.Event{
		Kind:      broker.EntryAppended,
		ChatID:    chatID,
		Sequence:  entry.Sequence,
		EntryHash: entry.EntryHash,
	})
	if (entry.Sequence+1)%models.SnapshotInterval == 0 {
		// The message is already stored, so a failure here must not be reported
		// as a failed append. ProveInclusion seals missed snapshots on demand.
		if err := l.sealSnapshots(chatID, entry.Sequence); err != nil {
			slog.Error("could not seal snapshot; it will be retried", "error", err)
		}
	}
}

// Tip returns the position of the chat's last entry, or storage.ErrNotFound if
// the chat is empty.
func (l *Log) Tip(chatID string) (storage.Tip, error) {
	return l.store.Tip(chatID)
}

// appendToTip chains msg to the current tip. The chat lock only covers this
// process; when another node takes the sequence first, it retries on the new
// tip.
func (l *Log) appendToTip(msg models.SignedMessage) (models.LogEntry, error) {
	for attempt := 1; ; attempt++ {
		// Checked on every attempt: the entry that won the race may be this
		// very message, submitted through another node.
		if exists, err := l.store.HasMessage(msg.ChatID, msg.MessageID); err != nil {
			return models.LogEntry{}, fmt.Errorf("look up message: %w", err)
		} else if exists {
			return models.LogEntry{}, ErrDuplicateMessage
		}

		entry := models.LogEntry{Message: msg, PrevHash: models.GenesisHash}
		tip, err := l.store.Tip(msg.ChatID)
		if err == nil {
			entry.Sequence = tip.Sequence + 1
			entry.PrevHash = tip.EntryHash
		} else if !errors.Is(err, storage.ErrNotFound) {
			return models.LogEntry{}, fmt.Errorf("read tip: %w", err)
		}
		entry.EntryHash = entry.ComputeHash()

		err = l.store.AppendEntry(msg.ChatID, entry)
		if err == nil {
			return entry, nil
		}
		if !errors.Is(err, storage.ErrSequenceConflict) || attempt == maxAppendAttempts {
			return models.LogEntry{}, fmt.Errorf("append: %w", err)
		}
	}
}

// publish notifies subscribers on a best-effort basis: they always re-read the
// log itself, so a lost event delays an update but never loses a message.
func (l *Log) publish(evt broker.Event) {
	if err := l.broker.Publish(evt); err != nil {
		slog.Warn("could not publish event", "kind", evt.Kind, "error", err)
	}
}

// sealSnapshots builds a snapshot for every complete window of
// models.SnapshotInterval entries up to tip that does not have one yet. Caller
// must hold the chat lock.
func (l *Log) sealSnapshots(chatID string, tip uint64) error {
	var index uint64
	if prev, err := l.store.LatestSnapshot(chatID); err == nil {
		index = prev.SnapshotIndex + 1
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}

	for ; (index+1)*models.SnapshotInterval <= tip+1; index++ {
		from := index * models.SnapshotInterval
		to := from + models.SnapshotInterval - 1
		leaves, err := l.windowHashes(chatID, from, to)
		if err != nil {
			return err
		}
		snap := models.MerkleSnapshot{
			ChatID:        chatID,
			SnapshotIndex: index,
			FromSequence:  from,
			ToSequence:    to,
			MerkleRoot:    merkle.Root(leaves),
			LastEntryHash: leaves[len(leaves)-1],
			CreatedAt:     time.Now().UTC().Truncate(time.Millisecond),
		}
		if err := l.store.SaveSnapshot(snap); err != nil {
			return err
		}
		l.publish(broker.Event{
			Kind:      broker.SnapshotCreated,
			ChatID:    chatID,
			Sequence:  to,
			EntryHash: snap.LastEntryHash,
		})
	}
	return nil
}

// entryHash returns the hash of one entry, or "" if there is no such entry.
func (l *Log) entryHash(chatID string, sequence uint64) (string, error) {
	hashes, err := l.store.EntryHashes(chatID, sequence, sequence)
	if err != nil || len(hashes) == 0 {
		return "", err
	}
	return hashes[0], nil
}

func (l *Log) windowHashes(chatID string, from, to uint64) ([]string, error) {
	hashes, err := l.store.EntryHashes(chatID, from, to)
	if err != nil {
		return nil, err
	}
	if want := to - from + 1; uint64(len(hashes)) != want {
		return nil, fmt.Errorf("snapshot window incomplete: have %d of %d", len(hashes), want)
	}
	return hashes, nil
}

// Subscribe returns a channel of log events (new entries, sealed snapshots)
// across all chats on this node, plus a cancel func the caller must call to
// stop delivery and release the subscription.
func (l *Log) Subscribe() (<-chan broker.Event, func(), error) {
	return l.broker.Subscribe()
}

// ErrNotSnapshotted is returned when no sealed Merkle snapshot yet covers the
// requested message. Snapshots are sealed every models.SnapshotInterval
// messages, so the most recent messages are not provable until the window fills.
var ErrNotSnapshotted = errors.New("chatlog: message not yet covered by a snapshot")

// InclusionProof shows that a specific entry is part of a sealed snapshot's
// Merkle tree. A verifier checks it with merkle.VerifyProof(EntryHash, Proof,
// MerkleRoot) and confirms MerkleRoot against a trusted snapshot.
type InclusionProof struct {
	ChatID        string             `json:"chat_id"`
	Sequence      uint64             `json:"sequence"`
	EntryHash     string             `json:"entry_hash"`
	SnapshotIndex uint64             `json:"snapshot_index"`
	MerkleRoot    string             `json:"merkle_root"`
	Proof         []merkle.ProofNode `json:"proof"`
}

// ProveInclusion builds a Merkle inclusion proof for the message at the given
// sequence against the snapshot whose window contains it. It returns
// ErrNotSnapshotted if that snapshot has not been sealed yet.
func (l *Log) ProveInclusion(chatID string, sequence uint64) (InclusionProof, error) {
	snap, err := l.sealedSnapshot(chatID, sequence/models.SnapshotInterval)
	if err != nil {
		return InclusionProof{}, err
	}
	if sequence < snap.FromSequence || sequence > snap.ToSequence {
		return InclusionProof{}, fmt.Errorf("snapshot %d does not cover sequence %d", snap.SnapshotIndex, sequence)
	}

	leaves, err := l.windowHashes(chatID, snap.FromSequence, snap.ToSequence)
	if err != nil {
		return InclusionProof{}, err
	}
	localIdx := int(sequence - snap.FromSequence)
	proof, root := merkle.Proof(leaves, localIdx)
	if root != snap.MerkleRoot {
		return InclusionProof{}, fmt.Errorf("recomputed root does not match snapshot")
	}
	return InclusionProof{
		ChatID:        chatID,
		Sequence:      sequence,
		EntryHash:     leaves[localIdx],
		SnapshotIndex: snap.SnapshotIndex,
		MerkleRoot:    snap.MerkleRoot,
		Proof:         proof,
	}, nil
}

// sealedSnapshot returns the snapshot with the given index, sealing it first if
// its window is complete but an earlier attempt failed. It returns
// ErrNotSnapshotted while the window is still filling up.
func (l *Log) sealedSnapshot(chatID string, index uint64) (models.MerkleSnapshot, error) {
	if snap, ok := l.cache.Snapshot(chatID, index); ok {
		return snap, nil
	}

	snap, err := l.store.SnapshotAt(chatID, index)
	if errors.Is(err, storage.ErrNotFound) {
		tip, tipErr := l.store.Tip(chatID)
		if errors.Is(tipErr, storage.ErrNotFound) || (tipErr == nil && (tip.Sequence+1)/models.SnapshotInterval <= index) {
			return models.MerkleSnapshot{}, ErrNotSnapshotted
		}
		if tipErr != nil {
			return models.MerkleSnapshot{}, tipErr
		}

		lock := l.chatLock(chatID)
		lock.Lock()
		sealErr := l.sealSnapshots(chatID, tip.Sequence)
		lock.Unlock()
		if sealErr != nil {
			return models.MerkleSnapshot{}, sealErr
		}
		snap, err = l.store.SnapshotAt(chatID, index)
	}
	if err != nil {
		return models.MerkleSnapshot{}, err
	}
	l.cache.SetSnapshot(snap)
	return snap, nil
}

// Page is a run of consecutive entries. NextFrom is the sequence to continue
// from, or nil when the end of the log was reached.
type Page struct {
	Entries  []models.LogEntry
	NextFrom *uint64
}

// History returns up to limit entries starting at sequence from, in order. A
// page also ends early once its content exceeds maxPageBytes.
func (l *Log) History(chatID string, from uint64, limit int) (Page, error) {
	page := Page{Entries: []models.LogEntry{}}
	size := 0
	err := l.store.ScanEntries(chatID, from, func(e models.LogEntry) bool {
		page.Entries = append(page.Entries, e)
		size += len(e.Message.Content)
		if len(page.Entries) < limit && size < maxPageBytes {
			return true
		}
		next := e.Sequence + 1
		page.NextFrom = &next
		return false
	})
	return page, err
}

// Tail returns the last limit entries, in order.
func (l *Log) Tail(chatID string, limit int) (Page, error) {
	tip, err := l.store.Tip(chatID)
	if errors.Is(err, storage.ErrNotFound) {
		return Page{Entries: []models.LogEntry{}}, nil
	}
	if err != nil {
		return Page{}, err
	}
	var from uint64
	if count := tip.Sequence + 1; count > uint64(limit) {
		from = count - uint64(limit)
	}
	return l.History(chatID, from, limit)
}

// Hashes returns up to limit entry hashes starting at sequence from, so that
// histories can be compared without downloading any content.
func (l *Log) Hashes(chatID string, from uint64, limit int) ([]string, error) {
	if from > math.MaxInt64-uint64(limit) { // beyond what storage can address
		return nil, nil
	}
	return l.store.EntryHashes(chatID, from, from+uint64(limit)-1)
}

// Entry returns a single log entry by its sequence number.
func (l *Log) Entry(chatID string, sequence uint64) (models.LogEntry, error) {
	return l.store.Entry(chatID, sequence)
}

// MessageVerification reports the outcome of verifying a single message.
type MessageVerification struct {
	Sequence uint64 `json:"sequence"`
	Valid    bool   `json:"valid"`
	Reason   string `json:"reason,omitempty"` // populated when Valid is false
}

// VerifyEntry checks one message in isolation: supported schema version, intact
// entry hash, valid signature, a correct chain link to its predecessor, and
// that the entry its author had seen is still there. It
// returns storage.ErrNotFound if the message does not exist.
func (l *Log) VerifyEntry(chatID string, sequence uint64) (MessageVerification, error) {
	e, err := l.store.Entry(chatID, sequence)
	if err != nil {
		return MessageVerification{}, err
	}

	res := MessageVerification{Sequence: sequence}
	switch {
	case !supportedVersion(e.Message.SchemaVersion):
		res.Reason = "unsupported schema version"
	case e.ComputeHash() != e.EntryHash:
		res.Reason = "tampered entry"
	case !crypto.VerifyMessage(e.Message):
		res.Reason = "bad signature"
	default:
		expectedPrev := models.GenesisHash
		if sequence > 0 {
			if expectedPrev, err = l.entryHash(chatID, sequence-1); err != nil {
				return MessageVerification{}, err
			}
		}
		if e.PrevHash != expectedPrev {
			res.Reason = "broken chain link to previous entry"
			return res, nil
		}
		if seen := e.Message.Seen; seen != nil {
			hash, err := l.entryHash(chatID, seen.Sequence)
			if err != nil {
				return MessageVerification{}, err
			}
			if seen.Sequence >= sequence || hash != seen.EntryHash {
				res.Reason = "author saw a different history"
				return res, nil
			}
		}
		res.Valid = true
	}
	return res, nil
}

// VerifyResult reports the outcome of a full-chain integrity check.
type VerifyResult struct {
	Valid   bool   `json:"valid"`
	Entries uint64 `json:"entries"`
	Reason  string `json:"reason,omitempty"` // populated when Valid is false
}

// Verify walks a chat's entire log, checking the hash chain, recomputing each
// entry hash, verifying every signature, and comparing the history with what
// each author had seen.
func (l *Log) Verify(chatID string) (VerifyResult, error) {
	var (
		prevHash = models.GenesisHash
		count    uint64
		reason   string
		hashes   []string
	)
	err := l.store.ScanEntries(chatID, 0, func(e models.LogEntry) bool {
		switch {
		case e.Sequence != count:
			reason = fmt.Sprintf("sequence gap at %d", count)
		case e.PrevHash != prevHash:
			reason = fmt.Sprintf("broken chain at seq %d", e.Sequence)
		case !supportedVersion(e.Message.SchemaVersion):
			reason = fmt.Sprintf("unsupported schema version at seq %d", e.Sequence)
		case e.ComputeHash() != e.EntryHash:
			reason = fmt.Sprintf("tampered entry at seq %d", e.Sequence)
		case !crypto.VerifyMessage(e.Message):
			reason = fmt.Sprintf("bad signature at seq %d", e.Sequence)
		case e.Message.Seen != nil &&
			(e.Message.Seen.Sequence >= count || hashes[e.Message.Seen.Sequence] != e.Message.Seen.EntryHash):
			reason = fmt.Sprintf("author of seq %d saw a different history", e.Sequence)
		default:
			prevHash = e.EntryHash
			hashes = append(hashes, e.EntryHash)
			count++
			return true
		}
		return false
	})
	if err != nil {
		return VerifyResult{}, err
	}
	return VerifyResult{Valid: reason == "", Entries: count, Reason: reason}, nil
}

// SyncBundle is the minimal data a new participant needs to catch up: the
// latest snapshot (if any) plus the entries recorded after it.
type SyncBundle struct {
	Snapshot    *models.MerkleSnapshot `json:"snapshot,omitempty"`
	NewEntries  []models.LogEntry      `json:"new_entries"`
	CurrentHash string                 `json:"current_hash"`
	// NextFrom is set when the tail did not fit in one response; the rest is
	// available from the history endpoint starting at this sequence.
	NextFrom *uint64 `json:"next_from,omitempty"`
}

// Sync returns the catch-up bundle for a chat. New participants verify the
// snapshot's Merkle root, then replay NewEntries from the snapshot tip.
func (l *Log) Sync(chatID string) (SyncBundle, error) {
	bundle := SyncBundle{CurrentHash: models.GenesisHash}
	var from uint64

	if snap, err := l.store.LatestSnapshot(chatID); err == nil {
		bundle.Snapshot = &snap
		from = snap.ToSequence + 1
	} else if !errors.Is(err, storage.ErrNotFound) {
		return SyncBundle{}, err
	}

	page, err := l.History(chatID, from, 2*models.SnapshotInterval)
	if err != nil {
		return SyncBundle{}, err
	}
	bundle.NewEntries = page.Entries
	bundle.NextFrom = page.NextFrom

	if tip, err := l.store.Tip(chatID); err == nil {
		bundle.CurrentHash = tip.EntryHash
	} else if !errors.Is(err, storage.ErrNotFound) {
		return SyncBundle{}, err
	}
	return bundle, nil
}
