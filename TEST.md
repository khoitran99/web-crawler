# TEST.md — Manual Testing Guide

This document provides step-by-step procedures for manually verifying every feature of the web crawler. It covers environment setup, automated test execution, and hands-on functional testing of each component.

---

## Table of Contents

1. [Environment Setup](#1-environment-setup)
2. [Automated Test Suite](#2-automated-test-suite)
3. [Smoke Test — First Crawl](#3-smoke-test--first-crawl)
4. [URL Normalizer](#4-url-normalizer)
5. [URL Filter Chain](#5-url-filter-chain)
6. [URL Deduplication (Bloom Filter)](#6-url-deduplication-bloom-filter)
7. [Content Deduplication (SHA-256)](#7-content-deduplication-sha-256)
8. [HTML Storage (Local Disk)](#8-html-storage-local-disk)
9. [URL Frontier (Priority + Politeness)](#9-url-frontier-priority--politeness)
10. [robots.txt Compliance](#10-robotstxt-compliance)
11. [Retry on HTTP Errors](#11-retry-on-http-errors)
12. [Spider Trap Detection](#12-spider-trap-detection)
13. [Graceful Shutdown](#13-graceful-shutdown)
14. [REST API Endpoints](#14-rest-api-endpoints)
15. [WebSocket Live Metrics](#15-websocket-live-metrics)
16. [Crawler Control (Pause / Resume / Stop)](#16-crawler-control-pause--resume--stop)
17. [Domain Blacklist Management](#17-domain-blacklist-management)
18. [Monitoring Dashboard (React)](#18-monitoring-dashboard-react)
19. [Database Persistence](#19-database-persistence)
20. [Crash Recovery](#20-crash-recovery)

---

## 1. Environment Setup

### Prerequisites

| Tool | Minimum Version | Check |
|------|-----------------|-------|
| Go | 1.18 | `go version` |
| Docker + Docker Compose | 24 / 2.20 | `docker --version` |
| Node.js + npm | 18 / 9 | `node --version` |
| `redis-cli` | any | `redis-cli --version` |
| `curl` | any | `curl --version` |

### Start infrastructure

```bash
# From project root
docker-compose up -d

# Verify services are healthy
docker-compose ps
# Expected: redis → Up (healthy), postgres → Up (healthy)
```

Expected output:
```
web-crawler-redis-1     Up (healthy)    0.0.0.0:6379->6379/tcp
web-crawler-postgres-1  Up (healthy)    0.0.0.0:5434->5432/tcp
```

### Run DB migrations

```bash
go run cmd/migrate/main.go up
```

Expected:
```
migrations applied successfully
```

### Verify connectivity

```bash
redis-cli ping                            # → PONG
PGPASSWORD=crawler psql -h 127.0.0.1 -p 5434 -U crawler -d webcrawler -c "SELECT 1"
# → 1 row
```

---

## 2. Automated Test Suite

Run all automated tests before any manual testing session to ensure a clean baseline.

```bash
# Unit tests (no external services required)
go test ./internal/... -race -count=1 -timeout 60s

# Integration tests (requires docker-compose up -d)
POSTGRES_DSN="postgres://crawler:crawler@127.0.0.1:5434/webcrawler?sslmode=disable" \
  go test ./tests/integration/... -race -count=1 -timeout 120s -v

# Frontend unit tests
cd web && npm test
```

**Expected outcome:** All 53 tests pass, zero races.

| Suite | Tests | Expected |
|-------|-------|----------|
| Go unit tests | 41 | All pass, `ok` on every package |
| Go integration tests | 4 | `PASS` on all 4 |
| Vitest (frontend) | 12 | 3 test files, all pass |

---

## 3. Smoke Test — First Crawl

**Purpose:** Verify the complete pipeline runs end-to-end with real URLs.

### Steps

```bash
# Edit seeds.txt to contain one known-good URL
echo "https://go.dev" > seeds.txt

# Start the crawler (10 workers, bounded by max_depth: 2)
go run cmd/crawler/main.go \
  --seeds seeds.txt \
  --workers 10 \
  --config config/config.yaml
```

### Expected log output (within ~10 seconds)

```json
{"level":"INFO","msg":"crawler starting","workers":10,"api":":8080"}
{"level":"INFO","msg":"crawled","url":"https://go.dev","status":200,"bytes":...}
```

### When does it stop?

With `max_depth: 2` (current config default), the crawler visits:
- Depth 0: the seed itself (`https://go.dev`)
- Depth 1: every link found on the seed page
- Depth 2: every link found on those pages

This is a bounded set — typically a few hundred pages for a well-structured site. The crawl finishes naturally when the frontier drains. Watch the stats log (printed every 10 seconds):

```json
{"msg":"stats","pages":320,"discovered":410,"errors":5,"workers":10}
```

**It is done when** `discovered` stops growing and the `pages` count stabilises across two consecutive stat lines. At that point press **Ctrl+C** for a graceful shutdown.

> **Note:** If `discovered` keeps growing unboundedly, the site has deep link graphs. Lower `max_depth` to `1` in `config/config.yaml` and restart.

### Verify HTML was stored

```bash
ls data/html/
# Should contain subdirectories like: 2a/ 4f/ b1/ ...

find data/html -name "*.html.gz" | head -5
# Example: data/html/2a/4f/2a4f...sha256....html.gz

# Decompress and inspect one file
gunzip -c $(find data/html -name "*.html.gz" | head -1) | head -20
# Should show valid HTML
```

### Verify Redis state

```bash
redis-cli keys "content:*" | wc -l      # → ≥ 1 content hash stored
redis-cli keys "url:*" | wc -l          # → ≥ 1 URL marked as seen
```

**Pass criteria:** At least one `.html.gz` file on disk, at least one `content:*` key in Redis.

---

## 4. URL Normalizer

**Purpose:** Confirm URLs are canonicalised consistently before dedup.

```bash
# Run the normalizer test directly
go test ./internal/normalizer/... -v -run TestNormalize
```

### Manual spot-checks (use a small Go playground or the test)

| Input | Expected Output |
|-------|----------------|
| `HTTP://Example.COM/path` | `http://example.com/path` |
| `https://example.com:443/page` | `https://example.com/page` |
| `https://example.com/a/b/../c` | `https://example.com/a/c` |
| `https://example.com/page#section` | `https://example.com/page` |
| `ftp://example.com/file` | **error** (unsupported scheme) |

**Pass criteria:** All 12 sub-tests pass.

---

## 5. URL Filter Chain

**Purpose:** Verify each filter correctly allows/rejects URLs.

```bash
go test ./internal/filter/... -v
```

### Manual verification checklist

| Filter | Test URL | Expected |
|--------|----------|----------|
| SchemeFilter | `javascript:void(0)` | REJECTED |
| SchemeFilter | `https://example.com/` | ALLOWED |
| ExtensionFilter | `https://example.com/style.css` | REJECTED |
| ExtensionFilter | `https://example.com/article` | ALLOWED |
| ExtensionFilter | `https://example.com/page.html` | ALLOWED |
| MaxLengthFilter | URL > 2048 chars | REJECTED |
| MaxDepthFilter | depth=11 (max=10) | REJECTED |
| Chain short-circuit | First rejecting filter stops chain | Confirmed by `TestChainShortCircuits` |

**Pass criteria:** All 6 filter tests pass.

---

## 6. URL Deduplication (Bloom Filter)

**Purpose:** Confirm the same URL is never re-crawled.

### Test using the crawler log

```bash
# Add the same URL as the only seed — run for 10 seconds
echo "https://go.dev" > seeds.txt
go run cmd/crawler/main.go --seeds seeds.txt --workers 2 &
CRAWLER_PID=$!
sleep 10
kill $CRAWLER_PID
```

### Check Redis — the URL key should exist exactly once

```bash
redis-cli keys "url:*" | wc -l
# Even though multiple workers ran, the URL is marked once
```

### Check download count in logs

```bash
# In the log output, search for crawl events for the same URL
grep '"url":"https://go.dev"' /tmp/crawler.log | wc -l
# Should be 1 (first fetch) — the URL is marked seen before enqueueing, preventing re-crawl
```

**Pass criteria:** `url:*` keys in Redis match the number of unique normalised URLs crawled; no URL appears in logs more than once.

---

## 7. Content Deduplication (SHA-256)

**Purpose:** Confirm pages with identical HTML bodies are stored only once.

### Setup a test server (two URLs returning the same HTML)

```bash
# Create a minimal test server
cat > /tmp/test_server.go << 'EOF'
package main

import (
    "fmt"
    "net/http"
)

func main() {
    body := "<html><body>Identical content</body></html>"
    http.HandleFunc("/page-a", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "text/html")
        fmt.Fprint(w, body)
    })
    http.HandleFunc("/page-b", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "text/html")
        fmt.Fprint(w, body)
    })
    http.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(404)
    })
    http.ListenAndServe(":9999", nil)
}
EOF
go run /tmp/test_server.go &
SERVER_PID=$!

# Seed both URLs
printf "http://localhost:9999/page-a\nhttp://localhost:9999/page-b\n" > seeds.txt

# Flush Redis to start clean
redis-cli flushdb

# Run crawler
go run cmd/crawler/main.go --seeds seeds.txt --workers 2 &
CRAWLER_PID=$!
sleep 5
kill $CRAWLER_PID $SERVER_PID
```

### Verify only one file was stored

```bash
find data/html -name "*.html.gz" | wc -l
# → 1  (same SHA-256 hash = same file, second page was deduped)

redis-cli keys "content:*" | wc -l
# → 1 content hash
```

**Pass criteria:** Exactly 1 `.html.gz` file on disk regardless of how many URLs served identical content.

---

## 8. HTML Storage (Local Disk)

**Purpose:** Verify the sharded directory structure and gzip integrity.

```bash
# After any crawl, inspect a stored file
HASH_FILE=$(find data/html -name "*.html.gz" | head -1)
echo "File: $HASH_FILE"

# Extract the hash from the path
HASH=$(basename "$HASH_FILE" .html.gz)
echo "Hash: $HASH"

# Verify hash[0:2] and hash[2:4] match the directory path
DIR=$(dirname "$HASH_FILE")
echo "Dir:  $DIR"
# e.g. data/html/2a/4f/2a4f....html.gz — first 4 chars match dirs

# Verify the file decompresses cleanly
gunzip -t "$HASH_FILE" && echo "gzip OK"

# Verify SHA-256 of decompressed content matches the filename
CONTENT=$(gunzip -c "$HASH_FILE")
COMPUTED=$(printf '%s' "$CONTENT" | sha256sum | cut -d' ' -f1)
echo "Filename hash: $HASH"
echo "Computed hash: $COMPUTED"
# Should match
```

**Pass criteria:** Directory path matches first 4 hex chars of SHA-256; `gunzip -t` exits 0.

---

## 9. URL Frontier (Priority + Politeness)

**Purpose:** Verify higher-priority (shallow) URLs are crawled before deeper ones, and that the crawler respects the politeness delay.

### Priority test

```bash
# Run crawler, watch log timestamps
go run cmd/crawler/main.go --seeds seeds.txt --workers 5 2>&1 | \
  grep '"crawled"' | head -20
```

Observe: URLs with shorter paths (depth 0–1) should appear early in the log before deeply nested URLs.

### Politeness delay test

```bash
# Set a larger politeness delay temporarily for an observable effect
# Edit config/config.yaml: downloader.politeness_delay: 2s

go run cmd/crawler/main.go --seeds seeds.txt --workers 2 2>&1 | \
  grep '"crawled"' | grep "go.dev" | head -5
```

Observe: consecutive crawl events for the **same host** should be separated by ≥ 2 seconds in the log timestamps. The default config uses `200ms`; increase it to `2s` only for this manual check, then revert.

**Pass criteria:** Shallow URLs appear before deep ones; same-host requests separated by ≥ `politeness_delay`.

---

## 10. robots.txt Compliance

**Purpose:** Confirm the crawler obeys `Disallow` directives.

### Setup

```bash
cat > /tmp/robots_test.go << 'EOF'
package main

import (
    "fmt"
    "net/http"
)

func main() {
    http.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
        fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
    })
    http.HandleFunc("/public", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "text/html")
        fmt.Fprint(w, `<html><body><a href="/private/secret">link</a></body></html>`)
    })
    http.HandleFunc("/private/secret", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "text/html")
        fmt.Fprint(w, "<html><body>SECRET</body></html>")
    })
    http.ListenAndServe(":9998", nil)
}
EOF
go run /tmp/robots_test.go &

echo "http://localhost:9998/public" > seeds.txt
redis-cli flushdb
go run cmd/crawler/main.go --seeds seeds.txt --workers 2 2>&1 | tee /tmp/crawl.log &
sleep 6; kill %2
```

### Verify

```bash
grep "public" /tmp/crawl.log     # → should show "crawled" entry
grep "private" /tmp/crawl.log    # → should show "disallowed by robots.txt"
find data/html -name "*.html.gz" | wc -l
# → 1 (only /public, not /private/secret)
```

**Pass criteria:** `/public` is crawled and stored; `/private/secret` is not downloaded; log shows robots disallowed message.

---

## 11. Retry on HTTP Errors

**Purpose:** Confirm transient 5xx errors trigger retries and permanent 4xx errors do not.

```bash
cat > /tmp/retry_test.go << 'EOF'
package main

import (
    "fmt"
    "net/http"
    "sync/atomic"
)

var attempts int64

func main() {
    http.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
    http.HandleFunc("/flaky", func(w http.ResponseWriter, r *http.Request) {
        n := atomic.AddInt64(&attempts, 1)
        fmt.Printf("Attempt #%d\n", n)
        if n < 3 {
            w.WriteHeader(503) // fail first 2 times
            return
        }
        w.Header().Set("Content-Type", "text/html")
        fmt.Fprint(w, "<html><body>Success after retries</body></html>")
    })
    http.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(404)
    })
    http.ListenAndServe(":9997", nil)
}
EOF
go run /tmp/retry_test.go &

echo "http://localhost:9997/flaky" > seeds.txt
redis-cli flushdb
go run cmd/crawler/main.go --seeds seeds.txt --workers 1 2>&1 | grep -E "crawled|error|retry|5xx"
```

### Expected

- `/flaky`: appears in logs as **crawled** after 3 attempts (back-off: 1s, 2s, then success)
- `/missing`: appears as **error** (4xx permanent, no retry)

**Pass criteria:** Flaky URL eventually succeeds; 404 URL errors once and is not retried.

---

## 12. Spider Trap Detection

**Purpose:** Confirm a domain generating too many URLs gets auto-blacklisted.

```bash
cat > /tmp/spider_trap.go << 'EOF'
package main

import (
    "fmt"
    "net/http"
    "strconv"
    "strings"
)

func main() {
    http.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
    http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
        depth := strings.Count(r.URL.Path, "/")
        w.Header().Set("Content-Type", "text/html")
        // Generate 20 links per page, creating an exponential explosion
        var links strings.Builder
        for i := 0; i < 20; i++ {
            links.WriteString(fmt.Sprintf(`<a href="%s/%d">link%d</a>`, r.URL.Path, i, i))
        }
        fmt.Fprintf(w, "<html><body>Depth %d %s</body></html>", depth, links.String())
    })
    http.ListenAndServe(":9996", nil)
}
EOF
go run /tmp/spider_trap.go &

echo "http://localhost:9996/" > seeds.txt
redis-cli flushdb
# The current config has spider_trap_threshold: 500.
# For a faster trigger during this test, lower it temporarily:
# Edit config/config.yaml: crawler.spider_trap_threshold: 50
go run cmd/crawler/main.go --seeds seeds.txt --workers 3 2>&1 | tee /tmp/trap.log &
sleep 10; kill %2
```

### Verify

```bash
# Check error_logs table
PGPASSWORD=crawler psql -h 127.0.0.1 -p 5434 -U crawler -d webcrawler \
  -c "SELECT * FROM error_logs WHERE error_type='spider_trap' LIMIT 5;"

# Check blacklist table
PGPASSWORD=crawler psql -h 127.0.0.1 -p 5434 -U crawler -d webcrawler \
  -c "SELECT * FROM domain_blacklist WHERE reason LIKE '%spider trap%';"
```

**Pass criteria:** `error_logs` shows `spider_trap` entry; `domain_blacklist` contains `127.0.0.1`.

---

## 13. Graceful Shutdown

**Purpose:** Confirm that SIGINT flushes the frontier log and persists the Bloom filter before exiting.

```bash
echo "https://go.dev" > seeds.txt
redis-cli flushdb
rm -f data/frontier.log

# Start crawler in background
go run cmd/crawler/main.go --seeds seeds.txt --workers 5 &
CRAWLER_PID=$!

# Let it run for 5 seconds and discover URLs
sleep 5

# Send SIGINT
kill -INT $CRAWLER_PID
wait $CRAWLER_PID 2>/dev/null
```

### Verify

```bash
# Frontier log should exist and have content
ls -lh data/frontier.log
wc -l data/frontier.log   # → > 0 lines

# Bloom filter snapshot in Redis
redis-cli exists "bloom:url:snapshot"  # → 1

# Log should show shutdown messages
# → "shutting down — flushing state"
# → "shutdown complete"
```

**Pass criteria:** `frontier.log` has content; `bloom:url:snapshot` key exists in Redis; crawler exits cleanly (exit code 0).

---

## 14. REST API Endpoints

**Purpose:** Verify every API endpoint responds correctly.

### Start the crawler with API server

```bash
echo "https://go.dev" > seeds.txt
go run cmd/crawler/main.go --seeds seeds.txt --workers 3 &
sleep 2  # wait for server to start
```

### Health check

```bash
curl -s http://localhost:8080/health
# Expected: {"status":"ok"}
```

### Crawler state

```bash
curl -s http://localhost:8080/api/v1/crawler/state | python3 -m json.tool
# Expected:
# {
#   "state": "running",
#   "active_workers": 3,
#   "pages_total": ...,
#   "frontier_depth": ...
# }
```

### Stats history

```bash
curl -s "http://localhost:8080/api/v1/stats/history?minutes=10" | python3 -m json.tool
# Expected: JSON array (may be empty if no snapshots yet)
```

### Blacklist CRUD

```bash
# Add
curl -s -X POST http://localhost:8080/api/v1/blacklist \
  -H "Content-Type: application/json" \
  -d '{"domain":"spamsite.com","reason":"manual test"}' | python3 -m json.tool
# Expected: {"domain":"spamsite.com","status":"blacklisted"}

# List
curl -s http://localhost:8080/api/v1/blacklist | python3 -m json.tool
# Expected: array containing spamsite.com

# Remove
curl -s -X DELETE http://localhost:8080/api/v1/blacklist/spamsite.com | python3 -m json.tool
# Expected: {"domain":"spamsite.com","status":"removed"}

# Verify removed
curl -s http://localhost:8080/api/v1/blacklist | python3 -m json.tool
# Expected: empty array []
```

### Errors log

```bash
curl -s "http://localhost:8080/api/v1/errors?limit=5&offset=0" | python3 -m json.tool
# Expected: JSON array (may be empty if no errors yet)
```

**Pass criteria:** All endpoints return `200`/`201`; JSON is valid; blacklist add/remove reflects correctly.

---

## 15. WebSocket Live Metrics

**Purpose:** Verify the WebSocket endpoint pushes snapshots every second.

### Using `websocat` (install: `brew install websocat` or `cargo install websocat`)

```bash
# Connect and receive 3 snapshots
websocat ws://localhost:8080/ws/metrics | head -3
```

Expected (one JSON object per line, every ~1 second):
```json
{"timestamp":"2026-05-21T06:00:00Z","qps":2.1,"pages_total":47,"pages_deduped":3,"urls_discovered":210,"errors":0,"frontier_depth":180,"active_workers":3}
{"timestamp":"2026-05-21T06:00:01Z","qps":2.3,"pages_total":49,...}
{"timestamp":"2026-05-21T06:00:02Z","qps":1.9,"pages_total":51,...}
```

### Using `curl` (basic upgrade check)

```bash
curl -v --no-buffer \
  -H "Connection: Upgrade" \
  -H "Upgrade: websocket" \
  -H "Sec-WebSocket-Version: 13" \
  -H "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==" \
  http://localhost:8080/ws/metrics
# Expected: HTTP 101 Switching Protocols
```

**Pass criteria:** WebSocket upgrade succeeds (101); JSON snapshots arrive at ~1-second intervals; `pages_total` increments across snapshots while crawler is running.

---

## 16. Crawler Control (Pause / Resume / Stop)

**Purpose:** Verify the control API pauses, resumes, and stops worker goroutines.

### Setup

```bash
echo "https://go.dev" > seeds.txt
go run cmd/crawler/main.go --seeds seeds.txt --workers 5 &
sleep 3  # let it crawl some pages
```

### Pause

```bash
curl -s -X POST http://localhost:8080/api/v1/crawler/control \
  -H "Content-Type: application/json" \
  -d '{"action":"pause"}' | python3 -m json.tool
# Expected: {"action":"pause","state":"paused"}

sleep 2
# Check state
curl -s http://localhost:8080/api/v1/crawler/state | python3 -m json.tool
# Expected: "state": "paused", "active_workers": 0
```

Observe log: no new `crawled` entries during the paused period.

### Resume

```bash
curl -s -X POST http://localhost:8080/api/v1/crawler/control \
  -H "Content-Type: application/json" \
  -d '{"action":"start"}' | python3 -m json.tool
# Expected: {"action":"start","state":"running"}

sleep 2
curl -s http://localhost:8080/api/v1/crawler/state | python3 -m json.tool
# Expected: "state": "running", "active_workers": 5
```

Observe log: new `crawled` entries resume after a short delay.

### Stop

```bash
curl -s -X POST http://localhost:8080/api/v1/crawler/control \
  -H "Content-Type: application/json" \
  -d '{"action":"stop"}' | python3 -m json.tool
# Expected: {"action":"stop","state":"stopped"}

# API server is still running but workers are stopped
curl -s http://localhost:8080/api/v1/crawler/state | python3 -m json.tool
# Expected: "state": "stopped", "active_workers": 0
```

**Pass criteria:** Each action transitions state correctly; `active_workers` reaches 0 on pause/stop; crawl log entries stop when paused/stopped.

---

## 17. Domain Blacklist Management

**Purpose:** Verify the blacklist takes effect immediately without restarting.

### Test setup

```bash
# Server with two paths
cat > /tmp/blacklist_test.go << 'EOF'
package main

import (
    "fmt"
    "net/http"
)

func main() {
    http.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
    http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "text/html")
        fmt.Fprint(w, `<html><body>
            <a href="http://allowed.local:9995/">allowed site</a>
        </body></html>`)
    })
    http.ListenAndServe(":9995", nil)
}
EOF
go run /tmp/blacklist_test.go &

echo "http://localhost:9995/" > seeds.txt
redis-cli flushdb
go run cmd/crawler/main.go --seeds seeds.txt --workers 2 &
sleep 2
```

### Add a domain to the blacklist while the crawler is running

```bash
curl -s -X POST http://localhost:8080/api/v1/blacklist \
  -H "Content-Type: application/json" \
  -d '{"domain":"localhost","reason":"test hot-reload"}'
```

### Verify the blacklist filter loaded the new entry

```bash
PGPASSWORD=crawler psql -h 127.0.0.1 -p 5434 -U crawler -d webcrawler \
  -c "SELECT * FROM domain_blacklist;"
# → row with domain='localhost'
```

After the blacklist update, any new URLs pointing to `localhost` should be rejected by the filter (visible in the log as no new crawl events for that host).

**Pass criteria:** Domain appears in PG blacklist table; no further `crawled` events for the blacklisted domain after the API call.

---

## 18. Monitoring Dashboard (React)

### Start the dashboard

```bash
cd web && npm run dev
# Open http://localhost:5173 in a browser
```

### Overview page

| Element | What to check |
|---------|---------------|
| Connection badge | Shows **Live** (green dot) when WebSocket is connected |
| QPS card | Updates every second; shows non-zero value while crawler runs |
| Pages Total card | Increments as pages are crawled |
| Dedup Hit Rate | Shows percentage after content-duplicate pages are seen |
| QPS line chart | Draws a continuous line; x-axis shows timestamps |
| Frontier Depth chart | Rises and falls as URLs are discovered and consumed |

### Blacklist Manager page

1. Navigate to **Blacklist** in the sidebar.
2. Enter `testdomain.com` in the domain field and `manual test` in the reason field.
3. Click **Block**.
4. ✅ Row appears in the table immediately.
5. Click the trash icon on the `testdomain.com` row.
6. ✅ Row disappears immediately (optimistic update).
7. Run `curl -s http://localhost:8080/api/v1/blacklist` — row should be gone from the API too.

### Error Log page

1. Navigate to **Error Log**.
2. If the crawler has encountered any 4xx/5xx responses or robots.txt disallows, they appear here.
3. Test: add a URL that returns 404 to `seeds.txt` and restart the crawler briefly.
4. ✅ Error row appears with the correct URL, error type, and status code.
5. Test pagination: if > 20 errors exist, the **Next →** button should load the next page.

### Crawler Control Panel page

1. Navigate to **Control Panel**.
2. ✅ State badge shows **Running** (green).
3. Click **Pause** — badge changes to **Paused** (yellow).
4. Click **Resume** — badge changes back to **Running** (green).
5. Click **Stop** → confirm dialog → badge changes to **Stopped** (red).
6. ✅ Worker count gauge drops to 0 on pause/stop.

**Pass criteria:** All four dashboard pages load without errors; live data updates without page refresh; mutations (blacklist add/remove, control actions) are reflected immediately.

---

## 19. Database Persistence

**Purpose:** Verify crawl state survives a crawler restart.

```bash
echo "https://go.dev" > seeds.txt
redis-cli flushdb

# First run — crawl for 10 seconds
go run cmd/crawler/main.go --seeds seeds.txt --workers 3 &
sleep 10; kill %1; sleep 2  # wait for graceful shutdown

# Record counts
PAGES_1=$(redis-cli keys "content:*" | wc -l | tr -d ' ')
BLOOM=$(redis-cli exists bloom:url:snapshot)
echo "Pages after run 1: $PAGES_1, bloom snapshot: $BLOOM"

# Second run — should NOT re-crawl already-seen URLs
go run cmd/crawler/main.go --seeds seeds.txt --workers 3 2>&1 | tee /tmp/run2.log &
sleep 10; kill %1

PAGES_2=$(redis-cli keys "content:*" | wc -l | tr -d ' ')
echo "Pages after run 2: $PAGES_2"

# New pages should be minimal; seeds themselves were already visited
```

### Verify frontier replay

```bash
cat data/frontier.log | wc -l   # Should have entries from the first run

# Check PostgreSQL error logs for continuity
PGPASSWORD=crawler psql -h 127.0.0.1 -p 5434 -U crawler -d webcrawler \
  -c "SELECT COUNT(*) FROM error_logs;"
```

**Pass criteria:** `bloom:url:snapshot` exists after graceful shutdown; second run crawls significantly fewer new pages than the first run (most URLs already seen via Bloom filter).

---

## 20. Crash Recovery

**Purpose:** Verify the crawler can resume after an unexpected termination.

```bash
echo "https://go.dev" > seeds.txt
redis-cli flushdb

# Start crawler
go run cmd/crawler/main.go --seeds seeds.txt --workers 3 &
sleep 5

# Simulate crash with SIGKILL (no graceful shutdown)
kill -KILL %1
sleep 1

# Check if frontier.log has some data from the periodic flush
ls -lh data/frontier.log
cat data/frontier.log | wc -l
```

**Expected:** `frontier.log` may have partial data from the last flush cycle (every 30 seconds by default). The Bloom filter snapshot may or may not exist depending on timing.

```bash
# Restart — crawler should replay any unflushed URLs from the log
go run cmd/crawler/main.go --seeds seeds.txt --workers 3 2>&1 | head -20
```

**Pass criteria:** Crawler restarts without errors; previously discovered URLs in `frontier.log` are replayed (minus any already in the Bloom filter); no panic or fatal error on startup.

---

## Quick Checklist

Use this table to track a testing session:

| # | Test | Status | Notes |
|---|------|--------|-------|
| 1 | Environment setup | ☐ | |
| 2 | Automated tests all pass | ☐ | 53 tests, 0 races |
| 3 | Smoke test — first crawl | ☐ | HTML files on disk |
| 4 | URL normalizer | ☐ | |
| 5 | URL filter chain | ☐ | |
| 6 | URL dedup (Bloom) | ☐ | Same URL not re-crawled |
| 7 | Content dedup (SHA-256) | ☐ | 1 file for duplicate HTML |
| 8 | Storage path sharding | ☐ | Hash matches dir names |
| 9 | Priority + politeness | ☐ | Shallow URLs first; delay observed |
| 10 | robots.txt compliance | ☐ | /private/ not downloaded |
| 11 | Retry on 5xx | ☐ | Succeeds after back-off |
| 12 | Spider trap detection | ☐ | Auto-blacklisted |
| 13 | Graceful shutdown | ☐ | Bloom + frontier flushed |
| 14 | REST API endpoints | ☐ | All 7 endpoints correct |
| 15 | WebSocket metrics | ☐ | 1-second push |
| 16 | Crawler control | ☐ | Pause/resume/stop work |
| 17 | Blacklist hot-reload | ☐ | No restart required |
| 18 | Dashboard UI | ☐ | All 4 pages functional |
| 19 | DB persistence | ☐ | Bloom reloaded on restart |
| 20 | Crash recovery | ☐ | Frontier replayed |

---

## Common Issues & Fixes

| Symptom | Likely Cause | Fix |
|---------|-------------|-----|
| `redis: connection refused` | Docker not running | `docker-compose up -d` |
| `role "crawler" does not exist` | Local PG on port 5432 conflicts | Use port 5434 as configured in `cmd/migrate/main.go` |
| `open frontier.log: no such file or directory` | `data/` dir missing | `mkdir -p data` |
| Crawler exits immediately with no log | `seeds.txt` is empty or all URLs invalid | Add a valid URL to `seeds.txt` |
| Crawler runs forever; `discovered` keeps growing | `max_depth` too high or site has deep link graph | Lower `max_depth` to `2` (or `1`) in `config/config.yaml` |
| Very slow crawl (< 1 page/s with many workers) | `politeness_delay` is too long | Default is `200ms`; check it wasn't accidentally set to `1s` or higher |
| `failed to connect to redis` after restart | Redis container restarted, state cleared | Bloom filter will be rebuilt from scratch |
| Dashboard shows "Reconnecting…" | API server not running | Start crawler with `go run cmd/crawler/main.go` |
| `gunzip: unexpected end of file` | Crawler killed mid-write | Atomic rename prevents partial files — this should not occur |
