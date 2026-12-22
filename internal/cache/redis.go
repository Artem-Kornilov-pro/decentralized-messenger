package cache

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// Redis is a Cache backed by Redis.
type Redis struct {
	client *redis.Client
	ttl    time.Duration
}

// compile-time assertion that Redis satisfies the Cache port.
var _ Cache = (*Redis)(nil)

// NewRedis returns a Redis-backed cache. ttl <= 0 means keys never expire.
func NewRedis(addr, password string, db int, ttl time.Duration) *Redis {
	return &Redis{
		client: redis.NewClient(&redis.Options{Addr: addr, Password: password, DB: db}),
		ttl:    ttl,
	}
}

// Ping verifies connectivity to the Redis server.
func (r *Redis) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// Close releases the underlying connection pool.
func (r *Redis) Close() error { return r.client.Close() }

func (r *Redis) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func snapshotRedisKey(chatID string, index uint64) string {
	return "snapshot:" + chatID + ":" + strconv.FormatUint(index, 10)
}

func (r *Redis) SetSnapshot(snap models.MerkleSnapshot) {
	body, err := json.Marshal(snap)
	if err != nil {
		return
	}
	ctx, cancel := r.ctx()
	defer cancel()
	r.client.Set(ctx, snapshotRedisKey(snap.ChatID, snap.SnapshotIndex), body, r.ttl)
}

func (r *Redis) Snapshot(chatID string, index uint64) (models.MerkleSnapshot, bool) {
	ctx, cancel := r.ctx()
	defer cancel()
	body, err := r.client.Get(ctx, snapshotRedisKey(chatID, index)).Bytes()
	if err != nil {
		return models.MerkleSnapshot{}, false
	}
	var snap models.MerkleSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		return models.MerkleSnapshot{}, false
	}
	return snap, true
}
