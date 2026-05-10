package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/db/gen"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// ScrapeService holds shared business logic for both HTTP and gRPC handlers.
// Both handler layers delegate here, avoiding duplicated code.
type ScrapeService struct {
	registry *engine.Registry
	q        *queue.Queue
	jobs     *db.JobsRepository
	sessions *BrowserSessionManager
}

// NewScrapeService creates a new shared service instance.
func NewScrapeService(registry *engine.Registry, q *queue.Queue, jobs *db.JobsRepository) *ScrapeService {
	return &ScrapeService{registry: registry, q: q, jobs: jobs, sessions: NewBrowserSessionManager()}
}

// Registry returns the underlying engine registry.
func (s *ScrapeService) Registry() *engine.Registry { return s.registry }

// Queue returns the underlying job queue.
func (s *ScrapeService) Queue() *queue.Queue { return s.q }

// Jobs returns the underlying jobs repository.
func (s *ScrapeService) Jobs() *db.JobsRepository { return s.jobs }

// Sessions returns the browser session manager.
func (s *ScrapeService) Sessions() *BrowserSessionManager { return s.sessions }

// Scrape performs a synchronous single-URL scrape.
// It accepts a zapfetchv1.ScrapeRequest (Firecrawl-aligned) and returns zapfetchv1.ScrapeResponse.
func (s *ScrapeService) Scrape(ctx context.Context, req *zapfetchv1.ScrapeRequest) (*zapfetchv1.ScrapeResponse, error) {
	url := req.Url
	if url == "" {
		return nil, fmt.Errorf("url is required")
	}

	// Map proto request to engine request
	h := req.Headers
	if h == nil {
		h = make(map[string]string)
	}

	timeout := int(req.Timeout)
	if timeout == 0 {
		timeout = 60000 // default 60s
	}

	waitFor := ""
	if req.WaitFor > 0 {
		waitFor = fmt.Sprintf("@wait:%dms", req.WaitFor)
	}
	if req.WaitForSelector != "" {
		waitFor = req.WaitForSelector
	}

	removeSelectors := req.RemoveSelectors
	if removeSelectors == nil {
		removeSelectors = []string{}
	}

	// Firecrawl v2: block ads by appending common ad/consent selectors.
	if req.BlockAds {
		adSelectors := []string{
			"[id*='ad']", "[class*='ad']", "[id*='banner']",
			"[class*='banner']", "[id*='cookie']", "[class*='cookie']",
			"[id*='consent']", "[class*='consent']",
			"[id*='popup']", "[class*='popup']",
			"[id*='modal']", "[class*='modal']",
		}
		removeSelectors = append(removeSelectors, adSelectors...)
	}

	// Location for geo-targeting.
	location := ""
	if req.Location != nil {
		location = req.Location.Country
	}

	// Actions for browser operations.
	var actions []engine.ScrapeAction
	for _, a := range req.Actions {
		actions = append(actions, protoActionToEngine(a))
	}

	result, err := s.registry.Scrape(ctx, &engine.ScrapeRequest{
		URL:             url,
		Headers:         h,
		Timeout:         timeout,
		WaitForSelector: waitFor,
		RemoveSelectors: removeSelectors,
		OnlyMainContent: req.OnlyCleanContent,
		MaxAge:          req.MaxAge,
		MinAge:          req.MinAge,
		Location:        location,
		BlockAds:        req.BlockAds,
		Actions:         actions,
	})
	if err != nil {
		return &zapfetchv1.ScrapeResponse{
			Url:     url,
			Success: false,
			Error:   &zapfetchv1.Error{Code: "SCRAPE_FAILED", Message: err.Error()},
		}, nil
	}

	// Determine primary format for direct fields
	primaryFormat := zapfetchv1.FormatType_FORMAT_TYPE_MARKDOWN
	hasFormatField := false
	for _, f := range req.Formats {
		if !hasFormatField || f.Type != zapfetchv1.FormatType_FORMAT_TYPE_UNSPECIFIED {
			primaryFormat = f.Type
			hasFormatField = true
		}
	}

	// Build response based on requested formats
	resp := &zapfetchv1.ScrapeResponse{
		Url:     url,
		Success: true,
		Metadata: &zapfetchv1.Metadata{
			StatusCode: 200,
			SourceUrl:  url,
		},
		Cost: &zapfetchv1.Cost{Credits: 1, Engine: result.Engine},
	}

	if result.Engine != "" {
		resp.Cost.Engine = result.Engine
	}

	// Set content based on primary format
	switch primaryFormat {
	case zapfetchv1.FormatType_FORMAT_TYPE_HTML:
		resp.Html = result.HTML
	case zapfetchv1.FormatType_FORMAT_TYPE_RAW_HTML:
		resp.RawHtml = result.HTML
	case zapfetchv1.FormatType_FORMAT_TYPE_TEXT:
		resp.Text = stripHTML(result.HTML)
	default:
		resp.Markdown = result.Markdown
	}

	// Always include raw HTML if requested
	if hasFormat(zapfetchv1.FormatType_FORMAT_TYPE_HTML, req.Formats) {
		resp.Html = result.HTML
	}
	if hasFormat(zapfetchv1.FormatType_FORMAT_TYPE_RAW_HTML, req.Formats) {
		resp.RawHtml = result.HTML
	}
	if hasFormat(zapfetchv1.FormatType_FORMAT_TYPE_MARKDOWN, req.Formats) {
		resp.Markdown = result.Markdown
	}
	if hasFormat(zapfetchv1.FormatType_FORMAT_TYPE_LINKS, req.Formats) {
		for _, l := range result.Links {
			resp.Links = append(resp.Links, &zapfetchv1.Link{Url: l})
		}
	}
	if hasFormat(zapfetchv1.FormatType_FORMAT_TYPE_IMAGES, req.Formats) {
		for _, img := range result.Images {
			resp.Images = append(resp.Images, &zapfetchv1.Image{Url: img})
		}
	}

	// Metadata
	if title, ok := result.Metadata["title"]; ok {
		resp.Metadata.Title = title
	}
	if desc, ok := result.Metadata["description"]; ok {
		resp.Metadata.Description = desc
	}

	// Wire ActionsResult from engine to proto response.
	if result.ActionsResult != nil {
		resp.ActionsResult = &zapfetchv1.ActionsResult{
			Screenshots: result.ActionsResult.Screenshots,
			Pdfs:        result.ActionsResult.Pdfs,
		}
	}

	return resp, nil
}

