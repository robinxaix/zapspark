package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GrpcHandler implements ZapfetchServiceServer for gRPC.
// It delegates all business logic to ScrapeService.
type GrpcHandler struct {
	zapfetchv1.UnimplementedZapfetchServiceServer
	svc *ScrapeService
}

// NewGrpcHandler creates a new gRPC handler.
func NewGrpcHandler(svc *ScrapeService) *GrpcHandler {
	return &GrpcHandler{svc: svc}
}

// ============================================================================
// Scrape
// ============================================================================

func (h *GrpcHandler) Scrape(ctx context.Context, req *zapfetchv1.ScrapeRequest) (*zapfetchv1.ScrapeResponse, error) {
	if req.Url == "" {
		return nil, status.Error(codes.InvalidArgument, "url is required")
	}

	resp, err := h.svc.Scrape(ctx, req)
	if err != nil {
		return &zapfetchv1.ScrapeResponse{Success: false, Error: &zapfetchv1.Error{Message: err.Error()}}, nil
	}
	return resp, nil
}

// ============================================================================
// ScrapeAsync
// ============================================================================

func (h *GrpcHandler) ScrapeAsync(ctx context.Context, req *zapfetchv1.ScrapeRequest) (*zapfetchv1.ScrapeAsyncResponse, error) {
	if req.Url == "" {
		return nil, status.Error(codes.InvalidArgument, "url is required")
	}

	jobID, err := h.svc.ScrapeAsync(ctx, req, zeroTeamID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	return &zapfetchv1.ScrapeAsyncResponse{
		JobId: jobID,
		State: zapfetchv1.JobState_JOB_STATE_PENDING,
	}, nil
}

// ============================================================================
// GetScrapeJob
// ============================================================================

func (h *GrpcHandler) GetScrapeJob(ctx context.Context, req *zapfetchv1.GetScrapeJobRequest) (*zapfetchv1.ScrapeJobResponse, error) {
	if req.JobId == "" {
		return nil, status.Error(codes.InvalidArgument, "job_id is required")
	}

	job, err := h.svc.GetScrapeJob(ctx, req.JobId)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "%v", err)
	}

	s := jobState(job.Status)
	resp := &zapfetchv1.ScrapeJobResponse{
		JobId:    req.JobId,
		State:    s,
		Progress: jobProgress(job.Status),
	}

	if job.CreatedAt.Valid {
		resp.CreatedAtMs = job.CreatedAt.Time.UnixMilli()
	}
	if job.CompletedAt.Valid {
		resp.CompletedAtMs = job.CompletedAt.Time.UnixMilli()
	}
	if len(job.Result) > 0 && s == zapfetchv1.JobState_JOB_STATE_COMPLETED {
		var scrapeResult zapfetchv1.ScrapeResponse
		if err := json.Unmarshal(job.Result, &scrapeResult); err == nil {
			resp.Result = &scrapeResult
		}
	}

	return resp, nil
}

// ============================================================================
// BatchScrape
// ============================================================================

func (h *GrpcHandler) BatchScrape(ctx context.Context, req *zapfetchv1.BatchScrapeRequest) (*zapfetchv1.BatchScrapeResponse, error) {
	if len(req.Urls) == 0 {
		return nil, status.Error(codes.InvalidArgument, "at least one url required")
	}

	batchID, err := h.svc.BatchScrapeAsync(ctx, req.Urls, zeroTeamID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	return &zapfetchv1.BatchScrapeResponse{
		JobId: batchID,
		State: zapfetchv1.JobState_JOB_STATE_PENDING,
		Total: int32(len(req.Urls)),
	}, nil
}

// ============================================================================
// GetBatchScrapeJob
// ============================================================================

func (h *GrpcHandler) GetBatchScrapeJob(ctx context.Context, req *zapfetchv1.GetBatchScrapeJobRequest) (*zapfetchv1.BatchScrapeJobResponse, error) {
	if req.JobId == "" {
		return nil, status.Error(codes.InvalidArgument, "job_id is required")
	}

	job, err := h.svc.GetScrapeJob(ctx, req.JobId)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "%v", err)
	}

	// Parse original batch URLs from options
	var urls []string
	var batchOpts struct {
		Urls []string `json:"urls"`
	}
	if err := json.Unmarshal(job.Options, &batchOpts); err == nil {
		urls = batchOpts.Urls
	}

	total := int32(len(urls))
	completed := int32(0)
	failed := int32(0)
	for range urls {
		completed++
	}

	s := jobState(job.Status)
	resp := &zapfetchv1.BatchScrapeJobResponse{
		JobId:     req.JobId,
		State:     s,
		Total:     total,
		Completed: completed,
		Failed:    failed,
	}

	if s == zapfetchv1.JobState_JOB_STATE_COMPLETED && len(job.Result) > 0 {
		var storedResults []*zapfetchv1.ScrapeResponse
		if json.Unmarshal(job.Result, &storedResults) == nil {
			resp.Results = storedResults
		}
	}

	return resp, nil
}

// ============================================================================
// Crawl
// ============================================================================

