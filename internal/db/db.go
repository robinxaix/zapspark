package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robinxaix/zapspark/internal/db/gen"
)

// DB 数据库连接封装
type DB struct {
	pool    *pgxpool.Pool
	queries *gen.Queries
}

// PoolConfig configures the pgx connection pool.
type PoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

// DefaultPoolConfig returns sensible defaults.
func DefaultPoolConfig() PoolConfig {
	return PoolConfig{
		MaxConns:        20,
		MinConns:        2,
		MaxConnLifetime: 1 * time.Hour,
		MaxConnIdleTime: 30 * time.Minute,
	}
}

// New 创建新的数据库连接
func New(ctx context.Context, connString string) (*DB, error) {
	return NewWithPoolConfig(ctx, connString, DefaultPoolConfig())
}

// NewWithPoolConfig 创建带连接池配置的数据库连接
func NewWithPoolConfig(ctx context.Context, connString string, cfg PoolConfig) (*DB, error) {
	if connString == "" {
		return nil, fmt.Errorf("connection string is required")
	}

	pgCfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("parse connection string: %w", err)
	}

	pgCfg.MaxConns = cfg.MaxConns
	pgCfg.MinConns = cfg.MinConns
	pgCfg.MaxConnLifetime = cfg.MaxConnLifetime
	pgCfg.MaxConnIdleTime = cfg.MaxConnIdleTime

	pool, err := pgxpool.NewWithConfig(ctx, pgCfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	// 测试连接
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return &DB{
		pool:    pool,
		queries: gen.New(pool),
	}, nil
}

// Close 关闭数据库连接
func (db *DB) Close() {
	if db.pool != nil {
		db.pool.Close()
	}
}

// Pool 返回连接池
func (db *DB) Pool() *pgxpool.Pool {
	return db.pool
}

// Queries 返回查询接口
func (db *DB) Queries() *gen.Queries {
	return db.queries
}
