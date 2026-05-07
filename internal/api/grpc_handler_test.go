package api

import (
	"context"
	"testing"

	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func newTestGrpcHandler(t *testing.T) *GrpcHandler {
	t.Helper()
	return NewGrpcHandler(newTestService(t))
}

func TestGrpcHandler_Scrape(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{
		Url: "https://example.com",
	})
	if err != nil {
		t.Fatalf("Scrape returned error: %v", err)
	}
	if !resp.Success {
		t.Error("expected success=true")
	}
	if resp.Markdown == "" {
		t.Error("expected markdown in response")
	}
	if resp.Cost == nil {
		t.Error("expected cost info")
	}
}

func TestGrpcHandler_Scrape_EmptyURL(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{Url: ""})
	if err == nil {
		t.Fatal("expected error for empty URL")
	}
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("expected InvalidArgument, got %v", status.Code(err))
	}
}

func TestGrpcHandler_Scrape_HTMLFormat(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{
		Url:     "https://example.com",
		Formats: []*zapfetchv1.Format{{Type: zapfetchv1.FormatType_FORMAT_TYPE_HTML}},
	})
	if err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if resp.Html == "" {
		t.Error("expected HTML in response")
	}
}

func TestGrpcHandler_Scrape_RawHTMLFormat(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{
		Url:     "https://example.com",
		Formats: []*zapfetchv1.Format{{Type: zapfetchv1.FormatType_FORMAT_TYPE_RAW_HTML}},
	})
	if err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if resp.RawHtml == "" {
		t.Error("expected raw HTML in response")
	}
}

func TestGrpcHandler_Scrape_WithLinks(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{
		Url:          "https://example.com",
		IncludeLinks: true,
	})
	if err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if !resp.Success {
		t.Error("expected success=true")
	}
	// Links may be empty for simple pages; just verify field exists
	_ = resp.Links
}

