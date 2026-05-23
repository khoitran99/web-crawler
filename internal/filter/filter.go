// Package filter provides a composable URL filtering chain.
package filter

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/web-crawler/internal/db"
	"github.com/web-crawler/internal/model"
)

// Chain applies a sequence of URLFilters in order,
// returning false on the first rejection.
type Chain struct {
	filters []model.URLFilter
}

// NewChain creates a Chain from the given filters (applied left-to-right).
func NewChain(filters ...model.URLFilter) *Chain {
	return &Chain{filters: filters}
}

func (c *Chain) Allow(ctx context.Context, normalized string, depth int) (bool, error) {
	for _, f := range c.filters {
		ok, err := f.Allow(ctx, normalized, depth)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// ── Individual Filters ───────────────────────────────────────────────────────

// SchemeFilter allows only http and https.
type SchemeFilter struct{}

func (f *SchemeFilter) Allow(_ context.Context, normalized string, _ int) (bool, error) {
	u, err := url.Parse(normalized)
	if err != nil {
		return false, nil
	}
	s := strings.ToLower(u.Scheme)
	return s == "http" || s == "https", nil
}

// blockedExtensions is the set of file extensions that are never HTML.
var blockedExtensions = map[string]bool{
	".css": true, ".js": true, ".jpg": true, ".jpeg": true,
	".png": true, ".gif": true, ".svg": true, ".ico": true,
	".pdf": true, ".zip": true, ".gz": true, ".tar": true,
	".woff": true, ".woff2": true, ".ttf": true, ".eot": true,
	".mp4": true, ".mp3": true, ".avi": true, ".webp": true,
	".xml": true, ".json": true, ".csv": true,
}

// ExtensionFilter rejects URLs whose path ends with a non-HTML extension.
type ExtensionFilter struct{}

func (f *ExtensionFilter) Allow(_ context.Context, normalized string, _ int) (bool, error) {
	u, err := url.Parse(normalized)
	if err != nil {
		return false, nil
	}
	ext := strings.ToLower(filepath.Ext(u.Path))
	if ext == "" || ext == ".html" || ext == ".htm" || ext == ".php" || ext == ".asp" || ext == ".aspx" {
		return true, nil
	}
	return !blockedExtensions[ext], nil
}

// MaxLengthFilter rejects URLs longer than maxLen characters.
type MaxLengthFilter struct {
	MaxLen int
}

func (f *MaxLengthFilter) Allow(_ context.Context, normalized string, _ int) (bool, error) {
	return len(normalized) <= f.MaxLen, nil
}

// MaxDepthFilter rejects URLs deeper than MaxDepth link-hops from a seed.
type MaxDepthFilter struct {
	MaxDepth int
}

func (f *MaxDepthFilter) Allow(_ context.Context, _ string, depth int) (bool, error) {
	return depth <= f.MaxDepth, nil
}

// BlacklistFilter rejects URLs whose hostname is in the domain blacklist.
// It loads the blacklist from PostgreSQL at creation and refreshes every RefreshInterval.
type BlacklistFilter struct {
	querier         *db.Querier
	cache           sync.Map // domain → struct{}
	RefreshInterval time.Duration
	stopCh          chan struct{}
}

// NewBlacklistFilter creates a BlacklistFilter, loads the initial blacklist,
// and starts a background refresh goroutine.
func NewBlacklistFilter(querier *db.Querier, refreshInterval time.Duration) (*BlacklistFilter, error) {
	f := &BlacklistFilter{
		querier:         querier,
		RefreshInterval: refreshInterval,
		stopCh:          make(chan struct{}),
	}
	if err := f.reload(context.Background()); err != nil {
		return nil, err
	}
	go f.refreshLoop()
	return f, nil
}

func (f *BlacklistFilter) reload(ctx context.Context) error {
	entries, err := f.querier.ListBlacklist(ctx)
	if err != nil {
		return err
	}
	// Clear and repopulate
	f.cache.Range(func(k, _ interface{}) bool { f.cache.Delete(k); return true })
	for _, e := range entries {
		f.cache.Store(e.Domain, struct{}{})
	}
	return nil
}

func (f *BlacklistFilter) refreshLoop() {
	ticker := time.NewTicker(f.RefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			_ = f.reload(context.Background())
		case <-f.stopCh:
			return
		}
	}
}

// AddDomain adds a domain to the in-memory cache immediately
// (used for hot-reload from the API and spider trap detection).
func (f *BlacklistFilter) AddDomain(domain string) {
	f.cache.Store(domain, struct{}{})
}

// Stop shuts down the background refresh goroutine.
func (f *BlacklistFilter) Stop() { close(f.stopCh) }

func (f *BlacklistFilter) Allow(_ context.Context, normalized string, _ int) (bool, error) {
	u, err := url.Parse(normalized)
	if err != nil {
		return false, nil
	}
	host := strings.ToLower(u.Hostname())
	_, found := f.cache.Load(host)
	return !found, nil
}

// SpiderTrapFilter detects domains that generate an unusually high number
// of discovered URLs, flags them in the DB, and adds them to the in-memory
// blacklist immediately.
type SpiderTrapFilter struct {
	threshold int
	querier   *db.Querier
	blacklist *BlacklistFilter
	counts    sync.Map // host → *int64
}

// NewSpiderTrapFilter creates a filter that triggers at threshold discovered URLs per domain.
func NewSpiderTrapFilter(threshold int, querier *db.Querier, blacklist *BlacklistFilter) *SpiderTrapFilter {
	return &SpiderTrapFilter{
		threshold: threshold,
		querier:   querier,
		blacklist: blacklist,
	}
}

func (f *SpiderTrapFilter) Allow(ctx context.Context, normalized string, _ int) (bool, error) {
	u, err := url.Parse(normalized)
	if err != nil {
		return false, nil
	}
	host := strings.ToLower(u.Hostname())

	// Load or create counter for this host
	val, _ := f.counts.LoadOrStore(host, new(int64))
	counter := val.(*int64)
	n := atomic.AddInt64(counter, 1)

	if int(n) > f.threshold {
		// Flag and blacklist
		_ = f.querier.InsertErrorLog(ctx, normalized, host, "spider_trap", 0,
			"domain exceeded discovered-URL threshold")
		_ = f.querier.AddToBlacklist(ctx, host, "auto: spider trap detected")
		f.blacklist.AddDomain(host)
		return false, nil
	}
	return true, nil
}
