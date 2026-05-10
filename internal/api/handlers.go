package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/go-chi/chi/v5"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/middleware"
	"github.com/robinxaix/zapspark/internal/quota"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// Handlers bundles dependencies for all V2 API handlers.
// All business logic is delegated to Svc (ScrapeService).
type Handlers struct {
	Svc      *ScrapeService
	Registry *engine.Registry
	DB       *db.DB
	JobsRepo *db.JobsRepository
	Queue    *queue.Queue
	Quota    *quota.Manager
}

// NewHandlers creates a Handlers instance.
func NewHandlers(reg *engine.Registry, database *db.DB, jobsRepo *db.JobsRepository, q *queue.Queue, qm *quota.Manager, svc *ScrapeService) *Handlers {
	return &Handlers{
		Svc:      svc,
		Registry: reg,
		DB:       database,
		JobsRepo: jobsRepo,
		Queue:    q,
		Quota:    qm,
	}
}

// ErrInfo is used for error responses.
type ErrInfo struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	sonic.ConfigDefault.NewEncoder(w).Encode(map[string]interface{}{
		"success": false,
		"error":   ErrInfo{Code: code, Message: msg},
	})
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	sonic.ConfigDefault.NewEncoder(w).Encode(v)
}

func getTeam(r *http.Request) *middleware.TeamInfo {
	return middleware.GetTeamFromContext(r)
}

// ============================================================================
// 1. MapHandler — Sitemap XML parsing (delegates to Svc.MapSite)
// ============================================================================

type mapReq struct {
	URL                   string `json:"url"`
	Search                string `json:"search,omitempty"`
	SitemapMode           string `json:"sitemap,omitempty"`
	IncludeSubdomains     bool   `json:"includeSubdomains,omitempty"`
	IgnoreQueryParameters bool   `json:"ignoreQueryParameters,omitempty"`
	IgnoreCache           bool   `json:"ignoreCache,omitempty"`
	Limit                 int    `json:"limit,omitempty"`
	Timeout               int    `json:"timeout,omitempty"`
}

type mapEntry struct {
	Loc         string  `json:"loc"`
	LastMod     string  `json:"lastmod,omitempty"`
	ChangeFreq  string  `json:"changefreq,omitempty"`
	Priority    float64 `json:"priority,omitempty"`
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
}

func (h *Handlers) MapHandler(w http.ResponseWriter, r *http.Request) {
	var req mapReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if req.URL == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_URL", "url is required")
		return
	}

	limit := int32(req.Limit)
	if limit <= 0 {
		limit = 5000
	}

	entries, err := h.Svc.MapSite(r.Context(), req.URL, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "SCRAPE_FAILED", err.Error())
		return
	}

	// Convert to Firecrawl v2 Map response: {url, title, description}
	links := make([]map[string]string, 0, len(entries))
	for _, e := range entries {
		links = append(links, map[string]string{
			"url":         e.Loc,
			"title":       e.Title,
			"description": e.Description,
		})
	}

	// Record quota usage
	if h.Quota != nil {
		if t := getTeam(r); t != nil {
			h.Quota.RecordUsage(r.Context(), t.TeamID, quota.OpScrape, len(links))
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"links":   links,
		"total":   len(links),
	})
}

// ============================================================================
// 2. ExtractHandler — Structured data extraction (delegates to Svc.ExtractData)
// ============================================================================

type extractReq struct {
	URL     string            `json:"url"`
	Schema  map[string]string `json:"schema,omitempty"`
	Type    string            `json:"type,omitempty"`
	Timeout int               `json:"timeout,omitempty"`
	WaitFor string            `json:"waitFor,omitempty"`
}