func (h *GrpcHandler) Crawl(ctx context.Context, req *zapfetchv1.CrawlRequest) (*zapfetchv1.CrawlResponse, error) {
	if req.Url == "" {
		return nil, status.Error(codes.InvalidArgument, "url is required")
	}

	maxPages := req.Limit
	if maxPages == 0 {
		maxPages = req.MaxPages // fallback to deprecated field
	}
	if maxPages <= 0 {
		maxPages = 10000
	}
	maxDepth := req.MaxDiscoveryDepth
	if maxDepth == 0 {
		maxDepth = req.MaxDepth // fallback to deprecated field
	}
	if maxDepth <= 0 {
		maxDepth = 2
	}

	// Extract headers from scrape_options if present
	var headers map[string]string
	var timeoutMs int32
	var waitFor string
	var scrapeOptsJSON json.RawMessage
	if req.ScrapeOptions != nil {
		headers = req.ScrapeOptions.Headers
		timeoutMs = req.ScrapeOptions.Timeout
		if req.ScrapeOptions.WaitFor > 0 {
			waitFor = fmt.Sprintf("@wait:%dms", req.ScrapeOptions.WaitFor)
		}
		// Marshal scrape_options for queue payload
		b, _ := json.Marshal(req.ScrapeOptions)
		scrapeOptsJSON = json.RawMessage(b)
	}

	includePaths := req.IncludePaths
	if len(includePaths) == 0 {
		includePaths = req.IncludePatterns // fallback to deprecated
	}
	excludePaths := req.ExcludePaths
	if len(excludePaths) == 0 {
		excludePaths = req.ExcludePatterns // fallback to deprecated
	}

	// Webhook config
	var webhookCfg *WebhookConfig
	if req.Webhook != nil {
		webhookCfg = &WebhookConfig{
			URL:     req.Webhook.Url,
			Headers: req.Webhook.Headers,
		}
	}

	opts := CrawlOptions{
		MaxDiscoveryDepth:  maxDepth,
		MaxPages:           maxPages,
		IncludePaths:       includePaths,
		ExcludePaths:       excludePaths,
		AllowSubdomains:    req.AllowSubdomains,
		AllowExternalLinks: req.AllowExternalLinks,
		CrawlEntireDomain:  req.CrawlEntireDomain,
		IgnoreQueryParams:  req.IgnoreQueryParameters,
		RegexOnFullURL:     req.RegexOnFullUrl,
		Sitemap:            req.Sitemap,
		Delay:              req.Delay,
		MaxConcurrency:     req.MaxConcurrency,
		IgnoreRobotsTxt:    req.IgnoreRobotsTxt,
		RobotsUserAgent:    req.RobotsUserAgent,
		Headers:            headers,
		TimeoutMs:          timeoutMs,
		WaitFor:            waitFor,
		ScrapeOptions:      scrapeOptsJSON,
		Webhook:            webhookCfg,
		Prompt:             req.Prompt,
		IdempotencyKey:     req.IdempotencyKey,
		// Deprecated compat
		MaxDepth:        maxDepth,
		IncludePatterns: includePaths,
		ExcludePatterns: excludePaths,
	}

	jobID, err := h.svc.Crawl(ctx, req.Url, opts, zeroTeamID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	return &zapfetchv1.CrawlResponse{
		JobId:      jobID,
		State:      zapfetchv1.JobState_JOB_STATE_PENDING,
		TotalPages: maxPages,
	}, nil
}

// ============================================================================
// GetCrawlJob
// ============================================================================

func (h *GrpcHandler) GetCrawlJob(ctx context.Context, req *zapfetchv1.GetCrawlJobRequest) (*zapfetchv1.CrawlJobResponse, error) {
	if req.JobId == "" {
		return nil, status.Error(codes.InvalidArgument, "job_id is required")
	}

	job, err := h.svc.GetScrapeJob(ctx, req.JobId)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "%v", err)
	}

	totalPages := int32(0)
	if job.Options != nil {
		var opts struct {
			MaxPages int32 `json:"max_pages"`
		}
		if json.Unmarshal(job.Options, &opts) == nil {
			totalPages = opts.MaxPages
		}
	}

	s := jobState(job.Status)
	resp := &zapfetchv1.CrawlJobResponse{
		JobId:          req.JobId,
		State:          s,
		TotalPages:     totalPages,
		CompletedPages: jobProgressCount(job.Status, totalPages),
		Progress:       jobProgress(job.Status),
	}

	if s == zapfetchv1.JobState_JOB_STATE_COMPLETED && len(job.Result) > 0 {
		var results []*zapfetchv1.ScrapeResponse
		if json.Unmarshal(job.Result, &results) == nil {
			resp.Results = results
		}
	}

	return resp, nil
}

// ============================================================================
// Map
// ============================================================================

