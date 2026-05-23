-- name: ListBlacklist :many
SELECT id, domain, reason, added_at
FROM domain_blacklist
ORDER BY added_at DESC;

-- name: AddToBlacklist :exec
INSERT INTO domain_blacklist (domain, reason)
VALUES ($1, $2)
ON CONFLICT (domain) DO NOTHING;

-- name: RemoveFromBlacklist :exec
DELETE FROM domain_blacklist
WHERE domain = $1;

-- name: IsDomainBlacklisted :one
SELECT EXISTS (
    SELECT 1 FROM domain_blacklist WHERE domain = $1
) AS blacklisted;
