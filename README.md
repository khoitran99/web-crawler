# Web Crawler

A scalable, distributed web crawler designed for search engine indexing, capable of collecting 1 billion pages per month.

## Implementation Status

| Phase | Description | Status |
|-------|-------------|--------|
| **Phase 1** | Backend crawler pipeline | ✅ Complete |
| **Phase 2** | REST API + WebSocket server | ✅ Complete |
| **Phase 3** | React monitoring dashboard | ✅ Complete |

---

## Requirements

### Functional
- Crawl and store HTML pages from the web
- Deduplicate content — pages with duplicate content are ignored
- Support seed URL input and recursive link discovery
- Store crawled HTML for 5 years

### Non-Functional
- **Scalability**: Parallel crawling across distributed workers (~400 QPS steady, ~800 QPS peak)
- **Storage**: ~500 TB/month → 30 PB over 5 years
- **Robustness**: Handles bad HTML, unresponsive servers, crashes, and malicious links
- **Politeness**: Rate-limits requests per host to avoid flooding servers
- **Extensibility**: Pluggable module design to support new content types with minimal changes

## Back-of-the-Envelope Estimates

| Metric | Value |
|--------|-------|
| Pages per month | 1 billion |
| Average QPS | ~400 pages/sec |
| Peak QPS | ~800 pages/sec |
| Average page size | 500 KB |
| Storage per month | ~500 TB |
| Total storage (5 years) | ~30 PB |

---

## High-Level Architecture

```
Seed URLs → URL Frontier → HTML Downloader → Content Parser → Content Seen?
                ↑               ↑ DNS cache                       │      │
                │                                           (dup) │      │ (new)
                │                                        discard  │      ▼
                │                                                 Content Storage
                │                                                       │
                │                                    ┌──── Extension Module ────┐
                │                                    │  LinkExtractor | ...      │
                │                                    └──────────────────────────┘
                │                                                       │
                │                                                  URL Filter
                │                                                       │
                └──────────────────────────────── URL Seen? (Bloom filter)
                                                                        │
                                                               PostgreSQL (audit)
```

### Crawl Workflow

1. Seed URLs loaded from `seeds.txt` into the URL Frontier
2. HTML Downloader fetches URLs (after robots.txt check and DNS resolution)
3. Content Parser validates and tokenises the HTML
4. **Content Seen?** deduplicates by SHA-256 body hash (Redis)
5. New pages stored as gzip-compressed files on disk, keyed by content hash
6. **Link Extractor** resolves outbound links to absolute URLs
7. **URL Filter** drops non-HTML, blocked extensions, blacklisted domains, and deep URLs
8. **URL Seen?** Bloom filter prevents re-crawling (Redis-backed for durability)
9. New URLs enqueued into the Frontier for the next crawl cycle

---

## Design Deep Dive

### URL Frontier — two-layer design

The Frontier has two completely separate internal layers. URLs flow through **front queues first, then back queues**.

```
        input URLs
             │
             ▼
       ┌───────────┐
       │Prioritizer│  ← scores by URL depth: priority = max(1, 5−depth)
       └─────┬─────┘
             │
      [f1][f2]...[fn]  ← front queues (priority 1–5)
             │
    ┌──────────────────┐
    │ FrontQueueSelector│  ← biased-random: higher queues picked more often
    └─────────┬────────┘
              │
    ┌─────────┴──────┐   ┌───────────────┐
    │ BackQueueRouter│──▶│ MappingTable  │  host → queue index
    └─────────┬──────┘   └───────────────┘
              │
      [b1][b2]...[bn]     ← back queues (one dedicated FIFO per hostname)
              │
    ┌──────────────────┐
    │BackQueueSelector │  ← worker i drains queue i, enforces politeness_delay
    └─────────┬────────┘
              │
    [Worker 1][Worker 2]...[Worker N]
```

**Frontier persistence**: URLs appended to an on-disk JSON log (`data/frontier.log`). An in-memory ring buffer absorbs high-frequency writes; the buffer is flushed to disk every `frontier.flush_interval`. On startup, the log is replayed — URLs already in URL Seen? are skipped.

### Deduplication

| Check | Where | Mechanism |
|-------|-------|-----------|
| **URL Seen?** | After URL Filter, before Enqueue | Bloom filter (bits-and-blooms) in-process + Redis confirmation |
| **Content Seen?** | After Content Parser, before Storage | SHA-256(body) → Redis `SET NX` with 5-year TTL |

