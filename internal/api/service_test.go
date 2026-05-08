package api

import (
	"context"
	"strings"
	"testing"

	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

func newTestService(t *testing.T) *ScrapeService {
	t.Helper()
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	return NewScrapeService(reg, nil, nil)
}

func TestScrapeService_Scrape(t *testing.T) {
	svc := newTestService(t)

	result, err := svc.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{
		Url:     "https://example.com",
		Timeout: 15000,
		Formats: []*zapfetchv1.Format{
			{Type: zapfetchv1.FormatType_FORMAT_TYPE_HTML},
			{Type: zapfetchv1.FormatType_FORMAT_TYPE_MARKDOWN},
		},
	})
	if err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if result.Url == "" {
		t.Error("expected url in result")
	}
	if result.Html == "" {
		t.Error("expected HTML in result")
	}
	if result.Markdown == "" {
		t.Error("expected Markdown in result")
	}
}

func TestScrapeService_Scrape_InvalidURL(t *testing.T) {
	svc := newTestService(t)

	result, err := svc.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{Url: "not-a-valid-url", Timeout: 5000})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("expected success=false for invalid URL")
	}
	if result.Error == nil || result.Error.Code == "" {
		t.Error("expected error info")
	}
}

func TestScrapeService_Scrape_EmptyURL(t *testing.T) {
	svc := newTestService(t)

	// Engine will fail on empty URL
	_, err := svc.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{Url: "", Timeout: 5000})
	if err == nil {
		t.Error("expected error for empty URL")
	}
}

func TestScrapeService_MapSite(t *testing.T) {
	svc := newTestService(t)

	// example.com doesn't have a sitemap, so it should still return without error
	// (the HTML won't be a valid sitemap XML, so links will be empty)
	entries, err := svc.MapSite(context.Background(), "https://example.com", 5000)
	if err != nil {
		t.Fatalf("MapSite failed: %v", err)
	}
	if entries == nil {
		t.Error("expected non-nil entries slice")
	}
}

func TestScrapeService_MapSite_InvalidURL(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.MapSite(context.Background(), "://bad-url", 5000)
	if err == nil {
		t.Error("expected error for invalid URL")
	}
}

func TestScrapeService_BatchScrapeSync(t *testing.T) {
	svc := newTestService(t)

	urls := []string{"https://example.com", "https://httpbin.org/html"}
	results, succeeded, failed := svc.BatchScrapeSync(context.Background(), urls, nil, 10000, 2)

	if len(results) != 2 {
		t.Errorf("expected 2 results, got %d", len(results))
	}
	if succeeded != 2 {
		t.Errorf("expected 2 succeeded, got %d", succeeded)
	}
	if failed != 0 {
		t.Errorf("expected 0 failed, got %d", failed)
	}
}

func TestScrapeService_BatchScrapeSync_PartialFailure(t *testing.T) {
	svc := newTestService(t)

	urls := []string{"https://example.com", "://invalid"}
	results, succeeded, failed := svc.BatchScrapeSync(context.Background(), urls, nil, 10000, 2)

	if len(results) != 2 {
		t.Errorf("expected 2 results, got %d", len(results))
	}
	if succeeded != 1 {
		t.Errorf("expected 1 succeeded, got %d", succeeded)
	}
	if failed != 1 {
		t.Errorf("expected 1 failed, got %d", failed)
	}
}

func TestScrapeService_BatchScrapeSync_Empty(t *testing.T) {
	svc := newTestService(t)

	results, _, _ := svc.BatchScrapeSync(context.Background(), nil, nil, 10000, 2)
	if len(results) != 0 {
		t.Errorf("expected 0 results for empty urls, got %d", len(results))
	}
}

func TestScrapeService_BatchScrapeAsync_NoQueue(t *testing.T) {
	// service without queue should still return a batch ID
	svc := newTestService(t)

	batchID, err := svc.BatchScrapeAsync(context.Background(), []string{"https://example.com"}, "")
	if err != nil {
		t.Fatalf("BatchScrapeAsync failed: %v", err)
	}
	if batchID == "" {
		t.Error("expected non-empty batch ID")
	}
}

func TestScrapeService_ScrapeAsync_NoQueue(t *testing.T) {
	svc := newTestService(t)

	jobID, err := svc.ScrapeAsync(context.Background(), &zapfetchv1.ScrapeRequest{Url: "https://example.com", Timeout: 15000}, "")
	if err != nil {
		t.Fatalf("ScrapeAsync failed: %v", err)
	}
	if jobID == "" {
		t.Error("expected non-empty job ID")
	}
}

