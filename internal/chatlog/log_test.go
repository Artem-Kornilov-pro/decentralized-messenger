package chatlog

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/broker"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/cache"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/merkle"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

func newSignedMessage(t *testing.T, chatID, text string, priv, pub []byte) models.SignedMessage {
	t.Helper()
	msg := models.SignedMessage{
		SchemaVersion: models.CurrentSchemaVersion,
		MessageID:     text,
		ChatID:        chatID,
		SenderID:      "alice",
		Content:       []byte(text),
		Timestamp:     time.Now().UTC().Truncate(time.Millisecond),
		PublicKey:     pub,
	}
	return crypto.SignMessage(msg, priv)
}

func TestAppendChainsHashes(t *testing.T) {
	store := storage.NewInMemoryStorage()
	lg := New(store)
	priv, pub, _ := crypto.GenerateKeyPair()

	e0, err := lg.Append(newSignedMessage(t, "c1", "first", priv, pub))
	if err != nil {
		t.Fatal(err)
	}
	if e0.PrevHash != models.GenesisHash {
		t.Fatal("first entry should chain from genesis")
	}

	e1, err := lg.Append(newSignedMessage(t, "c1", "second", priv, pub))
	if err != nil {
		t.Fatal(err)
	}
	if e1.PrevHash != e0.EntryHash {
		t.Fatal("second entry should chain from first")
	}
	if e1.Sequence != 1 {
		t.Fatalf("expected sequence 1, got %d", e1.Sequence)
	}
}

func TestAppendRejectsBadSignature(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	_, pub, _ := crypto.GenerateKeyPair()

	msg := models.SignedMessage{
		SchemaVersion: models.CurrentSchemaVersion,
		MessageID:     "x",
		ChatID:        "c1",
		SenderID:      "alice",
		Content:       []byte("unsigned"),
		Timestamp:     time.Now().UTC().Truncate(time.Millisecond),
		PublicKey:     pub,
		Signature:     []byte("not a real signature"),
	}
	if _, err := lg.Append(msg); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}
}

func TestAppendRejectsUnsupportedVersion(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	msg := models.SignedMessage{
		SchemaVersion: models.CurrentSchemaVersion + 1, // a version this node can't validate
		MessageID:     "x",
		ChatID:        "c1",
		SenderID:      "alice",
		Content:       []byte("hi"),
		Timestamp:     time.Now().UTC().Truncate(time.Millisecond),
		PublicKey:     pub,
	}
	msg = crypto.SignMessage(msg, priv) // a perfectly valid signature...
	if _, err := lg.Append(msg); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion, got %v", err)
	}
}

