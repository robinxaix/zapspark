package config

import (
	"strings"
	"time"

	"github.com/knadh/koanf"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/robinxaix/zapspark/internal/db"
)

type Config struct {
	Server   ServerConfig   `koanf:"server"`
	Database DatabaseConfig `koanf:"database"`
	Redis    RedisConfig    `koanf:"redis"`
	Browser  BrowserConfig  `koanf:"browser"`
	Queue    QueueConfig    `koanf:"queue"`
	Logging  LoggingConfig  `koanf:"logging"`
	Scrape   ScrapeConfig   `koanf:"scrape"`
	Worker   WorkerConfig   `koanf:"worker"`
}

type ServerConfig struct {
	Host string `koanf:"host"`
	Port int    `koanf:"port"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	URL              string `koanf:"url"`
	MaxConns         int32  `koanf:"max_conns"`
	MinConns         int32  `koanf:"min_conns"`
	MaxConnLifetime  string `koanf:"max_conn_lifetime"`
	MaxConnIdleTime  string `koanf:"max_conn_idle_time"`
	HealthCheckPeriod string `koanf:"health_check_period"`
	Host             string `koanf:"host"`
	Port             int    `koanf:"port"`
}

// RedisConfig Redis 配置
type RedisConfig struct {
	URL      string `koanf:"url"`
	PoolSize int    `koanf:"pool_size"`
	Addr     string `koanf:"addr"`
	Stream   string `koanf:"stream"`
	Group    string `koanf:"group"`
	Consumer string `koanf:"consumer"`
}

type BrowserConfig struct {
	Headless       bool `koanf:"headless"`
	MaxPages       int  `koanf:"max_pages"`
	TimeoutSeconds int  `koanf:"timeout_seconds"`
}

type QueueConfig struct {
	Stream   string `koanf:"stream"`
	Group    string `koanf:"group"`
	Consumer string `koanf:"consumer"`
}

type LoggingConfig struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

// ScrapeConfig 抓取相关配置
type ScrapeConfig struct {
	UserAgent string            `koanf:"user_agent"`
	HTTP     HTTPEngineConfig  `koanf:"http"`
	Rod      RodEngineConfig   `koanf:"rod"`
}

type HTTPEngineConfig struct {
	Timeout string `koanf:"timeout"`
}

type RodEngineConfig struct {
	Enabled     bool  `koanf:"enabled"`
	Headless    bool  `koanf:"headless"`
	MaxPages    int   `koanf:"max_pages"`
	Timeout     int   `koanf:"timeout"`
	WaitTimeout int   `koanf:"wait_timeout"`
	Proxy       string `koanf:"proxy"`
}

// WorkerConfig Worker 配置
type WorkerConfig struct {
	Count     int `koanf:"count"`
	BlockTime int `koanf:"block_time"`
	MaxRetries int `koanf:"max_retries"`
	RetryDelay int `koanf:"retry_delay"`
}

func Load(path string) (*Config, error) {
	k := koanf.New(".")

	// 设置默认值
	k.Set("server.host", "0.0.0.0")
	k.Set("server.port", 3002)
	k.Set("redis.pool_size", 100)
	k.Set("browser.headless", true)
	k.Set("browser.max_pages", 10)
	k.Set("browser.timeout_seconds", 30)
	k.Set("logging.level", "info")
	k.Set("logging.format", "json")
	k.Set("queue.stream", "zapfetch:jobs")
	k.Set("queue.group", "workers")
	k.Set("queue.consumer", "worker-1")

	// Worker 默认值
	k.Set("worker.count", 4)
	k.Set("worker.block_time", 5) // 秒
	k.Set("worker.max_retries", 3)
	k.Set("worker.retry_delay", 10) // 秒

	// Database pool defaults
	k.Set("database.max_conns", 50)   // Higher default for web scraping concurrency
	k.Set("database.min_conns", 5)
	k.Set("database.max_conn_lifetime", "1h")
	k.Set("database.max_conn_idle_time", "30m")
	k.Set("database.health_check_period", "1m")

	// Scrape 默认值
	k.Set("scrape.user_agent", "Zapfetch/1.0 (+https://zapfetch.dev)")
	k.Set("scrape.http.timeout", "30s")
	k.Set("scrape.rod.enabled", true)
	k.Set("scrape.rod.headless", true)
	k.Set("scrape.rod.max_pages", 5)
	k.Set("scrape.rod.timeout", 30) // 秒
	k.Set("scrape.rod.wait_timeout", 5) // 秒

	// 1. 加载文件（如果提供）
	if path != "" {
		if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
			return nil, err
		}
	}

	// 2. 加载环境变量（覆盖文件）
	if err := k.Load(env.Provider("ZAPFETCH_", ".", func(s string) string {
		return strings.Replace(strings.ToLower(
			strings.TrimPrefix(s, "ZAPFETCH_")), "_", ".", -1)
	}), nil); err != nil {
		return nil, err
	}

	var cfg Config
	if err := k.Unmarshal("", &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// parseDuration parses a duration string, defaulting to dflt on error.
func parseDuration(s string, dflt time.Duration) time.Duration {
	if s == "" {
		return dflt
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return dflt
	}
	return d
}

// ToPoolConfig converts the database config to a db.PoolConfig.
func (d *DatabaseConfig) ToPoolConfig() db.PoolConfig {
	cfg := db.DefaultPoolConfig()
	if d.MaxConns > 0 {
		cfg.MaxConns = d.MaxConns
	}
	if d.MinConns > 0 {
		cfg.MinConns = d.MinConns
	}
	if d.MaxConnLifetime != "" {
		cfg.MaxConnLifetime = parseDuration(d.MaxConnLifetime, cfg.MaxConnLifetime)
	}
	if d.MaxConnIdleTime != "" {
		cfg.MaxConnIdleTime = parseDuration(d.MaxConnIdleTime, cfg.MaxConnIdleTime)
	}
	if d.HealthCheckPeriod != "" {
		cfg.HealthCheckPeriod = parseDuration(d.HealthCheckPeriod, cfg.HealthCheckPeriod)
	}
	return cfg
}
