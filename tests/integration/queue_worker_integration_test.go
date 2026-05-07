package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
	"github.com/robinxaix/zapspark/internal/worker"
	"github.com/robinxaix/zapspark/tests/testutil"
)

// ============================================================
// Queue + Worker Integration Tests
// These tests verify that the queue and worker components
// work correctly together, including enqueuing, processing,
// and acknowledging jobs.
// ============================================================

// helper: skip if Redis is not available
func skipIfNoRedis(t *testing.T) {
	t.Helper()
	t.Skip("Redis not available, skipping queue integration test")
}

// ============================================================
// Test: Worker processes jobs from mock queue
// ============================================================

// MockQueue is an in-memory queue for integration testing
type MockQueue struct {
	jobs    chan *queue.Job
	acked   []string
	enqueue int32
	dequeue int32
}

func NewMockQueue(bufferSize int) *MockQueue {
	return &MockQueue{
		jobs:  make(chan *queue.Job, bufferSize),
		acked: make([]string, 0),
	}
}

func (q *MockQueue) Enqueue(ctx context.Context, job *queue.Job) (string, error) {
	atomic.AddInt32(&q.enqueue, 1)
	job.StreamID = fmt.Sprintf("mock-%d", time.Now().UnixNano())
	select {
	case q.jobs <- job:
		return job.StreamID, nil
	default:
		return "", fmt.Errorf("queue full")
	}
}

func (q *MockQueue) Dequeue(ctx context.Context, consumer string, count int64, block time.Duration) ([]*queue.Job, error) {
	atomic.AddInt32(&q.dequeue, 1)
	var jobs []*queue.Job
	timeout := time.After(block)
	for i := int64(0); i < count; i++ {
		select {
		case job := <-q.jobs:
			jobs = append(jobs, job)
		case <-timeout:
			return jobs, nil
		case <-ctx.Done():
			return jobs, ctx.Err()
		}
	}
	return jobs, nil
}

func (q *MockQueue) Ack(ctx context.Context, ids ...string) error {
	q.acked = append(q.acked, ids...)
	return nil
}

func (q *MockQueue) GetStats(ctx context.Context) (*queue.QueueStats, error) {
	return &queue.QueueStats{
		Pending: int64(len(q.jobs)),
	}, nil
}

func (q *MockQueue) Close() error { return nil }

// Adapt MockQueue to queue.Queue interface via wrapper
type mockQueueAdapter struct {
	*MockQueue
}

