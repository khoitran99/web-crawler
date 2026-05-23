// Package db provides type-safe database access using pgx/v4.
package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v4/pgxpool"
)

// Querier is the database access object.
type Querier struct {
	pool *pgxpool.Pool
}

// New creates a new Querier backed by the given connection pool.
func New(pool *pgxpool.Pool) *Querier {
	return &Querier{pool: pool}
}

// ── Blacklist ────────────────────────────────────────────────────────────────

// BlacklistEntry represents a row in domain_blacklist.
type BlacklistEntry struct {
	ID      int64     `json:"id"`
	Domain  string    `json:"domain"`
	Reason  string    `json:"reason"`
	AddedAt time.Time `json:"added_at"`
}

// ListBlacklist returns all blacklisted domains ordered by most-recently added.
func (q *Querier) ListBlacklist(ctx context.Context) ([]BlacklistEntry, error) {
	rows, err := q.pool.Query(ctx,
		`SELECT id, domain, COALESCE(reason,''), added_at
		 FROM domain_blacklist ORDER BY added_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []BlacklistEntry
	for rows.Next() {
		var e BlacklistEntry
		if err := rows.Scan(&e.ID, &e.Domain, &e.Reason, &e.AddedAt); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// AddToBlacklist inserts a domain; ignores duplicates.
func (q *Querier) AddToBlacklist(ctx context.Context, domain, reason string) error {
	_, err := q.pool.Exec(ctx,
		`INSERT INTO domain_blacklist (domain, reason)
		 VALUES ($1, $2) ON CONFLICT (domain) DO NOTHING`,
		domain, reason)
	return err
}

// RemoveFromBlacklist deletes a domain from the blacklist.
func (q *Querier) RemoveFromBlacklist(ctx context.Context, domain string) error {
	_, err := q.pool.Exec(ctx,
		`DELETE FROM domain_blacklist WHERE domain = $1`, domain)
	return err
}

// IsDomainBlacklisted returns true if the domain exists in the table.
func (q *Querier) IsDomainBlacklisted(ctx context.Context, domain string) (bool, error) {
	var blacklisted bool
	err := q.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM domain_blacklist WHERE domain = $1)`,
		domain).Scan(&blacklisted)
	return blacklisted, err
}

// ── Error Logs ───────────────────────────────────────────────────────────────

// ErrorLogEntry represents a row in error_logs.
type ErrorLogEntry struct {
	ID         int64     `json:"id"`
	URL        string    `json:"url"`
	Host       string    `json:"host"`
	ErrorType  string    `json:"error_type"`
	StatusCode int       `json:"status_code"`
	Message    string    `json:"message"`
	OccurredAt time.Time `json:"occurred_at"`
}

// InsertErrorLog records a crawl error.
func (q *Querier) InsertErrorLog(ctx context.Context, url, host, errType string, statusCode int, message string) error {
	_, err := q.pool.Exec(ctx,
		`INSERT INTO error_logs (url, host, error_type, status_code, message)
		 VALUES ($1, $2, $3, $4, $5)`,
		url, host, errType, statusCode, message)
	return err
}

// ListRecentErrors returns the most recent errors, paginated.
func (q *Querier) ListRecentErrors(ctx context.Context, limit, offset int) ([]ErrorLogEntry, error) {
	rows, err := q.pool.Query(ctx,
		`SELECT id, url, host, error_type, COALESCE(status_code,0), COALESCE(message,''), occurred_at
		 FROM error_logs ORDER BY occurred_at DESC LIMIT $1 OFFSET $2`,
		limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []ErrorLogEntry
	for rows.Next() {
		var e ErrorLogEntry
		if err := rows.Scan(&e.ID, &e.URL, &e.Host, &e.ErrorType, &e.StatusCode, &e.Message, &e.OccurredAt); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// CountErrors returns the number of errors since the given time.
func (q *Querier) CountErrors(ctx context.Context, since time.Time) (int64, error) {
	var count int64
	err := q.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM error_logs WHERE occurred_at > $1`, since).Scan(&count)
	return count, err
}

// ── Crawl Stats ──────────────────────────────────────────────────────────────

// CrawlStatEntry represents a row in crawl_stats.
type CrawlStatEntry struct {
	ID             int64     `json:"id"`
	RecordedAt     time.Time `json:"recorded_at"`
	QPS            float64   `json:"qps"`
	PagesTotal     int64     `json:"pages_total"`
	PagesDeduped   int64     `json:"pages_deduped"`
	URLsDiscovered int64     `json:"urls_discovered"`
	Errors         int64     `json:"errors"`
	FrontierDepth  int       `json:"frontier_depth"`
	ActiveWorkers  int       `json:"active_workers"`
}

// InsertCrawlStat persists a metrics snapshot.
func (q *Querier) InsertCrawlStat(ctx context.Context, qps float64, pagesTotal, pagesDeduped, urlsDiscovered, errors int64, frontierDepth, activeWorkers int) error {
	_, err := q.pool.Exec(ctx,
		`INSERT INTO crawl_stats (qps, pages_total, pages_deduped, urls_discovered, errors, frontier_depth, active_workers)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		qps, pagesTotal, pagesDeduped, urlsDiscovered, errors, frontierDepth, activeWorkers)
	return err
}

// ListStatsHistory returns stats since the given time.
func (q *Querier) ListStatsHistory(ctx context.Context, since time.Time, limit int) ([]CrawlStatEntry, error) {
	rows, err := q.pool.Query(ctx,
		`SELECT id, recorded_at, qps, pages_total, pages_deduped, urls_discovered, errors, frontier_depth, active_workers
		 FROM crawl_stats WHERE recorded_at > $1 ORDER BY recorded_at ASC LIMIT $2`,
		since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []CrawlStatEntry
	for rows.Next() {
		var e CrawlStatEntry
		if err := rows.Scan(&e.ID, &e.RecordedAt, &e.QPS, &e.PagesTotal, &e.PagesDeduped, &e.URLsDiscovered, &e.Errors, &e.FrontierDepth, &e.ActiveWorkers); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}
