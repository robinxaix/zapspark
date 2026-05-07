package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/robinxaix/zapspark/internal/config"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/logger"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
	"github.com/robinxaix/zapspark/internal/worker"
)

func main() {
	ctx := context.Background()

	// 加载配置
	cfg, err := config.Load("")
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// 初始化日志
	logger.Init(cfg.Logging.Level, cfg.Logging.Format, os.Stdout)
	log := slog.Default()
	log.Info("worker starting")

	// 连接数据库
	database, err := db.New(ctx, cfg.Database.URL)
	if err != nil {
		log.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer database.Close()
	log.Info("database connected", "host", cfg.Database.Host)

	// 连接 Redis
	redisClient := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		PoolSize: cfg.Redis.PoolSize,
	})
	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Error("failed to connect to redis", "error", err)
		os.Exit(1)
	}
	defer redisClient.Close()
	log.Info("redis connected", "addr", cfg.Redis.Addr)

	// 初始化 Redis 队列
	q := queue.NewQueue(redisClient, cfg.Redis.Stream, cfg.Redis.Group)
	if err := q.InitGroup(ctx); err != nil {
		log.Warn("failed to init queue group", "error", err)
	}

	// 初始化引擎注册表
	registry := engine.NewRegistry()

	// 注册 HTTP 引擎
	httpEngine := engine.NewHTTPEngine()
	registry.Register(httpEngine)
	log.Info("registered engine", "name", httpEngine.Name())

	// 注册 Rod 浏览器引擎（如果配置启用）
	if cfg.Scrape.Rod.Enabled {
		rodEngine, err := engine.NewRodEngine(engine.RodConfig{
			Headless:    cfg.Scrape.Rod.Headless,
			Timeout:     time.Duration(cfg.Scrape.Rod.Timeout) * time.Second,
			WaitTimeout: time.Duration(cfg.Scrape.Rod.WaitTimeout) * time.Second,
			Proxy:       cfg.Scrape.Rod.Proxy,
			UserAgent:   cfg.Scrape.UserAgent,
		})
		if err != nil {
			log.Warn("failed to init rod engine, skipping", "error", err)
		} else {
			registry.Register(rodEngine)
			log.Info("registered engine", "name", rodEngine.Name())
			defer rodEngine.Close()
		}
	}

	// Worker 配置
	workerConfig := worker.Config{
		Queue:      q,
		DB:        database,
		Registry:   registry,
		Workers:    cfg.Worker.Count,
		BlockTime:  time.Duration(cfg.Worker.BlockTime) * time.Second,
		MaxRetries: cfg.Worker.MaxRetries,
		RetryDelay: time.Duration(cfg.Worker.RetryDelay) * time.Second,
		Logger:     log,
	}

	// 创建 Worker
	w := worker.New(workerConfig)

	// 启动 Worker
	if err := w.Start(ctx); err != nil {
		log.Error("failed to start worker", "error", err)
		os.Exit(1)
	}
	log.Info("worker started", "workers", cfg.Worker.Count)

	// 等待信号
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Info("received shutdown signal")
	w.Stop()
	fmt.Println("worker stopped")
}
