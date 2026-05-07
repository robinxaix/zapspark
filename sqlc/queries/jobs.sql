-- name: CreateJob :one
INSERT INTO jobs (team_id, type, status, url, options, priority)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: CreateBatchJob :one
INSERT INTO jobs (team_id, type, status, urls, options, priority)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetJobByID :one
SELECT * FROM jobs WHERE id = $1 LIMIT 1;

-- name: GetJobsByTeamID :many
SELECT * FROM jobs
WHERE team_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetJobsByTeamAndStatus :many
SELECT * FROM jobs
WHERE team_id = $1 AND status = $2
ORDER BY created_at DESC
LIMIT $3 OFFSET $4;

-- name: GetPendingJobs :many
SELECT * FROM jobs
WHERE status = 'pending'
ORDER BY priority DESC, created_at ASC
LIMIT $1;

-- name: UpdateJobStatus :one
UPDATE jobs
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CompleteJob :one
UPDATE jobs
SET status = 'completed',
    result = $2,
    updated_at = now(),
    completed_at = now()
WHERE id = $1
RETURNING *;

-- name: FailJob :one
UPDATE jobs
SET status = 'failed',
    error = $2,
    updated_at = now(),
    completed_at = now()
WHERE id = $1
RETURNING *;

-- name: StartJob :one
UPDATE jobs
SET status = 'processing',
    started_at = now(),
    attempts = attempts + 1,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CountJobsByTeamAndStatus :one
SELECT COUNT(*) FROM jobs
WHERE team_id = $1 AND status = $2;

-- name: CountJobsByTeam :one
SELECT COUNT(*) FROM jobs
WHERE team_id = $1;

-- name: DeleteOldJobs :exec
DELETE FROM jobs
WHERE status IN ('completed', 'failed', 'cancelled')
AND completed_at < now() - INTERVAL '7 days';
