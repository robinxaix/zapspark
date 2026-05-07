package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

func TestScrapeHandler_Success(t *testing.T) {
	h := newTestHandlers(t)

	body := `{"url":"https://example.com","includeLinks":true}`
	req := httptest.NewRequest("POST", "/v2/scrape", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ScrapeHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp ScrapeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if !resp.Success {
		t.Error("expected success=true")
	}
	if resp.Data == nil {
		t.Fatal("expected non-nil data")
	}
	if resp.Data.URL == "" {
		t.Error("expected URL in data")
	}
	if resp.Data.Markdown == "" {
		t.Error("expected Markdown in data")
	}
}

func TestScrapeHandler_EmptyURL(t *testing.T) {
	h := newTestHandlers(t)

	req := httptest.NewRequest("POST", "/v2/scrape", strings.NewReader(`{"url":""}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ScrapeHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rec.Code)
	}
}

func TestScrapeHandler_InvalidJSON(t *testing.T) {
	h := newTestHandlers(t)

	req := httptest.NewRequest("POST", "/v2/scrape", strings.NewReader(`not json`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ScrapeHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rec.Code)
	}
}

func TestScrapeHandler_InvalidURL(t *testing.T) {
	h := newTestHandlers(t)

	req := httptest.NewRequest("POST", "/v2/scrape", strings.NewReader(`{"url":"://bad"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ScrapeHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var resp ScrapeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}
	if resp.Success {
		t.Error("expected success=false for invalid URL")
	}
}

// TestNewRouterNilSvc verifies NewRouter auto-creates ScrapeService when svc is nil.
func TestNewRouterNilSvc(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())

	// Passing nil svc should NOT panic — auto-create inside NewRouter
	router := NewRouter(reg, nil, nil, nil, nil)
	if router == nil {
		t.Fatal("expected non-nil router")
	}
}

func TestScrapeHandler_WithTimeout(t *testing.T) {
	h := newTestHandlers(t)

	body := `{"url":"https://httpbin.org/delay/1","timeout":5000}`
	req := httptest.NewRequest("POST", "/v2/scrape", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ScrapeHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func newTestHandlers(t *testing.T) *Handlers {
	t.Helper()
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	svc := NewScrapeService(reg, nil, nil)
	return NewHandlers(reg, nil, nil, nil, nil, svc)
}

func TestScrapeResponse_JSON(t *testing.T) {
	// Verify ScrapeResponse serializes correctly
	resp := ScrapeResponse{
		Success: true,
		Data: &engine.ScrapeResult{
			URL:      "https://x.com",
			Markdown: "# Test",
			Engine:   "http",
		},
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var parsed ScrapeResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !parsed.Success || parsed.Data.Markdown != "# Test" {
		t.Error("round-trip mismatch")
	}
}

func TestScrapeResponse_Error(t *testing.T) {
	resp := ScrapeResponse{
		Success: false,
		Error:   &ErrInfo{Code: "FAIL", Message: "something went wrong"},
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var parsed ScrapeResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if parsed.Success {
		t.Error("expected success=false")
	}
	if parsed.Error == nil || parsed.Error.Code != "FAIL" {
		t.Error("error round-trip mismatch")
	}
}
