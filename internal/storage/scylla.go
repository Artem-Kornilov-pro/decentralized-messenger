package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

	// Content larger than inlineContentLimit lives here, addressed by its
	// SHA-256. ScyllaDB rejects mutations above half a commitlog segment
	// (16 MiB by default), so a video cannot be stored as a single cell.
	`CREATE TABLE IF NOT EXISTS content_chunks (
	    content_hash text,
	    chunk        int,
	    data         blob,
	    PRIMARY KEY (content_hash, chunk)
	) WITH CLUSTERING ORDER BY (chunk ASC)`,

	// A local index is kept on the same replicas as the chat's partition and is
	// updated synchronously, so a duplicate check sees every completed append.
	`CREATE INDEX IF NOT EXISTS log_entries_by_message_id
	    ON log_entries ((chat_id), message_id)`,
}

// addedColumns were introduced after the first release of the schema; they are
// added to log_entries tables created by an older node.
var addedColumns = []struct{ name, cqlType string }{
	{"content_hash", "text"},
	{"seen_sequence", "bigint"},
	{"seen_hash", "text"}, // empty when the author had seen nothing
}

const (
	// inlineContentLimit is the largest content stored in the entry row itself.
	inlineContentLimit = 256 << 10
	// contentChunkSize is the size of one content_chunks cell.
	contentChunkSize = 1 << 20
)