The Bloom filter lives in-process (ns-latency lookups). It is serialized to Redis every 5 minutes so restarts don't lose state. A Redis `EXISTS` call confirms Bloom positives to eliminate false-positives after restarts.

### HTML Downloader

- **robots.txt**: fetched once per host, cached in memory with a configurable TTL. Fail-open on fetch errors.
- **DNS cache**: shared in-process `map[host]IP` with TTL; eliminates 10–200 ms DNS lookups.
- **Retry**: exponential back-off (1s → 2s → 4s, max 3 attempts) on 5xx / timeout. 4xx is permanent, no retry.
- **Body size cap**: responses larger than `downloader.max_body_size` (default 10 MB) are truncated.

### URL Filter Chain

Applied in order; short-circuits on first rejection:

1. `SchemeFilter` — allow only `http://` and `https://`
2. `ExtensionFilter` — drop `.css`, `.js`, `.jpg`, `.png`, `.pdf`, etc.
3. `MaxLengthFilter` — drop URLs longer than `max_url_length` (default 2048)
4. `MaxDepthFilter` — drop URLs deeper than `max_depth` hops from a seed
5. `BlacklistFilter` — drop URLs whose hostname is in `domain_blacklist` table
6. `SpiderTrapFilter` — auto-blacklist hosts that generate more than `spider_trap_threshold` URLs

---

## Tech Stack

### Backend (Phase 1 — implemented)

| Layer | Technology | Version |
|-------|-----------|---------|
| Language | Go | 1.18 |
| Worker pool | `golang.org/x/sync/errgroup` | v0.3.0 |
| PostgreSQL driver | `pgx/v4` | v4.18.1 |
| Redis client | `go-redis/v9` | v9.3.1 |
| HTML parser | `golang.org/x/net/html` | v0.15.0 |
| Bloom filter | `bits-and-blooms/bloom/v3` | v3.7.0 |
| robots.txt parser | `temoto/robotstxt` | v1.1.2 |
| Config | `spf13/viper` (YAML + env vars) | v1.16.0 |
| LRU cache | `hashicorp/golang-lru/v2` | v2.0.7 |
| Logging | custom JSON logger (`internal/logger`) | — |

### Backend (Phase 2 — implemented)

| Layer | Technology | Version |
|-------|-----------|---------|
| HTTP router | `go-chi/chi/v5` | v5.1.0 |
| WebSocket | `gorilla/websocket` | v1.5.3 |

### Frontend (Phase 3 — implemented)

| Layer | Technology | Version |
|-------|-----------|---------|
| Framework | React 18 + Vite | React 19, Vite 8 |
| Data fetching | TanStack Query v5 | v5.100 |
| Charting | Recharts | v3.8 |
| Icons | Lucide React | v1.16 |
| Styling | Tailwind CSS v3 | v3.4 |
| Language | TypeScript | v6 |
| Tests | Vitest | v4.1 |

### Data Stores

| Store | Dev | Production | Owns |
|-------|-----|-----------|------|
| Hot dedup + Bloom filter | Redis (port 6379) | AWS ElastiCache | Content hashes, URL Bloom filter |
| Metadata + audit | PostgreSQL (port 5434) | AWS RDS | Blacklist, error logs, crawl stats |
| Raw HTML | Local disk (`data/html/`) | AWS S3 | Gzip-compressed files keyed by SHA-256 |

---

## REST API Reference (Phase 2)

The crawler starts an HTTP server (default `:8080`) alongside the crawl workers.

### Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/health` | Liveness check |
| `GET` | `/api/v1/crawler/state` | Current crawler state + live counters |
| `POST` | `/api/v1/crawler/control` | Pause / resume / stop the crawler |
| `GET` | `/api/v1/stats/history` | Crawl stats time-series (last N minutes) |
| `GET` | `/api/v1/blacklist` | List blacklisted domains |
| `POST` | `/api/v1/blacklist` | Add a domain to the blacklist |
| `DELETE` | `/api/v1/blacklist/{domain}` | Remove a domain from the blacklist |
| `GET` | `/api/v1/errors` | Recent crawl errors (paginated) |
| `GET` | `/ws/metrics` | WebSocket — live MetricsSnapshot push every 1s |

### Crawler Control

```bash
# Pause all workers
curl -X POST http://localhost:8080/api/v1/crawler/control \
  -H "Content-Type: application/json" \
  -d '{"action":"pause"}'

# Resume
curl -X POST http://localhost:8080/api/v1/crawler/control \
  -d '{"action":"start"}'

# Stop permanently
curl -X POST http://localhost:8080/api/v1/crawler/control \
  -d '{"action":"stop"}'
```

