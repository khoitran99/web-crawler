// Package dedup provides URL and content deduplication.
package dedup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"fmt"
	"sync"
	"time"

	"github.com/bits-and-blooms/bloom/v3"
	"github.com/redis/go-redis/v9"
)

// URLChecker implements model.URLChecker using a Bloom filter backed by Redis.
type URLChecker struct {
	mu      sync.RWMutex
	filter  *bloom.BloomFilter
	rdb     *redis.Client
	persistInterval time.Duration
	stopCh  chan struct{}
}

const (
	redisBloomKey  = "bloom:url:snapshot"
	redisURLPrefix = "url:"
)

// NewURLChecker creates a URLChecker.
// It attempts to restore a previously persisted Bloom filter from Redis.
func NewURLChecker(rdb *redis.Client, capacity uint, fpRate float64, persistInterval time.Duration) (*URLChecker, error) {
	uc := &URLChecker{
		rdb:             rdb,
		persistInterval: persistInterval,
		stopCh:          make(chan struct{}),
	}

	// Try to restore from Redis
	if err := uc.restore(context.Background(), capacity, fpRate); err != nil {
		// No snapshot found — create fresh filter
		uc.filter = bloom.NewWithEstimates(capacity, fpRate)
	}

	go uc.persistLoop()
	return uc, nil
}

func (uc *URLChecker) restore(ctx context.Context, capacity uint, fpRate float64) error {
	data, err := uc.rdb.Get(ctx, redisBloomKey).Bytes()
	if err != nil {
		return err // redis.Nil if not found
	}
	f := bloom.NewWithEstimates(capacity, fpRate)
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(f); err != nil {
		return err
	}
	uc.filter = f
	return nil
}

func (uc *URLChecker) persistLoop() {
	ticker := time.NewTicker(uc.persistInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			_ = uc.Persist(context.Background())
		case <-uc.stopCh:
			return
		}
	}
}

// Persist serialises the Bloom filter to Redis.
func (uc *URLChecker) Persist(ctx context.Context) error {
	uc.mu.RLock()
	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(uc.filter)
	uc.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("encode bloom filter: %w", err)
	}
	return uc.rdb.Set(ctx, redisBloomKey, buf.Bytes(), 0).Err()
}

// urlKey returns the Redis key for a confirmed URL.
func urlKey(normalized string) string {
	h := sha256.Sum256([]byte(normalized))
	return fmt.Sprintf("%s%x", redisURLPrefix, h)
}

// Seen returns true if the URL was previously marked.
// Two-step check: Bloom filter (fast, in-memory) then Redis confirmation
// (eliminates false positives after a restart).
func (uc *URLChecker) Seen(ctx context.Context, normalized string) (bool, error) {
	uc.mu.RLock()
	inBloom := uc.filter.Test([]byte(normalized))
	uc.mu.RUnlock()

	if !inBloom {
		return false, nil
	}
	// Confirm with Redis to rule out false positives
	n, err := uc.rdb.Exists(ctx, urlKey(normalized)).Result()
	if err != nil {
		return false, fmt.Errorf("redis exists: %w", err)
	}
	return n > 0, nil
}

// Mark records the URL as seen in both the Bloom filter and Redis.
func (uc *URLChecker) Mark(ctx context.Context, normalized string) error {
	uc.mu.Lock()
	uc.filter.Add([]byte(normalized))
	uc.mu.Unlock()

	return uc.rdb.Set(ctx, urlKey(normalized), 1, 0).Err()
}

// Stop shuts down the background persist goroutine.
func (uc *URLChecker) Stop() { close(uc.stopCh) }
