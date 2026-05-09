DROP INDEX IF EXISTS idx_activity_type;
DROP INDEX IF EXISTS idx_activity_created_at;
DROP INDEX IF EXISTS idx_activity_team_id;
DROP TABLE IF EXISTS activity_log;

DROP INDEX IF EXISTS idx_api_keys_role;
ALTER TABLE api_keys DROP COLUMN IF EXISTS role;