func (h *Handlers) ExtractHandler(w http.ResponseWriter, r *http.Request) {
	var req extractReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if req.URL == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_URL", "url is required")
		return
	}

	payload, err := h.Svc.ExtractData(r.Context(), req.URL)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "SCRAPE_FAILED", err.Error())
		return
	}

	// Optional selector-based extraction (on top of the base payload)
	selectors := make(map[string]interface{})
	if len(req.Schema) > 0 {
		selectors = extractBySelectors(payload.Fields, req.Schema)
	}
	for k, v := range selectors {
		payload.Fields[k] = v
	}
	payload.Count = len(payload.Fields) + len(payload.JSONLD)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"url":    req.URL,
			"fields": payload.Fields,
			"jsonld": payload.JSONLD,
			"count":  payload.Count,
			"engine": payload.Engine,
		},
	})
}

// ============================================================================
// 3. SearchHandler — Internal search (delegates to Svc.SearchJobs)
// ============================================================================

type searchReq struct {
	Query            string          `json:"query"`
	URL             string          `json:"url,omitempty"`
	Limit           int             `json:"limit,omitempty"`
	Offset          int             `json:"offset,omitempty"`
	// Firecrawl v2 search fields
	Sources         []string        `json:"sources,omitempty"`      // web, news, images, videos
	Categories     []string        `json:"categories,omitempty"`  // news, blog, product
	IncludeDomains []string        `json:"includeDomains,omitempty"`
	ExcludeDomains []string        `json:"excludeDomains,omitempty"`
	Tbs            string          `json:"tbs,omitempty"`        // time-based search (e.g., "d1" for past day)
	Location      string          `json:"location,omitempty"`     // geographic location
	ScrapeOptions  json.RawMessage `json:"scrapeOptions,omitempty"` // scrape each result
}

type searchResult struct {
	Title   string            `json:"title"`
	URL     string            `json:"url"`
	Snippet string            `json:"snippet"`
	Score   float64           `json:"score"`
	Meta    map[string]string `json:"meta,omitempty"`
}

func (h *Handlers) SearchHandler(w http.ResponseWriter, r *http.Request) {
	var req searchReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if req.Query == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_QUERY", "query is required")
		return
	}

	teamID := ""
	if t := getTeam(r); t != nil {
		teamID = t.TeamID
	}

	results, err := h.Svc.SearchJobs(r.Context(), SearchParams{
		Query:          req.Query,
		TeamID:         teamID,
		Limit:          int32(req.Limit),
		IncludeDomains: req.IncludeDomains,
		ExcludeDomains: req.ExcludeDomains,
		Sources:        req.Sources,
		Tbs:            req.Tbs,
		Location:       req.Location,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "SEARCH_FAILED", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"query":   req.Query,
			"results": results,
			"total":   len(results),
		},
	})
}

// ============================================================================
// 4. BatchScrapeHandler — sync & async batch scrape
//    (delegates to Svc.BatchScrapeSync / Svc.BatchScrapeAsync)
// ============================================================================

type batchReq struct {
	URLs            []string          `json:"urls"`
	Headers         map[string]string `json:"headers,omitempty"`
	Timeout         int               `json:"timeout,omitempty"`
	IncludeHTML     bool              `json:"includeHtml,omitempty"`
	IncludeMarkdown bool              `json:"includeMarkdown,omitempty"`
	Async           bool              `json:"async,omitempty"`
}

type batchResult struct {
	URL     string               `json:"url"`
	Success bool                 `json:"success"`
	Data    *engine.ScrapeResult `json:"data,omitempty"`
	Error   string               `json:"error,omitempty"`
	Engine  string               `json:"engine,omitempty"`
	JobID   string               `json:"jobId,omitempty"`
}