### Blacklist Management

```bash
# Add a domain
curl -X POST http://localhost:8080/api/v1/blacklist \
  -H "Content-Type: application/json" \
  -d '{"domain":"spamsite.com","reason":"spider trap"}'

# Remove a domain
curl -X DELETE http://localhost:8080/api/v1/blacklist/spamsite.com

# List all
curl http://localhost:8080/api/v1/blacklist
```

### WebSocket Metrics Payload

The `/ws/metrics` endpoint pushes a JSON snapshot every second:

```json
{
  "timestamp":       "2026-05-21T05:30:44Z",
  "qps":             18.4,
  "pages_total":     1024,
  "pages_deduped":   87,
  "urls_discovered": 5312,
  "errors":          3,
  "frontier_depth":  820,
  "active_workers":  10
}
```

---

## Monitoring Dashboard (Phase 3)

A React SPA served at `http://localhost:5173` (dev) or built to `web/dist/` (production).

### Pages

| Page | Route | Description |
|------|-------|-------------|
| **Overview** | default | Live QPS line chart, frontier depth chart, 8 stat cards. Powered by WebSocket feed — updates every second without polling. |
| **Control Panel** | control | Pause / Resume / Stop crawler via API. Shows live QPS gauge and current state badge. |
| **Blacklist Manager** | blacklist | Table of blocked domains with add-domain form and per-row remove button. Optimistic updates via TanStack Query mutations. |
| **Error Log** | errors | Paginated table of crawl errors with URL, error type, HTTP status, and timestamp. |

### Tech Highlights

- **WebSocket hook** (`useLiveMetrics`): maintains a 60-point rolling history window; auto-reconnects after disconnect.
- **TanStack Query**: all REST data is cached and invalidated on mutations (e.g. adding to blacklist immediately refreshes the list).
- **Vite proxy**: `/api` and `/ws` are proxied to `localhost:8080` in dev, so no CORS configuration is needed.

---

## Project Structure

```
web-crawler/
├── cmd/
│   ├── crawler/main.go         # entry point: constructor injection + signal handling
│   └── migrate/main.go         # database migration runner (up / down)
├── internal/
│   ├── model/
│   │   ├── types.go            # URL, Page, ParsedPage, MetricsSnapshot
│   │   └── interfaces.go       # Frontier, Downloader, Parser, ContentChecker, URLChecker,
│   │                           #   ContentStore, Handler, URLFilter, ErrorLogger, Metrics
│   ├── config/config.go        # Viper loader; all config structs
│   ├── logger/logger.go        # minimal JSON structured logger (Go 1.18 compatible)
│   ├── normalizer/
│   │   ├── normalizer.go       # URL canonicalisation (lowercase, port strip, ../ resolve)
│   │   └── normalizer_test.go
│   ├── filter/
│   │   ├── filter.go           # Chain + 6 filter implementations
│   │   └── filter_test.go
│   ├── dedup/
│   │   ├── url_seen.go         # Bloom filter + Redis (URL dedup)
│   │   ├── content_seen.go     # SHA-256 + Redis SET NX (content dedup)
│   │   └── dedup_test.go
│   ├── storage/
│   │   ├── local.go            # LocalStore: gzip + atomic write + LRU cache
│   │   ├── local_test.go
│   │   └── error_logger.go     # ErrorLogger → PostgreSQL
│   ├── frontier/
│   │   ├── priority.go         # Prioritizer (DepthScorer) + FrontQueueSelector
│   │   ├── politeness.go       # MappingTable + BackQueueRouter + BackQueueSelector
│   │   ├── storage.go          # append-only log + in-memory buffer
│   │   ├── frontier.go         # Frontier: wires priority → politeness
│   │   └── frontier_test.go
│   ├── downloader/
│   │   ├── dns.go              # DNSCache (TTL + RWMutex)
│   │   ├── robots.go           # RobotsCache (temoto + fail-open)
│   │   ├── client.go           # HTTP client (timeout + redirect cap + User-Agent)
│   │   ├── downloader.go       # Downloader: robots → DNS → fetch → retry
│   │   └── downloader_test.go
│   ├── parser/
│   │   ├── parser.go           # HTMLParser (x/net/html tokenizer + recover)
│   │   └── parser_test.go
│   ├── extractor/
│   │   ├── handler.go          # Handler interface + Dispatcher
│   │   ├── link_extractor.go   # LinkExtractor (relative → absolute URL resolution)
│   │   └── extractor_test.go
│   ├── crawler/
│   │   ├── crawler.go          # pipeline orchestrator + errgroup worker pool
│   │   ├── metrics.go          # AtomicMetrics (Go 1.18 sync/atomic)
│   │   └── controller.go       # CrawlerController (pause/resume/stop)
│   ├── db/db.go                # type-safe PostgreSQL access (pgx/v4)
│   └── api/
│       ├── server.go           # chi router + CORS middleware
│       ├── ws.go               # WebSocket Hub + broadcast loop
│       ├── handlers.go         # REST: /stats, /blacklist, /errors, /control
│       └── handlers_test.go
├── db/
│   ├── migrations/001_initial.sql
│   └── queries/                # SQL query files (blacklist, errors)
├── tests/integration/
│   └── pipeline_test.go        # end-to-end tests (Redis + PostgreSQL)
├── web/                        # React monitoring dashboard
│   ├── src/
│   │   ├── types/index.ts      # MetricsSnapshot, BlacklistEntry, ErrorLogEntry, etc.
│   │   ├── hooks/
│   │   │   ├── useLiveMetrics.ts # WebSocket hook: 60-point rolling history
│   │   │   └── useApi.ts         # TanStack Query hooks for all REST endpoints
│   │   ├── pages/
│   │   │   ├── Overview.tsx      # QPS/depth charts + 8 stat cards
│   │   │   ├── BlacklistManager.tsx # Add/remove domains
│   │   │   ├── ErrorLog.tsx      # Paginated error table
│   │   │   └── ControlPanel.tsx  # Pause/resume/stop + live QPS
│   │   ├── App.tsx               # Sidebar nav + QueryClientProvider
│   │   └── test/                 # Vitest tests (useLiveMetrics, Overview, Blacklist)
│   ├── vite.config.ts            # proxy /api + /ws → :8080, vitest config
│   ├── tailwind.config.js
│   └── package.json
├── config/config.yaml          # all defaults; env var override support
├── docker-compose.yml          # Redis :6379, PostgreSQL :5434
├── Makefile
├── seeds.txt
└── go.mod                      # Go 1.18, all deps pinned
```

