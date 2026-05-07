package testutil

import (
	"context"
	"sync"

	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// MockEngine is a mock scrape engine for testing
type MockEngine struct {
	name      string
	priority  int
	canHandle bool
	result    *engine.ScrapeResult
	err       error
	mu        sync.Mutex
	callCount int
	lastURL   string
}

// NewMockEngine creates a new mock engine
func NewMockEngine(name string, priority int) *MockEngine {
	return &MockEngine{
		name:      name,
		priority:  priority,
		canHandle: true,
		result: &engine.ScrapeResult{
			URL:      "https://test.example.com",
			Markdown: "# Test Content\n\nThis is mocked content.",
			HTML:     "<h1>Test Content</h1><p>This is mocked content.</p>",
			Links:    []string{"https://test.example.com/link1", "https://test.example.com/link2"},
			Images:   []string{"https://test.example.com/img.png"},
			Metadata: map[string]string{"title": "Test Page", "engine": name},
			Engine:   name,
		},
	}
}

// Name returns the engine name
func (m *MockEngine) Name() string { return m.name }

// Priority returns the engine priority
func (m *MockEngine) Priority() int { return m.priority }

// CanHandle returns whether the engine can handle the URL
func (m *MockEngine) CanHandle(_ context.Context, url string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastURL = url
	return m.canHandle
}

// Scrape performs a mock scrape
func (m *MockEngine) Scrape(ctx context.Context, req *engine.ScrapeRequest) (*engine.ScrapeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callCount++
	m.lastURL = req.URL
	if m.err != nil {
		return nil, m.err
	}
	if m.result != nil {
		result := *m.result
		result.URL = req.URL
		return &result, nil
	}
	return nil, engine.ErrNoEngineAvailable
}

// SetResult sets the mock result
func (m *MockEngine) SetResult(result *engine.ScrapeResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.result = result
}

// SetError sets the mock error
func (m *MockEngine) SetError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

// SetCanHandle sets whether the engine can handle requests
func (m *MockEngine) SetCanHandle(can bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.canHandle = can
}

// CallCount returns the number of times Scrape was called
func (m *MockEngine) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.callCount
}

// LastURL returns the last URL that was scraped
func (m *MockEngine) LastURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastURL
}

// Reset resets the mock state
func (m *MockEngine) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callCount = 0
	m.lastURL = ""
	m.err = nil
}

// MockEngine404 creates a mock engine that returns 404 page status
func MockEngine404() *MockEngine {
	m := NewMockEngine("mock-404", 100)
	m.result.Metadata = map[string]string{
		"title":          "Not Found",
		"pageStatusCode": "404",
	}
	m.result.Markdown = "# 404 Not Found"
	m.result.HTML = "<h1>404 Not Found</h1>"
	return m
}

// MockEnginePDF creates a mock engine that returns PDF content
func MockEnginePDF() *MockEngine {
	m := NewMockEngine("mock-pdf", 100)
	m.result.Markdown = "Spectrophotometric observations of galaxies in the cluster Abell 2256"
	m.result.HTML = ""
	m.result.Metadata = map[string]string{
		"title":   "Research Paper",
		"pdf":     "true",
		"engine":  "mock-pdf",
	}
	return m
}

// MockEngineError creates a mock engine that always errors
func MockEngineError(engineName string) *MockEngine {
	m := NewMockEngine(engineName, 100)
	m.err = &ScrapeError{Code: "TIMEOUT", Message: "request timed out"}
	return m
}

// ScrapeError is a mock scrape error
type ScrapeError struct {
	Code    string
	Message string
}

func (e *ScrapeError) Error() string { return e.Message }
