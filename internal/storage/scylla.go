package storage

import (
	"fmt"
	"regexp"
	"time"

	"github.com/gocql/gocql"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// schema is the CQL the adapter needs. It is idempotent and applied on every
// start, so a node can boot against an empty cluster.
//
// Critical data is immutable: entries are inserted with IF NOT EXISTS and never
// updated or deleted, satisfying the append-only guarantee at the storage tier.
var schema = []string{
	`CREATE TABLE IF NOT EXISTS log_entries (
	    chat_id        text,
	    sequence       bigint,
	    schema_version int,
	    message_id     text,
	    sender_id      text,
	    content        blob,
	    content_type   text,
	    filename       text,
	    encrypted      boolean,
	    ts             timestamp,
	    public_key     blob,
	    signature      blob,
	    prev_hash      text,
	    entry_hash     text,
	    PRIMARY KEY (chat_id, sequence)
	) WITH CLUSTERING ORDER BY (sequence ASC)`,

	`CREATE TABLE IF NOT EXISTS snapshots (
	    chat_id         text,
	    snapshot_index  bigint,
	    from_sequence   bigint,
	    to_sequence     bigint,
	    merkle_root     text,
	    last_entry_hash text,
	    created_at      timestamp,
	    PRIMARY KEY (chat_id, snapshot_index)
	) WITH CLUSTERING ORDER BY (snapshot_index ASC)`,
}

// keyspaceName restricts keyspaces to plain identifiers: CQL cannot bind a
// keyspace as a query parameter, so it is interpolated into the statement.
var keyspaceName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,47}$`)

// Scylla is a Storage backed by ScyllaDB (or Cassandra) via gocql.
type Scylla struct {
	session *gocql.Session
}

// compile-time assertion that Scylla satisfies the Storage port.
var _ Storage = (*Scylla)(nil)

// ScyllaConfig configures the ScyllaDB adapter.
type ScyllaConfig struct {
	Hosts    []string
	Keyspace string
	// ReplicationFactor applies only when the keyspace is created by this node;
	// an existing keyspace keeps its own replication settings.
	ReplicationFactor int
}

// NewScylla connects to the cluster, creates the keyspace and tables if they do
// not exist yet, and returns a ready-to-use adapter.
func NewScylla(cfg ScyllaConfig) (*Scylla, error) {
	if !keyspaceName.MatchString(cfg.Keyspace) {
		return nil, fmt.Errorf("invalid keyspace name %q", cfg.Keyspace)
	}
	if cfg.ReplicationFactor < 1 {
		return nil, fmt.Errorf("replication factor must be at least 1, got %d", cfg.ReplicationFactor)
	}
	if err := createKeyspace(cfg); err != nil {
		return nil, fmt.Errorf("create keyspace: %w", err)
	}

	cluster := newCluster(cfg.Hosts)
	cluster.Keyspace = cfg.Keyspace
	session, err := cluster.CreateSession()
	if err != nil {
		return nil, err
	}
	for _, stmt := range schema {
		if err := session.Query(stmt).Exec(); err != nil {
			session.Close()
			return nil, fmt.Errorf("apply schema: %w", err)
		}
	}
	return &Scylla{session: session}, nil
}

func newCluster(hosts []string) *gocql.ClusterConfig {
	cluster := gocql.NewCluster(hosts...)
	cluster.Consistency = gocql.Quorum
	cluster.Timeout = 10 * time.Second
	cluster.ConnectTimeout = 10 * time.Second
	return cluster
}

func createKeyspace(cfg ScyllaConfig) error {
	session, err := newCluster(cfg.Hosts).CreateSession()
	if err != nil {
		return err
	}
	defer session.Close()
	return session.Query(fmt.Sprintf(
		`CREATE KEYSPACE IF NOT EXISTS %s
		 WITH replication = {'class': 'NetworkTopologyStrategy', 'replication_factor': %d}`,
		cfg.Keyspace, cfg.ReplicationFactor,
	)).Exec()
}

// Close releases the session.
func (s *Scylla) Close() { s.session.Close() }

func (s *Scylla) AppendEntry(chatID string, entry models.LogEntry) error {
	m := entry.Message
	applied, err := s.session.Query(
		`INSERT INTO log_entries
		    (chat_id, sequence, schema_version, message_id, sender_id, content, content_type, filename, encrypted, ts, public_key, signature, prev_hash, entry_hash)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) IF NOT EXISTS`,
		chatID, int64(entry.Sequence), m.SchemaVersion, m.MessageID, m.SenderID, m.Content, m.ContentType, m.Filename, m.Encrypted,
		m.Timestamp, m.PublicKey, m.Signature, entry.PrevHash, entry.EntryHash,
	).MapScanCAS(map[string]any{})
	if err != nil {
		return err
	}
	if !applied {
		// A row already occupies this (chat_id, sequence) — immutability holds.
		return ErrSequenceGap
	}
	return nil
}

func (s *Scylla) LastEntry(chatID string) (models.LogEntry, error) {
	iter := s.session.Query(
		`SELECT sequence, schema_version, message_id, sender_id, content, content_type, filename, encrypted, ts, public_key, signature, prev_hash, entry_hash
		 FROM log_entries WHERE chat_id = ? ORDER BY sequence DESC LIMIT 1`,
		chatID,
	).Iter()
	entry, ok := scanEntry(chatID, iter)
	if err := iter.Close(); err != nil {
		return models.LogEntry{}, err
	}
	if !ok {
		return models.LogEntry{}, ErrNotFound
	}
	return entry, nil
}

func (s *Scylla) Entry(chatID string, sequence uint64) (models.LogEntry, error) {
	iter := s.session.Query(
		`SELECT sequence, schema_version, message_id, sender_id, content, content_type, filename, encrypted, ts, public_key, signature, prev_hash, entry_hash
		 FROM log_entries WHERE chat_id = ? AND sequence = ?`,
		chatID, int64(sequence),
	).Iter()
	entry, ok := scanEntry(chatID, iter)
	if err := iter.Close(); err != nil {
		return models.LogEntry{}, err
	}
	if !ok {
		return models.LogEntry{}, ErrNotFound
	}
	return entry, nil
}

func (s *Scylla) EntriesSince(chatID string, fromSequence uint64) ([]models.LogEntry, error) {
	iter := s.session.Query(
		`SELECT sequence, schema_version, message_id, sender_id, content, content_type, filename, encrypted, ts, public_key, signature, prev_hash, entry_hash
		 FROM log_entries WHERE chat_id = ? AND sequence >= ? ORDER BY sequence ASC`,
		chatID, int64(fromSequence),
	).Iter()

	var out []models.LogEntry
	for {
		entry, ok := scanEntry(chatID, iter)
		if !ok {
			break
		}
		out = append(out, entry)
	}
	if err := iter.Close(); err != nil {
		return nil, err
	}
	return out, nil
}

// scanEntry reads one row into a LogEntry; ok is false when the iterator is
// exhausted.
func scanEntry(chatID string, iter *gocql.Iter) (models.LogEntry, bool) {
	var (
		seq                                        int64
		schemaVersion                              int
		messageID, senderID, contentType, filename string
		prevHash, entryHash                        string
		encrypted                                  bool
		content, publicKey, signature              []byte
		ts                                         time.Time
	)
	if !iter.Scan(&seq, &schemaVersion, &messageID, &senderID, &content, &contentType, &filename, &encrypted, &ts, &publicKey, &signature, &prevHash, &entryHash) {
		return models.LogEntry{}, false
	}
	return models.LogEntry{
		Sequence: uint64(seq),
		Message: models.SignedMessage{
			SchemaVersion: schemaVersion,
			MessageID:     messageID,
			ChatID:        chatID,
			SenderID:      senderID,
			Content:       content,
			ContentType:   contentType,
			Filename:      filename,
			Encrypted:     encrypted,
			Timestamp:     ts.UTC(),
			PublicKey:     publicKey,
			Signature:     signature,
		},
		PrevHash:  prevHash,
		EntryHash: entryHash,
	}, true
}

func (s *Scylla) SnapshotAt(chatID string, index uint64) (models.MerkleSnapshot, error) {
	var (
		from, to       int64
		root, lastHash string
		createdAt      time.Time
	)
	err := s.session.Query(
		`SELECT from_sequence, to_sequence, merkle_root, last_entry_hash, created_at
		 FROM snapshots WHERE chat_id = ? AND snapshot_index = ?`,
		chatID, int64(index),
	).Scan(&from, &to, &root, &lastHash, &createdAt)
	if err == gocql.ErrNotFound {
		return models.MerkleSnapshot{}, ErrNotFound
	}
	if err != nil {
		return models.MerkleSnapshot{}, err
	}
	return models.MerkleSnapshot{
		ChatID:        chatID,
		SnapshotIndex: index,
		FromSequence:  uint64(from),
		ToSequence:    uint64(to),
		MerkleRoot:    root,
		LastEntryHash: lastHash,
		CreatedAt:     createdAt.UTC(),
	}, nil
}

func (s *Scylla) SaveSnapshot(snap models.MerkleSnapshot) error {
	return s.session.Query(
		`INSERT INTO snapshots
		    (chat_id, snapshot_index, from_sequence, to_sequence, merkle_root, last_entry_hash, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		snap.ChatID, int64(snap.SnapshotIndex), int64(snap.FromSequence), int64(snap.ToSequence),
		snap.MerkleRoot, snap.LastEntryHash, snap.CreatedAt,
	).Exec()
}

func (s *Scylla) LatestSnapshot(chatID string) (models.MerkleSnapshot, error) {
	var (
		index, from, to int64
		root, lastHash  string
		createdAt       time.Time
	)
	err := s.session.Query(
		`SELECT snapshot_index, from_sequence, to_sequence, merkle_root, last_entry_hash, created_at
		 FROM snapshots WHERE chat_id = ? ORDER BY snapshot_index DESC LIMIT 1`,
		chatID,
	).Scan(&index, &from, &to, &root, &lastHash, &createdAt)
	if err == gocql.ErrNotFound {
		return models.MerkleSnapshot{}, ErrNotFound
	}
	if err != nil {
		return models.MerkleSnapshot{}, err
	}
	return models.MerkleSnapshot{
		ChatID:        chatID,
		SnapshotIndex: uint64(index),
		FromSequence:  uint64(from),
		ToSequence:    uint64(to),
		MerkleRoot:    root,
		LastEntryHash: lastHash,
		CreatedAt:     createdAt.UTC(),
	}, nil
}