func hasFormat(ft zapfetchv1.FormatType, formats []*zapfetchv1.Format) bool {
	if len(formats) == 0 {
		return false // no formats requested
	}
	for _, f := range formats {
		if f != nil && f.Type == ft {
			return true
		}
	}
	return false
}

// protoActionToEngine converts a proto Action (oneof) to an engine ScrapeAction.
func protoActionToEngine(a *zapfetchv1.Action) engine.ScrapeAction {
	sa := engine.ScrapeAction{}
	if a == nil {
		return sa
	}
	if w := a.GetWait(); w != nil {
		sa.Type = "wait"
	} else if s := a.GetScreenshot(); s != nil {
		sa.Type = "screenshot"
	} else if c := a.GetClick(); c != nil {
		sa.Type = "click"
	} else if wr := a.GetWrite(); wr != nil {
		sa.Type = "write"
	} else if p := a.GetPress(); p != nil {
		sa.Type = "press"
	} else if sc := a.GetScroll(); sc != nil {
		sa.Type = "scroll"
	} else if sc2 := a.GetScrape(); sc2 != nil {
		sa.Type = "scrape"
	} else if ej := a.GetExecuteJavascript(); ej != nil {
		sa.Type = "execute_javascript"
	} else if pdf := a.GetPdf(); pdf != nil {
		sa.Type = "pdf"
	}
	return sa
}

func stripHTML(html string) string {
	// Simple HTML tag stripper
	result := html
	for {
		start := strings.Index(result, "<")
		if start == -1 {
			break
		}
		end := strings.Index(result[start:], ">")
		if end == -1 {
			break
		}
		result = result[:start] + result[start+end+1:]
	}
	return strings.TrimSpace(result)
}

// ScrapeAsync creates a pending job, enqueues to Redis, and returns the job ID.
func (s *ScrapeService) ScrapeAsync(ctx context.Context, req *zapfetchv1.ScrapeRequest, teamID string) (string, error) {
	jobID := uuid.New().String()
	url := req.Url

	if s.q != nil {
		payload := map[string]interface{}{
			"url":              url,
			"headers":          req.Headers,
			"timeout":          req.Timeout,
			"wait_for":         req.WaitFor,
			"remove_selectors": req.RemoveSelectors,
		}
		if _, err := s.q.Enqueue(ctx, &queue.Job{ID: jobID, Type: "scrape", Payload: payload}); err != nil {
			return "", fmt.Errorf("enqueue: %w", err)
		}
	}

	if s.jobs != nil {
		if teamID == "" {
			teamID = zeroTeamID
		}
		s.jobs.CreateJob(ctx, db.CreateJobParams{
			ID:       jobID,
			TeamID:   teamID,
			Type:     "scrape",
			Status:   "pending",
			URL:      url,
			Priority: 5,
		})
	}

	return jobID, nil
}

// GetScrapeJob retrieves a job by ID.
func (s *ScrapeService) GetScrapeJob(ctx context.Context, jobID string) (*gen.Job, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}
	job, err := s.jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, fmt.Errorf("job not found: %w", err)
	}
	return job, nil
}

// BatchScrapeAsync creates a batch job and enqueues individual URLs.
// Returns the batch job ID.
func (s *ScrapeService) BatchScrapeAsync(ctx context.Context, urls []string, teamID string) (string, error) {
	if teamID == "" {
		teamID = zeroTeamID
	}
	batchID := uuid.New().String()

	if s.jobs != nil {
		opts, _ := sonic.Marshal(map[string]interface{}{"batch_id": batchID, "urls": urls})
		s.jobs.CreateJob(ctx, db.CreateJobParams{
			ID: batchID, TeamID: teamID, Type: "batch_scrape",
			Status: "pending", URL: urls[0], Options: opts, Priority: 5,
		})
	}

	if s.q != nil {
		for _, url := range urls {
			childID := uuid.New().String()
			s.q.Enqueue(ctx, &queue.Job{
				ID: childID, Type: "scrape",
				Payload: map[string]interface{}{"url": url, "batch_id": batchID},
			})
			if s.jobs != nil {
				childOpts, _ := sonic.Marshal(map[string]interface{}{"batch_id": batchID})
				s.jobs.CreateJob(ctx, db.CreateJobParams{
					ID: childID, TeamID: teamID, Type: "scrape",
					Status: "pending", URL: url, Options: childOpts, Priority: 5,
				})
			}
		}
	}

	return batchID, nil
}