func (h *Handlers) BatchScrapeHandler(w http.ResponseWriter, r *http.Request) {
	var req batchReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if len(req.URLs) == 0 {
		writeErr(w, http.StatusBadRequest, "MISSING_URLS", "urls array cannot be empty")
		return
	}

	team := getTeam(r)

	// Plan limits
	if h.Quota != nil && team != nil {
		plan := quota.Plan(team.Plan)
		limits := quota.GetPlanLimits(plan)
		if len(req.URLs) > limits.MaxURLsPerBatch {
			writeErr(w, http.StatusBadRequest, "BATCH_TOO_LARGE",
				fmt.Sprintf("batch size %d exceeds plan limit %d", len(req.URLs), limits.MaxURLsPerBatch))
			return
		}
	}

	if req.Async {
		teamID := ""
		if team != nil {
			teamID = team.TeamID
		}
		batchID, err := h.Svc.BatchScrapeAsync(r.Context(), req.URLs, teamID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "BATCH_ENQUEUE_FAILED", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": true,
			"data": map[string]interface{}{
				"results":   []batchResult{},
				"succeeded": len(req.URLs),
				"failed":    0,
				"total":     len(req.URLs),
				"batchId":   batchID,
			},
		})
		return
	}

	// Sync mode
	results, succeeded, failed := h.Svc.BatchScrapeSync(r.Context(), req.URLs, req.Headers, req.Timeout, 5)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"results":   results,
			"succeeded": succeeded,
			"failed":    failed,
			"total":     len(req.URLs),
		},
	})
}

// ============================================================================
// 5. CrawlHandler — Create crawl job (delegates to Svc.Crawl)
// ============================================================================

type webhookReq struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Events  []string          `json:"events,omitempty"`
}

type crawlReq struct {
	URLs             []string          `json:"urls"`
	MaxDiscoveryDepth int              `json:"maxDiscoveryDepth,omitempty"`
	MaxPages         int               `json:"limit,omitempty"` // Firecrawl uses "limit"
	AllowedDomains   []string          `json:"allowedDomains,omitempty"`  // legacy compat
	BlockedDomains   []string          `json:"blockedDomains,omitempty"`   // legacy compat
	IncludePaths     []string          `json:"includePaths,omitempty"`     // Firecrawl
	ExcludePaths     []string          `json:"excludePaths,omitempty"`
	AllowSubdomains  bool              `json:"allowSubdomains,omitempty"`
	AllowExternalLinks bool            `json:"allowExternalLinks,omitempty"`
	CrawlEntireDomain bool             `json:"crawlEntireDomain,omitempty"`
	IgnoreQueryParameters bool         `json:"ignoreQueryParameters,omitempty"`
	RegexOnFullUrl   bool              `json:"regexOnFullUrl,omitempty"`
	Sitemap          string            `json:"sitemap,omitempty"`
	Delay            float64           `json:"delay,omitempty"`
	MaxConcurrency   int               `json:"maxConcurrency,omitempty"`
	IgnoreRobotsTxt  bool              `json:"ignoreRobotsTxt,omitempty"`
	RobotsUserAgent  string            `json:"robotsUserAgent,omitempty"`
	Headers          map[string]string `json:"headers,omitempty"`
	Timeout          int               `json:"timeout,omitempty"`
	WaitFor          int               `json:"waitFor,omitempty"`
	ScrapeOptions    json.RawMessage   `json:"scrapeOptions,omitempty"`
	Webhook          *webhookReq       `json:"webhook,omitempty"`
	Prompt           string            `json:"prompt,omitempty"`
	IdempotencyKey   string            `json:"idempotencyKey,omitempty"`
	FollowExternal   bool              `json:"-"` // legacy compat
	RespectRobotsTxt bool              `json:"-"` // legacy compat
	// Deprecated
	MaxDepth         int               `json:"maxDepth,omitempty"`
}