---

## Getting Started

### Prerequisites

- Go 1.18+
- Docker + Docker Compose

### 1. Start local services

```bash
docker-compose up -d
# Redis       → localhost:6379
# PostgreSQL  → localhost:5434
```

### 2. Run database migrations

```bash
go run cmd/migrate/main.go up
```

### 3. Start the crawler + API server

```bash
go run cmd/crawler/main.go --seeds seeds.txt --workers 10
# Crawler workers start immediately
# REST API + WebSocket hub on :8080
```

The crawler will:
- Load URLs from `seeds.txt` into the two-layer frontier
- Fetch pages (respecting robots.txt and politeness delay)
- Store gzip-compressed HTML in `data/html/{hash[0:2]}/{hash[2:4]}/{hash}.html.gz`
- Deduplicate via Bloom filter (URLs) and SHA-256 (content)
- Log all events as JSON to stdout
- Persist Bloom filter to Redis every 5 minutes
- Flush frontier log to `data/frontier.log` every 30 seconds
- Expose REST API at `http://localhost:8080/api/v1/`
- Push live metrics over WebSocket at `ws://localhost:8080/ws/metrics`

### 4. Start the dashboard (optional)

```bash
cd web && npm install && npm run dev
# Dashboard → http://localhost:5173
```

---

## Development

```bash
# ── Backend ────────────────────────────────────────────────────────────────
go mod tidy                            # install Go deps
go build ./cmd/...                     # compile all binaries
go test ./internal/... -race -count=1  # unit tests (no external services needed)

# Integration tests (docker-compose up -d first)
POSTGRES_DSN="postgres://crawler:crawler@127.0.0.1:5434/webcrawler?sslmode=disable" \
  go test ./tests/integration/... -v -timeout 90s

golangci-lint run ./...                # lint

# ── Frontend ───────────────────────────────────────────────────────────────
cd web
npm install              # install deps
npm run dev              # dev server → http://localhost:5173
npm test                 # Vitest unit tests (12 tests)
npm run build            # production build → web/dist/
```

---

## Configuration

All values in `config/config.yaml`. Every key is overridable via environment variable (e.g. `REDIS_ADDR=...`, `CRAWLER_WORKERS=50`).

