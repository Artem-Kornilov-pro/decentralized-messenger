package cache

import (
	"os"
	"testing"
	"time"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// The contract test runs against Redis too when REDIS_TEST_ADDR is set (see
// `make test-integration`).
func TestSnapshotRoundTrip(t *testing.T) {
	test := func(t *testing.T, c Cache) {
		chatID := "test-" + models.NewMessageID()
		snap := models.MerkleSnapshot{
			ChatID: chatID, SnapshotIndex: 1, FromSequence: 100, ToSequence: 199,
			MerkleRoot: "root", LastEntryHash: "last", CreatedAt: time.UnixMilli(1).UTC(),
		}
		if _, ok := c.Snapshot(chatID, 1); ok {
			t.Fatal("expected a miss on an empty cache")
		}
		c.SetSnapshot(snap)
		if got, ok := c.Snapshot(chatID, 1); !ok || got != snap {
			t.Fatalf("got %+v, ok=%t", got, ok)
		}
		if _, ok := c.Snapshot(chatID, 0); ok {
			t.Fatal("expected a miss for another index")
		}
	}

	t.Run("InMemory", func(t *testing.T) { test(t, NewInMemory()) })
	t.Run("Redis", func(t *testing.T) {
		addr := os.Getenv("REDIS_TEST_ADDR")
		if addr == "" {
			t.Skip("REDIS_TEST_ADDR is not set")
		}
		r := NewRedis(addr, "", 0, time.Minute)
		defer r.Close()
		test(t, r)
	})
}

func TestUnreachableRedisIsAMiss(t *testing.T) {
	r := NewRedis("127.0.0.1:1", "", 0, time.Minute)
	defer r.Close()
	r.SetSnapshot(models.MerkleSnapshot{ChatID: "c1"})
	if _, ok := r.Snapshot("c1", 0); ok {
		t.Fatal("expected a miss")
	}
}

func TestNoopAlwaysMisses(t *testing.T) {
	var c Cache = Noop{}
	c.SetSnapshot(models.MerkleSnapshot{ChatID: "c1"})
	if _, ok := c.Snapshot("c1", 0); ok {
		t.Fatal("noop cache should never hit")
	}
}