func (h *Handlers) CrawlHandler(w http.ResponseWriter, r *http.Request) {
	var req crawlReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if len(req.URLs) == 0 {
		writeErr(w, http.StatusBadRequest, "MISSING_URLS", "urls is required")
		return
	}

	team := getTeam(r)

	// Plan feature check
	if team != nil {
		plan := quota.Plan(team.Plan)
		if !quota.HasFeature(plan, "crawl") {
			writeErr(w, http.StatusForbidden, "FEATURE_NOT_ALLOWED", "crawl is not available on your plan")
			return
		}
		limits := quota.GetPlanLimits(plan)
		maxDepth := req.MaxDiscoveryDepth
		if maxDepth <= 0 {
			maxDepth = req.MaxDepth // fallback deprecated
		}
		if maxDepth <= 0 {
			maxDepth = 2
		}
		if maxDepth > limits.MaxDepth {
			writeErr(w, http.StatusBadRequest, "DEPTH_EXCEEDED",
				fmt.Sprintf("maxDiscoveryDepth %d exceeds plan limit %d", maxDepth, limits.MaxDepth))
			return
		}
	}

	teamID := ""
	if team != nil {
		teamID = team.TeamID
	}

	// Resolve include/exclude paths: prefer Firecrawl fields, fall back to legacy domain fields
	includePaths := req.IncludePaths
	if len(includePaths) == 0 {
		includePaths = req.AllowedDomains
	}
	excludePaths := req.ExcludePaths
	if len(excludePaths) == 0 {
		excludePaths = req.BlockedDomains
	}

	// WaitFor string from millisecond int
	var waitFor string
	if req.WaitFor > 0 {
		waitFor = fmt.Sprintf("@wait:%dms", req.WaitFor)
	}

	// Webhook config
	var webhookCfg *WebhookConfig
	if req.Webhook != nil {
		webhookCfg = &WebhookConfig{
			URL:     req.Webhook.URL,
			Headers: req.Webhook.Headers,
			Events:  req.Webhook.Events,
		}
	}

	opts := CrawlOptions{
		MaxDiscoveryDepth: int32(req.MaxDiscoveryDepth),
		MaxPages:          int32(req.MaxPages),
		IncludePaths:      includePaths,
		ExcludePaths:      excludePaths,
		AllowSubdomains:   req.AllowSubdomains || req.FollowExternal,
		AllowExternalLinks: req.AllowExternalLinks,
		CrawlEntireDomain: req.CrawlEntireDomain,
		IgnoreQueryParams: req.IgnoreQueryParameters,
		RegexOnFullURL:    req.RegexOnFullUrl,
		Sitemap:           req.Sitemap,
		Delay:             req.Delay,
		MaxConcurrency:    int32(req.MaxConcurrency),
		IgnoreRobotsTxt:   req.IgnoreRobotsTxt,
		RobotsUserAgent:   req.RobotsUserAgent,
		Headers:           req.Headers,
		TimeoutMs:         int32(req.Timeout),
		WaitFor:           waitFor,
		ScrapeOptions:     req.ScrapeOptions,
		Webhook:           webhookCfg,
		Prompt:            req.Prompt,
		IdempotencyKey:    req.IdempotencyKey,
		// Deprecated compat
		MaxDepth:        int32(req.MaxDepth),
		IncludePatterns: includePaths,
		ExcludePatterns: excludePaths,
	}

	jobID, err := h.Svc.Crawl(r.Context(), req.URLs[0], opts, teamID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "CRAWL_FAILED", err.Error())
		return
	}

	maxPages := req.MaxPages
	if maxPages <= 0 {
		maxPages = 10000
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"jobId":              jobID,
			"status":             "pending",
			"maxDiscoveryDepth":  req.MaxDiscoveryDepth,
			"limit":              maxPages,
			"includePaths":       includePaths,
			"excludePaths":       excludePaths,
			"createdAt":          time.Now().UTC().Format(time.RFC3339),
		},
	})
}

// ============================================================================
// 6. ScrapeStatusHandler — Query scrape job status (delegates to Svc.GetScrapeJob)
// ============================================================================

func (h *Handlers) ScrapeStatusHandler(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_JOB_ID", "jobId is required")
		return
	}

	job, err := h.Svc.GetScrapeJob(r.Context(), jobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found: "+jobID)
		return
	}

	var result map[string]interface{}
	if len(job.Result) > 0 {
		_ = sonic.Unmarshal(job.Result, &result)
	}
	errStr := ""
	if job.Error.Valid {
		errStr = job.Error.String
	}
	completedAt := ""
	if job.CompletedAt.Valid {
		completedAt = job.CompletedAt.Time.Format(time.RFC3339)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"jobId":       jobID,
			"type":        job.Type,
			"status":      job.Status,
			"url":         job.Url.String,
			"result":      result,
			"error":       errStr,
			"attempts":    job.Attempts,
			"createdAt":   job.CreatedAt.Time.Format(time.RFC3339),
			"updatedAt":   job.UpdatedAt.Time.Format(time.RFC3339),
			"completedAt": completedAt,
		},
	})
}