| Parameter | Default | Description |
|-----------|---------|-------------|
| `crawler.workers` | 10 | Parallel worker goroutines |
| `crawler.max_depth` | 10 | Maximum link-follow depth per seed |
| `crawler.max_url_length` | 2048 | URL length cap (spider trap prevention) |
| `crawler.spider_trap_threshold` | 10000 | Per-domain URL discovery cap |
| `downloader.page_timeout` | 10s | Hard HTTP request timeout |
| `downloader.max_redirects` | 5 | Redirect hop limit |
| `downloader.politeness_delay` | 1s | Delay between requests to the same host |
| `downloader.user_agent` | `WebCrawler/1.0` | HTTP User-Agent header |
| `downloader.dns_cache_ttl` | 1h | DNS entry TTL |
| `downloader.robots_cache_ttl` | 24h | robots.txt cache TTL per host |
| `downloader.max_body_size` | 10485760 | Max response body size (10 MB) |
| `frontier.num_priority_queues` | 5 | Number of priority (front) queues |
| `frontier.num_back_queues` | 100 | Number of politeness (back) queues |
| `frontier.buffer_size` | 10000 | In-memory frontier buffer capacity |
| `frontier.flush_interval` | 30s | Frontier log flush cadence |
| `frontier.log_path` | `data/frontier.log` | Frontier persistence file |
| `dedup.bloom_capacity` | 1_000_000_000 | Bloom filter expected URL count |
| `dedup.bloom_fp_rate` | 0.001 | Bloom filter false-positive rate (~1.8 GB) |
| `dedup.bloom_persist_interval` | 5m | How often Bloom filter is saved to Redis |
| `storage.backend` | `local` | `local` or `s3` |
| `storage.html_path` | `data/html` | Local HTML storage root |
| `storage.lru_cache_size` | 10000 | In-memory LRU entry count for reads |
| `redis.addr` | `localhost:6379` | Redis address |
| `postgres.dsn` | `postgres://crawler:crawler@127.0.0.1:5434/webcrawler?sslmode=disable` | PostgreSQL DSN |

---

## Test Results (All Phases)

```
ok  github.com/web-crawler/internal/dedup        (Hash, ContentKey, URLKey)
ok  github.com/web-crawler/internal/downloader   (Success, RobotsDisallow, 5xxRetry, 404NoRetry, NonHTML)
ok  github.com/web-crawler/internal/extractor    (RelativeURLs, Deduplication, InvalidHref, Dispatcher)
ok  github.com/web-crawler/internal/filter       (Scheme, Extension, MaxLength, MaxDepth, Chain)
ok  github.com/web-crawler/internal/frontier     (DepthScorer, Priority, MappingTable, Storage)
ok  github.com/web-crawler/internal/normalizer   (12 subtests: lowercase, port strip, ../ resolve, fragment, query)
ok  github.com/web-crawler/internal/parser       (ValidHTML, MalformedNoPanic, EmptyBody, SkipFragmentJS)
ok  github.com/web-crawler/internal/storage      (Store, GzipRoundtrip, PathSharding, LRUCache)
ok  github.com/web-crawler/internal/api          (Health, Blacklist CRUD, StatsHistory, Errors, Control, CrawlerState)
--- integration (Go) ---
PASS  TestFullPipeline       5 pages crawled, 1 deduped, 5 discovered, 0 errors
PASS  TestContentDedup       1 stored, 1 deduped (same HTML body at /a and /b)
PASS  TestRobotsExclusion    /public crawled, /private/secret blocked by robots.txt
PASS  TestURLDedup           1 download for a twice-enqueued URL
--- frontend (Vitest) ---
PASS  useLiveMetrics (5)     connected state, history accumulation, 60-point cap, malformed JSON
PASS  Overview (3)           stat cards render, Live badge, QPS value from snapshot
PASS  BlacklistManager (4)   domain list, count badge, add form submit, remove button
```

---

## Architecture Design Diagrams

Interactive concurrency model diagrams are available at:
```
docs/concurrency.html
```
Open with `npx serve docs` or any static file server.

---

## References

- [Mercator: A scalable, extensible web crawler](https://dl.acm.org/doi/10.1023/A:1019213109274) — Heydon & Najork, 1999
- [Web Crawling Survey](http://infolab.stanford.edu/~olston/publications/crawling_survey.pdf) — Olston & Najork
- [The PageRank Citation Ranking](http://ilpubs.stanford.edu:8090/422/) — Page, Brin et al., 1998
- [Space/Time Trade-offs in Hash Coding](https://dl.acm.org/doi/10.1145/362686.362692) — Bloom, 1970
- [Google Dynamic Rendering](https://developers.google.com/search/docs/guides/dynamic-rendering)