func (h *GrpcHandler) Map(ctx context.Context, req *zapfetchv1.MapRequest) (*zapfetchv1.MapResponse, error) {
	if req.Url == "" {
		return nil, status.Error(codes.InvalidArgument, "url is required")
	}

	links, err := h.svc.MapSite(ctx, req.Url, req.MaxDepth, req.MaxPages, req.ExcludePatterns)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	// Also apply include patterns (substring match)
	if len(req.IncludePatterns) > 0 {
		filtered := make([]string, 0, len(links))
		for _, l := range links {
		for _, pat := range req.IncludePatterns {
				if strings.Contains(l, pat) {
					filtered = append(filtered, l)
					break
				}
			}
		}
		links = filtered
	}

	entries := make([]*zapfetchv1.MapEntry, 0, len(links))
	for _, l := range links {
		entries = append(entries, &zapfetchv1.MapEntry{Url: l})
	}

	return &zapfetchv1.MapResponse{
		Url:   req.Url,
		Links: entries,
		Total: int32(len(links)),
		Metadata: &zapfetchv1.Metadata{
			Title:       fmt.Sprintf("Sitemap for %s", req.Url),
			Description: fmt.Sprintf("Discovered %d URLs", len(links)),
		},
	}, nil
}

// ============================================================================
// Search
// ============================================================================

func (h *GrpcHandler) Search(ctx context.Context, req *zapfetchv1.SearchRequest) (*zapfetchv1.SearchResponse, error) {
	if req.Query == "" {
		return nil, status.Error(codes.InvalidArgument, "query is required")
	}

	sr, err := h.svc.SearchJobs(ctx, req.Query, zeroTeamID, req.Limit)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "%v", err)
	}

	results := make([]*zapfetchv1.SearchResult, 0, len(sr))
	for _, r := range sr {
		var scr *zapfetchv1.ScrapeResponse
		results = append(results, &zapfetchv1.SearchResult{
			Url:            r.URL,
			Title:          r.Title,
			Description:    r.Snippet,
			ScrapedContent: scr,
		})
	}

	return &zapfetchv1.SearchResponse{
		Query:   req.Query,
		Results: results,
		Total:   int32(len(results)),
	}, nil
}

// ============================================================================
// Extract
// ============================================================================

func (h *GrpcHandler) Extract(ctx context.Context, req *zapfetchv1.ExtractRequest) (*zapfetchv1.ExtractResponse, error) {
	if len(req.Urls) == 0 {
		return nil, status.Error(codes.InvalidArgument, "at least one url required")
	}

	payloads := h.svc.ExtractBatch(ctx, req.Urls)

	results := make([]*zapfetchv1.ExtractResult, 0, len(payloads))
	for _, p := range payloads {
		data, _ := json.Marshal(p)
		results = append(results, &zapfetchv1.ExtractResult{
			Url:  p.URL,
			Data: string(data),
		})
	}

	return &zapfetchv1.ExtractResponse{
		Results: results,
		Total:   int32(len(results)),
	}, nil
}

// ============================================================================
// helpers
// ============================================================================

const zeroTeamID = "00000000-0000-0000-0000-000000000000"

func engineResultToProto(url string, result *engine.ScrapeResult, format zapfetchv1.FormatType) *zapfetchv1.ScrapeResponse {
	resp := &zapfetchv1.ScrapeResponse{
		Url:     url,
		Success: true,
		Metadata: &zapfetchv1.Metadata{
			StatusCode: 200,
		},
		Cost: &zapfetchv1.Cost{Credits: 1, Engine: result.Engine},
	}

	if title, ok := result.Metadata["title"]; ok {
		resp.Metadata.Title = title
	}
	if desc, ok := result.Metadata["description"]; ok {
		resp.Metadata.Description = desc
	}

	switch format {
	case zapfetchv1.FormatType_FORMAT_TYPE_HTML:
		resp.Html = result.HTML
	case zapfetchv1.FormatType_FORMAT_TYPE_RAW_HTML:
		resp.RawHtml = result.HTML
	default:
		resp.Markdown = result.Markdown
	}

	resp.RawHtml = result.HTML
	for _, l := range result.Links {
		resp.Links = append(resp.Links, &zapfetchv1.Link{Url: l})
	}
	for _, img := range result.Images {
		resp.Images = append(resp.Images, &zapfetchv1.Image{Url: img})
	}

	return resp
}

func jobState(s string) zapfetchv1.JobState {
	switch s {
	case "pending":
		return zapfetchv1.JobState_JOB_STATE_PENDING
	case "processing":
		return zapfetchv1.JobState_JOB_STATE_PROCESSING
	case "completed":
		return zapfetchv1.JobState_JOB_STATE_COMPLETED
	case "failed":
		return zapfetchv1.JobState_JOB_STATE_FAILED
	case "cancelled":
		return zapfetchv1.JobState_JOB_STATE_FAILED
	default:
		return zapfetchv1.JobState_JOB_STATE_UNSPECIFIED
	}
}

func jobProgress(s string) float64 {
	switch s {
	case "completed", "failed", "cancelled":
		return 100
	case "processing":
		return 50
	default:
		return 0
	}
}

func jobProgressCount(s string, total int32) int32 {
	switch s {
	case "completed":
		return total
	case "processing":
		return total / 2
	default:
		return 0
	}
}