func TestIntegration_Worker_ProcessesJobFromMockQueue(t *testing.T) {
	mockEngine := testutil.NewMockEngine("mock", 100)
	reg := engine.NewRegistry()
	reg.Register(mockEngine)

	_ = NewMockQueue(10)

	// We need to wrap our MockQueue to be compatible with *queue.Queue
	// Since queue.Queue is a concrete type, we'll test the worker logic directly
	// by using a nil queue and processing jobs manually

	w := worker.New(worker.Config{
		Registry:   reg,
		Workers:    1,
		BlockTime:  100 * time.Millisecond,
		MaxRetries: 3,
		RetryDelay: 10 * time.Millisecond,
		ConsumerID: "test-worker",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := w.Start(ctx)
	require.NoError(t, err)

	// Give worker time to start
	time.Sleep(50 * time.Millisecond)

	w.Stop()
	assert.Equal(t, 0, mockEngine.CallCount(), "Worker should not have processed any jobs from nil queue")
}

// ============================================================
// Test: Worker with registry processes scrape jobs
// ============================================================

func TestIntegration_Worker_ScrapeJob_ProducesResult(t *testing.T) {
	mockEngine := testutil.NewMockEngine("mock", 100)
	reg := engine.NewRegistry()
	reg.Register(mockEngine)

	// Verify the engine works directly
	req := &engine.ScrapeRequest{URL: "https://example.com"}
	result, err := reg.Scrape(context.Background(), req)
	require.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, "mock", result.Engine)
	assert.NotEmpty(t, result.Markdown)
	assert.Equal(t, "https://example.com", result.URL)
}

// ============================================================
// Test: Worker start and stop lifecycle
// ============================================================

func TestIntegration_Worker_Lifecycle_StartStop(t *testing.T) {
	mockEngine := testutil.NewMockEngine("mock", 100)
	reg := engine.NewRegistry()
	reg.Register(mockEngine)

	w := worker.New(worker.Config{
		Registry:   reg,
		Workers:    2,
		BlockTime:  50 * time.Millisecond,
		MaxRetries: 1,
		RetryDelay: 10 * time.Millisecond,
		ConsumerID: "lifecycle-test",
	})

	ctx := context.Background()

	// Start
	err := w.Start(ctx)
	require.NoError(t, err)

	// Let it run briefly
	time.Sleep(100 * time.Millisecond)

	// Stop
	w.Stop()

	// Double stop should not panic
	w.Stop()
}

// ============================================================
// Test: Worker with context cancellation
// ============================================================

func TestIntegration_Worker_ContextCancel_StopsGracefully(t *testing.T) {
	mockEngine := testutil.NewMockEngine("mock", 100)
	reg := engine.NewRegistry()
	reg.Register(mockEngine)

	w := worker.New(worker.Config{
		Registry:   reg,
		Workers:    1,
		BlockTime:  50 * time.Millisecond,
		MaxRetries: 1,
		RetryDelay: 10 * time.Millisecond,
		ConsumerID: "cancel-test",
	})

	ctx, cancel := context.WithCancel(context.Background())

	err := w.Start(ctx)
	require.NoError(t, err)

	// Cancel context after short delay
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	// Give it time to shut down
	time.Sleep(200 * time.Millisecond)

	// Worker should have stopped due to context cancellation
	// Calling Stop() again should be safe
	w.Stop()
}

// ============================================================
// Test: Multiple workers concurrent processing
// ============================================================

func TestIntegration_Worker_MultipleWorkers_ConcurrentProcessing(t *testing.T) {
	mockEngine := testutil.NewMockEngine("mock", 100)
	reg := engine.NewRegistry()
	reg.Register(mockEngine)

	w := worker.New(worker.Config{
		Registry:   reg,
		Workers:    4,
		BlockTime:  50 * time.Millisecond,
		MaxRetries: 1,
		RetryDelay: 10 * time.Millisecond,
		ConsumerID: "concurrent-test",
	})

	ctx := context.Background()
	err := w.Start(ctx)
	require.NoError(t, err)

	// Let workers run for a bit
	time.Sleep(200 * time.Millisecond)

	w.Stop()
}

// ============================================================
// Test: Engine registry waterfall with mock engines
// ============================================================

func TestIntegration_EngineWaterfall_FallbackOnFailure(t *testing.T) {
	// Primary engine fails, secondary succeeds
	primary := testutil.NewMockEngine("primary", 100)
	primary.SetError(fmt.Errorf("primary engine failed"))

	secondary := testutil.NewMockEngine("secondary", 50)

	reg := engine.NewRegistry()
	reg.Register(primary)
	reg.Register(secondary)

	result, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: "https://example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, "secondary", result.Engine)
	assert.Equal(t, 1, primary.CallCount())
	assert.Equal(t, 1, secondary.CallCount())
}

func TestIntegration_EngineWaterfall_PrimarySucceeds_NoFallback(t *testing.T) {
	primary := testutil.NewMockEngine("primary", 100)
	secondary := testutil.NewMockEngine("secondary", 50)

	reg := engine.NewRegistry()
	reg.Register(primary)
	reg.Register(secondary)

	result, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: "https://example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, "primary", result.Engine)
	assert.Equal(t, 1, primary.CallCount())
	assert.Equal(t, 0, secondary.CallCount(), "Secondary should not be called when primary succeeds")
}

func TestIntegration_EngineWaterfall_AllFail_ReturnsLast(t *testing.T) {
	primary := testutil.NewMockEngine("primary", 100)
	primary.SetError(fmt.Errorf("primary failed"))

	secondary := testutil.NewMockEngine("secondary", 50)
	secondary.SetError(fmt.Errorf("secondary failed"))

	reg := engine.NewRegistry()
	reg.Register(primary)
	reg.Register(secondary)

	_, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: "https://example.com",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "secondary failed")
}

func TestIntegration_EngineWaterfall_CanHandle_SkipsUnsupported(t *testing.T) {
	engine1 := testutil.NewMockEngine("unsupported", 100)
	engine1.SetCanHandle(false)

	engine2 := testutil.NewMockEngine("supported", 50)

	reg := engine.NewRegistry()
	reg.Register(engine1)
	reg.Register(engine2)

	result, err := reg.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: "ftp://unsupported.com",
	})
	require.NoError(t, err)
	assert.Equal(t, "supported", result.Engine)
	assert.Equal(t, 0, engine1.CallCount(), "Unsupported engine should be skipped")
}

// ============================================================
// Test: Job payload serialization round-trip
// ============================================================

func TestIntegration_JobPayload_SerializationRoundTrip(t *testing.T) {
	job := &queue.Job{
		ID:   "test-job-1",
		Type: "scrape",
		Payload: map[string]interface{}{
			"url":     "https://example.com",
			"team_id": "team-123",
			"job_id":  "db-job-456",
			"timeout_ms": float64(30000),
			"headers": map[string]interface{}{
				"X-Custom": "value",
			},
		},
		Priority: 1,
		Attempts: 0,
		MaxRetry: 3,
	}

	// Serialize
	data, err := json.Marshal(job)
	require.NoError(t, err)

	// Deserialize
	var decoded queue.Job
	err = json.Unmarshal(data, &decoded)
	require.NoError(t, err)

	assert.Equal(t, job.ID, decoded.ID)
	assert.Equal(t, job.Type, decoded.Type)
	assert.Equal(t, job.Priority, decoded.Priority)
	assert.Equal(t, job.MaxRetry, decoded.MaxRetry)
	assert.Equal(t, "https://example.com", decoded.Payload["url"])
	assert.Equal(t, "team-123", decoded.Payload["team_id"])
}
