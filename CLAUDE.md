# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Distributed web crawler for search engine indexing. Target scale: **1 billion pages/month** (~400 QPS steady, ~800 QPS peak), HTML-only, storing crawled content for 5 years (~30 PB total). The codebase is Go-based with thin `cmd/` entry points and all logic in `internal/`. A React dashboard lives under `web/`.

## Tech Stack

### Backend (Crawler + API)
| Concern | Choice |
|---------|--------|
| Language | Go 1.22+ |
| HTTP router | `chi` |
| WebSocket | `gorilla/websocket` |
| PostgreSQL driver | `pgx/v5` |
| SQL codegen | `sqlc` |
| Redis client | `go-redis/v9` |
| HTML parser | `golang.org/x/net/html` |
| Bloom filter | `bits-and-blooms/bloom/v3` |
| robots.txt parser | `temoto/robotstxt` |
| Config | `spf13/viper` (YAML + env var overrides) |
| LRU cache | `hashicorp/golang-lru/v2` |
| Worker pool | `golang.org/x/sync/errgroup` |
| Structured logging | `log/slog` (JSON output) |

### Frontend (Dashboard — `web/`)
| Concern | Choice |
|---------|--------|
| Framework | React 18 + Vite |
| Data fetching | TanStack Query v5 |
| Styling | Tailwind CSS v3 |
| Language | TypeScript |
| Unit tests | Vitest |

### Databases
| Store | Technology | Owns |
|-------|-----------|------|
| Hot dedup + frontier buffers | Redis (local) / ElastiCache (prod) | Content hashes, URL Bloom filter, in-flight frontier URLs |
| Metadata + audit | PostgreSQL (local) / RDS (prod) | Crawl jobs, domain blacklist, robots.txt cache, recrawl schedule, error logs |
| Raw HTML | Local disk (dev) / S3 (prod) | Compressed HTML files keyed by SHA-256 |

### Cloud (Production — AWS)
- **ECS Fargate** — crawler worker containers
- **S3** — raw HTML object store (5-year lifecycle policy)
- **ElastiCache Redis** — managed Redis cluster (Multi-AZ)
- **RDS PostgreSQL** — managed PostgreSQL (Multi-AZ, automated backups)
- **ECR** — container image registry

### CI/CD & Infrastructure
- **GitHub Actions** — build / test / deploy pipeline
- **Terraform** — provisions ECS, RDS, ElastiCache, S3, ECR

## Commands

### Backend
```bash
# Install dependencies
go mod tidy

# Build all binaries
go build ./cmd/...

# Run the crawler
go run cmd/crawler/main.go --seeds seeds.txt --workers 100

# Run all tests
go test ./...

# Run tests for a single package
go test ./internal/frontier/...

# Run a single test
go test ./internal/frontier/ -run TestPolitenessQueue

# Lint
golangci-lint run ./...

# Generate type-safe Go code from SQL queries (sqlc)
sqlc generate

# Run DB migrations
go run cmd/migrate/main.go up
```

### Frontend (`web/`)
```bash
npm install          # install deps
npm run dev          # dev server (http://localhost:5173)
npm run build        # production build
npm run test         # Vitest unit tests
npm run lint         # ESLint
```

### Local development (full stack)
```bash
docker-compose up -d   # starts Redis + PostgreSQL
make run               # starts the crawler + API server
cd web && npm run dev  # starts the React dashboard
```

### Testing
```bash
# Backend unit + integration tests (Testcontainers spins up Redis + PG)
go test ./...

# Frontend unit tests
cd web && npm run test

# Integration test suite only
go test ./tests/integration/...
```

## Repository Structure

