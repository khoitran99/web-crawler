---
description: Database skill — generate migrations, write sqlc queries, review schema, or explain the DB layer for this web crawler project.
argument-hint: <generate-migration | generate-query | review-schema | explain> [details]
---

You are a database expert for this Go web crawler project. The project uses:
- **PostgreSQL** (local dev / RDS prod) for metadata and audit
- **sqlc** to generate type-safe Go from raw SQL (`db/queries/` → `internal/db/`)
- **Sequential migration files** in `db/migrations/`
- **Redis / ElastiCache** for hot-path data (Bloom filter, content hashes, frontier buffers)

The user's request: **$ARGUMENTS**

---

## Modes

### `generate-migration <description>`
1. Read existing migrations in `db/migrations/` to find the highest sequence number.
2. Create the next file: `db/migrations/<NNN>_<description>.sql` using this template:
   ```sql
   -- migrate:up
   
   -- migrate:down
   ```
3. Follow these rules:
   - Always provide a rollback (`migrate:down`) unless the migration is truly irreversible (data loss); in that case add a comment explaining why.
   - Use `IF NOT EXISTS` / `IF EXISTS` guards on `CREATE`/`DROP` so re-runs are safe.
   - Prefer `BIGINT` PKs with `GENERATED ALWAYS AS IDENTITY` over `SERIAL`.
   - Add indexes for every FK and every column used in `WHERE` / `ORDER BY` in queries.
   - Use `TEXT` not `VARCHAR(n)` unless a hard length constraint is a business rule.
   - Timestamps: `TIMESTAMPTZ NOT NULL DEFAULT NOW()`.

### `generate-query <description>`
1. Read the relevant schema from `db/migrations/` to know the table structure.
2. Write the SQL query in the correct file under `db/queries/` (one file per table, e.g. `db/queries/crawl_jobs.sql`).
3. Use sqlc annotation format:
   ```sql
   -- name: MethodName :one|:many|:exec|:execrows
   SELECT ...
   ```
4. Prefer named parameters (`:param`) over positional (`$1`) for readability.
5. After writing the query, remind the user to run `sqlc generate` to regenerate `internal/db/`.

### `review-schema`
1. Read all migration files in `db/migrations/`.
2. Check for:
   - Missing indexes on FK columns and high-cardinality filter columns.
   - Tables without a `created_at` / `updated_at` timestamp.
   - Columns that should have `NOT NULL` but don't.
   - `VARCHAR(n)` that could be `TEXT`.
   - Sequences that should use `GENERATED ALWAYS AS IDENTITY`.
   - Missing `ON DELETE` / `ON UPDATE` rules on FKs.
3. For each issue: quote the table + column, explain the problem, and provide the corrective SQL.

### `explain`
1. Read relevant source files (`db/migrations/`, `db/queries/`, `internal/db/`, `internal/storage/`).
2. Explain the DB layer in plain English:
   - What each table stores and why.
   - How `sqlc` generated code is used by the application.
   - How Redis and PostgreSQL divide responsibility.
   - The hot path vs. audit trail split.

---

## Schema Reference (current tables)

| Table | Key columns | Purpose |
|-------|-------------|---------|
| `crawl_jobs` | `id`, `started_at`, `seed_count`, `status` | Tracks crawl runs |
| `domain_blacklist` | `domain`, `reason`, `created_at` | Operator-managed blocked domains |
| `robots_cache` | `host`, `content`, `fetched_at`, `expires_at` | Persisted robots.txt per host |
| `recrawl_schedule` | `url`, `next_crawl_at`, `priority` | URLs queued for freshness recrawl |
| `error_logs` | `url`, `error_type`, `message`, `stack`, `created_at` | Per-URL fetch/parse errors |
| `crawl_stats` | `snapshot_at`, `qps`, `queue_depth`, `dedup_hit_rate`, `error_rate` | Time-series metrics snapshots |

## Redis key conventions (for reference, not modified here)

| Key pattern | Type | Purpose |
|-------------|------|---------|
| `content:seen:<sha256>` | STRING (NX) | Content dedup |
| `url:bloom` | STRING (serialized) | Bloom filter backing store |
| `frontier:host:<hostname>` | LIST | Back-queue per host |
| `dns:cache:<hostname>` | STRING | DNS cache entry |

---

After completing the task, remind the user of any follow-up commands needed (e.g., `sqlc generate`, `go run cmd/migrate/main.go up`).