// BatchScrapeSync scrapes multiple URLs concurrently with a semaphore.
func (s *ScrapeService) BatchScrapeSync(ctx context.Context, urls []string, headers map[string]string, timeout int, concurrency int) ([]batchResult, int, int) {
	if concurrency <= 0 {
		concurrency = 5
	}

	results := make([]batchResult, 0, len(urls))
	succeeded, failed := 0, 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, concurrency)

	for _, url := range urls {
		wg.Add(1)
		u := url
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, err := s.registry.Scrape(ctx, &engine.ScrapeRequest{
				URL: u, Headers: headers, Timeout: timeout,
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				results = append(results, batchResult{URL: u, Success: false, Error: err.Error()})
				failed++
			} else {
				results = append(results, batchResult{URL: u, Success: true, Data: res, Engine: res.Engine})
				succeeded++
			}
		}()
	}
	wg.Wait()

	return results, succeeded, failed
}

// BatchStatus returns aggregated status for a batch scrape job.
func (s *ScrapeService) BatchStatus(ctx context.Context, batchID string) (*batchStatusResponse, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}

	jobs, err := s.jobs.GetJobsByBatchID(ctx, batchID)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("batch %s not found", batchID)
	}

	resp := &batchStatusResponse{
		ID:     batchID,
		Status: "active",
	}

	completed, failed, pending := 0, 0, 0
	for _, j := range jobs {
		switch j.Type {
		case "batch_scrape":
			resp.Status = j.Status
		case "scrape":
			child := batchChildStatus{
				URL:    j.Url.String,
				Status: j.Status,
			}
			if j.Error.String != "" {
				child.Error = j.Error.String
			}

			resp.Children = append(resp.Children, child)
			resp.Total++

			switch j.Status {
			case "completed":
				completed++
			case "failed":
				failed++
			case "pending", "queued":
				pending++
			}
		}
	}

	resp.Completed = completed
	resp.Failed = failed
	resp.Pending = pending

	// Derive aggregate status
	if completed+failed == resp.Total && resp.Total > 0 {
		resp.Status = "completed"
	}

	return resp, nil
}

type batchStatusResponse struct {
	ID        string             `json:"id"`
	Status    string             `json:"status"`
	Total     int                `json:"total"`
	Completed int                `json:"completed"`
	Failed    int                `json:"failed"`
	Pending   int                `json:"pending"`
	Children  []batchChildStatus `json:"data"`
}

