// Package downloader provides the HTML downloading pipeline.
package downloader

import (
	"context"
	"net"
	"sync"
	"time"
)

type dnsEntry struct {
	ips       []string
	expiresAt time.Time
}

// DNSCache is a thread-safe in-memory DNS resolver cache.
// It eliminates redundant net.LookupHost calls (10–200 ms each).
type DNSCache struct {
	mu      sync.RWMutex
	entries map[string]dnsEntry
	ttl     time.Duration
}

// NewDNSCache creates a DNSCache with the given per-entry TTL.
func NewDNSCache(ttl time.Duration) *DNSCache {
	return &DNSCache{
		entries: make(map[string]dnsEntry),
		ttl:     ttl,
	}
}

// Resolve returns a cached IP for the given host, falling back to net.LookupHost.
func (c *DNSCache) Resolve(ctx context.Context, host string) (string, error) {
	c.mu.RLock()
	e, ok := c.entries[host]
	c.mu.RUnlock()

	if ok && time.Now().Before(e.expiresAt) && len(e.ips) > 0 {
		return e.ips[0], nil
	}

	// Cache miss or expired — look up
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return "", err
	}
	if len(addrs) == 0 {
		return "", nil
	}

	c.mu.Lock()
	c.entries[host] = dnsEntry{ips: addrs, expiresAt: time.Now().Add(c.ttl)}
	c.mu.Unlock()

	return addrs[0], nil
}