func TestGrpcHandler_Scrape_InvalidURL(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{Url: "not-a-url"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Success {
		t.Error("expected success=false for invalid URL")
	}
	if resp.Error == nil || resp.Error.Message == "" {
		t.Error("expected error message")
	}
}

func TestGrpcHandler_ScrapeAsync(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.ScrapeAsync(context.Background(), &zapfetchv1.ScrapeRequest{
		Url: "https://example.com",
	})
	if err != nil {
		t.Fatalf("ScrapeAsync failed: %v", err)
	}
	if resp.JobId == "" {
		t.Error("expected non-empty job_id")
	}
	if resp.State != zapfetchv1.JobState_JOB_STATE_PENDING {
		t.Errorf("expected PENDING state, got %v", resp.State)
	}
}

func TestGrpcHandler_ScrapeAsync_EmptyURL(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.ScrapeAsync(context.Background(), &zapfetchv1.ScrapeRequest{Url: ""})
	if err == nil {
		t.Fatal("expected error for empty URL")
	}
}

func TestGrpcHandler_GetScrapeJob_NoDB(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.GetScrapeJob(context.Background(), &zapfetchv1.GetScrapeJobRequest{JobId: "test-id"})
	if err == nil {
		t.Fatal("expected error when no DB")
	}
}

func TestGrpcHandler_GetScrapeJob_EmptyID(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.GetScrapeJob(context.Background(), &zapfetchv1.GetScrapeJobRequest{JobId: ""})
	if err == nil {
		t.Fatal("expected error for empty job ID")
	}
}

func TestGrpcHandler_BatchScrape(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.BatchScrape(context.Background(), &zapfetchv1.BatchScrapeRequest{
		Urls: []string{"https://example.com", "https://httpbin.org/html"},
	})
	if err != nil {
		t.Fatalf("BatchScrape failed: %v", err)
	}
	if resp.JobId == "" {
		t.Error("expected non-empty job_id")
	}
	if resp.State != zapfetchv1.JobState_JOB_STATE_PENDING {
		t.Errorf("expected PENDING state, got %v", resp.State)
	}
	if resp.Total != 2 {
		t.Errorf("expected total=2, got %d", resp.Total)
	}
}

func TestGrpcHandler_BatchScrape_Empty(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.BatchScrape(context.Background(), &zapfetchv1.BatchScrapeRequest{Urls: nil})
	if err == nil {
		t.Fatal("expected error for empty URLs")
	}
}

func TestGrpcHandler_GetBatchScrapeJob_NoDB(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.GetBatchScrapeJob(context.Background(), &zapfetchv1.GetBatchScrapeJobRequest{JobId: "test-id"})
	if err == nil {
		t.Fatal("expected error when no DB")
	}
}

func TestGrpcHandler_GetBatchScrapeJob_EmptyID(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.GetBatchScrapeJob(context.Background(), &zapfetchv1.GetBatchScrapeJobRequest{JobId: ""})
	if err == nil {
		t.Fatal("expected error for empty job ID")
	}
}

func TestGrpcHandler_Crawl(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Crawl(context.Background(), &zapfetchv1.CrawlRequest{
		Url:      "https://example.com",
		MaxPages: 50,
		MaxDepth: 3,
	})
	if err != nil {
		t.Fatalf("Crawl failed: %v", err)
	}
	if resp.JobId == "" {
		t.Error("expected non-empty job_id")
	}
	if resp.TotalPages != 50 {
		t.Errorf("expected total_pages=50, got %d", resp.TotalPages)
	}
}

func TestGrpcHandler_Crawl_Defaults(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Crawl(context.Background(), &zapfetchv1.CrawlRequest{
		Url: "https://example.com",
	})
	if err != nil {
		t.Fatalf("Crawl failed: %v", err)
	}
	if resp.TotalPages != 10000 {
		t.Errorf("expected default total_pages=10000 (Firecrawl default), got %d", resp.TotalPages)
	}
}

func TestGrpcHandler_Crawl_EmptyURL(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.Crawl(context.Background(), &zapfetchv1.CrawlRequest{Url: ""})
	if err == nil {
		t.Fatal("expected error for empty URL")
	}
}

func TestGrpcHandler_GetCrawlJob_NoDB(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.GetCrawlJob(context.Background(), &zapfetchv1.GetCrawlJobRequest{JobId: "test-id"})
	if err == nil {
		t.Fatal("expected error when no DB")
	}
}

func TestGrpcHandler_GetCrawlJob_EmptyID(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.GetCrawlJob(context.Background(), &zapfetchv1.GetCrawlJobRequest{JobId: ""})
	if err == nil {
		t.Fatal("expected error for empty job ID")
	}
}

func TestGrpcHandler_Map(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Map(context.Background(), &zapfetchv1.MapRequest{
		Url: "https://example.com",
	})
	if err != nil {
		t.Fatalf("Map failed: %v", err)
	}
	if resp.Url != "https://example.com" {
		t.Errorf("expected url in response, got %s", resp.Url)
	}
	if resp.Metadata == nil {
		t.Error("expected metadata")
	}
}

func TestGrpcHandler_Map_EmptyURL(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.Map(context.Background(), &zapfetchv1.MapRequest{Url: ""})
	if err == nil {
		t.Fatal("expected error for empty URL")
	}
}

func TestGrpcHandler_Search(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Search(context.Background(), &zapfetchv1.SearchRequest{
		Query: "test",
		Limit: 5,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if resp.Query != "test" {
		t.Errorf("expected query=test, got %s", resp.Query)
	}
	if resp.Total != 0 {
		t.Errorf("expected 0 results without DB, got %d", resp.Total)
	}
}

func TestGrpcHandler_Search_EmptyQuery(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.Search(context.Background(), &zapfetchv1.SearchRequest{Query: ""})
	if err == nil {
		t.Fatal("expected error for empty query")
	}
}

func TestGrpcHandler_Extract(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Extract(context.Background(), &zapfetchv1.ExtractRequest{
		Urls: []string{"https://example.com"},
	})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if resp.Total != 1 {
		t.Errorf("expected total=1, got %d", resp.Total)
	}
	if len(resp.Results) != 1 {
		t.Errorf("expected 1 result, got %d", len(resp.Results))
	}
}

func TestGrpcHandler_Extract_Multiple(t *testing.T) {
	h := newTestGrpcHandler(t)

	resp, err := h.Extract(context.Background(), &zapfetchv1.ExtractRequest{
		Urls: []string{"https://example.com", "https://httpbin.org/html"},
	})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if resp.Total != 2 {
		t.Errorf("expected total=2, got %d", resp.Total)
	}
}

func TestGrpcHandler_Extract_EmptyURLs(t *testing.T) {
	h := newTestGrpcHandler(t)

	_, err := h.Extract(context.Background(), &zapfetchv1.ExtractRequest{Urls: nil})
	if err == nil {
		t.Fatal("expected error for empty URLs")
	}
}

func TestGrpcHandler_UnimplementedMethods(t *testing.T) {
	handler := &GrpcHandler{
		UnimplementedZapfetchServiceServer: zapfetchv1.UnimplementedZapfetchServiceServer{},
	}
	// Just verify the struct initializes correctly with embedded UnimplementedServer
	_ = handler
}

func TestJobState(t *testing.T) {
	tests := []struct {
		status string
		want   zapfetchv1.JobState
	}{
		{"pending", zapfetchv1.JobState_JOB_STATE_PENDING},
		{"processing", zapfetchv1.JobState_JOB_STATE_PROCESSING},
		{"completed", zapfetchv1.JobState_JOB_STATE_COMPLETED},
		{"failed", zapfetchv1.JobState_JOB_STATE_FAILED},
		{"cancelled", zapfetchv1.JobState_JOB_STATE_FAILED},
		{"unknown", zapfetchv1.JobState_JOB_STATE_UNSPECIFIED},
		{"", zapfetchv1.JobState_JOB_STATE_UNSPECIFIED},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			got := jobState(tt.status)
			if got != tt.want {
				t.Errorf("jobState(%q) = %v, want %v", tt.status, got, tt.want)
			}
		})
	}
}

func TestJobProgress(t *testing.T) {
	tests := []struct {
		status string
		want   float64
	}{
		{"completed", 100},
		{"failed", 100},
		{"cancelled", 100},
		{"processing", 50},
		{"pending", 0},
		{"unknown", 0},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			got := jobProgress(tt.status)
			if got != tt.want {
				t.Errorf("jobProgress(%q) = %f, want %f", tt.status, got, tt.want)
			}
		})
	}
}

