package testutil

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robinxaix/zapspark/internal/api"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// TestAPIKey is a mock API key for testing
const TestAPIKey = "test-zapfetch-api-key-12345"

// NewTestServer creates a test HTTP server with the full router
func NewTestServer(t *testing.T, reg *engine.Registry) *httptest.Server {
	t.Helper()
	router := api.NewRouter(reg, nil, nil, nil, nil, nil)
	return httptest.NewServer(router)
}

// NewTestRouter creates a chi router for testing without starting a server
func NewTestRouter(reg *engine.Registry) http.Handler {
	return api.NewRouter(reg, nil, nil, nil, nil, nil)
}

// NewTestRegistry creates an engine registry with HTTP engine
func NewTestRegistry() *engine.Registry {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	return reg
}

// NewTestContext creates a context for testing
func NewTestContext() context.Context {
	return context.Background()
}

// MustDo executes an HTTP request and fails the test on error
func MustDo(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to do request: %v", err)
	}
	return resp
}

// MustNewRequest creates a new HTTP request and fails the test on error
func MustNewRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	return req
}

// ReadBody reads and returns the response body
func ReadBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	return data
}

// SetupAuth sets up authentication headers on a request
func SetupAuth(req *http.Request) {
	req.Header.Set("x-api-key", TestAPIKey)
}

// SetupBearerAuth sets up Bearer authentication headers on a request
func SetupBearerAuth(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+TestAPIKey)
}
