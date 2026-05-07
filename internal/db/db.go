package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robinxaix/zapspark/internal/db/gen"
)

// DB 数据库连接封装
type DB struct {
	pool    *pgxpool.Pool
	queries *gen.Queries
}

// New 创建新的数据库连接
func New(ctx context.Context, connString string) (*DB, error) {
	if connString == "" {
		return nil, fmt.Errorf("connection string is required")
	}

	pool, err := pgxpool.New(ctx, connString)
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
