-- name: InsertErrorLog :exec
INSERT INTO error_logs (url, host, error_type, status_code, message)
VALUES ($1, $2, $3, $4, $5);

-- name: ListRecentErrors :many
SELECT id, url, host, error_type, status_code, message, occurred_at
FROM error_logs
ORDER BY occurred_at DESC
LIMIT $1 OFFSET $2;

-- name: CountErrors :one
SELECT COUNT(*) FROM error_logs
WHERE occurred_at > $1;