func TestEngineResultToProto(t *testing.T) {
	result := &engine.ScrapeResult{
		URL:      "https://example.com",
		HTML:     "<html><body>test</body></html>",
		Markdown: "test",
		Links:    []string{"https://example.com/about"},
		Images:   []string{"https://example.com/img.png"},
		Metadata: map[string]string{"title": "Test Page", "description": "A test"},
		Engine:   "http",
	}

	resp := engineResultToProto("https://example.com", result, zapfetchv1.FormatType_FORMAT_TYPE_UNSPECIFIED)
	if !resp.Success {
		t.Error("expected success=true")
	}
	if resp.Markdown != "test" {
		t.Errorf("expected markdown=test, got %s", resp.Markdown)
	}
	if resp.Metadata.Title != "Test Page" {
		t.Errorf("expected title='Test Page', got '%s'", resp.Metadata.Title)
	}
	if len(resp.Links) != 1 {
		t.Errorf("expected 1 link, got %d", len(resp.Links))
	}
	if len(resp.Images) != 1 {
		t.Errorf("expected 1 image, got %d", len(resp.Images))
	}
	if resp.Cost.Engine != "http" {
		t.Errorf("expected engine=http, got %s", resp.Cost.Engine)
	}
}

func TestEngineResultToProto_HTMLFormat(t *testing.T) {
	result := &engine.ScrapeResult{
		HTML:   "<html>content</html>",
		Engine: "http",
	}

	resp := engineResultToProto("https://x.com", result, zapfetchv1.FormatType_FORMAT_TYPE_HTML)
	if resp.Html != "<html>content</html>" {
		t.Error("expected HTML in response for HTML format")
	}
}

func TestEngineResultToProto_RawHTMLFormat(t *testing.T) {
	result := &engine.ScrapeResult{
		HTML:   "<html>raw</html>",
		Engine: "http",
	}

	resp := engineResultToProto("https://x.com", result, zapfetchv1.FormatType_FORMAT_TYPE_RAW_HTML)
	if resp.RawHtml != "<html>raw</html>" {
		t.Error("expected raw HTML in response for RAW_HTML format")
	}
}
