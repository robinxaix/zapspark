package webhook

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/bytedance/sonic"
)

// Config controls retry behavior and timeouts.
type Config struct {
	Timeout   time.Duration
	MaxRetries int
	RetryDelay time.Duration
}

// Defaults for Config.
func DefaultConfig() Config {
	return Config{
		Timeout:    30 * time.Second,
		MaxRetries: 3,
		RetryDelay: 5 * time.Second,
	}
}

// Dispatcher sends webhook notifications.
type Dispatcher struct {
	client *http.Client
	cfg    Config
	logger *slog.Logger
}

// New creates a Dispatcher.
func New(cfg Config, logger *slog.Logger) *Dispatcher {
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 3
	}
	if cfg.RetryDelay == 0 {
		cfg.RetryDelay = 5 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		client: &http.Client{
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   30 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     90 * time.Second,
			},
			Timeout: cfg.Timeout,
		},
		cfg:    cfg,
		logger: logger,
	}
}

// Event names that can be subscribed to.
const (
	EventStarted   = "started"
	EventPage      = "page"
	EventCompleted = "completed"
	EventFailed    = "failed"
)

// Payload is the JSON body sent to the webhook URL.
type Payload struct {
	Event     string      `json:"event"`
	JobID     string      `json:"jobId"`
	JobType   string      `json:"jobType"`
	TeamID    string      `json:"teamId"`
	URL       string      `json:"url,omitempty"`
	Status    string      `json:"status"` // completed | failed | processing
	Data      interface{} `json:"data,omitempty"`
	Error     string      `json:"error,omitempty"`
	Timestamp string      `json:"timestamp"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// ShouldFire reports whether the webhook should fire for a given event,
// given the user's subscribed events list. Empty list means all events.
func ShouldFire(subscribed []string, event string) bool {
	if len(subscribed) == 0 {
		return true
	}
	for _, e := range subscribed {
		if e == event {
			return true
		}
	}
	return false
}

// Send delivers a webhook payload to the configured URL with retries.
// It is a synchronous blocking call — callers should run it in a goroutine
// if they don't want to block the worker loop.
func (d *Dispatcher) Send(ctx context.Context, url string, headers map[string]string, payload Payload) error {
	body, err := sonic.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ZapSpark-Webhook/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	var lastErr error
	for attempt := 0; attempt <= d.cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			delay := time.Duration(attempt) * d.cfg.RetryDelay
			d.logger.Debug("retrying webhook",
				"attempt", attempt, "delay", delay, "url", url)

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		resp, err := d.client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				d.logger.Debug("webhook delivered",
					"status", resp.StatusCode, "url", url, "event", payload.Event)
				return nil
			}
			// Read body for error logging
			if resp.Body != nil {
				resp.Body.Close()
			}
			lastErr = fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
			d.logger.Warn("webhook delivery failed",
				"status", resp.StatusCode, "attempt", attempt+1, "url", url)
		} else {
			lastErr = fmt.Errorf("webhook request: %w", err)
			d.logger.Warn("webhook request error",
				"error", err, "attempt", attempt+1, "url", url)
		}
	}

	return fmt.Errorf("webhook delivery exhausted retries: %w", lastErr)
}

// SendAsync wraps Send in a goroutine and logs errors. Use this from the worker
// loop so webhook failures don't block job completion.
func (d *Dispatcher) SendAsync(url string, headers map[string]string, payload Payload) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), d.cfg.Timeout+time.Duration(d.cfg.MaxRetries)*d.cfg.RetryDelay)
		defer cancel()

		if err := d.Send(ctx, url, headers, payload); err != nil {
			d.logger.Error("webhook delivery failed",
				"error", err, "url", url, "event", payload.Event, "job_id", payload.JobID)
		}
	}()
}