// ============================================================================
// 7. CrawlStatusHandler — Query crawl job status (delegates to Svc.GetScrapeJob)
// ============================================================================

func (h *Handlers) CrawlStatusHandler(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_JOB_ID", "jobId is required")
		return
	}

	job, err := h.Svc.GetScrapeJob(r.Context(), jobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found: "+jobID)
		return
	}

	var result map[string]interface{}
	if len(job.Result) > 0 {
		_ = sonic.Unmarshal(job.Result, &result)
	}
	errStr := ""
	if job.Error.Valid {
		errStr = job.Error.String
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"jobId":     jobID,
			"type":      job.Type,
			"status":    job.Status,
			"url":       job.Url.String,
			"result":    result,
			"error":     errStr,
			"attempts":  job.Attempts,
			"createdAt": job.CreatedAt.Time.Format(time.RFC3339),
			"updatedAt": job.UpdatedAt.Time.Format(time.RFC3339),
		},
	})
}

// ============================================================================
// 8. CrawlCancelHandler — Cancel a crawl job (delegates to Svc.UpdateJobStatus)
// ============================================================================

func (h *Handlers) CrawlCancelHandler(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_JOB_ID", "jobId is required")
		return
	}

	job, err := h.Svc.GetScrapeJob(r.Context(), jobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found: "+jobID)
		return
	}

	switch job.Status {
	case "completed", "failed", "cancelled":
		writeErr(w, http.StatusConflict, "CANNOT_CANCEL",
			"job is already in terminal state: "+job.Status)
		return
	}

	_, err = h.Svc.UpdateJobStatus(r.Context(), jobID, "cancelled")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "CANCEL_FAILED", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    map[string]string{"jobId": jobID, "status": "cancelled"},
	})
}

// ============================================================================
// 9. QueueStatusHandler — Team queue stats (delegates to Svc.CountJobsByTeam)
// ============================================================================

func (h *Handlers) QueueStatusHandler(w http.ResponseWriter, r *http.Request) {
	team := getTeam(r)
	if team == nil {
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "team not found in context")
		return
	}

	pending, active := int64(0), int64(0)
	if h.Queue != nil {
		stats, err := h.Queue.GetStats(r.Context())
		if err == nil {
			pending = stats.Pending
			active = stats.Active
		}
	}

	breakdown, err := h.Svc.CountJobsByTeam(r.Context(), team.TeamID)
	if err != nil {
		breakdown = make(map[string]int64)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"teamId":       team.TeamID,
			"pending":      pending,
			"active":       active,
			"total":        pending + active,
			"jobBreakdown": breakdown,
		},
	})
}

// ============================================================================
// 10. CreditUsageHandler — Team credit usage
// ============================================================================

func (h *Handlers) CreditUsageHandler(w http.ResponseWriter, r *http.Request) {
	team := getTeam(r)
	if team == nil {
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "team not found in context")
		return
	}

	if h.Quota != nil {
		stats, err := h.Quota.GetUsage(r.Context(), team.TeamID)
		if err == nil {
			pct := float64(0)
			if stats.CreditsLimit > 0 {
				pct = float64(stats.CreditsUsed) / float64(stats.CreditsLimit) * 100
			}
			if stats.CreditsLimit == -1 {
				pct = 0
			}

			writeJSON(w, http.StatusOK, map[string]interface{}{
				"success": true,
				"data": map[string]interface{}{
					"teamId":           stats.TeamID,
					"plan":             stats.Plan,
					"creditsUsed":      stats.CreditsUsed,
					"creditsLimit":     stats.CreditsLimit,
					"creditsRemaining": stats.CreditsRemaining,
					"usagePercent":     pct,
					"scrapeCount":      stats.ScrapeCount,
					"crawlCount":       stats.CrawlCount,
					"searchCount":      stats.SearchCount,
					"period":           time.Now().Format("2006-01"),
				},
			})
			return
		}
	}

	// Fallback
	limits := quota.GetPlanLimits(quota.Plan(team.Plan))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"teamId":           team.TeamID,
			"plan":             team.Plan,
			"creditsUsed":      0,
			"creditsLimit":     limits.Credits,
			"creditsRemaining": team.Credits,
			"usagePercent":     0,
			"period":           time.Now().Format("2006-01"),
		},
	})
}


