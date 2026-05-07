package engine_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

func TestHTTPEngine_Name(t *testing.T) {
	httpEngine := engine.NewHTTPEngine()
	assert.Equal(t, "http", httpEngine.Name())
}

func TestHTTPEngine_Priority(t *testing.T) {
	httpEngine := engine.NewHTTPEngine()
	assert.Equal(t, 50, httpEngine.Priority())
}

func TestHTTPEngine_CanHandle(t *testing.T) {
	httpEngine := engine.NewHTTPEngine()
	ctx := context.Background()

	assert.True(t, httpEngine.CanHandle(ctx, "https://example.com"))
	assert.True(t, httpEngine.CanHandle(ctx, "http://example.com"))
	assert.False(t, httpEngine.CanHandle(ctx, "ftp://example.com"))
	assert.False(t, httpEngine.CanHandle(ctx, "javascript:alert(1)"))
	assert.False(t, httpEngine.CanHandle(ctx, ""))
}

func TestHTTPEngine_Scrape_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><head><title>Test Page</title></head><body><h1>Hello World</h1><p>This is a test.</p></body></html>`))
	}))
	defer server.Close()

	httpEngine := engine.NewHTTPEngine()
	result, err := httpEngine.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: server.URL,
	})

	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, server.URL, result.URL)
	assert.Equal(t, "http", result.Engine)
	assert.Contains(t, result.Markdown, "Hello World")
	assert.Contains(t, result.HTML, "<h1>Hello World</h1>")
}

func TestHTTPEngine_Scrape_WithCustomHeaders(t *testing.T) {
	var receivedHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeader = r.Header.Get("X-Custom-Header")
		w.Write([]byte(`<html><body>OK</body></html>`))
	}))
	defer server.Close()

	httpEngine := engine.NewHTTPEngine()
	_, err := httpEngine.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: server.URL,
		Headers: map[string]string{
			"X-Custom-Header": "custom-value",
		},
	})

	assert.NoError(t, err)
	assert.Equal(t, "custom-value", receivedHeader)
}

func TestHTTPEngine_Scrape_404Page(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`<html><body>404 Not Found</body></html>`))
	}))
	defer server.Close()

	httpEngine := engine.NewHTTPEngine()
	result, err := httpEngine.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: server.URL,
	})

	// HTTP 引擎应该返回 200，即使页面状态码是 404
	assert.NoError(t, err)
	assert.NotNil(t, result)
}

func TestHTTPEngine_Scrape_InvalidURL(t *testing.T) {
	httpEngine := engine.NewHTTPEngine()
	_, err := httpEngine.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: "http://invalid-domain-that-does-not-exist.example",
	})

	assert.Error(t, err)
}

func TestHTTPEngine_Scrape_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	httpEngine := engine.NewHTTPEngine()
	result, err := httpEngine.Scrape(context.Background(), &engine.ScrapeRequest{
		URL: server.URL,
	})

	// 服务器错误也应该能获取到内容
	assert.NoError(t, err)
	assert.NotNil(t, result)
}
