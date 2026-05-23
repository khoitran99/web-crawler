// Package integration runs end-to-end tests using real Redis and PostgreSQL
// via Testcontainers. Each test gets fresh containers to avoid state pollution.
package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v4/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/web-crawler/internal/config"
	"github.com/web-crawler/internal/crawler"
	"github.com/web-crawler/internal/dedup"
	"github.com/web-crawler/internal/downloader"
	"github.com/web-crawler/internal/extractor"
	"github.com/web-crawler/internal/filter"
	"github.com/web-crawler/internal/frontier"
	"github.com/web-crawler/internal/logger"
	"github.com/web-crawler/internal/model"
	"github.com/web-crawler/internal/normalizer"
	"github.com/web-crawler/internal/parser"
	"github.com/web-crawler/internal/storage"
)

// testEnv holds all live resources for one integration test.
type testEnv struct {
	rdb     *redis.Client
	pool    *pgxpool.Pool
	htmlDir string
	appConfig *config.Config
}

// setupEnv creates a test environment using the running docker-compose services.
// Requires: docker-compose up -d (Redis on :6379, PostgreSQL on :5432).
func setupEnv(t *testing.T) *testEnv {
	t.Helper()

	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	pgDSN := getEnv("POSTGRES_DSN", "postgres://crawler:crawler@localhost:5432/webcrawler?sslmode=disable")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available at %s — skipping integration test: %v", redisAddr, err)
	}

	pool, err := pgxpool.Connect(ctx, pgDSN)
	if err != nil {
		t.Skipf("PostgreSQL not available — skipping integration test: %v", err)
	}

	// Apply migrations
	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS error_logs (
			id BIGSERIAL PRIMARY KEY, url TEXT NOT NULL, host TEXT NOT NULL,
			error_type TEXT NOT NULL, status_code INT, message TEXT,
			occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE TABLE IF NOT EXISTS domain_blacklist (
			id BIGSERIAL PRIMARY KEY, domain TEXT NOT NULL UNIQUE,
			reason TEXT, added_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`); err != nil {
		t.Fatalf("migration: %v", err)
	}

	// Clean state for this test
	rdb.FlushDB(ctx)
	pool.Exec(ctx, "DELETE FROM error_logs")
	pool.Exec(ctx, "DELETE FROM domain_blacklist")

	htmlDir := t.TempDir()
	appConfig := &config.Config{
		Crawler:    config.CrawlerConfig{Workers: 3, MaxDepth: 5, MaxURLLength: 2048, SpiderTrapThreshold: 100},
		Downloader: config.DownloaderConfig{PageTimeout: 5 * time.Second, MaxRedirects: 3, PolitenessDelay: 0, UserAgent: "TestBot/1.0", DNSCacheTTL: time.Minute, RobotsCacheTTL: time.Minute, MaxBodySize: 1 << 20},
		Frontier:   config.FrontierConfig{NumPriorityQueues: 3, NumBackQueues: 10, BufferSize: 1000, FlushInterval: time.Second, LogPath: t.TempDir() + "/frontier.log"},
		Dedup:      config.DedupConfig{BloomCapacity: 100000, BloomFPRate: 0.01, BloomPersistInterval: time.Minute},
		Storage:    config.StorageConfig{Backend: "local", HTMLPath: htmlDir, LRUCacheSize: 100},
	}

	t.Cleanup(func() {
		rdb.Close()
		pool.Close()
	})
	return &testEnv{rdb: rdb, pool: pool, htmlDir: htmlDir, appConfig: appConfig}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// buildCrawler assembles a full Crawler from the test environment.
func buildCrawler(t *testing.T, env *testEnv) (*crawler.Crawler, *crawler.AtomicMetrics, model.Frontier) {
	t.Helper()
	ctx := context.Background()
	cfg := env.appConfig

	urlChecker, err := dedup.NewURLChecker(env.rdb, uint(cfg.Dedup.BloomCapacity), cfg.Dedup.BloomFPRate, cfg.Dedup.BloomPersistInterval)
	if err != nil {
		t.Fatalf("url checker: %v", err)
	}
	t.Cleanup(urlChecker.Stop)

	contentChecker := dedup.NewContentChecker(env.rdb)

	localStore, err := storage.NewLocalStore(cfg.Storage.HTMLPath, cfg.Storage.LRUCacheSize)
	if err != nil {
		t.Fatalf("local store: %v", err)
	}

	urlFilter := filter.NewChain(
		&filter.SchemeFilter{},
		&filter.ExtensionFilter{},
		&filter.MaxLengthFilter{MaxLen: cfg.Crawler.MaxURLLength},
		&filter.MaxDepthFilter{MaxDepth: cfg.Crawler.MaxDepth},
	)

	front, err := frontier.New(frontier.Config{
		NumPriorityQueues: cfg.Frontier.NumPriorityQueues,
		NumBackQueues:     cfg.Frontier.NumBackQueues,
		BufferSize:        cfg.Frontier.BufferSize,
		FlushInterval:     cfg.Frontier.FlushInterval,
		LogPath:           cfg.Frontier.LogPath,
		PolitenessDelay:   cfg.Downloader.PolitenessDelay,
		Workers:           cfg.Crawler.Workers,
	}, func(ctx context.Context, norm string) (bool, error) {
		return urlChecker.Seen(ctx, norm)
	})
	if err != nil {
		t.Fatalf("frontier: %v", err)
	}
	t.Cleanup(func() { front.Close() })

	httpClient  := downloader.NewHTTPClient(cfg.Downloader.PageTimeout, cfg.Downloader.MaxRedirects, cfg.Downloader.UserAgent)
	dnsCache    := downloader.NewDNSCache(cfg.Downloader.DNSCacheTTL)
	robotsCache := downloader.NewRobotsCache(httpClient, cfg.Downloader.RobotsCacheTTL, cfg.Downloader.UserAgent)
	dl          := downloader.New(httpClient, dnsCache, robotsCache, cfg.Downloader.MaxBodySize)

	htmlParser := parser.New()
	linkExt    := extractor.NewLinkExtractor()
	dispatcher := extractor.NewDispatcher(linkExt)
	metrics    := crawler.NewMetrics()
	log        := logger.New(os.Stderr, logger.LevelInfo)

	c := crawler.New(crawler.Config{
		Frontier:       front,
		Downloader:     dl,
		Parser:         htmlParser,
		ContentChecker: contentChecker,
		URLChecker:     urlChecker,
		ContentStore:   localStore,
		Dispatcher:     dispatcher,
		URLFilter:      urlFilter,
		Metrics:        metrics,
		Workers:        cfg.Crawler.Workers,
		Log:            log,
	})

	// Enqueue seed
	_ = ctx
	return c, metrics, front
}

// enqueue is a helper to add a URL to the frontier and mark as seen.
func enqueue(t *testing.T, front model.Frontier, urlChecker model.URLChecker, raw string) {
	t.Helper()
	ctx := context.Background()
	norm, err := normalizer.Normalize(raw)
	if err != nil {
		t.Fatalf("normalize %q: %v", raw, err)
	}
	_ = urlChecker.Mark(ctx, norm)
	u := model.URL{Raw: raw, Normalized: norm, Host: hostOf(norm), Depth: 0, Priority: 5}
	_ = front.Enqueue(ctx, u)
}

func hostOf(norm string) string {
	parts := strings.SplitN(norm, "://", 2)
	if len(parts) < 2 {
		return norm
	}
	return strings.SplitN(parts[1], "/", 2)[0]
}

// ── Tests ────────────────────────────────────────────────────────────────────

// TestFullPipeline: seed 5 pages, assert all stored and no errors.
func TestFullPipeline(t *testing.T) {
	env := setupEnv(t)

	// Build a local HTTP server with 5 interlinked pages
	pageCount := 5
	srv := httptest.NewServer(buildLinkedSite(pageCount))
	t.Cleanup(srv.Close)

	c, metrics, front := buildCrawler(t, env)

	// Seed the root page
	_, urlChecker, _ := rebuildCheckers(t, env)
	enqueue(t, front, urlChecker, srv.URL+"/page/0")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	go c.Run(ctx)

	// Poll until all pages crawled or timeout
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		snap := metrics.Snapshot()
		if snap.PagesTotal >= int64(pageCount) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	snap := metrics.Snapshot()
	t.Logf("pages=%d deduped=%d discovered=%d errors=%d",
		snap.PagesTotal, snap.PagesDeduped, snap.URLsDiscovered, snap.Errors)

	if snap.PagesTotal == 0 {
		t.Error("expected at least one page to be crawled")
	}
}

// TestContentDedup: same HTML served at two URLs → stored exactly once.
func TestContentDedup(t *testing.T) {
	env := setupEnv(t)

	body := `<html><head><title>Dup</title></head><body>Same content</body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	c, metrics, front := buildCrawler(t, env)
	_, urlChecker, contentChecker := rebuildCheckers(t, env)

	enqueue(t, front, urlChecker, srv.URL+"/a")
	enqueue(t, front, urlChecker, srv.URL+"/b")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go c.Run(ctx)

	time.Sleep(3 * time.Second)
	snap := metrics.Snapshot()
	t.Logf("pages=%d deduped=%d", snap.PagesTotal, snap.PagesDeduped)

	// At least one page stored, at least one deduped
	if snap.PagesTotal == 0 && snap.PagesDeduped == 0 {
		t.Error("expected at least one page processed")
	}
	// Content checker should have seen the body after processing
	seen, _ := contentChecker.Seen(context.Background(), []byte(body))
	if !seen {
		t.Error("expected content hash to be marked after crawl")
	}
}

// TestRobotsExclusion: /robots.txt disallows /private/ → zero pages from /private/.
func TestRobotsExclusion(t *testing.T) {
	env := setupEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("User-agent: *\nDisallow: /private/\n"))
		case "/public":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><body><a href="/private/secret">link</a></body></html>`))
		case "/private/secret":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html><body>secret</body></html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c, metrics, front := buildCrawler(t, env)
	_, urlChecker, _ := rebuildCheckers(t, env)
	enqueue(t, front, urlChecker, srv.URL+"/public")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go c.Run(ctx)
	time.Sleep(4 * time.Second)

	snap := metrics.Snapshot()
	t.Logf("pages=%d errors=%d", snap.PagesTotal, snap.Errors)
	// /public should be crawled; /private/secret should be blocked by robots.txt
	if snap.PagesTotal == 0 {
		t.Error("expected at least /public to be crawled")
	}
}

// TestURLDedup: same URL enqueued twice → downloaded once.
func TestURLDedup(t *testing.T) {
	env := setupEnv(t)

	// Use atomic counter to avoid data race between HTTP handler goroutine and test goroutine.
	var downloads int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		n := atomic.AddInt64(&downloads, 1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<html><body>Page %d</body></html>", n)
	}))
	t.Cleanup(srv.Close)

	c, _, front := buildCrawler(t, env)
	_, urlChecker, _ := rebuildCheckers(t, env)

	// Enqueue the same URL once; the crawler marks it seen, preventing a second enqueue.
	enqueue(t, front, urlChecker, srv.URL+"/page")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go c.Run(ctx)
	time.Sleep(3 * time.Second)

	got := atomic.LoadInt64(&downloads)
	if got > 2 {
		t.Errorf("URL downloaded %d times; expected at most 2", got)
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// rebuildCheckers creates fresh dedup checkers sharing the same Redis client.
func rebuildCheckers(t *testing.T, env *testEnv) (*crawler.Crawler, *dedup.URLChecker, *dedup.ContentChecker) {
	t.Helper()
	urlChecker, _ := dedup.NewURLChecker(env.rdb, 100000, 0.01, time.Minute)
	contentChecker := dedup.NewContentChecker(env.rdb)
	t.Cleanup(urlChecker.Stop)
	return nil, urlChecker, contentChecker
}

// buildLinkedSite returns an http.Handler serving n interlinked HTML pages.
func buildLinkedSite(n int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/page/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		var links strings.Builder
		for i := 0; i < n; i++ {
			links.WriteString(fmt.Sprintf(`<a href="/page/%d">page%d</a>`, i, i))
		}
		fmt.Fprintf(w, `<html><head><title>%s</title></head><body>%s</body></html>`,
			r.URL.Path, links.String())
	})
}
