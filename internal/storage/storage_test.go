package storage

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// The contract tests run against every adapter. ScyllaDB is included when
// SCYLLA_TEST_HOSTS points at a cluster (see `make test-integration`).
func forEachStorage(t *testing.T, test func(t *testing.T, s Storage, chatID string)) {
	t.Run("InMemory", func(t *testing.T) {
		test(t, NewInMemoryStorage(), "c1")
	})
	t.Run("Scylla", func(t *testing.T) {
		hosts := os.Getenv("SCYLLA_TEST_HOSTS")
		if hosts == "" {
			t.Skip("SCYLLA_TEST_HOSTS is not set")
		}
		s, err := NewScylla(ScyllaConfig{
			Hosts:             strings.Split(hosts, ","),
			Keyspace:          "messenger_test",
			ReplicationFactor: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		test(t, s, "test-"+models.NewMessageID())
	})
}

func testEntry(seq uint64, content []byte) models.LogEntry {
	var seen *models.EntryRef
	if seq > 0 {
		seen = &models.EntryRef{Sequence: seq - 1, EntryHash: fmt.Sprintf("hash-%d", seq-1)}
	}
	return models.LogEntry{
		Sequence: seq,
		Message: models.SignedMessage{
			SchemaVersion: models.CurrentSchemaVersion,
			MessageID:     fmt.Sprintf("m-%d", seq),
			SenderID:      "alice",
			Content:       content,
			ContentType:   models.ContentTypeText,
			Timestamp:     time.UnixMilli(1_700_000_000_123).UTC(),
			PublicKey:     []byte("pub"),
			Signature:     []byte("sig"),
			Seen:          seen,
		},
		PrevHash:  "prev",
		EntryHash: fmt.Sprintf("hash-%d", seq),
	}
}

func mustAppend(t *testing.T, s Storage, chatID string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if err := s.AppendEntry(chatID, testEntry(uint64(i), []byte("hi"))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEmptyChat(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		if _, err := s.Tip(chatID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Tip: want ErrNotFound, got %v", err)
		}
		if _, err := s.Entry(chatID, 0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Entry: want ErrNotFound, got %v", err)
		}
		if _, err := s.LatestSnapshot(chatID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("LatestSnapshot: want ErrNotFound, got %v", err)
		}
		if ok, err := s.HasMessage(chatID, "m-0"); ok || err != nil {
			t.Fatalf("HasMessage: want false, got %v, %v", ok, err)
		}
	})
}

func TestAppendAndRead(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		mustAppend(t, s, chatID, 5)

		tip, err := s.Tip(chatID)
		if err != nil || tip != (Tip{Sequence: 4, EntryHash: "hash-4"}) {
			t.Fatalf("unexpected tip %+v, %v", tip, err)
		}

		for _, seq := range []uint64{0, 2} { // the first one has no Seen
			got, err := s.Entry(chatID, seq)
			if err != nil {
				t.Fatal(err)
			}
			want := testEntry(seq, []byte("hi"))
			want.Message.ChatID = got.Message.ChatID
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("entry changed in storage:\n got %+v\nwant %+v", got, want)
			}
		}

		if ok, err := s.HasMessage(chatID, "m-3"); !ok || err != nil {
			t.Fatalf("HasMessage: want true, got %v, %v", ok, err)
		}

		hashes, err := s.EntryHashes(chatID, 1, 3)
		if err != nil || fmt.Sprint(hashes) != "[hash-1 hash-2 hash-3]" {
			t.Fatalf("unexpected hashes %v, %v", hashes, err)
		}
	})
}

func TestAppendRejectsTakenSequence(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		mustAppend(t, s, chatID, 1)
		other := testEntry(0, []byte("overwrite"))
		if err := s.AppendEntry(chatID, other); !errors.Is(err, ErrSequenceConflict) {
			t.Fatalf("want ErrSequenceConflict, got %v", err)
		}
		got, err := s.Entry(chatID, 0)
		if err != nil || string(got.Message.Content) != "hi" {
			t.Fatalf("entry was overwritten: %q, %v", got.Message.Content, err)
		}
	})
}

func TestConcurrentAppendsTakeASequenceOnce(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		var (
			wg   sync.WaitGroup
			mu   sync.Mutex
			wins int
		)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := s.AppendEntry(chatID, testEntry(0, []byte("x"))); err == nil {
					mu.Lock()
					wins++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if wins > 1 {
			t.Fatalf("sequence 0 was appended %d times", wins)
		}
	})
}

func TestScanStopsWhenAsked(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		mustAppend(t, s, chatID, 5)
		var seen []uint64
		err := s.ScanEntries(chatID, 1, func(e models.LogEntry) bool {
			seen = append(seen, e.Sequence)
			return len(seen) < 2
		})
		if err != nil || fmt.Sprint(seen) != "[1 2]" {
			t.Fatalf("unexpected scan %v, %v", seen, err)
		}
	})
}

func TestLargeContentRoundTrip(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		content := make([]byte, 40<<20+17)
		for i := range content {
			content[i] = byte(i * 31 >> 3)
		}
		if err := s.AppendEntry(chatID, testEntry(0, content)); err != nil {
			t.Fatal(err)
		}
		got, err := s.Entry(chatID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Message.Content, content) {
			t.Fatalf("content changed in storage: got %d bytes, want %d", len(got.Message.Content), len(content))
		}
	})
}

func TestSnapshotsAreImmutable(t *testing.T) {
	forEachStorage(t, func(t *testing.T, s Storage, chatID string) {
		first := models.MerkleSnapshot{ChatID: chatID, SnapshotIndex: 0, ToSequence: 99, MerkleRoot: "root", CreatedAt: time.UnixMilli(1).UTC()}
		if err := s.SaveSnapshot(first); err != nil {
			t.Fatal(err)
		}
		changed := first
		changed.MerkleRoot = "forged"
		if err := s.SaveSnapshot(changed); err != nil {
			t.Fatal(err)
		}
		for name, read := range map[string]func() (models.MerkleSnapshot, error){
			"LatestSnapshot": func() (models.MerkleSnapshot, error) { return s.LatestSnapshot(chatID) },
			"SnapshotAt":     func() (models.MerkleSnapshot, error) { return s.SnapshotAt(chatID, 0) },
		} {
			if got, err := read(); err != nil || got != first {
				t.Fatalf("%s: got %+v, %v", name, got, err)
			}
		}
	})
}
