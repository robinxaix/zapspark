-- 迁移回滚: 001_initial_schema
-- 描述: 回滚初始数据库架构

-- 删除触发器
DROP TRIGGER IF EXISTS update_subscriptions_updated_at ON subscriptions;
DROP TRIGGER IF EXISTS update_jobs_updated_at ON jobs;
DROP TRIGGER IF EXISTS update_teams_updated_at ON teams;

-- 删除函数
DROP FUNCTION IF EXISTS update_updated_at_column();

-- 删除表
DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS subscriptions;
DROP TABLE IF EXISTS usage_records;
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS teams;

-- 删除扩展（谨慎）
-- DROP EXTENSION IF EXISTS "uuid-ossp";