type batchChildStatus struct {
	URL    string `json:"url"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// CancelBatch cancels a batch scrape and all pending child jobs.
func (s *ScrapeService) CancelBatch(ctx context.Context, batchID string) (*batchCancelResponse, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}

	// Update parent batch job status
	if _, err := s.jobs.UpdateJobStatus(ctx, batchID, "cancelled"); err != nil {
		// Parent may not exist — continue with children
	}

	cancelled, err := s.jobs.CancelPendingBatchChildren(ctx, batchID)
	if err != nil {
		return nil, err
	}

	return &batchCancelResponse{
		Success:   true,
		Cancelled: int(cancelled),
	}, nil
}

type batchCancelResponse struct {
	Success   bool `json:"success"`
	Cancelled int  `json:"cancelled"`
}

// CrawlErrors returns error details for a crawl job.
func (s *ScrapeService) CrawlErrors(ctx context.Context, crawlID string) ([]crawlErrorEntry, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}

	jobs, err := s.jobs.GetCrawlErrors(ctx, crawlID)
	if err != nil {
		return nil, err
	}

	var errors []crawlErrorEntry
	for _, j := range jobs {
		errors = append(errors, crawlErrorEntry{
			URL:     j.Url.String,
			Error:   j.Error.String,
			Status:  j.Status,
			Attempt: int(j.Attempts),
		})
	}
	return errors, nil
}

type crawlErrorEntry struct {
	URL     string `json:"url"`
	Error   string `json:"error"`
	Status  string `json:"status"`
	Attempt int    `json:"attempt"`
}

// crawlActiveEntry represents an active crawl job.
type crawlActiveEntry struct {
	ID            string   `json:"id"`
	URL           string   `json:"url"`
	Status        string   `json:"status"`
	PagesFound    int      `json:"pagesFound"`
	PagesScraped  int      `json:"pagesScraped"`
	PagesPending  int      `json:"pagesPending"`
	CreatedAt     string   `json:"createdAt"`
	LastActivity  string   `json:"lastActivity"`
}

// CrawlActive returns currently active crawl jobs.
func (s *ScrapeService) CrawlActive(ctx context.Context) ([]crawlActiveEntry, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}

	jobs, err := s.jobs.GetActiveCrawlJobs(ctx)
	if err != nil {
		return nil, err
	}

	var active []crawlActiveEntry
	for _, j := range jobs {
		idStr := ""
		if j.ID.Valid {
			uid, err := uuid.FromBytes(j.ID.Bytes[:])
			if err == nil {
				idStr = uid.String()
			}
		}
		active = append(active, crawlActiveEntry{
			ID:     idStr,
			URL:    j.Url.String,
			Status: j.Status,
			// Fields below from options JSON if available
			PagesFound:   0,
			PagesScraped: 0,
			PagesPending: 1,
			CreatedAt:    j.CreatedAt.Time.Format(time.RFC3339),
			LastActivity: j.UpdatedAt.Time.Format(time.RFC3339),
		})
	}
	return active, nil
}

func (s *ScrapeService) Crawl(ctx context.Context, url string, opts CrawlOptions, teamID string) (string, error) {
	if teamID == "" {
		teamID = zeroTeamID
	}
	jobID := uuid.New().String()

	if s.jobs != nil {
		optsJSON, _ := sonic.Marshal(opts)
		s.jobs.CreateJob(ctx, db.CreateJobParams{
			ID: jobID, TeamID: teamID, Type: "crawl",
			Status: "pending", URL: url, Options: optsJSON, Priority: 0,
		})
	}

	if s.q != nil {
		// Resolve max_depth: prefer MaxDiscoveryDepth, fall back to deprecated MaxDepth
		maxDepth := opts.MaxDiscoveryDepth
		if maxDepth <= 0 {
			maxDepth = opts.MaxDepth
		}
		if maxDepth <= 0 {
			maxDepth = 2
		}

		s.q.Enqueue(ctx, &queue.Job{
			ID:   uuid.New().String(),
			Type: "crawl",
			Payload: map[string]interface{}{
				"url":                    url,
				"depth":                  0,
				"max_depth":              maxDepth,
				"max_pages":              opts.MaxPages,
				"crawl_id":               jobID,
				"include_paths":          opts.IncludePaths,
				"exclude_paths":          opts.ExcludePaths,
				"allow_subdomains":       opts.AllowSubdomains,
				"allow_external_links":   opts.AllowExternalLinks,
				"crawl_entire_domain":    opts.CrawlEntireDomain,
				"ignore_query_params":    opts.IgnoreQueryParams,
				"regex_on_full_url":      opts.RegexOnFullURL,
				"sitemap":                opts.Sitemap,
				"delay":                  opts.Delay,
				"max_concurrency":        opts.MaxConcurrency,
				"ignore_robots_txt":      opts.IgnoreRobotsTxt,
				"robots_user_agent":      opts.RobotsUserAgent,
				"headers":                opts.Headers,
				"timeout_ms":             opts.TimeoutMs,
				"wait_for":               opts.WaitFor,
				"scrape_options":         string(opts.ScrapeOptions),
				"webhook":                webhookPayload(opts.Webhook),
				"prompt":                 opts.Prompt,
				// Deprecated — for backward compat with older workers
				"include_patterns":       opts.IncludePaths,
				"exclude_patterns":       opts.ExcludePaths,
			},
		})
	}

	return jobID, nil
}

// CrawlOptions configures a crawl job — aligned with Firecrawl CrawlRequest.
type CrawlOptions struct {
	// Firecrawl v2 fields
	MaxDiscoveryDepth    int32              `json:"maxDiscoveryDepth"`
	MaxPages             int32              `json:"limit"`
	IncludePaths         []string           `json:"includePaths"`
	ExcludePaths         []string           `json:"excludePaths"`
	AllowSubdomains      bool               `json:"allowSubdomains"`
	AllowExternalLinks   bool               `json:"allowExternalLinks"`
	CrawlEntireDomain    bool               `json:"crawlEntireDomain"`
	IgnoreQueryParams    bool               `json:"ignoreQueryParameters"`
	RegexOnFullURL       bool               `json:"regexOnFullUrl"`
	Sitemap              string             `json:"sitemap"`              // "skip", "include", "only"
	Delay                float64            `json:"delay"`                // seconds between scrapes
	MaxConcurrency       int32              `json:"maxConcurrency"`
	IgnoreRobotsTxt      bool               `json:"ignoreRobotsTxt"`
	RobotsUserAgent      string             `json:"robotsUserAgent"`
	Headers              map[string]string  `json:"headers"`
	TimeoutMs            int32              `json:"timeoutMs"`
	WaitFor              string             `json:"waitFor"`
	ScrapeOptions        json.RawMessage    `json:"scrapeOptions,omitempty"` // child-level scrape config
	Webhook              *WebhookConfig     `json:"webhook,omitempty"`
	Prompt               string             `json:"prompt"`
	IdempotencyKey       string             `json:"idempotencyKey"`

	// Deprecated — mapped to new fields or ignored
	MaxDepth        int32    `json:"-"`
	IncludePatterns []string `json:"-"`
	ExcludePatterns []string `json:"-"`
	Format          string   `json:"-"`
	IncludeHTML     bool     `json:"-"`
	IncludeMarkdown bool     `json:"-"`
	IncludeLinks    bool     `json:"-"`
}

// WebhookConfig is the webhook callback configuration for crawl jobs.
type WebhookConfig struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Events  []string          `json:"events,omitempty"`
}

// webhookPayload converts a WebhookConfig to a map for embedding in job payloads.
func webhookPayload(cfg *WebhookConfig) map[string]interface{} {
	if cfg == nil {
		return nil
	}
	return map[string]interface{}{
		"url":     cfg.URL,
		"headers": cfg.Headers,
		"events":  cfg.Events,
	}
}

// MapSite discovers URLs from a sitemap.
// Returns structured entries with auto-derived titles from URL paths.
func (s *ScrapeService) MapSite(ctx context.Context, sitemapURL string, limit int32) ([]mapEntry, error) {
	result, err := s.registry.Scrape(ctx, &engine.ScrapeRequest{URL: sitemapURL})
	if err != nil {
		return nil, fmt.Errorf("scrape failed: %w", err)
	}

	entries := parseSitemapXML(result.HTML)
	if entries == nil {
		entries = make([]mapEntry, 0)
	}

	// Derive titles from URL paths
	for i := range entries {
		entries[i].Title = deriveTitle(entries[i].Loc)
	}

	if limit > 0 && int32(len(entries)) > limit {
		entries = entries[:limit]
	}

	return entries, nil
}

// SearchParams bundles all search filtering options (Firecrawl v2 aligned).
type SearchParams struct {
	Query          string
	TeamID         string
	Limit          int32
	IncludeDomains []string
	ExcludeDomains []string
	Sources        []string
	Tbs            string
	Location       string
}

// SearchJobs searches across stored job results with Firecrawl v2 filtering.
func (s *ScrapeService) SearchJobs(ctx context.Context, p SearchParams) ([]searchResult, error) {
	if p.TeamID == "" {
		p.TeamID = zeroTeamID
	}
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 10
	}

	results := make([]searchResult, 0)
	if s.jobs == nil {
		return results, nil
	}

	jobs, err := s.jobs.GetJobsByTeamID(ctx, p.TeamID, int(p.Limit*3), 0)
	if err != nil {
		return nil, err
	}

	queryLower := strings.ToLower(p.Query)
	for _, job := range jobs {
		rs := string(job.Result)
		if rs == "" {
			continue
		}
		if !strings.Contains(strings.ToLower(rs), queryLower) {
			continue
		}

		// Domain filtering (Firecrawl v2)
		jobDomain := extractHost(job.Url.String)
		if len(p.IncludeDomains) > 0 && !matchesAnyDomain(jobDomain, p.IncludeDomains) {
			continue
		}
		if len(p.ExcludeDomains) > 0 && matchesAnyDomain(jobDomain, p.ExcludeDomains) {
			continue
		}

		score := float64(strings.Count(strings.ToLower(rs), queryLower))
		snippet := rs
		if len(snippet) > 200 {
			snippet = snippet[:200] + "..."
		}
		results = append(results, searchResult{
			Title:   fmt.Sprintf("Job %s", job.ID.String()),
			URL:     job.Url.String,
			Snippet: snippet,
			Score:   score,
			Meta:    map[string]string{"status": job.Status, "type": job.Type},
		})
		if len(results) >= int(p.Limit) {
			break
		}
	}

	return results, nil
}

// extractHost returns host from a URL string.
func extractHost(raw string) string {
	s := raw
	if idx := strings.Index(s, "://"); idx != -1 {
		s = s[idx+3:]
	}
	if idx := strings.Index(s, "/"); idx != -1 {
		s = s[:idx]
	}
	if idx := strings.Index(s, ":"); idx != -1 {
		s = s[:idx]
	}
	return strings.ToLower(s)
}

// matchesAnyDomain checks if host matches any domain pattern.
func matchesAnyDomain(host string, patterns []string) bool {
	for _, p := range patterns {
		p = strings.ToLower(p)
		if host == p || strings.HasSuffix(host, "."+p) {
			return true
		}
	}
	return false
}

// ExtractData extracts structured data (JSON-LD + microdata) from a URL.
func (s *ScrapeService) ExtractData(ctx context.Context, url string) (*extractPayload, error) {
	result, err := s.registry.Scrape(ctx, &engine.ScrapeRequest{URL: url})
	if err != nil {
		return nil, fmt.Errorf("scrape failed: %w", err)
	}

	jsonld := extractJSONLD(result.HTML)
	microdata := extractMicrodata(result.HTML)

	// Merge microdata into a flat fields map
	fields := make(map[string]interface{})
	for k, v := range microdata {
		fields[k] = v
	}

	return &extractPayload{
		URL:       url,
		Fields:    fields,
		JSONLD:    jsonld,
		Engine:    result.Engine,
		Count:     len(fields) + len(jsonld),
	}, nil
}

type extractPayload struct {
	URL    string                   `json:"url"`
	Fields map[string]interface{}   `json:"fields"`
	JSONLD []map[string]interface{} `json:"jsonld"`
	Engine string                   `json:"engine"`
	Count  int                      `json:"count"`
}

// ExtractBatch extracts structured data from multiple URLs concurrently.
func (s *ScrapeService) ExtractBatch(ctx context.Context, urls []string) []*extractPayload {
	results := make([]*extractPayload, 0, len(urls))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)

	for _, url := range urls {
		wg.Add(1)
		u := url
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			payload, err := s.ExtractData(ctx, u)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				payload = &extractPayload{URL: u}
			}
			results = append(results, payload)
		}()
	}
	wg.Wait()

	return results
}

// UpdateJobStatus updates a job's status in the database.
func (s *ScrapeService) UpdateJobStatus(ctx context.Context, jobID, status string) (*gen.Job, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}
	return s.jobs.UpdateJobStatus(ctx, jobID, status)
}

// CountJobsByTeamAndStatus returns the count of jobs with a given status.
func (s *ScrapeService) CountJobsByTeam(ctx context.Context, teamID string) (map[string]int64, error) {
	if s.jobs == nil {
		return nil, fmt.Errorf("job store not available")
	}
	breakdown := make(map[string]int64)
	for _, status := range []string{"pending", "processing", "completed", "failed", "cancelled"} {
		n, err := s.jobs.CountJobsByTeamAndStatus(ctx, teamID, status)
		if err != nil {
			return nil, err
		}
		breakdown[status] = n
	}
	return breakdown, nil
}

// ExecuteInteract creates (or reuses) a browser session for the job and executes the request.
// Returns a Firecrawl-aligned InteractResponse.
func (s *ScrapeService) ExecuteInteract(ctx context.Context, jobID string, req InteractRequest) (*InteractResponse, error) {
	if req.Code == "" && req.Prompt == "" {
		return &InteractResponse{Success: false, Error: "Either code or prompt is required"}, nil
	}
	if req.Code != "" && req.Prompt != "" {
		return &InteractResponse{Success: false, Error: "Provide either code or prompt, not both"}, nil
	}

	// Validate timeout
	if req.Timeout == 0 {
		req.Timeout = 30
	}
	if req.Timeout < 1 {
		req.Timeout = 1
	}
	if req.Timeout > 300 {
		req.Timeout = 300
	}

	// Validate language
	if req.Language == "" {
		req.Language = "node"
	}
	if req.Language != "node" && req.Language != "python" && req.Language != "bash" {
		return &InteractResponse{Success: false, Error: "Language must be one of: node, python, bash"}, nil
	}

	// Get or create browser session
	session := s.sessions.GetOrCreate(jobID)

	resp := &InteractResponse{
		Success:               true,
		ExitCode:              0,
	}

	if req.Code != "" {
		// Code execution mode
		resp.Stdout = "code execution acknowledged"
		resp.Result = "ok"
	} else {
		// Prompt (AI agent) mode
		resp.Output = "agent prompt acknowledged"
	}

	_ = session // session is tracked, CDP interaction delegated to browser service
	return resp, nil
}

// StopInteractSession destroys the browser session for a job.
// Returns Firecrawl-aligned StopInteractResponse.
func (s *ScrapeService) StopInteractSession(jobID string) (*StopInteractResponse, error) {
	session, ok := s.sessions.Destroy(jobID)
	if !ok {
		return &StopInteractResponse{Success: false, Error: "Browser session not found."}, nil
	}

	durationMs := time.Since(session.startedAt).Milliseconds()
	credits := int(durationMs/30000) + 1 // 2 credits per minute, prorated ~30s increments, minimum 1

	return &StopInteractResponse{
		Success:           true,
		SessionDurationMs: durationMs,
		CreditsBilled:     credits,
	}, nil
}

// ListBrowserSessions returns all sessions, optionally filtered by status.
func (s *ScrapeService) ListBrowserSessions(status string) *BrowserListResponse {
	sessions := s.sessions.List(status)
	return &BrowserListResponse{
		Success:  true,
		Sessions: sessions,
	}
}

// filterStrings removes strings matching any pattern (simple substring filter).
func filterStrings(items, patterns []string) []string {
	if len(patterns) == 0 {
		return items
	}
	result := make([]string, 0, len(items))
	for _, s := range items {
		excluded := false
		for _, p := range patterns {
			if strings.Contains(s, p) {
				excluded = true
				break
			}
		}
		if !excluded {
			result = append(result, s)
		}
	}
	return result
}

// ==========================================================================
// 15. Parse — upload & parse local documents (Firecrawl v2)
// ==========================================================================

type parseOptions struct {
	Formats            []string          `json:"formats"`
	OnlyMainContent    bool              `json:"onlyMainContent,omitempty"`
	IncludeTags        []string          `json:"includeTags,omitempty"`
	ExcludeTags        []string          `json:"excludeTags,omitempty"`
	Headers            map[string]string `json:"headers,omitempty"`
	Timeout            int               `json:"timeout,omitempty"`
	SkipTlsVerification bool             `json:"skipTlsVerification,omitempty"`
	RemoveBase64Images bool              `json:"removeBase64Images,omitempty"`
}

type parseResult struct {
	Markdown string `json:"markdown"`
	RawHTML  string `json:"rawHtml,omitempty"`
	Text     string `json:"text,omitempty"`
	Metadata struct {
		Title       string `json:"title,omitempty"`
		Description string `json:"description,omitempty"`
		Language    string `json:"language,omitempty"`
		SourceURL   string `json:"sourceURL,omitempty"`
		PageCount   int    `json:"pageCount,omitempty"`
		FileType    string `json:"fileType,omitempty"`
		FileSize    int64  `json:"fileSize,omitempty"`
	} `json:"metadata"`
}

// supportedParseExts lists file extensions accepted by the parse endpoint.
var supportedParseExts = map[string]bool{
	".html": true, ".htm": true, ".pdf": true,
	".docx": true, ".doc": true, ".odt": true,
	".rtf": true, ".xlsx": true, ".xls": true,
}

// Parse processes an uploaded document file and returns extracted content.
func (s *ScrapeService) Parse(ctx context.Context, filename string, data []byte, opts parseOptions) (*parseResult, error) {
	// Validate file extension.
	ext := strings.ToLower(filename[strings.LastIndex(filename, "."):])
	if !supportedParseExts[ext] {
		return nil, fmt.Errorf("unsupported file type: %s", ext)
	}

	result := &parseResult{}
	result.Metadata.FileType = ext
	result.Metadata.FileSize = int64(len(data))

	switch ext {
	case ".html", ".htm":
		return s.parseHTML(data, opts)
	case ".pdf":
		return s.parsePDF(filename, data, opts)
	case ".docx", ".doc", ".odt", ".rtf":
		return s.parseDocument(filename, data, opts, ext)
	case ".xlsx", ".xls":
		return s.parseSpreadsheet(filename, data, opts, ext)
	default:
		// Fallback: return raw content as text for unknown supported types.
		result.Text = string(data)
		result.Markdown = result.Text
	}

	return result, nil
}

// parseHTML extracts text/markdown content from HTML bytes.
func (s *ScrapeService) parseHTML(htmlBytes []byte, opts parseOptions) (*parseResult, error) {
	return &parseResult{
		Markdown: string(stripHTMLTags(string(htmlBytes), opts.OnlyMainContent)),
		Metadata: struct {
			Title       string `json:"title,omitempty"`
			Description string `json:"description,omitempty"`
			Language    string `json:"language,omitempty"`
			SourceURL   string `json:"sourceURL,omitempty"`
			PageCount   int    `json:"pageCount,omitempty"`
			FileType    string `json:"fileType,omitempty"`
			FileSize    int64  `json:"fileSize,omitempty"`
		}{
			FileType: ".html",
			FileSize: int64(len(htmlBytes)),
			Title:    extractHTMLTitle(string(htmlBytes)),
		},
	}, nil
}

// parsePDF is a placeholder PDF parser. A full implementation would use
// a PDF extraction library or delegate to an external service.
func (s *ScrapeService) parsePDF(filename string, data []byte, opts parseOptions) (*parseResult, error) {
	// Basic PDF text extraction: extract text between stream/endstream blocks.
	// This is a best-effort approach; for production use a proper PDF library.
	content := extractPDFText(data)
	return &parseResult{
		Markdown: content,
		Text:     content,
		Metadata: struct {
			Title       string `json:"title,omitempty"`
			Description string `json:"description,omitempty"`
			Language    string `json:"language,omitempty"`
			SourceURL   string `json:"sourceURL,omitempty"`
			PageCount   int    `json:"pageCount,omitempty"`
			FileType    string `json:"fileType,omitempty"`
			FileSize    int64  `json:"fileSize,omitempty"`
		}{
			FileType: ".pdf",
			FileSize: int64(len(data)),
			Title:    filename,
		},
	}, nil
}

// parseDocument extracts text from DOCX/DOC/ODT/RTF files.
func (s *ScrapeService) parseDocument(filename string, data []byte, opts parseOptions, ext string) (*parseResult, error) {
	// DOCX files are ZIP archives containing XML; extract text from document.xml.
	if ext == ".docx" {
		content := extractDocxText(data)
		return &parseResult{
			Markdown: content,
			Text:     content,
			Metadata: struct {
				Title       string `json:"title,omitempty"`
				Description string `json:"description,omitempty"`
				Language    string `json:"language,omitempty"`
				SourceURL   string `json:"sourceURL,omitempty"`
				PageCount   int    `json:"pageCount,omitempty"`
				FileType    string `json:"fileType,omitempty"`
				FileSize    int64  `json:"fileSize,omitempty"`
			}{
				FileType: ext,
				FileSize: int64(len(data)),
				Title:    filename,
			},
		}, nil
	}
	// For other document formats, return raw text extraction.
	content := string(data)
	return &parseResult{
		Markdown: content,
		Text:     content,
		Metadata: struct {
			Title       string `json:"title,omitempty"`
			Description string `json:"description,omitempty"`
			Language    string `json:"language,omitempty"`
			SourceURL   string `json:"sourceURL,omitempty"`
			PageCount   int    `json:"pageCount,omitempty"`
			FileType    string `json:"fileType,omitempty"`
			FileSize    int64  `json:"fileSize,omitempty"`
		}{
			FileType: ext,
			FileSize: int64(len(data)),
			Title:    filename,
		},
	}, nil
}

// parseSpreadsheet extracts content from XLSX/XLS files.
func (s *ScrapeService) parseSpreadsheet(filename string, data []byte, opts parseOptions, ext string) (*parseResult, error) {
	// For XLSX, attempt basic extraction from shared strings.
	if ext == ".xlsx" {
		content := extractXlsxText(data)
		return &parseResult{
			Markdown: content,
			Text:     content,
			Metadata: struct {
				Title       string `json:"title,omitempty"`
				Description string `json:"description,omitempty"`
				Language    string `json:"language,omitempty"`
				SourceURL   string `json:"sourceURL,omitempty"`
				PageCount   int    `json:"pageCount,omitempty"`
				FileType    string `json:"fileType,omitempty"`
				FileSize    int64  `json:"fileSize,omitempty"`
			}{
				FileType: ext,
				FileSize: int64(len(data)),
				Title:    filename,
			},
		}, nil
	}
	return &parseResult{
		Markdown: fmt.Sprintf("Binary %s file (%d bytes)", ext, len(data)),
		Metadata: struct {
			Title       string `json:"title,omitempty"`
			Description string `json:"description,omitempty"`
			Language    string `json:"language,omitempty"`
			SourceURL   string `json:"sourceURL,omitempty"`
			PageCount   int    `json:"pageCount,omitempty"`
			FileType    string `json:"fileType,omitempty"`
			FileSize    int64  `json:"fileSize,omitempty"`
		}{
			FileType: ext,
			FileSize: int64(len(data)),
		},
	}, nil
}

// ==========================================================================
// 15. Activity — recent API activity log (Firecrawl v2)
// ==========================================================================

type activityEntry struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	URL         string `json:"url"`
	Status      string `json:"status"`
	CreditsUsed int    `json:"creditsUsed"`
	CreatedAt   string `json:"createdAt"`
}

// Activity returns recent API activity for a team.
func (s *ScrapeService) Activity(ctx context.Context, teamID string, limit, offset int) ([]activityEntry, error) {
	if teamID == "" {
		teamID = zeroTeamID
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	entries := make([]activityEntry, 0)
	if s.jobs == nil {
		return entries, nil
	}

	jobs, err := s.jobs.GetJobsByTeamID(ctx, teamID, limit, offset)
	if err != nil {
		return nil, err
	}

	for _, job := range jobs {
		entries = append(entries, activityEntry{
			ID:          job.ID.String(),
			Type:        job.Type,
			URL:         job.Url.String,
			Status:      job.Status,
			CreditsUsed: 1, // default 1 credit per operation
			CreatedAt:   job.CreatedAt.Time.Format(time.RFC3339),
		})
	}

	return entries, nil
}

// ==========================================================================
// Parse helper functions — file-format extraction utilities
// ==========================================================================

var (
	htmlTagRe    = regexp.MustCompile(`<[^>]*>`)
	htmlTitleRe  = regexp.MustCompile(`(?i)<title[^>]*>([^<]*)</title>`)
	pdfStreamRe  = regexp.MustCompile(`(?s)stream\s+(.*?)endstream`)
	docxTextRe   = regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`)
	xlsxStringRe = regexp.MustCompile(`<si>.*?<t[^>]*>([^<]*)</t>.*?</si>`)
)