// ============================================================================
// 11. InteractHandler — Execute code/prompt in browser session (Firecrawl aligned)
// ============================================================================

func (h *Handlers) InteractHandler(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_JOB_ID", "jobId is required")
		return
	}

	var req InteractRequest
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	resp, err := h.Svc.ExecuteInteract(r.Context(), jobID, req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INTERACT_FAILED", err.Error())
		return
	}

	if !resp.Success {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false,
			"error":   resp.Error,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":               resp.Success,
		"liveViewUrl":           resp.LiveViewUrl,
		"interactiveLiveViewUrl": resp.InteractiveLiveViewUrl,
		"output":                resp.Output,
		"stdout":                resp.Stdout,
		"result":                resp.Result,
		"stderr":                resp.Stderr,
		"exitCode":              resp.ExitCode,
		"killed":                resp.Killed,
	})
}

// ============================================================================
// 12. StopInteractHandler — Destroy browser session (Firecrawl aligned)
// ============================================================================

func (h *Handlers) StopInteractHandler(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_JOB_ID", "jobId is required")
		return
	}

	resp, err := h.Svc.StopInteractSession(jobID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "STOP_INTERACT_FAILED", err.Error())
		return
	}

	if !resp.Success {
		writeJSON(w, http.StatusNotFound, map[string]interface{}{
			"success": false,
			"error":   resp.Error,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":           resp.Success,
		"sessionDurationMs": resp.SessionDurationMs,
		"creditsBilled":     resp.CreditsBilled,
	})
}

// ============================================================================
// 13. BrowserListHandler — List browser sessions (Firecrawl aligned)
// ============================================================================

func (h *Handlers) BrowserListHandler(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && status != "active" && status != "destroyed" {
		writeErr(w, http.StatusBadRequest, "INVALID_STATUS", "status must be 'active' or 'destroyed'")
		return
	}

	resp := h.Svc.ListBrowserSessions(status)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":  resp.Success,
		"sessions": resp.Sessions,
	})
}

// ============================================================================
// Shared helpers — used by both Handlers and ScrapeService
// ============================================================================

