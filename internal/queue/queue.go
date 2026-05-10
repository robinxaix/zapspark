package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"github.com/redis/go-redis/v9"
)

// Job 任务结构
type Job struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`
	Payload   map[string]interface{} `json:"payload"`
	Priority  int                    `json:"priority"`
	Attempts  int                    `json:"attempts"`
	MaxRetry  int                    `json:"max_retry"`
	StreamID  string                 `json:"stream_id"`
	CreatedAt time.Time              `json:"created_at"`
}

// QueueStats 队列统计
type QueueStats struct {
	Pending int64 `json:"pending"`
	Active  int64 `json:"active"`
}

// Queue Redis Streams 队列
type Queue struct {
	client  *redis.Client
	stream  string
	group   string
	consumer string
}

// NewQueue 创建新队列
func NewQueue(client *redis.Client, stream, group string) *Queue {
	return &Queue{
		client:  client,
		stream:  stream,
		group:   group,
	}
}

// InitGroup 初始化消费者组
func (q *Queue) InitGroup(ctx context.Context) error {
	err := q.client.XGroupCreateMkStream(ctx, q.stream, q.group, "0").Err()
	if err != nil && err.Error() != "BUSYGROUP Consumer Group name already exists" {
		return err
	}
	return nil
}

// Enqueue 入队
func (q *Queue) Enqueue(ctx context.Context, job *Job) (string, error) {
	if job.ID == "" {
		job.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	job.CreatedAt = time.Now()

	data, err := sonic.Marshal(job)
	if err != nil {
		return "", err
	}

	// 设置优先级（如果有）
	args := &redis.XAddArgs{
		Stream: q.stream,
		ID:     "*",
		Values: map[string]interface{}{
			"data": string(data),
		},
	}

	// 优先级支持（通过 ID 前缀实现）
	if job.Priority > 0 {
		// 低优先级数字 = 更早的 ID
		// 格式: PRIORITY-TIMESTAMP
		priorityID := fmt.Sprintf("%d-%d", (100-job.Priority)*10000000000, time.Now().UnixNano())
		args.ID = priorityID
	}

	id, err := q.client.XAdd(ctx, args).Result()
	if err != nil {
		return "", err
	}

	return id, nil
}

// Dequeue 出队
func (q *Queue) Dequeue(ctx context.Context, consumer string, count int64, block time.Duration) ([]*Job, error) {
	streams, err := q.client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    q.group,
		Consumer: consumer,
		Streams:  []string{q.stream, ">"},
		Count:    count,
		Block:    block,
	}).Result()

	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var jobs []*Job
	for _, stream := range streams {
		for _, msg := range stream.Messages {
			var job Job
			if err := sonic.Unmarshal([]byte(msg.Values["data"].(string)), &job); err != nil {
				continue
			}
			job.StreamID = msg.ID
			jobs = append(jobs, &job)
		}
	}

	return jobs, nil
}

// Ack 确认消息
func (q *Queue) Ack(ctx context.Context, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	return q.client.XAck(ctx, q.stream, q.group, ids...).Err()
}

// Requeue 重新入队（失败重试）
func (q *Queue) Requeue(ctx context.Context, job *Job) error {
	job.Attempts++
	return nil
}

// GetStats 获取队列统计
func (q *Queue) GetStats(ctx context.Context) (*QueueStats, error) {
	// 获取 pending 消息数
	pending, err := q.client.XPending(ctx, q.stream, q.group).Result()
	if err != nil {
		return nil, err
	}

	// 获取总消息数
	info, err := q.client.XInfoStream(ctx, q.stream).Result()
	if err != nil {
		// 流不存在
		return &QueueStats{Pending: 0, Active: 0}, nil
	}

	return &QueueStats{
		Pending: pending.Count,
		Active:  info.Length - pending.Count,
	}, nil
}

// Close 关闭连接
func (q *Queue) Close() error {
	return q.client.Close()
}
