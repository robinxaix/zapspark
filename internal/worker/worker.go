package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/db/gen"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// Config Worker 配置
type Config struct {
	Queue      *queue.Queue     // Redis 队列
	DB         *db.DB           // 数据库
	Registry   *engine.Registry // 引擎注册表
	Workers    int              // 并发 worker 数
	BlockTime  time.Duration    // 阻塞等待时间
	MaxRetries int              // 最大重试次数
	RetryDelay time.Duration    // 重试延迟
	ConsumerID string           // 消费者 ID
	Logger     *slog.Logger     // 日志实例
}

// Worker 任务处理器
type Worker struct {
	cfg     Config
	logger  *slog.Logger
	wg      sync.WaitGroup
	stopCh  chan struct{}
	stopped bool
	mu      sync.Mutex
}

// New 创建 Worker
func New(cfg Config) *Worker {
	if cfg.Workers <= 0 {
		cfg.Workers = 1
	}
	if cfg.BlockTime <= 0 {
		cfg.BlockTime = 5 * time.Second
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 3
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = 10 * time.Second
	}
	if cfg.ConsumerID == "" {
		cfg.ConsumerID = fmt.Sprintf("worker-%d", time.Now().UnixNano()%10000)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	return &Worker{
		cfg:    cfg,
		logger: cfg.Logger.With("worker", cfg.ConsumerID),
		stopCh: make(chan struct{}),
	}
}

// Start 启动 Worker
func (w *Worker) Start(ctx context.Context) error {
	w.logger.Info("starting worker",
		"workers", w.cfg.Workers,
		"block_time", w.cfg.BlockTime,
		"consumer_id", w.cfg.ConsumerID,
	)

	// 启动多个 worker 协程
	for i := 0; i < w.cfg.Workers; i++ {
		w.wg.Add(1)
		go func(id int) {
			defer w.wg.Done()
			w.run(ctx, id)
		}(i)
	}

	return nil
}

// Stop 停止 Worker
func (w *Worker) Stop() {
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	w.stopped = true
	w.mu.Unlock()

	w.logger.Info("stopping worker")
	close(w.stopCh)
	w.wg.Wait()
	w.logger.Info("worker stopped")
}

// run Worker 主循环
func (w *Worker) run(ctx context.Context, id int) {
	log := w.logger.With("goroutine", id)

	for {
		select {
		case <-w.stopCh:
			log.Debug("worker received stop signal")
			return
		case <-ctx.Done():
			log.Debug("worker context cancelled")
			return
		default:
			// 尝试获取任务
			if w.cfg.Queue == nil {
				// 没有队列，等待一段时间后继续
				time.Sleep(w.cfg.BlockTime)
				continue
			}
			jobs, err := w.cfg.Queue.Dequeue(ctx, w.cfg.ConsumerID, 1, w.cfg.BlockTime)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Error("failed to dequeue", "error", err)
				time.Sleep(time.Second) // 避免频繁错误
				continue
			}

			for _, job := range jobs {
				w.processJob(ctx, job)
			}
		}
	}
}

// processJob 处理单个任务
func (w *Worker) processJob(ctx context.Context, qJob *queue.Job) {
	log := w.logger.With(
		"job_id", qJob.ID,
		"job_type", qJob.Type,
		"attempts", qJob.Attempts,
	)

	log.Debug("processing job")

	// 根据任务类型处理
	var result *ScrapeResult
	var err error

	switch qJob.Type {
	case "scrape":
		result, err = w.handleScrape(ctx, qJob)
	default:
		err = fmt.Errorf("unknown job type: %s", qJob.Type)
	}

	// 处理结果
	if err != nil {
		log.Error("job failed", "error", err, "attempts", qJob.Attempts)

		// 检查是否需要重试
		if qJob.Attempts < w.cfg.MaxRetries {
			w.retryJob(ctx, qJob, err)
		} else {
			w.failJob(ctx, qJob, err)
		}
	} else {
		w.completeJob(ctx, qJob, result)
	}
}

// ScrapeResult 抓取结果
type ScrapeResult struct {
	Markdown string                 `json:"markdown"`
	HTML     string                 `json:"html"`
	Metadata map[string]interface{} `json:"metadata"`
}

