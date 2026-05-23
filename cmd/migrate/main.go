package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/jackc/pgx/v4"
)

func main() {
	dsn := flag.String("dsn", "postgres://crawler:crawler@localhost:5434/webcrawler?sslmode=disable", "PostgreSQL DSN")
	flag.Parse()

	direction := "up"
	if len(os.Args) > 1 && (os.Args[1] == "up" || os.Args[1] == "down") {
		direction = os.Args[1]
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, *dsn)
	if err != nil {
		log.Fatalf("connect to postgres: %v", err)
	}
	defer conn.Close(ctx)

	switch direction {
	case "up":
		if err := migrateUp(ctx, conn); err != nil {
			log.Fatalf("migrate up: %v", err)
		}
		fmt.Println("migrations applied successfully")
	case "down":
		if err := migrateDown(ctx, conn); err != nil {
			log.Fatalf("migrate down: %v", err)
		}
		fmt.Println("migrations rolled back")
	default:
		log.Fatalf("unknown direction: %s", direction)
	}
}

func migrateUp(ctx context.Context, conn *pgx.Conn) error {
	_, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS error_logs (
			id          BIGSERIAL PRIMARY KEY,
			url         TEXT        NOT NULL,
			host        TEXT        NOT NULL,
			error_type  TEXT        NOT NULL,
			status_code INT,
			message     TEXT,
			occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_error_logs_host        ON error_logs(host);
		CREATE INDEX IF NOT EXISTS idx_error_logs_occurred_at ON error_logs(occurred_at DESC);

		CREATE TABLE IF NOT EXISTS domain_blacklist (
			id       BIGSERIAL PRIMARY KEY,
			domain   TEXT        NOT NULL UNIQUE,
			reason   TEXT,
			added_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS crawl_stats (
			id              BIGSERIAL PRIMARY KEY,
			recorded_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			qps             FLOAT       NOT NULL,
			pages_total     BIGINT      NOT NULL,
			pages_deduped   BIGINT      NOT NULL,
			urls_discovered BIGINT      NOT NULL,
			errors          BIGINT      NOT NULL,
			frontier_depth  INT         NOT NULL,
			active_workers  INT         NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_crawl_stats_recorded_at ON crawl_stats(recorded_at DESC);
	`)
	return err
}

func migrateDown(ctx context.Context, conn *pgx.Conn) error {
	_, err := conn.Exec(ctx, `
		DROP TABLE IF EXISTS crawl_stats;
		DROP TABLE IF EXISTS domain_blacklist;
		DROP TABLE IF EXISTS error_logs;
	`)
	return err
}
