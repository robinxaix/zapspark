-- 迁移: 002_admin_roles
-- 描述: 添加 API Key 角色（admin/user）支持

ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS role VARCHAR(20) NOT NULL DEFAULT 'user';
CREATE INDEX IF NOT EXISTS idx_api_keys_role ON api_keys(role);

-- 添加活动日志表
CREATE TABLE IF NOT EXISTS activity_log (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    type VARCHAR(50) NOT NULL,     -- scrape, crawl, map, search, extract, batch, parse
    status VARCHAR(50) NOT NULL,    -- success, failed, processing
    job_id UUID,
    url TEXT,
    credits_used INT NOT NULL DEFAULT 0,
    duration_ms DOUBLE PRECISION DEFAULT 0,
    metadata JSONB DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_activity_team_id ON activity_log(team_id);
CREATE INDEX IF NOT EXISTS idx_activity_created_at ON activity_log(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_activity_type ON activity_log(type);