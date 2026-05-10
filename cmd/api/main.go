package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
	"github.com/robinxaix/zapspark/internal/api"
	"github.com/robinxaix/zapspark/internal/apikey"
	"github.com/robinxaix/zapspark/internal/config"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/quota"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

func main() {
	cfg, err := config.Load("")
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	var logger *slog.Logger
	if os.Getenv("LOG_FORMAT") == "text" {
		logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
	} else {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	slog.SetDefault(logger)

	slog.Info("starting zapfetch",
		"host", cfg.Server.Host,
		"port", cfg.Server.Port,
		"env", os.Getenv("ENVIRONMENT"),
	)

	database, err := db.NewWithPoolConfig(context.Background(), cfg.Database.URL, cfg.Database.ToPoolConfig())
	if err != nil {
		slog.Warn("failed to connect to database, running without DB", "error", err)
		database = nil
	} else {
		defer database.Close()
		poolCfg := cfg.Database.ToPoolConfig()
		slog.Info("database connected",
			"max_conns", poolCfg.MaxConns,
			"min_conns", poolCfg.MinConns,
			"max_conn_lifetime", poolCfg.MaxConnLifetime,
			"health_check_period", poolCfg.HealthCheckPeriod,
		)
	}

	var q *queue.Queue
	if cfg.Redis.URL != "" || cfg.Redis.Addr != "" {
		addr := cfg.Redis.Addr
		if addr == "" {
			opt, err := redis.ParseURL(cfg.Redis.URL)
			if err != nil {
				slog.Warn("failed to parse redis URL", "error", err)
			} else {
				addr = opt.Addr
			}
		}
		if addr != "" {
			poolSize := cfg.Redis.PoolSize
		if poolSize == 0 {
			poolSize = 100
		}
		redisCli := redis.NewClient(&redis.Options{
			Addr:         addr,
			PoolSize:     poolSize,
			MinIdleConns: 10,
			MaxRetries:   3,
			ReadTimeout:  3 * time.Second,
			WriteTimeout: 3 * time.Second,
		})
			if err := redisCli.Ping(context.Background()).Err(); err != nil {
				slog.Warn("redis unavailable, queue disabled", "error", err)
				redisCli.Close()
			} else {
				stream := cfg.Redis.Stream
				if stream == "" {
					stream = "zapfetch:jobs"
				}
				group := cfg.Redis.Group
				if group == "" {
					group = "workers"
				}
				q = queue.NewQueue(redisCli, stream, group)
				_ = q.InitGroup(context.Background())
				slog.Info("redis queue initialized", "stream", stream, "group", group)
			}
		}
	}

	var qm *quota.Manager
	if database != nil {
		qm = quota.NewManager(database.Queries())
		slog.Info("quota manager initialized")
	}

	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())

	if cfg.Scrape.Rod.Enabled {
		rodEngine, err := engine.NewRodEngine(engine.RodConfig{
			Headless:       cfg.Scrape.Rod.Headless,
			Timeout:        time.Duration(cfg.Scrape.Rod.Timeout) * time.Second,
			WaitTimeout:    time.Duration(cfg.Scrape.Rod.WaitTimeout) * time.Second,
			Proxy:          cfg.Scrape.Rod.Proxy,
			MaxConcurrency: cfg.Scrape.Rod.MaxPages,
		})
		if err != nil {
			slog.Warn("failed to initialize Rod engine", "error", err)
		} else {
			reg.Register(rodEngine)
			slog.Info("rod engine registered")
			defer rodEngine.Close()
		}
	}

	slog.Info("engines registered", "count", len(reg.GetEngines()))

	// Shared service layer — used by both HTTP and gRPC handlers
	var jobsRepo *db.JobsRepository
	if database != nil {
		jobsRepo = db.NewJobsRepository(database)
	}
	scrapeService := api.NewScrapeService(reg, q, jobsRepo)

	// API Key manager (for admin panel key creation)
	var keyMgr *apikey.Manager
	if database != nil {
		keyMgr = apikey.NewManager(database.Queries())
	}

	router := api.NewRouter(reg, database, q, qm, scrapeService, keyMgr)

	// --- gRPC server ---
	var grpcSrv *grpc.Server
	grpcPort := cfg.Server.Port + 1
	if database != nil {
		grpcHandler := api.NewGrpcHandler(scrapeService)

		// Read API keys from env (comma-separated)
		var apiKeys []string
		if envKeys := os.Getenv("ZAPFETCH_API_KEYS"); envKeys != "" {
			for _, k := range strings.Split(envKeys, ",") {
				if k = strings.TrimSpace(k); k != "" {
					apiKeys = append(apiKeys, k)
				}
			}
		}

		grpcOpts := api.BuildGrpcInterceptors(apiKeys, 30*time.Second)
		grpcSrv = grpc.NewServer(grpcOpts)
		zapfetchv1.RegisterZapfetchServiceServer(grpcSrv, grpcHandler)

		grpcLis, err := net.Listen("tcp", fmt.Sprintf("%s:%d", cfg.Server.Host, grpcPort))
		if err != nil {
			slog.Error("failed to listen for gRPC", "error", err)
			os.Exit(1)
		}
		go func() {
			slog.Info("gRPC server starting", "addr", grpcLis.Addr().String())
			if err := grpcSrv.Serve(grpcLis); err != nil {
				slog.Error("gRPC server error", "error", err)
			}
		}()
	}

	addr := fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("server starting", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if q != nil {
		q.Close()
	}

	if grpcSrv != nil {
		slog.Info("shutting down gRPC server...")
		grpcSrv.GracefulStop()
	}

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shutdown", "error", err)
	}

	slog.Info("server stopped")
}