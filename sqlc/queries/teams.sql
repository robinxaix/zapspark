-- name: CreateTeam :one
INSERT INTO teams (name, plan, credits_balance)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetTeamByAPIKeyHash :one
SELECT t.id, t.name, t.plan, t.credits_balance
FROM teams t
JOIN api_keys ak ON t.id = ak.team_id
WHERE ak.key_hash = $1 AND ak.revoked_at IS NULL
LIMIT 1;

-- name: GetTeamByID :one
SELECT * FROM teams WHERE id = $1 LIMIT 1;

-- name: UpdateCreditsBalance :one
UPDATE teams
SET credits_balance = $2
WHERE id = $1
RETURNING *;

-- name: DeductCredits :one
UPDATE teams
SET credits_balance = credits_balance - $2
WHERE id = $1 AND credits_balance >= $2
RETURNING *;
