package webhook

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"log/slog"
)

func TestShouldFire(t *testing.T) {
	tests := []struct {
		name       string
		subscribed []string
		event      string
		want       bool
	}{
		{"empty-list means all events", nil, EventCompleted, true},
		{"empty-list matches any event", nil, EventFailed, true},
		{"subscribe completed, match", []string{EventCompleted}, EventCompleted, true},
		{"subscribe completed, no match for failed", []string{EventCompleted}, EventFailed, false},
		{"subscribe multiple, match one", []string{EventStarted, EventCompleted, EventFailed}, EventStarted, true},
		{"subscribe page only, no match completed", []string{EventPage}, EventCompleted, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ShouldFire(tt.subscribed, tt.event); got != tt.want {
				t.Errorf("ShouldFire(%v, %s) = %v, want %v", tt.subscribed, tt.event, got, tt.want)
			}
		})
	}
}

func TestSendPayload(t *testing.T) {
	var received Payload
	var mu sync.Mutex

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.WriteHeader(http.StatusOK)
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("failed to decode webhook body: %v", err)
		}
		// Verify headers
		if v := r.Header.Get("X-Custom"); v != "test-value" {
			t.Errorf("expected header X-Custom=test-value, got %s", v)
		}
	}))
	defer ts.Close()

	d := New(Config{Timeout: 5 * time.Second}, slog.Default())
	p := Payload{
		Event:     EventCompleted,
		JobID:     "job-123",
		JobType:   "scrape",
		Status:    "completed",
		URL:       "https://example.com",
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Data:      map[string]interface{}{"markdown": "# Hello"},
	}
	headers := map[string]string{"X-Custom": "test-value"}

	err := d.Send(t.Context(), ts.URL, headers, p)
	if err != nil {
		t.Fatalf("send: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if received.Event != EventCompleted {
		t.Errorf("event = %q, want %q", received.Event, EventCompleted)
	}
	if received.JobID != "job-123" {
		t.Errorf("jobID = %q, want %q", received.JobID, "job-123")
	}
	if received.URL != "https://example.com" {
		t.Errorf("URL = %q, want %q", received.URL, "https://example.com")
	}
}

func TestSendRetryAndTimeout(t *testing.T) {
	attempts := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	cfg := Config{
		Timeout:    5 * time.Second,
		MaxRetries: 3,
		RetryDelay: 50 * time.Millisecond,
	}
	d := New(cfg, slog.Default())
	p := Payload{Event: EventCompleted, JobID: "retry-1", Status: "completed", Timestamp: time.Now().UTC().Format(time.RFC3339)}

	err := d.Send(t.Context(), ts.URL, nil, p)
	if err != nil {
		t.Fatalf("expected success after retries, got: %v", err)
	}
	if attempts != 3 {
		t.Errorf("attempts = %d, want 3", attempts)
	}
}

func TestSendExhaustRetries(t *testing.T) {
	attempts := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	cfg := Config{
		Timeout:    5 * time.Second,
		MaxRetries: 2,
		RetryDelay: 10 * time.Millisecond,
	}
	d := New(cfg, slog.Default())
	p := Payload{Event: EventCompleted, JobID: "fail-1", Status: "completed", Timestamp: time.Now().UTC().Format(time.RFC3339)}

	err := d.Send(t.Context(), ts.URL, nil, p)
	if err == nil {
		t.Fatal("expected error after exhaust retries, got nil")
	}
	// 1 initial + 2 retries = 3 total
	if attempts != 3 {
		t.Errorf("attempts = %d, want 3", attempts)
	}
}

func TestSendAsync(t *testing.T) {
	var received bool
	var mu sync.Mutex
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		received = true
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	d := New(DefaultConfig(), slog.Default())
	p := Payload{Event: EventCompleted, JobID: "async-1", Status: "completed", Timestamp: time.Now().UTC().Format(time.RFC3339)}

	d.SendAsync(ts.URL, nil, p)

	// Give the goroutine a moment to deliver.
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if !received {
		t.Error("expected webhook to be delivered via SendAsync")
	}
}

func TestSendBadURL(t *testing.T) {
	cfg := Config{
		Timeout:    1 * time.Second,
		MaxRetries: 1,
		RetryDelay: 10 * time.Millisecond,
	}
	d := New(cfg, slog.Default())
	p := Payload{Event: EventCompleted, JobID: "bad-url", Status: "completed", Timestamp: time.Now().UTC().Format(time.RFC3339)}

	err := d.Send(t.Context(), "http://127.0.0.1:19999/nope", nil, p)
	if err == nil {
		t.Fatal("expected error for bad URL, got nil")
	}
}