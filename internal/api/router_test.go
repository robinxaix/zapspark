package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/api"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

func TestRouter_HealthCheck(t *testing.T) {
	router := api.NewRouter(nil, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	resp, err := http.Get(server.URL + "/health")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_V0_Scrape_MissingURL(t *testing.T) {
	router := api.NewRouter(nil, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v0/scrape", strings.NewReader(`{}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_V0_Scrape_InvalidJSON(t *testing.T) {
	router := api.NewRouter(nil, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v0/scrape", strings.NewReader(`{invalid`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_V0_Scrape_Success(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v0/scrape", strings.NewReader(`{"url":"https://example.com"}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_V1_Scrape_Success(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v1/scrape", strings.NewReader(`{"url":"https://example.com"}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_V2_Scrape_Success(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v2/scrape", strings.NewReader(`{"url":"https://example.com"}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_NotFound(t *testing.T) {
	router := api.NewRouter(nil, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	resp, err := http.Get(server.URL + "/nonexistent")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	resp.Body.Close()
}

// MockEngine for testing
type MockEngine struct {
	name      string
	priority  int
	canHandle bool
	result    *engine.ScrapeResult
	err       error
}

func (m *MockEngine) Name() string { return m.name }
func (m *MockEngine) Priority() int { return m.priority }
func (m *MockEngine) CanHandle(_ context.Context, url string) bool {
	_ = url
	return m.canHandle
}
func (m *MockEngine) Scrape(_ context.Context, req *engine.ScrapeRequest) (*engine.ScrapeResult, error) {
	_ = req
	return m.result, m.err
}

func TestRouter_Scrape_WithMockEngine(t *testing.T) {
	mock := &MockEngine{
		name:      "mock",
		priority:  100,
		canHandle: true,
		result: &engine.ScrapeResult{
			URL:      "https://test.com",
			Markdown: "mocked content",
			Engine:   "mock",
		},
	}

	reg := engine.NewRegistry()
	reg.Register(mock)
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v0/scrape", strings.NewReader(`{"url":"https://test.com"}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_Scrape_WithMockEngine_Error(t *testing.T) {
	mock := &MockEngine{
		name:      "mock-error",
		priority:  100,
		canHandle: true,
		result:    nil,
		err:       assert.AnError,
	}

	reg := engine.NewRegistry()
	reg.Register(mock)
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v0/scrape", strings.NewReader(`{"url":"https://test.com"}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_Scrape_WithHeaders(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	req, _ := http.NewRequest("POST", server.URL+"/v0/scrape", strings.NewReader(`{"url":"https://example.com","headers":{"X-Custom-Header":"test-value"}}`))
	req.Header.Set("x-api-key", "test-key")
	resp, err := http.DefaultClient.Do(req)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestRouter_AllVersionsSupported(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	for _, path := range []string{"/v0/scrape", "/v1/scrape", "/v2/scrape"} {
		req, _ := http.NewRequest("POST", server.URL+path, strings.NewReader(`{"url":"https://example.com"}`))
		req.Header.Set("x-api-key", "test-key")
		resp, err := http.DefaultClient.Do(req)
		assert.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		resp.Body.Close()
	}
}

func TestRouter_Unauthorized_NoAPIKey(t *testing.T) {
	router := api.NewRouter(nil, nil, nil, nil, nil, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	resp, err := http.Post(server.URL+"/v0/scrape", "application/json", strings.NewReader(`{"url":"https://example.com"}`))
	assert.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	resp.Body.Close()
}
