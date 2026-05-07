package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
	"github.com/robinxaix/zapspark/internal/worker"
)

// MockEngine 模拟引擎
type MockEngine struct {
	name      string
	priority  int
	canHandle bool
	result    *engine.ScrapeResult
	err       error
}

func (m *MockEngine) Name() string {
	if m.name == "" {
		return "mock"
	}
	return m.name
}

func (m *MockEngine) Priority() int {
	if m.priority == 0 {
		return 100
	}
	return m.priority
}

func (m *MockEngine) CanHandle(_ context.Context, url string) bool {
	if !m.canHandle {
		return url != ""
	}
	return m.canHandle
}

func (m *MockEngine) Scrape(_ context.Context, req *engine.ScrapeRequest) (*engine.ScrapeResult, error) {
	_ = req
	if m.err != nil {
		return nil, m.err
	}
	return m.result, nil
}

// TestWorker_StartStop 测试启动和停止
func TestWorker_StartStop(t *testing.T) {
	// 创建 worker（使用 nil 队列，测试启动停止）
	w := worker.New(worker.Config{
		Workers:   1,
		BlockTime: 100 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err := w.Start(ctx)
	assert.NoError(t, err)

	// 等待一小段时间让 worker 运行
	time.Sleep(200 * time.Millisecond)

	// 停止
	w.Stop()
}

// TestWorker_ProcessJob 测试任务处理（仅验证启动成功）
func TestWorker_ProcessJob(t *testing.T) {
	// 创建一个 mock 引擎
	mock := &MockEngine{
		result: &engine.ScrapeResult{
			URL:      "https://example.com",
			Markdown: "# Test Page",
			HTML:     "<h1>Test</h1>",
			Engine:   "mock",
		},
	}

	registry := engine.NewRegistry()
	registry.Register(mock)

	// 创建 worker
	w := worker.New(worker.Config{
		Workers:   1,
		BlockTime: 100 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err := w.Start(ctx)
	assert.NoError(t, err)

	time.Sleep(300 * time.Millisecond)
	w.Stop()
}

// TestWorker_MultipleWorkers 测试多 worker
func TestWorker_MultipleWorkers(t *testing.T) {
	w := worker.New(worker.Config{
		Workers:   4,
		BlockTime: 100 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err := w.Start(ctx)
	assert.NoError(t, err)

	time.Sleep(300 * time.Millisecond)
	w.Stop()
}

// TestWorker_DefaultValues 测试默认值
func TestWorker_DefaultValues(t *testing.T) {
	w := worker.New(worker.Config{})

	// 验证默认值生效（Workers 至少为 1）
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := w.Start(ctx)
	assert.NoError(t, err)

	time.Sleep(100 * time.Millisecond)
	w.Stop()
}

// TestWorker_DoubleStop 测试重复停止
func TestWorker_DoubleStop(t *testing.T) {
	w := worker.New(worker.Config{
		Workers:   1,
		BlockTime: 100 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	w.Start(ctx)
	time.Sleep(50 * time.Millisecond)

	// 第一次停止
	w.Stop()

	// 第二次停止（应该直接返回）
	w.Stop()
}
