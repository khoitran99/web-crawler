-- +migrate Up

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

-- +migrate Down

DROP TABLE IF EXISTS domain_blacklist;
DROP TABLE IF EXISTS error_logs;