// handleScrape 处理抓取任务
func (w *Worker) handleScrape(ctx context.Context, qJob *queue.Job) (*ScrapeResult, error) {
	log := w.logger.With("job_id", qJob.ID)

	// 解析请求
	payload := qJob.Payload
	url, ok := payload["url"].(string)
	if !ok || url == "" {
		return nil, fmt.Errorf("invalid url in job payload")
	}

	teamIDStr, _ := payload["team_id"].(string)
	jobIDStr, _ := payload["job_id"].(string)

	// 转换 job ID
	var jobID pgtype.UUID
	if jobIDStr != "" {
		id, err := uuid.Parse(jobIDStr)
		if err != nil {
			return nil, fmt.Errorf("invalid job id: %w", err)
		}
		jobID = pgtype.UUID{Bytes: id, Valid: true}
	}

	// 更新任务状态为进行中
	if w.cfg.DB != nil && jobID.Valid {
		_, err := w.cfg.DB.Queries().StartJob(ctx, jobID)
		if err != nil {
			log.Warn("failed to update job status to processing", "error", err)
		}
	}

	// 构建抓取请求
	req := &engine.ScrapeRequest{
		URL: url,
	}

	// 从 payload 中提取选项
	if timeout, ok := payload["timeout_ms"].(float64); ok {
		req.Timeout = int(timeout)
	}
	if headers, ok := payload["headers"].(map[string]interface{}); ok {
		req.Headers = make(map[string]string)
		for k, v := range headers {
			if s, ok := v.(string); ok {
				req.Headers[k] = s
			}
		}
	}
	if waitFor, ok := payload["wait_for_selector"].(string); ok {
		req.WaitForSelector = waitFor
	}

	// 执行抓取
	result, err := w.cfg.Registry.Scrape(ctx, req)
	if err != nil {
		return nil, err
	}

	log.Debug("scrape completed",
		"url", result.URL,
		"engine", result.Engine,
		"markdown_len", len(result.Markdown),
	)

	return &ScrapeResult{
		Markdown: result.Markdown,
		HTML:     result.HTML,
		Metadata: map[string]interface{}{
			"url":     result.URL,
			"engine":  result.Engine,
			"size":    len(result.Markdown),
			"team_id": teamIDStr,
		},
	}, nil
}

// completeJob 完成任务
func (w *Worker) completeJob(ctx context.Context, qJob *queue.Job, result *ScrapeResult) {
	log := w.logger.With("job_id", qJob.ID)

	// 确认消息
	if err := w.cfg.Queue.Ack(ctx, qJob.StreamID); err != nil {
		log.Error("failed to ack message", "error", err)
	}

	// 更新数据库状态
	if w.cfg.DB != nil {
		jobIDStr, _ := qJob.Payload["job_id"].(string)
		if jobIDStr != "" {
			jobID, err := uuid.Parse(jobIDStr)
			if err == nil {
				// 将结果序列化为 JSON
				var resultBytes []byte
				if result != nil {
					resultBytes, _ = json.Marshal(result)
				}
				_, err = w.cfg.DB.Queries().CompleteJob(ctx, gen.CompleteJobParams{
					ID:     pgtype.UUID{Bytes: jobID, Valid: true},
					Result: resultBytes,
				})
				if err != nil {
					log.Error("failed to complete job in database", "error", err)
				}
			}
		}
	}

	log.Info("job completed", "stream_id", qJob.StreamID)
}

// retryJob 重试任务
func (w *Worker) retryJob(ctx context.Context, qJob *queue.Job, jobErr error) {
	log := w.logger.With("job_id", qJob.ID)

	// 增加重试次数
	qJob.Attempts++

	// 延迟后重新入队
	delay := time.Duration(qJob.Attempts) * w.cfg.RetryDelay
	log.Info("scheduling retry", "attempt", qJob.Attempts, "delay", delay)

	go func() {
		time.Sleep(delay)
		retryCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// 重新入队
		_, err := w.cfg.Queue.Enqueue(retryCtx, qJob)
		if err != nil {
			log.Error("failed to requeue job", "error", err)
		}
	}()
}

// failJob 标记任务失败
func (w *Worker) failJob(ctx context.Context, qJob *queue.Job, jobErr error) {
	log := w.logger.With("job_id", qJob.ID)

	// 确认消息（即使失败也 ack，避免无限重试）
	if err := w.cfg.Queue.Ack(ctx, qJob.StreamID); err != nil {
		log.Error("failed to ack message", "error", err)
	}

	// 更新数据库状态
	if w.cfg.DB != nil {
		jobIDStr, _ := qJob.Payload["job_id"].(string)
		if jobIDStr != "" {
			jobID, err := uuid.Parse(jobIDStr)
			if err == nil {
				_, err = w.cfg.DB.Queries().FailJob(ctx, gen.FailJobParams{
					ID:    pgtype.UUID{Bytes: jobID, Valid: true},
					Error: pgtype.Text{String: jobErr.Error(), Valid: true},
				})
				if err != nil {
					log.Error("failed to mark job as failed in database", "error", err)
				}
			}
		}
	}

	log.Error("job failed permanently", "error", jobErr, "attempts", qJob.Attempts)
}
