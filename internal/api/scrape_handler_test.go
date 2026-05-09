package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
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

	var wrapper map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &wrapper); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if success, _ := wrapper["success"].(bool); !success {
		t.Error("expected success=true")
	}
	dataRaw, ok := wrapper["data"]
	if !ok {
		t.Fatal("expected non-nil data")
	}
	data, _ := json.Marshal(dataRaw)
	var respData map[string]interface{}
	json.Unmarshal(data, &respData)
	if url, _ := respData["url"].(string); url == "" {
		t.Error("expected url in data")
	}
	if md, _ := respData["markdown"].(string); md == "" {
		t.Error("expected markdown in data")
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

	var wrapper map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &wrapper); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}
	if success, _ := wrapper["success"].(bool); success {
		t.Error("expected success=false for invalid URL")
	}
}

// TestNewRouterNilSvc verifies NewRouter auto-creates ScrapeService when svc is nil.
func TestNewRouterNilSvc(t *testing.T) {
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())

	// Passing nil svc should NOT panic — auto-create inside NewRouter
	router := NewRouter(reg, nil, nil, nil, nil, nil)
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

func TestScrapeHandler_JSONResponse_RoundTrip(t *testing.T) {
	// Verify v0/v1 handler returns correct JSON structure
	resp := &zapfetchv1.ScrapeResponse{
		Url:      "https://x.com",
		Markdown: "# Test",
		Success:  true,
		Cost:     &zapfetchv1.Cost{Credits: 1, Engine: "http"},
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var parsed zapfetchv1.ScrapeResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !parsed.Success || parsed.Markdown != "# Test" {
		t.Error("round-trip mismatch")
	}
}

func TestScrapeHandler_Error_JSON(t *testing.T) {
	resp := &zapfetchv1.ScrapeResponse{
		Success: false,
		Error:   &zapfetchv1.Error{Code: "FAIL", Message: "something went wrong"},
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var parsed zapfetchv1.ScrapeResponse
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
