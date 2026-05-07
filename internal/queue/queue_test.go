package queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/queue"
)

func setupTestQueue(t *testing.T) *queue.Queue {
	client := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
	})

	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Skip("Redis not available")
	}

	// 清理测试数据
	client.Del(ctx, "test:scrape")

	return queue.NewQueue(client, "test:scrape", "test-workers")
}

func TestQueue_Enqueue(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	job := &queue.Job{
		Type:    "scrape",
		Payload: map[string]interface{}{"url": "https://example.com"},
	}

	jobID, err := q.Enqueue(ctx, job)
	assert.NoError(t, err)
	assert.NotEmpty(t, jobID)
	assert.NotEmpty(t, job.ID)
}

func TestQueue_EnqueueDequeue(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	// 初始化消费者组
	q.InitGroup(ctx)

	// 入队
	job := &queue.Job{
		Type:    "scrape",
		Payload: map[string]interface{}{"url": "https://example.com"},
		Priority: 1,
	}
	jobID, err := q.Enqueue(ctx, job)
	assert.NoError(t, err)
	assert.NotEmpty(t, jobID)

	// 出队
	jobs, err := q.Dequeue(ctx, "worker-1", 1, time.Second)
	assert.NoError(t, err)
	assert.Len(t, jobs, 1)
	assert.Equal(t, "scrape", jobs[0].Type)
	assert.Equal(t, jobID, jobs[0].ID)
}

func TestQueue_DequeueTimeout(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	q.InitGroup(ctx)

	// 没有消息，应该超时返回 nil
	jobs, err := q.Dequeue(ctx, "worker-1", 1, 100*time.Millisecond)
	assert.NoError(t, err)
	assert.Len(t, jobs, 0)
}

func TestQueue_Ack(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	// 入队
	job := &queue.Job{
		Type:    "scrape",
		Payload: map[string]interface{}{"url": "https://example.com"},
	}
	_, err := q.Enqueue(ctx, job)
	assert.NoError(t, err)

	q.InitGroup(ctx)

	// 出队
	jobs, err := q.Dequeue(ctx, "worker-1", 1, time.Second)
	assert.NoError(t, err)
	assert.Len(t, jobs, 1)

	// 确认
	err = q.Ack(ctx, jobs[0].StreamID)
	assert.NoError(t, err)
}

func TestQueue_Requeue(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	q.InitGroup(ctx)

	// 入队
	job := &queue.Job{
		Type:    "scrape",
		Payload: map[string]interface{}{"url": "https://example.com"},
	}
	_, err := q.Enqueue(ctx, job)
	assert.NoError(t, err)

	// 出队
	jobs, err := q.Dequeue(ctx, "worker-1", 1, time.Second)
	assert.NoError(t, err)
	assert.Len(t, jobs, 1)

	// 重新入队（失败重试）
	err = q.Requeue(ctx, jobs[0])
	assert.NoError(t, err)
	assert.Equal(t, 1, jobs[0].Attempts)
}

func TestQueue_GetStats(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	// 入队几个任务
	for i := 0; i < 3; i++ {
		job := &queue.Job{
			Type:    "scrape",
			Payload: map[string]interface{}{"url": "https://example.com"},
		}
		_, err := q.Enqueue(ctx, job)
		assert.NoError(t, err)
	}

	q.InitGroup(ctx)

	// 出队一个
	jobs, _ := q.Dequeue(ctx, "worker-1", 1, time.Second)
	if len(jobs) > 0 {
		q.Ack(ctx, jobs[0].StreamID)
	}

	stats, err := q.GetStats(ctx)
	assert.NoError(t, err)
	// 验证统计数据存在
	assert.NotNil(t, stats)
}

func TestQueue_Priority(t *testing.T) {
	q := setupTestQueue(t)
	ctx := context.Background()
	defer q.Close()

	// 入队低优先级任务
	job1 := &queue.Job{
		Type:     "scrape",
		Payload:  map[string]interface{}{"url": "https://low-priority.com"},
		Priority: 1,
	}
	jobID1, err := q.Enqueue(ctx, job1)
	assert.NoError(t, err)

	// 入队高优先级任务
	job2 := &queue.Job{
		Type:     "scrape",
		Payload:  map[string]interface{}{"url": "https://high-priority.com"},
		Priority: 10,
	}
	jobID2, err := q.Enqueue(ctx, job2)
	assert.NoError(t, err)

	assert.NotEmpty(t, jobID1)
	assert.NotEmpty(t, jobID2)
}