func parseSitemapXML(xml string) []mapEntry {
	var entries []mapEntry
	lines := strings.Split(xml, "\n")
	for _, line := range lines {
		loc := extractTag(line, "loc")
		if loc == "" {
			continue
		}
		entry := mapEntry{Loc: loc}
		if lm := extractTag(line, "lastmod"); lm != "" {
			entry.LastMod = lm
		}
		if cf := extractTag(line, "changefreq"); cf != "" {
			entry.ChangeFreq = cf
		}
		if p := extractTag(line, "priority"); p != "" {
			if f, err := strconv.ParseFloat(p, 64); err == nil {
				entry.Priority = f
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func extractTag(line, tag string) string {
	start := strings.Index(line, "<"+tag+">")
	if start == -1 {
		start = strings.Index(line, "<"+tag+" ")
	}
	if start == -1 {
		return ""
	}
	if tagEnd := strings.Index(line[start:], ">"); tagEnd != -1 {
		start = start + tagEnd + 1
	} else {
		start += len(tag) + 2
	}
	end := strings.Index(line[start:], "</"+tag+">")
	if end == -1 {
		return ""
	}
	return strings.TrimSpace(line[start : start+end])
}

func extractJSONLD(html string) []map[string]interface{} {
	var results []map[string]interface{}
	search := html
	for {
		idx := strings.Index(search, `application/ld+json"`)
		if idx == -1 {
			idx = strings.Index(search, "application/ld+json'")
			if idx == -1 {
				break
			}
		}
		search = search[idx:]
		gt := strings.Index(search, ">")
		if gt == -1 {
			break
		}
		contentStart := gt + 1
		scriptEnd := strings.Index(search[contentStart:], "</script>")
		if scriptEnd == -1 {
			break
		}
		raw := strings.TrimSpace(search[contentStart : contentStart+scriptEnd])
		var data map[string]interface{}
		if sonic.Unmarshal([]byte(raw), &data) == nil {
			results = append(results, data)
		}
		search = search[contentStart+scriptEnd:]
	}
	return results
}

func extractMicrodata(html string) map[string]interface{} {
	result := make(map[string]interface{})
	search := html
	for {
		idx := strings.Index(search, `itemprop="`)
		if idx == -1 && strings.Index(search, "itemprop='") == -1 {
			break
		}
		start := idx
		if start == -1 {
			start = strings.Index(search, "itemprop='")
		}
		search = search[start:]
		qStart := strings.Index(search, `"`)
		if qStart != -1 && search[:qStart] == "itemprop=" {
			qEnd := strings.Index(search[qStart+1:], `"`)
			if qEnd != -1 {
				prop := search[qStart+1 : qStart+1+qEnd]
				val := ""
				if ci := strings.Index(search, `content="`); ci != -1 && ci < qStart+200 {
					cv := search[ci+9:]
					if ce := strings.Index(cv, `"`); ce != -1 {
						val = cv[:ce]
					}
				} else if gt := strings.Index(search[qStart:], ">"); gt != -1 {
					body := search[qStart+gt+1:]
					if lt := strings.Index(body, "<"); lt != -1 {
						val = strings.TrimSpace(body[:lt])
					}
				}
				if val != "" {
					result[prop] = val
				}
			}
		}
		search = search[1:]
	}
	return result
}

// extractBySelectors applies CSS selectors to HTML (placeholder for goquery).
func extractBySelectors(fields map[string]interface{}, schema map[string]string) map[string]interface{} {
	result := make(map[string]interface{})
	for field, sel := range schema {
		result[field] = fmt.Sprintf("(selector: %q — use goquery for full HTML parsing)", sel)
	}
	return result
}

// deriveTitle extracts a human-readable title from a URL path.
// Example: "https://example.com/blog/my-great-post" → "My Great Post"
func deriveTitle(rawURL string) string {
	s := rawURL
	// Strip protocol
	if idx := strings.Index(s, "://"); idx != -1 {
		s = s[idx+3:]
	}
	// Strip hostname, keep path
	if idx := strings.Index(s, "/"); idx != -1 {
		s = s[idx:]
	} else {
		return ""
	}
	s = strings.Trim(s, "/")
	if s == "" {
		return ""
	}
	// Get last path segment
	if idx := strings.LastIndex(s, "/"); idx != -1 {
		s = s[idx+1:]
	}
	// Strip file extension
	if idx := strings.LastIndex(s, "."); idx != -1 {
		s = s[:idx]
	}
	// Replace separators
	s = strings.ReplaceAll(s, "-", " ")
	s = strings.ReplaceAll(s, "_", " ")
	// Title case each word
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// BatchStatusHandler returns the status of a batch scrape job (GET /v2/batch/{batchId}).
func (h *Handlers) BatchStatusHandler(w http.ResponseWriter, r *http.Request) {
	batchID := chi.URLParam(r, "batchId")
	if batchID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "batchId is required",
		})
		return
	}

	status, err := h.Svc.BatchStatus(r.Context(), batchID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]interface{}{
			"success": false, "error": err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    status,
	})
}

// BatchErrorsHandler returns errors for a batch scrape job (GET /v2/batch/{batchId}/errors).
func (h *Handlers) BatchErrorsHandler(w http.ResponseWriter, r *http.Request) {
	batchID := chi.URLParam(r, "batchId")
	if batchID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "batchId is required",
		})
		return
	}

	status, err := h.Svc.BatchStatus(r.Context(), batchID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]interface{}{
			"success": false, "error": err.Error(),
		})
		return
	}

	// Filter children with errors only
	var errors []batchChildStatus
	for _, c := range status.Children {
		if c.Error != "" || c.Status == "failed" {
			errors = append(errors, c)
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"errors":  errors,
		"total":   len(errors),
	})
}

