-- name: CreateUsageRecord :one
INSERT INTO usage_records (team_id, month, scrape_count, crawl_count, search_count, credits_used)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (team_id, month) DO UPDATE SET
    scrape_count = usage_records.scrape_count + $3,
    crawl_count = usage_records.crawl_count + $4,
    search_count = usage_records.search_count + $5,
    credits_used = usage_records.credits_used + $6,
    updated_at = now()
RETURNING *;

-- name: GetUsageByTeamAndMonth :one
SELECT * FROM usage_records
WHERE team_id = $1 AND month = $2
LIMIT 1;

-- name: GetUsageByTeamThisMonth :one
SELECT * FROM usage_records
WHERE team_id = $1 AND month = to_char(now(), 'YYYY-MM')
LIMIT 1;

-- name: GetUsageHistory :many
SELECT * FROM usage_records
WHERE team_id = $1
ORDER BY month DESC
LIMIT $2;

-- name: IncrementScrapeCount :one
UPDATE usage_records
SET scrape_count = scrape_count + $3,
    credits_used = credits_used + $3,
    updated_at = now()
WHERE team_id = $1 AND month = $2
RETURNING *;

-- name: IncrementCrawlCount :one
UPDATE usage_records
SET crawl_count = crawl_count + $3,
    credits_used = credits_used + $3,
    updated_at = now()
WHERE team_id = $1 AND month = $2
RETURNING *;

-- name: IncrementSearchCount :one
UPDATE usage_records
SET search_count = search_count + $3,
    credits_used = credits_used + ($3 * 5),
    updated_at = now()
WHERE team_id = $1 AND month = $2
RETURNING *;
