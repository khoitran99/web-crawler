# SYSTEM.md — System Architecture

> **Single source of truth** for understanding how the web crawler works end-to-end.
> Read this first before touching any code.

---

## Table of Contents

1. [What This System Does](#1-what-this-system-does)
2. [The Big Picture — One Diagram](#2-the-big-picture--one-diagram)
3. [Data Flow — Step by Step](#3-data-flow--step-by-step)
4. [Repository Map](#4-repository-map)
5. [Package-by-Package Guide](#5-package-by-package-guide)
6. [The URL Frontier — Deep Dive](#6-the-url-frontier--deep-dive)
7. [Deduplication — How Duplicates Are Caught](#7-deduplication--how-duplicates-are-caught)
8. [HTML Storage — How Pages Are Saved](#8-html-storage--how-pages-are-saved)
9. [The API Server and Dashboard](#9-the-api-server-and-dashboard)
10. [Data Models](#10-data-models)
11. [Database Schema](#11-database-schema)
12. [Configuration Reference](#12-configuration-reference)
13. [Concurrency Model](#13-concurrency-model)
14. [Graceful Shutdown](#14-graceful-shutdown)
15. [Extension Points](#15-extension-points)
16. [Technology Decisions](#16-technology-decisions)
17. [Known Limitations](#17-known-limitations)

---

## 1. What This System Does

This is a **distributed web crawler** built for search engine indexing.

| Goal | Target |
|------|--------|
| Pages collected per month | 1 billion |
| Average throughput | ~400 pages/second |
| Peak throughput | ~800 pages/second |
| Storage retention | 5 years (~30 PB) |
| Content crawled | HTML only |

It starts from a list of **seed URLs**, follows links on every page it downloads, and stores the raw HTML on disk. It deliberately avoids downloading the same page twice, respects every website's `robots.txt`, and never floods any single server with too many requests.

---

## 2. The Big Picture — One Diagram

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                         Web Crawler — System Overview                       │
└─────────────────────────────────────────────────────────────────────────────┘

  seeds.txt
      │
      ▼
┌───────────────────────────────────────────────────────────────────────┐
│                          URL Frontier                                 │
│                                                                       │
│  ┌─────────────────────┐        ┌──────────────────────────────────┐ │
│  │   Priority Layer    │──────▶ │       Politeness Layer           │ │
│  │                     │        │                                  │ │
│  │ f1  f2  f3  f4  f5  │        │  b1  b2  b3  ...  bn            │ │
│  │ (high priority)     │        │  (one queue per hostname)        │ │
│  └─────────────────────┘        └──────────────────────────────────┘ │
│  Disk: data/frontier.log  ◀─────── persisted every 30s              │
└───────────────────────────────────────────────────────────────────────┘
          │ URLs (one at a time per host)
          ▼
┌─────────────────────┐
│   HTML Downloader   │◀─── robots.txt cache (24h TTL, fail-open)
│                     │◀─── DNS cache        (1h TTL)
│  retry up to 3×     │     HTTP timeout:    10s
│  back-off: 1→2→4s  │     body cap:        10 MB
└────────┬────────────┘
         │ raw Page{Body, StatusCode, ContentType}
         ▼
┌─────────────────────┐
│   Content Parser    │  uses golang.org/x/net/html tokenizer
│   (never panics)    │  extracts: <title>, <a href>, body text
└────────┬────────────┘
         │ ParsedPage{Title, Links[], BodyText}
         ▼
┌─────────────────────┐     ┌──────────────────────┐
│   Content Seen?     │─YES─▶   DISCARD (duplicate) │
│   SHA-256 → Redis   │     └──────────────────────┘
└────────┬────────────┘
         │ NO (new content)
         ▼
┌──────────────────────────┐
│   Content Storage        │  data/html/{h[0:2]}/{h[2:4]}/{hash}.html.gz
│   (gzip + atomic write)  │  LRU cache: 10,000 pages in memory
│   LRU read cache         │
└────────┬─────────────────┘
         │
         ▼
┌─────────────────────────────────┐
│      Extension Module           │
│                                 │
│   [LinkExtractor]               │  resolves relative → absolute URLs
│   (more handlers plug in here)  │
└────────┬────────────────────────┘
         │ []string of discovered raw URLs
         ▼
┌─────────────────────┐
│    URL Filter        │  SchemeFilter  → http/https only
│    (chain pattern)   │  ExtensionFilter → drop .css .js .jpg ...
│                      │  MaxLengthFilter → drop URLs > 2048 chars
│                      │  MaxDepthFilter  → drop depth > 10
│                      │  BlacklistFilter → drop blacklisted domains
│                      │  SpiderTrapFilter→ auto-blacklist runaway domains
└────────┬─────────────┘
         │ allowed URLs
         ▼
┌─────────────────────┐     ┌──────────────────────┐
│   URL Seen?         │─YES─▶   DISCARD (visited)   │
│   Bloom + Redis     │     └──────────────────────┘
└────────┬────────────┘
         │ NO (new URL)
         │  Mark as seen → Enqueue back to Frontier
         └──────────────────────────────────────────────────┐
                                                             │
                                                     (cycle continues)
```

---

## 3. Data Flow — Step by Step

A URL goes through **exactly these 11 steps** every time it is processed. Understanding this sequence is the key to understanding the entire system.

```
Step  Who does it         What happens
────  ──────────────────  ─────────────────────────────────────────────────────
 1    main.go             Read seeds.txt → normalize each URL → Enqueue into Frontier

 2    Frontier            URL sits in a priority queue (scored by depth).
                          A transfer goroutine moves it to the correct back queue
                          for its hostname.

 3    Worker goroutine    Calls frontier.Dequeue(ctx).
                          Politeness delay is enforced here — at least 1 second
                          must pass between consecutive requests to the same host.

 4    Downloader          robots.txt check → DNS lookup → HTTP GET
                          Transient errors (5xx, 429) retry up to 3 times.
                          Permanent errors (4xx) are logged and dropped.

 5    Parser              Raw HTML → tokens → extracts title, href links, body text.
                          Panics are caught with defer/recover; partial results returned.

 6    ContentChecker      SHA-256(body) → Redis EXIST.
                          Duplicate body? → discard. New body? → continue.

 7    ContentStore        Compress body (gzip) → write to data/html/{sharded path}.
                          Atomic write (temp file + rename) prevents partial files.
                          Add hash to Redis (content:{sha256} = 1, TTL 5 years).

 8    LinkExtractor       Resolve each href relative to the page's base URL.
                          Deduplicate links within the page.

 9    URLFilter           Run the URL through the full filter chain.
                          First rejection wins (chain short-circuits).

10    URLChecker          Bloom filter check (in-memory, ~ns).
                          If Bloom says "maybe seen" → confirm with Redis (eliminates
                          false positives after a restart).
                          Already seen? → drop. New? → mark in both Bloom and Redis.

11    Frontier.Enqueue    New URL is scored, pushed into the correct priority queue,
                          and appended to frontier.log on disk.
```

---

## 4. Repository Map

```
web-crawler/
│
├── cmd/
│   ├── crawler/main.go       ← ENTRY POINT: wires all components, starts crawler + API
│   └── migrate/main.go       ← Creates/drops all database tables
│
├── internal/                 ← All application logic lives here
│   ├── model/                ← Shared types + ALL inter-package interfaces (read first)
│   │   ├── types.go          ← URL, Page, ParsedPage, MetricsSnapshot structs
│   │   └── interfaces.go     ← Frontier, Downloader, Parser, ContentChecker, etc.
│   │
│   ├── config/               ← Viper config loader (YAML file + env var overrides)
│   ├── logger/               ← Minimal JSON structured logger (stdlib-only)
│   ├── normalizer/           ← URL canonicalisation (lowercase, strip ports/fragments)
│   │
│   ├── frontier/             ← The URL queue — the heart of the crawler
│   │   ├── frontier.go       ← Public Frontier type that wires all layers together
│   │   ├── priority.go       ← Front queues: Prioritizer + FrontQueueSelector
│   │   ├── politeness.go     ← Back queues: BackQueueRouter + BackQueueSelector
│   │   └── storage.go        ← Disk persistence: append-only log + in-memory buffer
│   │
│   ├── downloader/           ← Everything needed to fetch one page
│   │   ├── downloader.go     ← Download(): robots → DNS → HTTP → retry
│   │   ├── client.go         ← http.Client with timeout + redirect cap + User-Agent
│   │   ├── dns.go            ← In-memory DNS cache with TTL
│   │   └── robots.go         ← robots.txt cache with TTL + fail-open
│   │
│   ├── parser/               ← HTML tokenizer; safe against malformed HTML
│   │
│   ├── dedup/                ← Two independent deduplication checks
│   │   ├── url_seen.go       ← URL dedup: Bloom filter (in-memory) + Redis (durable)
│   │   └── content_seen.go   ← Content dedup: SHA-256 → Redis SET NX
│   │
│   ├── filter/               ← URL filter chain (chain-of-responsibility pattern)
│   │
│   ├── extractor/            ← Extension Module: pluggable post-parse handlers
│   │   ├── handler.go        ← Handler interface + Dispatcher
│   │   └── link_extractor.go ← Built-in handler: resolve + deduplicate hrefs
│   │
│   ├── storage/              ← Persist HTML to disk; log errors to PostgreSQL
│   │   ├── local.go          ← LocalStore: gzip + atomic write + LRU cache
│   │   └── error_logger.go   ← Writes crawl errors to error_logs table
│   │
│   ├── crawler/              ← Pipeline orchestrator + worker pool
│   │   ├── crawler.go        ← Runs N goroutines; each executes the 11-step pipeline
│   │   ├── metrics.go        ← Atomic counters: pages, deduped, discovered, errors
│   │   └── controller.go     ← Pause / Resume / Stop the worker pool via API
│   │
│   ├── api/                  ← REST + WebSocket API server
│   │   ├── server.go         ← chi router, CORS, /health, route registration
│   │   ├── handlers.go       ← REST handlers for stats, blacklist, errors, control
│   │   └── ws.go             ← WebSocket hub: per-client write goroutine, 1s broadcast
│   │
│   └── db/                   ← Hand-written type-safe PostgreSQL access (pgx/v4)
│
├── db/
│   ├── migrations/           ← Raw SQL: CREATE TABLE statements
│   └── queries/              ← SQL queries (reference; code in internal/db/)
│
├── web/                      ← React dashboard (Vite + TypeScript + Tailwind)
│   └── src/
│       ├── hooks/            ← useApi.ts (REST), useLiveMetrics.ts (WebSocket)
│       ├── pages/            ← Overview, BlacklistManager, ErrorLog, ControlPanel
│       └── types/index.ts    ← TypeScript types matching Go JSON structs
│
├── tests/integration/        ← End-to-end tests using real Redis + PostgreSQL
├── config/config.yaml        ← All default configuration values
├── docker-compose.yml        ← Redis (6379) + PostgreSQL (5434) for local dev
├── Makefile                  ← build / test / test-int / lint / run / migrate
└── seeds.txt                 ← Starting URLs for the crawler
```

---

## 5. Package-by-Package Guide

### `internal/model` — The Contract Layer

**Read this package first.** It defines every shared type and every inter-package interface. No package imports another package's concrete types — they only import `model`. This is the main seam that keeps the system extensible and testable.

```go
// Every inter-package relationship looks like this:
type Downloader interface {
    Download(ctx context.Context, u URL) (*Page, error)
}
// The crawler only knows about this interface, never about the concrete *downloader.Downloader
```

### `internal/crawler` — The Orchestrator

Runs `workers` goroutines (default: 10). Each goroutine loops on the 11-step pipeline indefinitely until the context is cancelled. The `errgroup` package coordinates them: if any goroutine returns an error, all others are cancelled.

`Controller` sits alongside the crawler and exposes `Pause()`, `Resume()`, `Stop()` for the API to call. It holds the application-level root context (from `signal.NotifyContext`), so pausing and resuming workers does not interfere with HTTP request lifecycles.

### `internal/frontier` — The URL Queue

The frontier is split into **two independent layers** that run in sequence. This separation is what makes priority and politeness independently tunable:

- **Priority layer** (`priority.go`): decides *which* URL to crawl next.
- **Politeness layer** (`politeness.go`): decides *when* to crawl it, enforcing per-host rate limits.

A third component (`storage.go`) ensures no URLs are lost if the process crashes.

### `internal/downloader` — The HTTP Stack

Three cooperating components:

| Component | Purpose | TTL |
|-----------|---------|-----|
| `DNSCache` | Avoid repeated DNS lookups (10–200 ms each) | 1 hour |
| `RobotsCache` | Avoid re-fetching robots.txt on every request | 24 hours |
| `Downloader` | Orchestrates robots check → DNS → HTTP → retry | Per-request |

The HTTP client has a hard 10-second timeout. Redirects are capped at 5. The `User-Agent` header is injected by a custom `RoundTripper` so it cannot be forgotten.

### `internal/dedup` — Two Independent Dedup Checks

There are two checks that operate at different points in the pipeline:

```
Content Seen?  →  runs AFTER download, BEFORE storage
               →  "Did we already store this exact HTML?"
               →  SHA-256(body) checked against Redis

URL Seen?      →  runs AFTER URL filter, BEFORE re-enqueueing
               →  "Did we already crawl or schedule this URL?"
               →  Bloom filter (fast, ~ns) + Redis confirmation (eliminates FPs)
```

They are kept separate because the same URL can serve different content over time (freshness), and the same content can be served at different URLs (deduplication).

### `internal/filter` — URL Gating

A **chain-of-responsibility**: each filter is applied in sequence; the first rejection terminates the chain. This prevents wasted work on filters later in the chain.

Current filters in application order:

```
SchemeFilter      → reject non-http/https (javascript:, mailto:, ftp:)
ExtensionFilter   → reject .css .js .jpg .pdf .zip etc.
MaxLengthFilter   → reject URLs > 2048 characters
MaxDepthFilter    → reject URLs deeper than 10 hops from a seed
BlacklistFilter   → reject domains in the domain_blacklist table (hot-reloadable)
SpiderTrapFilter  → auto-blacklist domains that generate > 10,000 URLs
```

Adding a new filter requires implementing `model.URLFilter` and adding it to the chain in `main.go`. No other file changes.

### `internal/api` — REST + WebSocket Server

Built on the `chi` router (fully stdlib-compatible middleware). All handlers are methods on `*Server`, which holds all dependencies explicitly.

WebSocket uses a **per-client write goroutine** pattern. Each connected client gets its own `sendCh chan []byte`. The hub broadcasts to all clients by sending to their channels rather than writing directly — this avoids the gorilla/websocket concurrent-write constraint.

### `internal/db` — Database Access

Hand-written type-safe wrappers over `pgx/v4`. This is what `sqlc` would generate automatically in production, but was written by hand here for Go 1.18 compatibility. Every query is raw SQL; there is no ORM, no reflection.

---

## 6. The URL Frontier — Deep Dive

The frontier is the most complex component. Here is the exact flow of a URL through it:

```
Enqueue(url)
    │
    ▼
Prioritizer.Push(url)
    │  DepthScorer assigns priority 1–5 (depth 0 → priority 5, depth 4+ → priority 1)
    ▼
  ┌─────────────────────────────────────────────────────┐
  │ f1 (lowest)  f2    f3    f4    f5 (highest)          │  ← priority queues
  │ chan depth=10000, one goroutine-safe channel per level│
  └─────────────────────────────────────────────────────┘
         │  transferLoop goroutine reads these
         ▼
BackQueueRouter.Route(url)
    │  MappingTable: hostname → queue index (least-loaded assignment)
    │  All URLs from the same host always go to the same back queue
    ▼
  ┌───────────────────────────────────────────────────────┐
  │ b1  b2  b3  ...  bn   (100 back queues by default)   │  ← politeness queues
  │ one dedicated FIFO per hostname                       │
  └───────────────────────────────────────────────────────┘
         │  workers call TryDequeue() in a round-robin scan
         ▼
BackQueueSelector.TryDequeue(workerID)
    │  Enforces politeness_delay: waits until ≥ 1s since last request to this host
    ▼
Worker receives the URL → begins 11-step pipeline

Storage (disk log):
    Every Enqueue() also appends the URL to data/frontier.log (JSON, one per line).
    On startup, Replay() reads this log and re-enqueues any URL not yet seen.
    The buffer flushes to disk every 30 seconds and on Close().
```

**Why two layers?** Priority (which URL to crawl) and politeness (when to crawl it) are completely orthogonal. Merging them into one queue would make both harder to tune. The front queues control ordering; the back queues control rate.

---

## 7. Deduplication — How Duplicates Are Caught

### URL Deduplication (preventing re-crawling)

```
URL comes out of the filter chain
         │
         ▼
Bloom filter test (in-memory, ~10 ns)
         │
    ┌────┴──────────────────────────────────────────┐
    │ Definitely NOT in filter                       │ Possibly in filter
    │ (no false negatives possible)                  │
    ▼                                                ▼
 Mark in Bloom + Redis SET url:{sha256}=1   Redis EXISTS url:{sha256}
 Enqueue to Frontier                               │
                                              ┌────┴──────────┐
                                              │ Key exists     │ Key missing (FP)
                                              │ (truly seen)   │ (Bloom false positive)
                                              ▼                ▼
                                           DROP           Mark + Enqueue
```

**Why two layers?**
- The Bloom filter alone would lose its state on restart (in-memory only).
- Redis alone would add a network round-trip (200 µs) for every URL, even definitively new ones.
- Together: in-memory speed for new URLs; Redis accuracy for anything the Bloom thinks it has seen.

**Bloom filter parameters:**
- Capacity: 1 billion URLs
- False-positive rate: 0.1%
- Memory: ~1.8 GB at 1B URLs
- The filter is serialised to Redis every 5 minutes so it survives restarts.

### Content Deduplication (preventing duplicate storage)

```
SHA-256(page.Body) → hex string (64 chars)
         │
         ▼
Redis: GET content:{hash}
         │
    ┌────┴─────────────────────┐
    │ Key exists (duplicate)   │ Key missing (new)
    ▼                          ▼
 DISCARD page             Redis: SET content:{hash} 1 EX 5years
 (increment dedup counter) Write page to disk
```

~30% of web pages are exact duplicates (mirror sites, scrapers). This check alone avoids storing roughly 300 million redundant files per billion pages.

---

## 8. HTML Storage — How Pages Are Saved

Every unique HTML page is saved as a gzip-compressed file on disk. Files are **sharded** into subdirectories to avoid filesystem inode limits (a flat directory with 1 billion files would be unusable).

```
Content hash (SHA-256, 64 hex chars):
  2a4f8bc3d1e7...

Stored at:
  data/html / 2a / 4f / 2a4f8bc3d1e7....html.gz
              ↑     ↑
              hash[0:2]  hash[2:4]
              (first dir)  (second dir)
```

**Write is atomic:** the file is written to `{path}.tmp`, then renamed to its final path. A crash mid-write leaves only a `.tmp` file, which is cleaned up on the next write of the same URL. The final file is either complete or absent — never partial.

**LRU cache:** 10,000 recently-accessed pages are kept in memory (configurable). A second read of a popular page costs zero disk I/O.

---

## 9. The API Server and Dashboard

### REST Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| `GET` | `/health` | Service health check |
| `GET` | `/api/v1/crawler/state` | Current state + live counters |
| `POST` | `/api/v1/crawler/control` | `{"action":"pause\|start\|stop"}` |
| `GET` | `/api/v1/stats/history?minutes=60` | Historical crawl stats from PostgreSQL |
| `GET` | `/api/v1/blacklist` | List all blacklisted domains |
| `POST` | `/api/v1/blacklist` | `{"domain":"...","reason":"..."}` — add & hot-reload |
| `DELETE` | `/api/v1/blacklist/{domain}` | Remove domain |
| `GET` | `/api/v1/errors?limit=50&offset=0` | Paginated crawl error log |

### WebSocket — `/ws/metrics`

The server pushes one JSON snapshot **every second** to every connected client. There is no request — clients connect and receive a stream.

```json
{
  "timestamp":      "2026-05-21T06:00:00Z",
  "qps":            2.4,
  "pages_total":    142857,
  "pages_deduped":  38120,
  "urls_discovered": 894023,
  "errors":         312,
  "frontier_depth": 22419,
  "active_workers": 10
}
```

Each connected client has a **dedicated write goroutine** reading from a buffered `chan []byte`. The hub sends to each channel (never writes directly), so a slow client never blocks the broadcast loop.

### React Dashboard Pages

| Page | Path | Data source |
|------|------|------------|
| Overview | `/` | WebSocket (live) + REST history (TanStack Query) |
| Blacklist Manager | `/blacklist` | REST CRUD (TanStack Query mutations) |
| Error Log | `/errors` | REST paginated (TanStack Query) |
| Control Panel | `/control` | REST state + WebSocket workers count |

The dashboard talks to the API via the Vite dev proxy (`/api` and `/ws` → `localhost:8080`), so there are no CORS issues in development.

---

## 10. Data Models

### Core Go structs (shared across all packages via `internal/model`)

```go
// URL — everything needed to crawl and deduplicate a URL
type URL struct {
    Raw        string   // original href value, unmodified
    Normalized string   // canonical form (lowercase, no default port, no fragment)
    Host       string   // hostname only, used for politeness routing
    Depth      int      // link hops from the nearest seed URL
    Priority   int      // 1 (lowest) to 5 (highest); set by the Prioritizer
}

// Page — the raw HTTP response
type Page struct {
    URL         URL
    Body        []byte    // raw HTML bytes (capped at 10 MB)
    StatusCode  int
    ContentType string
    FetchedAt   time.Time
}

// ParsedPage — output of the HTML parser
type ParsedPage struct {
    URL      URL
    Title    string     // text content of <title>
    Links    []string   // raw href values (not yet resolved to absolute)
    BodyText string     // concatenated visible text (for future full-text indexing)
}

// MetricsSnapshot — broadcast over WebSocket every second
type MetricsSnapshot struct {
    Timestamp      time.Time
    QPS            float64
    PagesTotal     int64
    PagesDeduped   int64
    URLsDiscovered int64
    Errors         int64
    FrontierDepth  int
    ActiveWorkers  int
}
```

### How URL becomes Normalized

The normalizer applies these transformations in order:

| Rule | Example |
|------|---------|
| Lowercase scheme + host | `HTTP://Example.COM` → `http://example.com` |
| Remove default port | `https://example.com:443/` → `https://example.com/` |
| Resolve `../` segments | `/a/b/../c` → `/a/c` |
| Strip fragment | `/page#section` → `/page` |
| Preserve query string | `/search?q=go` stays as-is |
| Reject non-http/s | `ftp://`, `javascript:` → error |

---

## 11. Database Schema

PostgreSQL (port 5434 locally, RDS in production). All tables are created by `cmd/migrate/main.go up`.

### `error_logs`

Stores every fetch or parse failure. Used by the dashboard Error Log page and for debugging.

| Column | Type | Description |
|--------|------|-------------|
| `id` | `BIGSERIAL` | Auto-incrementing primary key |
| `url` | `TEXT` | The normalized URL that failed |
| `host` | `TEXT` | Hostname (indexed — queries filter by host) |
| `error_type` | `TEXT` | `fetch`, `parse`, `timeout`, `robots`, `spider_trap` |
| `status_code` | `INT` | HTTP status code if available (0 otherwise) |
| `message` | `TEXT` | Error message string |
| `occurred_at` | `TIMESTAMPTZ` | When the error happened (indexed DESC) |

### `domain_blacklist`

Operator-managed table. The `BlacklistFilter` reads this at startup and re-reads every 5 minutes. The API can add/remove entries at runtime without restarting.

| Column | Type | Description |
|--------|------|-------------|
| `id` | `BIGSERIAL` | Primary key |
| `domain` | `TEXT UNIQUE` | Hostname to block (e.g. `spamsite.com`) |
| `reason` | `TEXT` | Why it was blacklisted |
| `added_at` | `TIMESTAMPTZ` | When it was added |

### `crawl_stats`

Time-series snapshots written by the WebSocket hub every second. Used by the Overview chart and stats history endpoint.

| Column | Type | Description |
|--------|------|-------------|
| `id` | `BIGSERIAL` | Primary key |
| `recorded_at` | `TIMESTAMPTZ` | Snapshot time (indexed DESC) |
| `qps` | `FLOAT` | Pages per second at snapshot time |
| `pages_total` | `BIGINT` | Cumulative pages stored |
| `pages_deduped` | `BIGINT` | Cumulative duplicates dropped |
| `urls_discovered` | `BIGINT` | Cumulative new URLs found |
| `errors` | `BIGINT` | Cumulative errors |
| `frontier_depth` | `INT` | URLs currently queued in the frontier |
| `active_workers` | `INT` | Goroutines actively downloading |

---

## 12. Configuration Reference

All settings live in `config/config.yaml`. Every key can be overridden with an environment variable by uppercasing it and replacing dots with underscores (e.g. `REDIS_ADDR=...`, `CRAWLER_WORKERS=50`).

### `crawler` — Worker pool

| Key | Default | Effect |
|-----|---------|--------|
| `workers` | 10 | Number of parallel download goroutines |
| `max_depth` | 10 | Drop URLs more than 10 hops from a seed |
| `max_url_length` | 2048 | Drop URLs longer than 2048 bytes |
| `spider_trap_threshold` | 10000 | Auto-blacklist host after discovering this many URLs |

### `downloader` — HTTP + DNS + robots.txt

| Key | Default | Effect |
|-----|---------|--------|
| `page_timeout` | `10s` | Abort HTTP request after this long |
| `max_redirects` | 5 | Abort redirect chain after this many hops |
| `politeness_delay` | `1s` | Minimum gap between requests to the same host |
| `user_agent` | `WebCrawler/1.0` | Sent in every HTTP request header |
| `dns_cache_ttl` | `1h` | How long to cache DNS lookups |
| `robots_cache_ttl` | `24h` | How long to cache robots.txt per host |
| `max_body_size` | 10485760 (10 MB) | Truncate response body at this size |

### `frontier` — URL queue

| Key | Default | Effect |
|-----|---------|--------|
| `num_priority_queues` | 5 | Number of priority levels (f1…f5) |
| `num_back_queues` | 100 | Max distinct hosts in memory simultaneously |
| `buffer_size` | 10000 | In-memory buffer before flushing to disk |
| `flush_interval` | `30s` | How often the buffer is written to disk |
| `log_path` | `data/frontier.log` | On-disk persistence file |

### `dedup` — Deduplication

| Key | Default | Effect |
|-----|---------|--------|
| `bloom_capacity` | 1,000,000,000 | Expected number of unique URLs (affects memory) |
| `bloom_fp_rate` | 0.001 (0.1%) | False-positive rate (~1.8 GB at 1B URLs) |
| `bloom_persist_interval` | `5m` | How often Bloom filter is serialised to Redis |

### `storage` — HTML files

| Key | Default | Effect |
|-----|---------|--------|
| `backend` | `local` | `local` = disk, `s3` = AWS S3 |
| `html_path` | `data/html` | Root directory for local storage |
| `lru_cache_size` | 10000 | Pages held in memory for fast re-reads |

### `redis` / `postgres` / `api` / `logging`

| Key | Default |
|-----|---------|
| `redis.addr` | `localhost:6379` |
| `postgres.dsn` | `postgres://crawler:crawler@127.0.0.1:5434/webcrawler?sslmode=disable` |
| `api.addr` | `:8080` |
| `api.ws_broadcast_interval` | `1s` |
| `logging.level` | `info` |
| `logging.format` | `json` |

---

## 13. Concurrency Model

Understanding goroutine relationships prevents bugs when modifying the code.

```
main goroutine
│
├── signal.NotifyContext (root context — cancelled on SIGINT/SIGTERM)
│
├── frontier.transferLoop()          ← 1 goroutine, runs forever
│   reads front queues, writes back queues
│
├── frontier.storage.flushLoop()     ← 1 goroutine, flushes every 30s
│
├── dedup.URLChecker.persistLoop()   ← 1 goroutine, saves Bloom to Redis every 5m
│
├── filter.BlacklistFilter.refreshLoop() ← 1 goroutine, reloads PG blacklist every 5m
│
├── crawler.Run() — errgroup of N workers (default: 10)
│   │
│   ├── worker 0: frontier.Dequeue → download → parse → dedup → store → filter → enqueue
│   ├── worker 1: (same loop)
│   ├── ...
│   └── worker N: (same loop)
│
└── api.Server.Start()
    │
    ├── http.Server.ListenAndServe()  ← HTTP request handlers run per-request
    │
    └── hub.run()                     ← 1 goroutine, broadcasts WebSocket snapshots
        │
        └── per WebSocket client:
            ├── readPump goroutine    ← detects disconnects
            └── writePump goroutine   ← drains sendCh, writes to connection
```

### Thread-safety rules

| Component | Synchronisation used |
|-----------|---------------------|
| Bloom filter reads | `sync.RWMutex` — many concurrent readers |
| Bloom filter writes | `sync.Mutex` (exclusive) |
| DNS cache | `sync.RWMutex` |
| robots.txt cache | `sync.RWMutex` |
| MappingTable | `sync.RWMutex` with double-checked locking for assignment |
| BlacklistFilter | `sync.Map` (lock-free reads) |
| SpiderTrapFilter host counters | `sync.atomic.Int64` per host |
| Metrics counters | `sync/atomic` (lock-free) |
| WebSocket hub client set | `sync.RWMutex` |
| frontier.Frontier.closed flag | `sync.Mutex` |
| frontier.storage close guard | `sync.Once` |
| Controller state | `sync.Mutex` |

---

## 14. Graceful Shutdown

When `SIGINT` or `SIGTERM` is received, the application shuts down in this exact sequence:

```
1. signal.NotifyContext cancels the root context

2. crawler.Run() detects ctx.Done()
   → errgroup cancels all worker goroutines
   → each worker finishes its current page (no abrupt mid-page termination)
   → errgroup.Wait() returns (with 30s timeout in main.go)

3. api.Server.Start() detects ctx.Done()
   → http.Server.Shutdown() closes all connections gracefully (5s deadline)
   → hub.run() exits (its loop is ctx-driven)

4. dedup.URLChecker.Persist() is called explicitly
   → Bloom filter snapshot written to Redis

5. frontier.Close() is called explicitly
   → transferLoop goroutine exits
   → storage.Close() waits for flushLoop to complete its final write
   → frontier.log is fully flushed before the file is closed

6. main.go defers: redis.Close(), pgxpool.Close()
```

**Idempotent close:** Both `Frontier.Close()` and `FrontierStorage.Close()` are protected by `sync.Once`, so calling them multiple times (e.g. via `defer` and explicit call) is safe.

---

## 15. Extension Points

The system was designed so new features can be added by implementing an interface and registering it, without modifying existing code.

### Add a new URL Filter

```go
// 1. Implement model.URLFilter
type MyFilter struct { /* your fields */ }
func (f *MyFilter) Allow(ctx context.Context, normalized string, depth int) (bool, error) {
    // your logic here
    return true, nil
}

// 2. Add it to the chain in cmd/crawler/main.go
urlFilter := filter.NewChain(
    &filter.SchemeFilter{},
    // ... existing filters ...
    &MyFilter{},  // ← added here
)
```

### Add a new content handler (Extension Module)

```go
// 1. Implement model.Handler
type ImageDownloader struct { /* your fields */ }
func (h *ImageDownloader) Handle(ctx context.Context, pp *model.ParsedPage) ([]string, error) {
    // process pp.BodyText or pp.Links; return any new URLs to crawl
    return nil, nil
}

// 2. Register it in cmd/crawler/main.go
dispatcher := extractor.NewDispatcher(
    extractor.NewLinkExtractor(),  // existing
    &ImageDownloader{},             // ← new handler
)
```

### Swap the storage backend (e.g. S3 in production)

The `model.ContentStore` interface has two implementations: `storage.LocalStore` (disk) and an S3 implementation. The active backend is chosen at startup based on `config.storage.backend`. No other code changes.

### Swap the priority scorer

The `Prioritizer` accepts a `Scorer` interface. The default `DepthScorer` uses URL depth as a proxy for importance. To use a real PageRank signal:

```go
type PageRankScorer struct { api PageRankClient }
func (s *PageRankScorer) Score(u model.URL) int {
    rank := s.api.Get(u.Host)
    // map rank to 1–5
}
// Pass it to: frontier.NewPrioritizer(n, bufSize, &PageRankScorer{...})
```

---

## 16. Technology Decisions

| Decision | What was chosen | Why |
|----------|----------------|-----|
| Language | Go 1.18 | Goroutines give M:N concurrency — 1000s of workers at ~2 KB each vs ~1 MB/OS thread in Java |
| HTTP router | `chi` | 100% stdlib-compatible; third-party middleware composes without adapters |
| PostgreSQL driver | `pgx/v4` | Binary wire protocol, no reflection; no ORM magic that could run DDL on startup |
| Redis client | `go-redis/v9` | Typed API; native cluster support for ElastiCache in production |
| Bloom filter | `bits-and-blooms/bloom/v3` | In-process (~ns lookup vs ~200µs Redis round-trip per URL check) |
| HTML parser | `golang.org/x/net/html` | Streaming tokenizer — constant memory per page vs full DOM tree (2–5 MB per page with goquery) |
| Frontend | React + Vite | SSR not needed for an internal dashboard; Vite's HMR is faster than Next.js for iteration |
| Data fetching | TanStack Query | Fine-grained cache invalidation (invalidateQueries after blacklist mutations); superior to SWR for mutations |
| CI/CD | GitHub Actions | Native repo integration; OIDC for AWS credential federation (no long-lived secrets) |
| IaC | Terraform | Declarative HCL — same input always produces the same resource graph; CDK TypeScript is non-deterministic |
| Container hosting | ECS Fargate | No node management vs EKS; single-service crawler doesn't justify Kubernetes overhead |

---

## 17. Known Limitations

These are documented trade-offs, not bugs.

| Limitation | Impact | Future fix |
|-----------|--------|-----------|
| **No server-side rendering** | JavaScript-rendered links are not discovered | Add a headless browser step before the parser |
| **URL Seen? false-positive rate 0.1%** | ~1 in 1000 valid new URLs may be skipped | Acceptable for a crawler; can lower by reducing `bloom_fp_rate` (increases memory) |
| **Single-process frontier** | Frontier is in-memory; cannot be shared across multiple crawler processes | Replace with Redis-backed frontier for distributed deployment |
| **robots.txt in-memory only** | robots.txt cache is lost on restart; re-fetched on first request per host | Add `robots_cache` PostgreSQL table (already in schema design) |
| **No SimHash near-duplicate detection** | Mirror sites with minor differences (ads, timestamps) are stored separately | Implement SimHash in `dedup/content_seen.go` |
| **Politeness delay is global** | All hosts share one `politeness_delay` value | Per-domain delay configuration |
| **Spider trap threshold is global** | A site like Wikipedia could be falsely flagged | Per-domain whitelist to exclude known large sites |
| **`bloom_fp_rate` and memory** | At 0.1% FP with 1B URLs, the filter uses ~1.8 GB RAM | Pre-warm on a machine with sufficient memory before scaling |