```
web-crawler/
├── cmd/
│   ├── crawler/main.go      # entry point: crawler + API server
│   └── migrate/main.go      # DB migration runner
├── internal/
│   ├── model/               # shared structs + all inter-package interfaces
│   ├── config/              # Viper config loader
│   ├── frontier/
│   │   ├── priority.go      # Prioritizer + FrontQueueSelector (f1…fn)
│   │   ├── politeness.go    # BackQueueRouter + MappingTable + BackQueueSelector (b1…bn)
│   │   └── storage.go       # hybrid disk/memory buffer; flush + reload
│   ├── downloader/
│   │   ├── dns.go           # in-memory DNS cache + cron refresh
│   │   ├── robots.go        # robots.txt fetch, parse, cache
│   │   ├── client.go        # HTTP client: timeout, redirect cap, User-Agent
│   │   └── downloader.go    # Download(): robots check → DNS → fetch → retry
│   ├── parser/              # HTML tokenizer; recover() on malformed input
│   ├── dedup/
│   │   ├── content_seen.go  # SHA-256 → Redis SET NX
│   │   └── url_seen.go      # Bloom filter + Redis backing store
│   ├── extractor/
│   │   ├── handler.go       # Handler interface + Dispatcher
│   │   └── link_extractor.go # extracts + resolves <a href> links
│   ├── filter/              # URL filter chain (scheme, extension, length, blacklist, depth)
│   ├── storage/
│   │   ├── content.go       # gzip write to disk (dev) / S3 (prod); LRU read cache
│   │   └── url.go           # PostgreSQL visited-URL log
│   ├── api/
│   │   ├── server.go        # chi router setup
│   │   ├── handlers.go      # REST handlers (stats, blacklist, jobs)
│   │   └── ws.go            # WebSocket hub: broadcasts live metrics to dashboard
│   └── crawler/             # pipeline orchestrator; wires all stages; worker pool
├── db/
│   ├── migrations/          # sequential .sql migration files
│   └── queries/             # .sql files consumed by sqlc to generate Go code
├── web/                     # React + Vite dashboard
│   ├── src/
│   │   ├── components/
│   │   ├── hooks/           # TanStack Query hooks for each API endpoint
│   │   └── pages/
│   ├── vite.config.ts
│   └── package.json
├── terraform/               # AWS ECS, RDS, ElastiCache, S3, ECR modules
├── .github/workflows/       # CI/CD: test → build → push ECR → deploy ECS
├── docker-compose.yml       # local Redis + PostgreSQL
├── Makefile
├── config/config.yaml       # all defaults (overridable via env vars)
├── sqlc.yaml
└── seeds.txt
```

## Architecture

Data flows in one direction through independent pipeline stages. Each stage communicates via interfaces, not concrete types — this is the extensibility mechanism.

```
Seed URLs → URL Frontier → HTML Downloader → Content Parser
                ↑               ↑ DNS cache         │
                │                            Content Seen? (SHA-256 → Redis)
                │                                   │ (new only)
                │                            Content Storage (disk / S3)
                │                                   │
                │                         Extension Module (pluggable handlers)
                │                                   │
                │                            URL Filter
                │                                   │
                └──────────────────────── URL Seen? (Bloom filter → Redis)
                                                    │
                                           PostgreSQL (audit log)
```

---

### URL Frontier — two-layer design

The Frontier has two completely separate internal layers. URLs flow through **front queues first, then back queues**.

**Front queues (priority)** — `internal/frontier/priority.go`:
- `Prioritizer` scores each URL (mock: path-depth heuristic; real PageRank is a drop-in swap via `Scorer` interface) and routes it into one of `n` queues (`f1`…`fn`).
- `FrontQueueSelector` uses biased-random selection: higher-priority queues are picked more often.

**Back queues (politeness)** — `internal/frontier/politeness.go`:
- `BackQueueRouter` maps each hostname → a dedicated FIFO queue (`b1`…`bn`) via a `MappingTable`.
- Each worker thread owns exactly one back queue and downloads pages one at a time, inserting a `politeness_delay` between requests.
- One worker per host queue — this is what enforces politeness without any global lock.

**Frontier storage** — `internal/frontier/storage.go`:
- Hybrid: URLs are persisted to disk; small in-memory buffers handle enqueue/dequeue; buffers flush to disk periodically.

---

### HTML Downloader — `internal/downloader/`

- **robots.txt**: fetched once per host at first contact, cached in memory, refreshed by a background cron. URLs disallowed by robots.txt are dropped before download.
- **DNS cache**: DNS lookups block the calling thread (10–200 ms). A shared in-memory hostname→IP cache eliminates redundant lookups; a cron job refreshes entries.
- **Distributed crawl**: The URL space is partitioned across multiple downloader servers using consistent hashing. Adding or removing a server only reshuffles a fraction of URLs.
- **Timeouts**: hard `page_timeout` (default 10s) on every HTTP request; failed downloads retry with exponential back-off (max 3 attempts), then are dropped.

