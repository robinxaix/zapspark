package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/robinxaix/zapspark/internal/admin"
	"github.com/robinxaix/zapspark/internal/apikey"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/middleware"
	"github.com/robinxaix/zapspark/internal/quota"
	"github.com/robinxaix/zapspark/internal/queue"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// NewRouter creates HTTP router with all dependencies wired
func NewRouter(reg *engine.Registry, database *db.DB, q *queue.Queue, qm *quota.Manager, svc *ScrapeService, keyMgr *apikey.Manager) http.Handler {
	r := chi.NewRouter()

	// Create auth middleware (needed early for security headers)
	authMw := middleware.New(database)

	// Global middleware
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(chimw.Compress(5)) // gzip response compression
	r.Use(authMw.SecurityHeaders())

	// Create handlers instance
	var jobsRepo *db.JobsRepository
	if database != nil {
		jobsRepo = db.NewJobsRepository(database)
	}

	// Auto-create service layer if not provided (compat with tests)
	if svc == nil {
		svc = NewScrapeService(reg, q, jobsRepo)
	}

	h := NewHandlers(reg, database, jobsRepo, q, qm, svc)

	// Health check (no auth required)
	r.Get("/health", healthHandler)

	// Versioned API
	r.Route("/v0", func(r chi.Router) {
		r.Use(authMw.Auth())
		r.Use(authMw.RateLimit())
		r.Post("/scrape", h.ScrapeHandler)
		r.Post("/map", h.MapHandler)
	})

	r.Route("/v1", func(r chi.Router) {
		r.Use(authMw.Auth())
		r.Use(authMw.RateLimit())
		r.Post("/scrape", h.ScrapeHandler)
		r.Post("/extract", h.ExtractHandler)
	})

	r.Route("/v2", func(r chi.Router) {
		r.Use(authMw.Auth())
		r.Use(authMw.RateLimit())
		r.Post("/scrape", h.ScrapeHandler)
		r.Post("/crawl", h.CrawlHandler)
		r.Post("/map", h.MapHandler)
		r.Post("/extract", h.ExtractHandler)
		r.Post("/search", h.SearchHandler)
		r.Post("/batch/scrape", h.BatchScrapeHandler)
		r.Get("/batch/{batchId}", h.BatchStatusHandler)
		r.Get("/batch/{batchId}/errors", h.BatchErrorsHandler)
		r.Delete("/batch/{batchId}", h.BatchCancelHandler)

		// Async jobs
		r.Get("/scrape/{jobId}", h.ScrapeStatusHandler)
		r.Get("/crawl/{jobId}", h.CrawlStatusHandler)
		r.Get("/crawl/{jobId}/errors", h.CrawlErrorsHandler)
		r.Get("/crawl/active", h.CrawlActiveHandler)
		r.Delete("/crawl/{jobId}", h.CrawlCancelHandler)

		// Interact (browser session)
		r.Post("/scrape/{jobId}/interact", h.InteractHandler)
		r.Delete("/scrape/{jobId}/interact", h.StopInteractHandler)

		// Browser sessions
		r.Get("/browser", h.BrowserListHandler)

		// Activity log
		r.Get("/activity", h.ActivityHandler)

		// Parse (document upload)
		r.Post("/parse", h.ParseHandler)

		// Team
		r.Get("/team/queue-status", h.QueueStatusHandler)
		r.Get("/team/credit-usage", h.CreditUsageHandler)
		r.Get("/team/db-stats", h.DbStatsHandler)
	})

	// --- Admin Routes (require admin API key) ---
	if database != nil && keyMgr != nil {
		adminSvc := admin.New(database, keyMgr)
		adminMw := admin.NewAdminMiddleware(database)
		r.Route("/v2", func(r chi.Router) {
			r.Use(adminMw.RequireAdmin)
			adminSvc.RegisterRoutes(r)
		})
	}

	return r
}

// healthHandler health check
func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","service":"zapfetch"}`))
}
