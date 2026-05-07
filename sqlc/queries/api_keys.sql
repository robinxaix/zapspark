-- name: CreateAPIKey :one
INSERT INTO api_keys (team_id, key_hash, name)
VALUES ($1, $2, $3)
RETURNING *;


-- name: GetAPIKeyByHash :one
SELECT * FROM api_keys
WHERE key_hash = $1 AND revoked_at IS NULL
LIMIT 1;

-- name: RevokeAPIKey :one
UPDATE api_keys
SET revoked_at = now()
WHERE id = $1
RETURNING *;

-- name: GetAPIKeysByTeamID :many
SELECT * FROM api_keys
WHERE team_id = $1 AND revoked_at IS NULL
ORDER BY created_at DESC;

-- name: UpdateLastUsedAt :one
UPDATE api_keys
SET last_used_at = now()
WHERE id = $1
RETURNING *;
