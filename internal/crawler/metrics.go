package crawler

import (
	"sync/atomic"
	"time"

	"github.com/web-crawler/internal/model"
)

// AtomicMetrics tracks live crawl counters using lock-free atomic operations.
// Uses int64 + sync/atomic for Go 1.18 compatibility (atomic.Int64 added in 1.19).
type AtomicMetrics struct {
	pagesProcessed  int64
	pagesDeduped    int64
	urlsDiscovered  int64
	errors          int64
	activeWorkers   int64
}

// NewMetrics creates an AtomicMetrics instance.
func NewMetrics() *AtomicMetrics { return &AtomicMetrics{} }

func (m *AtomicMetrics) IncPages()          { atomic.AddInt64(&m.pagesProcessed, 1) }
func (m *AtomicMetrics) IncDeduped()        { atomic.AddInt64(&m.pagesDeduped, 1) }
func (m *AtomicMetrics) IncURLsDiscovered() { atomic.AddInt64(&m.urlsDiscovered, 1) }
func (m *AtomicMetrics) IncErrors()         { atomic.AddInt64(&m.errors, 1) }
func (m *AtomicMetrics) SetWorkers(n int)   { atomic.StoreInt64(&m.activeWorkers, int64(n)) }

// Snapshot returns a point-in-time MetricsSnapshot.
func (m *AtomicMetrics) Snapshot() model.MetricsSnapshot {
	return model.MetricsSnapshot{
		Timestamp:      time.Now(),
		PagesTotal:     atomic.LoadInt64(&m.pagesProcessed),
		PagesDeduped:   atomic.LoadInt64(&m.pagesDeduped),
		URLsDiscovered: atomic.LoadInt64(&m.urlsDiscovered),
		Errors:         atomic.LoadInt64(&m.errors),
		ActiveWorkers:  int(atomic.LoadInt64(&m.activeWorkers)),
	}
}