func TestVerifyValidLog(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	for i := 0; i < 5; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune('a'+i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
	res, err := lg.Verify("c1")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Entries != 5 {
		t.Fatalf("expected valid log of 5 entries, got %+v", res)
	}
}

func TestSnapshotCreatedAtInterval(t *testing.T) {
	store := storage.NewInMemoryStorage()
	lg := New(store)
	priv, pub, _ := crypto.GenerateKeyPair()

	for i := 0; i < models.SnapshotInterval; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune(i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := store.LatestSnapshot("c1")
	if err != nil {
		t.Fatalf("expected a snapshot after %d messages: %v", models.SnapshotInterval, err)
	}
	if snap.ToSequence != models.SnapshotInterval-1 || snap.MerkleRoot == "" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
}

func TestAppendPublishesEventAndCachesSnapshot(t *testing.T) {
	store := storage.NewInMemoryStorage()
	c := cache.NewInMemory()
	b := broker.NewInMemory()
	sub, cancel, err := b.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	lg := New(store, WithCache(c), WithBroker(b))
	priv, pub, _ := crypto.GenerateKeyPair()

	entry, err := lg.Append(newSignedMessage(t, "c1", "hi", priv, pub))
	if err != nil {
		t.Fatal(err)
	}

	select {
	case evt := <-sub:
		if evt.Kind != broker.EntryAppended || evt.EntryHash != entry.EntryHash {
			t.Fatalf("unexpected event %+v", evt)
		}
	default:
		t.Fatal("expected an EntryAppended event")
	}

	// Fill the rest of the window to seal a snapshot, then request a proof: the
	// snapshot it needs is cached for the next one.
	for i := 1; i < models.SnapshotInterval; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune(i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lg.ProveInclusion("c1", 0); err != nil {
		t.Fatal(err)
	}
	if snap, ok := c.Snapshot("c1", 0); !ok || snap.MerkleRoot == "" {
		t.Fatal("expected the snapshot to be cached")
	}
}

func TestVerifyEntryValid(t *testing.T) {
	store := storage.NewInMemoryStorage()
	lg := New(store)
	priv, pub, _ := crypto.GenerateKeyPair()
	for i := 0; i < 3; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune('a'+i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
	for seq := uint64(0); seq < 3; seq++ {
		res, err := lg.VerifyEntry("c1", seq)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Valid || res.Sequence != seq {
			t.Fatalf("seq %d: unexpected result %+v", seq, res)
		}
	}
}

func TestVerifyEntryDetectsTamper(t *testing.T) {
	store := storage.NewInMemoryStorage()
	lg := New(store)
	priv, pub, _ := crypto.GenerateKeyPair()

	// Craft an entry whose hash is valid for the original content, then forge the
	// content so the stored entry hash no longer matches.
	entry := models.LogEntry{Sequence: 0, Message: newSignedMessage(t, "c1", "hello", priv, pub), PrevHash: models.GenesisHash}
	entry.EntryHash = entry.ComputeHash()
	entry.Message.Content = []byte("forged")
	if err := store.AppendEntry("c1", entry); err != nil {
		t.Fatal(err)
	}

	res, err := lg.VerifyEntry("c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Valid || res.Reason == "" {
		t.Fatalf("expected tamper to be detected, got %+v", res)
	}
}

func TestVerifyEntryNotFound(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	if _, err := lg.VerifyEntry("c1", 0); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestProveInclusionVerifies(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	for i := 0; i < models.SnapshotInterval; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune(i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}

	for _, seq := range []uint64{0, 42, models.SnapshotInterval - 1} {
		proof, err := lg.ProveInclusion("c1", seq)
		if err != nil {
			t.Fatalf("seq %d: %v", seq, err)
		}
		if !merkle.VerifyProof(proof.EntryHash, proof.Proof, proof.MerkleRoot) {
			t.Fatalf("seq %d: proof failed to verify", seq)
		}
		// A wrong entry hash must not verify against the same proof.
		if merkle.VerifyProof("tampered", proof.Proof, proof.MerkleRoot) {
			t.Fatalf("seq %d: tampered leaf verified", seq)
		}
	}
}

func TestProveInclusionNotSnapshotted(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	// Only a handful of messages — no snapshot sealed yet.
	for i := 0; i < 5; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune(i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lg.ProveInclusion("c1", 2); !errors.Is(err, ErrNotSnapshotted) {
		t.Fatalf("expected ErrNotSnapshotted, got %v", err)
	}
}

func TestSyncReturnsTailAfterSnapshot(t *testing.T) {
	store := storage.NewInMemoryStorage()
	lg := New(store)
	priv, pub, _ := crypto.GenerateKeyPair()

	total := models.SnapshotInterval + 3
	for i := 0; i < total; i++ {
		if _, err := lg.Append(newSignedMessage(t, "c1", string(rune(i)), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := lg.Sync("c1")
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Snapshot == nil {
		t.Fatal("expected a snapshot in sync bundle")
	}
	if len(bundle.NewEntries) != 3 {
		t.Fatalf("expected 3 tail entries, got %d", len(bundle.NewEntries))
	}
}

func appendN(t *testing.T, lg *Log, chatID string, n int) {
	t.Helper()
	priv, pub, _ := crypto.GenerateKeyPair()
	for i := 0; i < n; i++ {
		if _, err := lg.Append(newSignedMessage(t, chatID, models.NewMessageID(), priv, pub)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAppendRejectsReplayedMessage(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	msg := newSignedMessage(t, "c1", "pay me", priv, pub)
	if _, err := lg.Append(msg); err != nil {
		t.Fatal(err)
	}
	if _, err := lg.Append(msg); !errors.Is(err, ErrDuplicateMessage) {
		t.Fatalf("want ErrDuplicateMessage, got %v", err)
	}
	if page, err := lg.History("c1", 0, 10); err != nil || len(page.Entries) != 1 {
		t.Fatalf("want 1 entry, got %d, %v", len(page.Entries), err)
	}
}

func TestAppendRejectsTimestampStorageCannotKeep(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	msg := newSignedMessage(t, "c1", "hi", priv, pub)
	msg.Timestamp = msg.Timestamp.Add(time.Nanosecond)
	if _, err := lg.Append(crypto.SignMessage(msg, priv)); !errors.Is(err, models.ErrInvalidMessage) {
		t.Fatalf("want ErrInvalidMessage, got %v", err)
	}
}

// Two nodes sharing one storage do not share the in-process chat lock.
func TestConcurrentNodesKeepOneChain(t *testing.T) {
	store := storage.NewInMemoryStorage()
	const nodes, perNode = 4, 30

	var wg sync.WaitGroup
	errs := make(chan error, nodes*perNode)
	for n := 0; n < nodes; n++ {
		node := New(store)
		priv, pub, _ := crypto.GenerateKeyPair()
		msgs := make([]models.SignedMessage, perNode)
		for i := range msgs {
			msgs[i] = newSignedMessage(t, "c1", models.NewMessageID(), priv, pub)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, m := range msgs {
				if _, err := node.Append(m); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	lg := New(store)
	if res, err := lg.Verify("c1"); err != nil || !res.Valid || res.Entries != nodes*perNode {
		t.Fatalf("unexpected verification %+v, %v", res, err)
	}
	if _, err := lg.ProveInclusion("c1", 5); err != nil {
		t.Fatalf("snapshot missing after concurrent appends: %v", err)
	}
}

// flakySnapshots fails SaveSnapshot while broken is set.
type flakySnapshots struct {
	storage.Storage
	broken bool
}

func (f *flakySnapshots) SaveSnapshot(s models.MerkleSnapshot) error {
	if f.broken {
		return errors.New("disk on fire")
	}
	return f.Storage.SaveSnapshot(s)
}

func TestMissedSnapshotIsSealedLater(t *testing.T) {
	store := &flakySnapshots{Storage: storage.NewInMemoryStorage(), broken: true}
	lg := New(store)
	// Every append succeeds even though the snapshot at 100 cannot be saved.
	appendN(t, lg, "c1", models.SnapshotInterval+5)

	store.broken = false
	proof, err := lg.ProveInclusion("c1", 42)
	if err != nil {
		t.Fatal(err)
	}
	if !merkle.VerifyProof(proof.EntryHash, proof.Proof, proof.MerkleRoot) {
		t.Fatal("proof failed to verify")
	}
	if _, err := lg.ProveInclusion("c1", models.SnapshotInterval+1); !errors.Is(err, ErrNotSnapshotted) {
		t.Fatalf("want ErrNotSnapshotted for the open window, got %v", err)
	}
}

func TestHistoryPageIsBoundedByContentSize(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	priv, pub, _ := crypto.GenerateKeyPair()
	for i := 0; i < 3; i++ {
		msg := newSignedMessage(t, "c1", models.NewMessageID(), priv, pub)
		msg.Content = make([]byte, maxPageBytes/2)
		if _, err := lg.Append(crypto.SignMessage(msg, priv)); err != nil {
			t.Fatal(err)
		}
	}
	page, err := lg.History("c1", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 2 || page.NextFrom == nil || *page.NextFrom != 2 {
		t.Fatalf("want 2 entries and next_from=2, got %d and %v", len(page.Entries), page.NextFrom)
	}
}

func TestVerifyDetectsTamper(t *testing.T) {
	store := storage.NewInMemoryStorage()
	lg := New(store)
	appendN(t, lg, "c1", 2)
	tip, _ := store.Tip("c1")
	priv, pub, _ := crypto.GenerateKeyPair()
	forged := models.LogEntry{Sequence: 2, Message: newSignedMessage(t, "c1", "x", priv, pub), PrevHash: tip.EntryHash}
	forged.EntryHash = forged.ComputeHash()
	forged.Message.Content = []byte("forged")
	if err := store.AppendEntry("c1", forged); err != nil {
		t.Fatal(err)
	}
	if res, err := lg.Verify("c1"); err != nil || res.Valid || res.Reason == "" {
		t.Fatalf("tampering not detected: %+v, %v", res, err)
	}
}

// reply appends a message whose author has seen the given entry.
func reply(t *testing.T, lg *Log, text string, seen models.LogEntry) (models.LogEntry, error) {
	t.Helper()
	priv, pub, _ := crypto.GenerateKeyPair()
	msg := newSignedMessage(t, "c1", text, priv, pub)
	msg.Seen = &models.EntryRef{Sequence: seen.Sequence, EntryHash: seen.EntryHash}
	return lg.Append(crypto.SignMessage(msg, priv))
}

func TestAppendRejectsUnknownHistory(t *testing.T) {
	lg := New(storage.NewInMemoryStorage())
	appendN(t, lg, "c1", 1)
	first, _ := lg.Entry("c1", 0)
	if _, err := reply(t, lg, "ok", first); err != nil {
		t.Fatal(err)
	}

	missing := first
	missing.Sequence = 7
	altered := first
	altered.EntryHash = models.GenesisHash
	for name, seen := range map[string]models.LogEntry{"missing entry": missing, "different entry": altered} {
		if _, err := reply(t, lg, name, seen); !errors.Is(err, ErrUnknownHistory) {
			t.Fatalf("%s: want ErrUnknownHistory, got %v", name, err)
		}
	}
}

// A database owner can remove a message and recompute every hash after it. The
// hash chain alone cannot tell, but the authors who replied to it can.
func TestVerifyDetectsDroppedMessage(t *testing.T) {
	original := New(storage.NewInMemoryStorage())
	appendN(t, original, "c1", 2)
	dropped, _ := original.Entry("c1", 1)
	if _, err := reply(t, original, "reply", dropped); err != nil {
		t.Fatal(err)
	}

	store := storage.NewInMemoryStorage()
	prev := models.GenesisHash
	for i, from := range []uint64{0, 2} { // everything except entry 1
		e, err := original.Entry("c1", from)
		if err != nil {
			t.Fatal(err)
		}
		e.Sequence, e.PrevHash = uint64(i), prev
		e.EntryHash = e.ComputeHash()
		prev = e.EntryHash
		if err := store.AppendEntry("c1", e); err != nil {
			t.Fatal(err)
		}
	}

	const reason = "a different history"
	forged := New(store)
	if res, err := forged.Verify("c1"); err != nil || res.Valid || !strings.Contains(res.Reason, reason) {
		t.Fatalf("Verify missed the dropped message: %+v, %v", res, err)
	}
	if res, err := forged.VerifyEntry("c1", 1); err != nil || res.Valid || !strings.Contains(res.Reason, reason) {
		t.Fatalf("VerifyEntry missed the dropped message: %+v, %v", res, err)
	}
}