// keyspaceName restricts keyspaces to plain identifiers: CQL cannot bind a
// keyspace as a query parameter, so it is interpolated into the statement.
var keyspaceName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,47}$`)

// Scylla is a Storage backed by ScyllaDB via gocql.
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
	if err := addMissingColumns(session, cfg.Keyspace); err != nil {
		session.Close()
		return nil, fmt.Errorf("upgrade schema: %w", err)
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

func addMissingColumns(session *gocql.Session, keyspace string) error {
	for _, col := range addedColumns {
		exists := func() (bool, error) {
			var n int
			err := session.Query(
				`SELECT COUNT(*) FROM system_schema.columns
				 WHERE keyspace_name = ? AND table_name = 'log_entries' AND column_name = ?`,
				keyspace, col.name,
			).Scan(&n)
			return n > 0, err
		}
		if ok, err := exists(); err != nil {
			return err
		} else if ok {
			continue
		}
		stmt := fmt.Sprintf(`ALTER TABLE log_entries ADD %s %s`, col.name, col.cqlType)
		if err := session.Query(stmt).Exec(); err != nil {
			// Another node may have added it at the same moment.
			if ok, checkErr := exists(); checkErr != nil || !ok {
				return err
			}
		}
	}
	return nil
}

// Close releases the session.
func (s *Scylla) Close() { s.session.Close() }

func (s *Scylla) AppendEntry(chatID string, entry models.LogEntry) error {
	m := entry.Message

	// Large content is written before the entry that refers to it: a crash in
	// between leaves unreferenced chunks, never an entry with missing content.
	inline, contentHash := m.Content, ""
	if len(m.Content) > inlineContentLimit {
		hash, err := s.saveContent(m.Content)
		if err != nil {
			return fmt.Errorf("save content: %w", err)
		}
		inline, contentHash = nil, hash
	}

	var seen models.EntryRef
	if m.Seen != nil {
		seen = *m.Seen
	}

	applied, err := s.session.Query(
		`INSERT INTO log_entries
		    (chat_id, sequence, schema_version, message_id, sender_id, content, content_hash, content_type, filename, encrypted, ts, public_key, signature, seen_sequence, seen_hash, prev_hash, entry_hash)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) IF NOT EXISTS`,
		chatID, int64(entry.Sequence), m.SchemaVersion, m.MessageID, m.SenderID, inline, contentHash, m.ContentType, m.Filename, m.Encrypted,
		m.Timestamp, m.PublicKey, m.Signature, int64(seen.Sequence), seen.EntryHash, entry.PrevHash, entry.EntryHash,
	).MapScanCAS(map[string]any{})
	if err != nil {
		return err
	}
	if !applied {
		// A row already occupies this (chat_id, sequence) — immutability holds.
		return ErrSequenceConflict
	}
	return nil
}

func (s *Scylla) saveContent(content []byte) (string, error) {
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	for i := 0; i*contentChunkSize < len(content); i++ {
		chunk := content[i*contentChunkSize : min((i+1)*contentChunkSize, len(content))]
		if err := s.session.Query(
			`INSERT INTO content_chunks (content_hash, chunk, data) VALUES (?, ?, ?)`,
			hash, i, chunk,
		).Exec(); err != nil {
			return "", err
		}
	}
	return hash, nil
}

// loadContent reassembles chunked content. Missing or altered chunks are not an
// error here: the entry then fails its hash check, which is how the log reports
// tampering.
func (s *Scylla) loadContent(hash string) ([]byte, error) {
	iter := s.session.Query(
		`SELECT data FROM content_chunks WHERE content_hash = ? ORDER BY chunk ASC`, hash,
	).PageSize(4).Iter()
	var content, chunk []byte
	for iter.Scan(&chunk) {
		content = append(content, chunk...)
	}
	return content, iter.Close()
}

func (s *Scylla) HasMessage(chatID, messageID string) (bool, error) {
	var seq int64
	err := s.session.Query(
		`SELECT sequence FROM log_entries WHERE chat_id = ? AND message_id = ? LIMIT 1`,
		chatID, messageID,
	).Scan(&seq)
	if errors.Is(err, gocql.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *Scylla) Tip(chatID string) (Tip, error) {
	var (
		seq  int64
		hash string
	)
	err := s.session.Query(
		`SELECT sequence, entry_hash FROM log_entries WHERE chat_id = ? ORDER BY sequence DESC LIMIT 1`,
		chatID,
	).Scan(&seq, &hash)
	if errors.Is(err, gocql.ErrNotFound) {
		return Tip{}, ErrNotFound
	}
	if err != nil {
		return Tip{}, err
	}
	return Tip{Sequence: uint64(seq), EntryHash: hash}, nil
}

const entryColumns = `sequence, schema_version, message_id, sender_id, content, content_hash, content_type, filename, encrypted, ts, public_key, signature, seen_sequence, seen_hash, prev_hash, entry_hash`

func (s *Scylla) Entry(chatID string, sequence uint64) (models.LogEntry, error) {
	iter := s.session.Query(
		`SELECT `+entryColumns+` FROM log_entries WHERE chat_id = ? AND sequence = ?`,
		chatID, int64(sequence),
	).Iter()
	entry, contentHash, ok := scanEntry(chatID, iter)
	if err := iter.Close(); err != nil {
		return models.LogEntry{}, err
	}
	if !ok {
		return models.LogEntry{}, ErrNotFound
	}
	if contentHash != "" {
		content, err := s.loadContent(contentHash)
		if err != nil {
			return models.LogEntry{}, err
		}
		entry.Message.Content = content
	}
	return entry, nil
}

func (s *Scylla) ScanEntries(chatID string, from uint64, visit func(models.LogEntry) bool) error {
	iter := s.session.Query(
		`SELECT `+entryColumns+` FROM log_entries WHERE chat_id = ? AND sequence >= ? ORDER BY sequence ASC`,
		chatID, int64(from),
	).PageSize(100).Iter()
	for {
		entry, contentHash, ok := scanEntry(chatID, iter)
		if !ok {
			return iter.Close()
		}
		if contentHash != "" {
			content, err := s.loadContent(contentHash)
			if err != nil {
				_ = iter.Close()
				return err
			}
			entry.Message.Content = content
		}
		if !visit(entry) {
			return iter.Close()
		}
	}
}

func (s *Scylla) EntryHashes(chatID string, from, to uint64) ([]string, error) {
	iter := s.session.Query(
		`SELECT entry_hash FROM log_entries WHERE chat_id = ? AND sequence >= ? AND sequence <= ? ORDER BY sequence ASC`,
		chatID, int64(from), int64(to),
	).Iter()
	var (
		hashes []string
		hash   string
	)
	for iter.Scan(&hash) {
		hashes = append(hashes, hash)
	}
	return hashes, iter.Close()
}

// scanEntry reads one row into a LogEntry; ok is false when the iterator is
// exhausted. A non-empty contentHash means the content lives in content_chunks
// and still has to be loaded.
func scanEntry(chatID string, iter *gocql.Iter) (entry models.LogEntry, contentHash string, ok bool) {
	var (
		seq, seenSeq                               int64
		schemaVersion                              int
		messageID, senderID, contentType, filename string
		seenHash, prevHash, entryHash              string
		encrypted                                  bool
		content, publicKey, signature              []byte
		ts                                         time.Time
	)
	if !iter.Scan(&seq, &schemaVersion, &messageID, &senderID, &content, &contentHash, &contentType, &filename, &encrypted, &ts, &publicKey, &signature, &seenSeq, &seenHash, &prevHash, &entryHash) {
		return models.LogEntry{}, "", false
	}
	var seen *models.EntryRef
	if seenHash != "" {
		seen = &models.EntryRef{Sequence: uint64(seenSeq), EntryHash: seenHash}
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
			Seen:          seen,
			PublicKey:     publicKey,
			Signature:     signature,
		},
		PrevHash:  prevHash,
		EntryHash: entryHash,
	}, contentHash, true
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
	if errors.Is(err, gocql.ErrNotFound) {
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
	_, err := s.session.Query(
		`INSERT INTO snapshots
		    (chat_id, snapshot_index, from_sequence, to_sequence, merkle_root, last_entry_hash, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?) IF NOT EXISTS`,
		snap.ChatID, int64(snap.SnapshotIndex), int64(snap.FromSequence), int64(snap.ToSequence),
		snap.MerkleRoot, snap.LastEntryHash, snap.CreatedAt,
	).MapScanCAS(map[string]any{})
	return err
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
	if errors.Is(err, gocql.ErrNotFound) {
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