func TestScrapeService_Crawl_NoQueue(t *testing.T) {
	svc := newTestService(t)

	opts := CrawlOptions{
		MaxDepth: 2,
		MaxPages: 10,
	}
	jobID, err := svc.Crawl(context.Background(), "https://example.com", opts, "")
	if err != nil {
		t.Fatalf("Crawl failed: %v", err)
	}
	if jobID == "" {
		t.Error("expected non-empty crawl job ID")
	}
}

func TestScrapeService_SearchJobs_NoDB(t *testing.T) {
	svc := newTestService(t)

	results, err := svc.SearchJobs(context.Background(), SearchParams{Query: "test", Limit: 10})
	if err != nil {
		t.Fatalf("SearchJobs failed: %v", err)
	}
	if results == nil {
		t.Error("expected non-nil results")
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results without DB, got %d", len(results))
	}
}

func TestScrapeService_ExtractData(t *testing.T) {
	svc := newTestService(t)

	payload, err := svc.ExtractData(context.Background(), "https://example.com")
	if err != nil {
		t.Fatalf("ExtractData failed: %v", err)
	}
	if payload.URL == "" {
		t.Error("expected URL in payload")
	}
	if payload.Engine == "" {
		t.Error("expected engine name in payload")
	}
}

func TestScrapeService_ExtractBatch(t *testing.T) {
	svc := newTestService(t)

	results := svc.ExtractBatch(context.Background(), []string{"https://example.com", "https://httpbin.org/html"})
	if len(results) != 2 {
		t.Errorf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if r.URL == "" {
			t.Error("expected URL in each result")
		}
	}
}

func TestScrapeService_ExtractBatch_Empty(t *testing.T) {
	svc := newTestService(t)

	results := svc.ExtractBatch(context.Background(), nil)
	if results == nil {
		t.Error("expected non-nil results slice")
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestScrapeService_GetScrapeJob_NoDB(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.GetScrapeJob(context.Background(), "some-id")
	if err == nil {
		t.Error("expected error when no DB")
	}
}

func TestScrapeService_UpdateJobStatus_NoDB(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.UpdateJobStatus(context.Background(), "some-id", "completed")
	if err == nil {
		t.Error("expected error when no DB")
	}
}

func TestScrapeService_CountJobsByTeam_NoDB(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.CountJobsByTeam(context.Background(), "team-id")
	if err == nil {
		t.Error("expected error when no DB")
	}
}

func TestScrapeService_RegistryAccessor(t *testing.T) {
	svc := newTestService(t)

	reg := svc.Registry()
	if reg == nil {
		t.Error("expected non-nil registry")
	}
}

func TestScrapeService_QueueAccessor(t *testing.T) {
	svc := newTestService(t)

	q := svc.Queue()
	if q != nil {
		t.Error("expected nil queue in test service")
	}
}

func TestScrapeService_JobsAccessor(t *testing.T) {
	svc := newTestService(t)

	jobs := svc.Jobs()
	if jobs != nil {
		t.Error("expected nil jobs in test service")
	}
}

func TestFilterStrings(t *testing.T) {
	tests := []struct {
		name     string
		items    []string
		patterns []string
		want     []string
	}{
		{"no patterns", []string{"a", "b"}, nil, []string{"a", "b"}},
		{"exclude one", []string{"abc", "def"}, []string{"abc"}, []string{"def"}},
		{"exclude all", []string{"abc", "def"}, []string{"a", "d"}, []string{}},
		{"exclude none", []string{"abc", "def"}, []string{"xyz"}, []string{"abc", "def"}},
		{"empty items", []string{}, []string{"x"}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterStrings(tt.items, tt.patterns)
			if len(got) != len(tt.want) {
				t.Errorf("len = %d, want %d", len(got), len(tt.want))
				return
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestScrapeService_Scrape_WithMetadata(t *testing.T) {
	// Test that scraping a real page returns some metadata
	svc := newTestService(t)

	result, err := svc.Scrape(context.Background(), &zapfetchv1.ScrapeRequest{
		Url:     "https://httpbin.org/html",
		Timeout: 10000,
		Formats: []*zapfetchv1.Format{{Type: zapfetchv1.FormatType_FORMAT_TYPE_HTML}},
	})
	if err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if result.Html == "" {
		t.Error("expected HTML content")
	}
	if !strings.Contains(result.Html, "<html") && !strings.Contains(result.Html, "<HTML") {
		t.Error("expected HTML to contain <html> tag")
	}
}