// BatchCancelHandler cancels a batch scrape job (DELETE /v2/batch/{batchId}).
func (h *Handlers) BatchCancelHandler(w http.ResponseWriter, r *http.Request) {
	batchID := chi.URLParam(r, "batchId")
	if batchID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "batchId is required",
		})
		return
	}

	result, err := h.Svc.CancelBatch(r.Context(), batchID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]interface{}{
			"success": false, "error": err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": result.Success,
		"data":    result,
	})
}

// CrawlErrorsHandler returns crawl error details (GET /v2/crawl/{jobId}/errors).
func (h *Handlers) CrawlErrorsHandler(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if jobID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "jobId is required",
		})
		return
	}

	errors, err := h.Svc.CrawlErrors(r.Context(), jobID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false, "error": err.Error(),
		})
		return
	}

	if errors == nil {
		errors = []crawlErrorEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"errors":  errors,
		"total":   len(errors),
	})
}

// ==========================================================================
// 18. CrawlActiveHandler — list active crawl jobs (Firecrawl v2)
// ==========================================================================

func (h *Handlers) CrawlActiveHandler(w http.ResponseWriter, r *http.Request) {
	active, err := h.Svc.CrawlActive(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false, "error": err.Error(),
		})
		return
	}

	if active == nil {
		active = []crawlActiveEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":  true,
		"sessions": active,
		"total":    len(active),
	})
}

// ==========================================================================
// 19. ActivityHandler — recent API activity log (Firecrawl v2)
// ==========================================================================

func (h *Handlers) ActivityHandler(w http.ResponseWriter, r *http.Request) {
	teamID := ""
	if t := getTeam(r); t != nil {
		teamID = t.TeamID
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	entries, err := h.Svc.Activity(r.Context(), teamID, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ACTIVITY_FAILED", err.Error())
		return
	}

	if entries == nil {
		entries = []activityEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"activities": entries,
		"total":      len(entries),
	})
}

// ==========================================================================
// 19. ParseHandler — upload & parse documents (Firecrawl v2)
// POST /v2/parse (multipart/form-data)
// ==========================================================================

func (h *Handlers) ParseHandler(w http.ResponseWriter, r *http.Request) {
	// Limit upload size to 50 MB.
	r.Body = http.MaxBytesReader(w, r.Body, 50<<20)

	if err := r.ParseMultipartForm(50 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "PARSE_FAILED", "failed to parse multipart form: "+err.Error())
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "PARSE_FAILED", "missing file field: "+err.Error())
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "PARSE_FAILED", "failed to read file: "+err.Error())
		return
	}

	// Parse options from the "options" form field (JSON).
	var opts parseOptions
	if rawOpts := r.FormValue("options"); rawOpts != "" {
		if err := sonic.Unmarshal([]byte(rawOpts), &opts); err != nil {
			writeErr(w, http.StatusBadRequest, "PARSE_FAILED", "invalid options JSON: "+err.Error())
			return
		}
	}

	result, err := h.Svc.Parse(r.Context(), header.Filename, data, opts)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "PARSE_FAILED", err.Error())
		return
	}

	// Build credit usage info.
	resp := map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"markdown": result.Markdown,
			"rawHtml":  result.RawHTML,
			"text":     result.Text,
			"metadata": map[string]interface{}{
				"title":       result.Metadata.Title,
				"description": result.Metadata.Description,
				"language":    result.Metadata.Language,
				"sourceURL":   result.Metadata.SourceURL,
				"pageCount":   result.Metadata.PageCount,
				"fileType":    result.Metadata.FileType,
				"fileSize":    result.Metadata.FileSize,
			},
			"cost": map[string]interface{}{
				"credits": 1,
			},
		},
	}

	writeJSON(w, http.StatusOK, resp)
}

// DbStatsHandler returns runtime database pool statistics.
func (h *Handlers) DbStatsHandler(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		http.Error(w, `{"error":"database_not_initialized"}`, http.StatusServiceUnavailable)
		return
	}
	stats := h.DB.PoolStats()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status": "ok",
		"pool":   stats,
	})
}