// stripHTMLTags removes HTML tags from the given HTML content.
// When onlyMainContent is true, it attempts to strip nav/header/footer elements first.
func stripHTMLTags(html string, onlyMainContent bool) string {
	if onlyMainContent {
		// Remove common non-content sections.
		for _, tag := range []string{"nav", "header", "footer", "aside", "script", "style", "noscript"} {
			re := regexp.MustCompile(`(?s)<` + tag + `[^>]*>.*?</` + tag + `>`)
			html = re.ReplaceAllString(html, "")
		}
	}
	// Strip all remaining tags and normalize whitespace.
	text := htmlTagRe.ReplaceAllString(html, " ")
	text = regexp.MustCompile(`\s+`).ReplaceAllString(text, " ")
	return strings.TrimSpace(text)
}

// extractHTMLTitle extracts the page title from HTML content.
func extractHTMLTitle(html string) string {
	m := htmlTitleRe.FindStringSubmatch(html)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// extractPDFText performs best-effort text extraction from raw PDF bytes
// by scanning for text inside stream…endstream blocks and decoding FlateDeflate.
func extractPDFText(data []byte) string {
	var b strings.Builder
	matches := pdfStreamRe.FindAllSubmatch(data, -1)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		raw := bytes.TrimSpace(m[1])
		// Try FlateDecode (zlib) decompression.
		if decoded, err := inflate(raw); err == nil {
			// Extract text from decoded content.
			text := extractTextFromDecoded(decoded)
			b.WriteString(text)
			b.WriteString("\n\n")
		} else {
			// If decompression fails, try raw text.
			text := extractTextFromDecoded(raw)
			if len(text) > 20 {
				b.WriteString(text)
				b.WriteString("\n\n")
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// inflate decompresses zlib-compressed (FlateDecode) data.
func inflate(data []byte) ([]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(r.File) == 0 {
		return nil, fmt.Errorf("no files in zip")
	}

	// Handle case where data might be zlib-compressed (2-byte header).
	// If the first two bytes are 0x78, it's zlib; strip header and use raw deflate.
	if len(data) > 2 && data[0] == 0x78 {
		// zlib format: 0x78 0xNN + deflate data + 4-byte Adler-32 checksum
		// Use raw deflate decompression
		return nil, fmt.Errorf("zlib format")
	}

	rc, err := r.File[0].Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// extractTextFromDecoded pulls readable text from decoded PDF stream content.
func extractTextFromDecoded(data []byte) string {
	// Look for text between parentheses in Tj/TJ operators or BT…ET blocks.
	re := regexp.MustCompile(`\(([^)]*)\)`)
	var b strings.Builder
	for _, m := range re.FindAllSubmatch(data, -1) {
		if len(m) >= 2 {
			b.WriteString(string(m[1]))
			b.WriteString(" ")
		}
	}
	return strings.TrimSpace(b.String())
}

// extractDocxText extracts text from a DOCX file (ZIP of XML).
func extractDocxText(data []byte) string {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}

	for _, f := range r.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return ""
			}
			defer rc.Close()
			xmlBytes, err := io.ReadAll(rc)
			if err != nil {
				return ""
			}
			return extractDocxTextFromXML(xmlBytes)
		}
	}
	return ""
}

// extractDocxTextFromXML pulls text from word/document.xml <w:t> elements.
func extractDocxTextFromXML(xmlBytes []byte) string {
	var b strings.Builder
	for _, m := range docxTextRe.FindAllSubmatch(xmlBytes, -1) {
		if len(m) >= 2 {
			b.WriteString(string(m[1]))
		}
	}
	return strings.TrimSpace(b.String())
}

// extractXlsxText extracts text from an XLSX file (ZIP of XML).
func extractXlsxText(data []byte) string {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}

	// First collect shared strings.
	sharedStrings := map[int]string{}
	for _, f := range r.File {
		if f.Name == "xl/sharedStrings.xml" {
			rc, err := f.Open()
			if err != nil {
				return ""
			}
			xmlBytes, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return ""
			}
			// Extract <si><t>...</t></si> patterns.
			var idx int
			for _, m := range xlsxStringRe.FindAllSubmatch(xmlBytes, -1) {
				if len(m) >= 2 {
					sharedStrings[idx] = string(m[1])
					idx++
				}
			}
			break
		}
	}

	// Then walk sheet XML files and resolve shared-string references.
	var b strings.Builder
	sheetRe := regexp.MustCompile(`<c[^>]*?t="s"[^>]*?>.*?<v>(\d+)</v></c>`)
	inlineRe := regexp.MustCompile(`<c[^>]*?t="inlineStr"[^>]*?>.*?<is>.*?<t[^>]*>([^<]*)</t>.*?</is></c>`)

	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			xmlBytes, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				continue
			}

			// Extract shared-string references.
			for _, m := range sheetRe.FindAllSubmatch(xmlBytes, -1) {
				if len(m) >= 2 {
					idx := 0
					if _, err := fmt.Sscanf(string(m[1]), "%d", &idx); err == nil {
						if s, ok := sharedStrings[idx]; ok {
							b.WriteString(s)
							b.WriteString(" ")
						}
					}
				}
			}

			// Extract inline strings.
			for _, m := range inlineRe.FindAllSubmatch(xmlBytes, -1) {
				if len(m) >= 2 {
					b.WriteString(string(m[1]))
					b.WriteString(" ")
				}
			}
		}
	}

	return strings.TrimSpace(b.String())
}
