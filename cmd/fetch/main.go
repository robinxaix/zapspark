package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/bytedance/sonic"
	"github.com/robinxaix/zapspark/internal/config"
	"github.com/robinxaix/zapspark/internal/logger"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

func main() {
	// 命令行参数
	url := flag.String("url", "", "URL to scrape (required)")
	timeout := flag.Duration("timeout", 30*time.Second, "Request timeout")
	waitFor := flag.String("wait-for", "", "CSS selector to wait for")
	format := flag.String("format", "markdown", "Output format: markdown, html, text")
	includeHTML := flag.Bool("html", false, "Include raw HTML")
	includeMarkdown := flag.Bool("markdown", false, "Include markdown (default if not specified)")
	verbose := flag.Bool("v", false, "Verbose output")
	flag.Parse()

	// 验证参数
	if *url == "" {
		fmt.Fprintln(os.Stderr, "Error: -url is required")
		flag.Usage()
		os.Exit(1)
	}

	// 初始化日志
	logger.Init("warn", "text", os.Stderr)
	if *verbose {
		logger.Init("debug", "text", os.Stderr)
	}
	log := slog.Default()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	// 加载配置
	cfg, err := config.Load("")
	if err != nil {
		log.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// 初始化引擎注册表
	registry := engine.NewRegistry()

	// 注册 HTTP 引擎
	httpEngine := engine.NewHTTPEngine()
	registry.Register(httpEngine)

	// 注册 Rod 引擎（如果可用）
	rodEngine, err := engine.NewRodEngine(engine.RodConfig{
		Headless:    true,
		Timeout:     *timeout,
		WaitTimeout: 5 * time.Second,
		UserAgent:   cfg.Scrape.UserAgent,
	})
	if err != nil {
		if *verbose {
			log.Info("Rod not available, using HTTP only", "error", err)
		}
	} else {
		registry.Register(rodEngine)
		defer rodEngine.Close()
	}

	if *verbose {
		log.Info("scraping", "url", *url, "timeout", *timeout)
	}

	// 构建抓取请求
	req := &engine.ScrapeRequest{
		URL:             *url,
		WaitForSelector: *waitFor,
		Headers:         map[string]string{},
	}

	// 执行抓取
	result, err := registry.Scrape(ctx, req)
	if err != nil {
		log.Error("scrape failed", "error", err)
		os.Exit(1)
	}

	if *verbose {
		log.Info("scrape completed",
			"engine", result.Engine,
			"size", len(result.Markdown),
			"url", result.URL,
		)
	}

	// 输出结果
	output := make(map[string]interface{})
	output["url"] = result.URL
	output["engine"] = result.Engine

	switch *format {
	case "markdown":
		fmt.Println(result.Markdown)
	case "html":
		fmt.Println(result.HTML)
	case "text":
		// 简单去除 markdown 标记
		text := result.Markdown
		fmt.Println(text)
	case "json":
		if *includeHTML {
			output["html"] = result.HTML
		}
		if *includeMarkdown || *format == "json" {
			output["markdown"] = result.Markdown
		}
		if result.Links != nil {
			output["links"] = result.Links
		}
		if result.Images != nil {
			output["images"] = result.Images
		}
		enc := sonic.ConfigDefault.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(output)
	default:
		fmt.Println(result.Markdown)
	}
}
