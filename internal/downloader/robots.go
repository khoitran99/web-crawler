package downloader

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/temoto/robotstxt"
)

type robotsEntry struct {
	data      *robotstxt.RobotsData
	expiresAt time.Time
}

// RobotsCache fetches, parses, and caches robots.txt per hostname.
// On fetch failures it is fail-open: if robots.txt cannot be retrieved,
// the URL is considered allowed.
type RobotsCache struct {
	mu        sync.RWMutex
	entries   map[string]robotsEntry
	ttl       time.Duration
	client    *http.Client
	userAgent string
}

// NewRobotsCache creates a RobotsCache that fetches with the given http.Client.
func NewRobotsCache(client *http.Client, ttl time.Duration, userAgent string) *RobotsCache {
	return &RobotsCache{
		entries:   make(map[string]robotsEntry),
		ttl:       ttl,
		client:    client,
		userAgent: userAgent,
	}
}

// Allowed returns true if the given URL is allowed by the host's robots.txt.
func (rc *RobotsCache) Allowed(ctx context.Context, rawURL string) (bool, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false, err
	}
	host := u.Scheme + "://" + u.Host

	rc.mu.RLock()
	e, ok := rc.entries[host]
	rc.mu.RUnlock()

	if ok && time.Now().Before(e.expiresAt) {
		return e.data.TestAgent(u.RequestURI(), rc.userAgent), nil
	}

	data, err := rc.fetch(ctx, host+"/robots.txt")
	if err != nil {
		// Fail-open: treat fetch failure as "everything allowed"
		return true, nil
	}

	rc.mu.Lock()
	rc.entries[host] = robotsEntry{data: data, expiresAt: time.Now().Add(rc.ttl)}
	rc.mu.Unlock()

	return data.TestAgent(u.RequestURI(), rc.userAgent), nil
}

func (rc *RobotsCache) fetch(ctx context.Context, robotsURL string) (*robotstxt.RobotsData, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", rc.userAgent)

	resp, err := rc.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		// No robots.txt → everything allowed
		return robotstxt.FromStatusAndBytes(resp.StatusCode, nil)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("robots.txt status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, err
	}
	return robotstxt.FromBytes(body)
}