---

### Extension Module — `internal/extractor/`

After `Content Seen?` approves a page, it dispatches to all registered `Handler` implementations. Phase 1 ships `LinkExtractor` only. New handlers (e.g. `WebMonitor`, `PNGDownloader`) are registered at startup — zero changes to the core pipeline.

---

### Deduplication — two separate checks

- **Content Seen?** (`internal/dedup/content_seen.go`): SHA-256 of raw HTML body → Redis `SET NX`. Checked *after* Content Parser, *before* Extension Module.
- **URL Seen?** (`internal/dedup/url_seen.go`): Bloom filter (0.1% FP rate, ~1.2 GB at 1B URLs) with Redis backing for persistence. Checked *after* URL Filter, *before* adding to Frontier. False positives (skipping a URL) are acceptable; false negatives (re-crawling) are not.

---

### API + Dashboard — `internal/api/`

- `chi` router serves REST endpoints under `/api/v1/`
- WebSocket endpoint at `/ws/metrics` — a hub goroutine broadcasts a metrics snapshot (QPS, queue depth, dedup hit rate, error rate) every second to all connected dashboard clients
- Dashboard at `web/` polls REST for historical data (TanStack Query) and holds a WebSocket for live charts

---

### PostgreSQL Schema (owned by `db/migrations/`)

| Table | Purpose |
|-------|---------|
| `crawl_jobs` | Tracks crawl runs: start time, seed count, status |
| `domain_blacklist` | Operator-managed blocked domains |
| `robots_cache` | Persisted robots.txt per host with expiry |
| `recrawl_schedule` | URLs queued for freshness recrawl with next-crawl timestamp |
| `error_logs` | Per-URL fetch / parse errors with stack and timestamp |
| `crawl_stats` | Time-series snapshots of QPS, queue depth, dedup rates |

SQL queries live in `db/queries/`; `sqlc generate` produces type-safe Go structs and methods in `internal/db/`.

---

### Storage tiers

| Data | Dev | Prod | Notes |
|------|-----|------|-------|
| Raw HTML | Local disk | S3 | Gzip-compressed, keyed by SHA-256; 5-year S3 lifecycle policy |
| Popular pages | In-memory LRU | In-memory LRU | Reduces read latency |
| Content hashes | Redis | ElastiCache | SHA-256 → bool, `SET NX` |
| URL Bloom filter | Redis | ElastiCache | Serialized periodically |
| Frontier buffers | Redis + disk | ElastiCache + EFS | Hybrid for durability + speed |
| Crawl metadata | PostgreSQL | RDS | Jobs, blacklist, errors, stats |

---

### Robustness invariants

- Workers must **never crash** on malformed HTML — Content Parser wraps all parsing in a recover.
- All outbound HTTP calls use a hard `page_timeout`; DNS resolution also has a timeout.
- Redirect chains capped at `max_redirects` (default 5); URL length capped at `max_url_length` (default 2048) — both prevent spider traps.
- **Spider trap detection**: domains yielding abnormally high discovered-URL counts are flagged in `error_logs` for manual review and added to `domain_blacklist`.
- Crawl state (frontier, visited URLs, content hashes) is written to persistent storage so any worker can resume after a crash.
- Consistent hashing across downloader nodes — a node failure only affects its URL partition; other nodes continue uninterrupted.

---

## Key Design Decisions

- **BFS via FIFO** — depth-first would exhaust a single domain; BFS distributes load across hosts naturally.
- **Front/back queue separation** — priority and politeness are orthogonal concerns; conflating them makes both harder to tune independently.
- **Bloom filter for URL dedup** — a hash table at 1B URLs needs tens of GB; Bloom filter at 0.1% FP fits in ~1.2 GB.
- **Hybrid frontier storage** — memory for throughput, disk for durability; pure memory doesn't survive restarts.
- **Pluggable Extension Module** — adding a new content handler requires zero changes to the download/parse/dedup pipeline.
- **sqlc over ORM** — generated type-safe code from raw SQL; no reflection overhead on the hot crawl path.
- **Redis owns the hot path; PostgreSQL owns the audit trail** — keeps Redis schema simple and PG queries dashboard-friendly.
- **Stateless workers** — all shared state lives in Redis/PG/S3, so ECS tasks can be added, removed, or restarted independently.
