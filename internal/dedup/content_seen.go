package dedup

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	contentPrefix = "content:"
	contentTTL    = 5 * 365 * 24 * time.Hour // 5 years
)

// ContentChecker implements model.ContentChecker using SHA-256 hashes stored in Redis.
type ContentChecker struct {
	rdb *redis.Client
}

// NewContentChecker creates a ContentChecker backed by Redis.
func NewContentChecker(rdb *redis.Client) *ContentChecker {
	return &ContentChecker{rdb: rdb}
}

// Hash returns the hex SHA-256 of the given body.
func Hash(body []byte) string {
	h := sha256.Sum256(body)
	return fmt.Sprintf("%x", h)
}

func contentKey(body []byte) string {
	return contentPrefix + Hash(body)
}

// Seen returns true if a page with the same body was previously stored.
func (cc *ContentChecker) Seen(ctx context.Context, body []byte) (bool, error) {
	n, err := cc.rdb.Exists(ctx, contentKey(body)).Result()
	if err != nil {
		return false, fmt.Errorf("redis exists content: %w", err)
	}
	return n > 0, nil
}

// Mark records the content hash in Redis with a 5-year TTL.
func (cc *ContentChecker) Mark(ctx context.Context, body []byte) error {
	return cc.rdb.Set(ctx, contentKey(body), 1, contentTTL).Err()
}
