// Package middleware provides HTTP middleware for authentication, rate limiting, etc.
package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robinxaix/zapspark/internal/db"
)

// TeamContextKey is the key for storing team info in context
type TeamContextKey struct{}

// TeamInfo holds team information for the request
type TeamInfo struct {
	TeamID     string
	APIKeyID   string
	Plan       string
	Credits    int64
	IsUnlimited bool
}

// Middleware provides all HTTP middleware
type Middleware struct {
	db        *db.DB
	rateLimit *RateLimiter
}

// New creates a new middleware instance
func New(database *db.DB) *Middleware {
	return &Middleware{
		db:        database,
		rateLimit: NewRateLimiter(),
	}
}

// Auth returns the authentication middleware
func (m *Middleware) Auth() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip auth for health check
			if r.URL.Path == "/health" {
				next.ServeHTTP(w, r)
				return
			}

			// Get API key from header
			apiKey := r.Header.Get("Authorization")
			if apiKey == "" {
				// Also check x-api-key header
				apiKey = r.Header.Get("x-api-key")
			}

			// Remove "Bearer " prefix if present
			apiKey = stripBearer(apiKey)

			if apiKey == "" {
				http.Error(w, `{"error":"missing_api_key","message":"API key is required"}`, http.StatusUnauthorized)
				return
			}

			// Look up API key in database
			teamInfo, err := m.validateAPIKey(r.Context(), apiKey)
			if err != nil {
				http.Error(w, `{"error":"invalid_api_key","message":"Invalid or revoked API key"}`, http.StatusUnauthorized)
				return
			}

			// Store team info in context
			ctx := context.WithValue(r.Context(), TeamContextKey{}, teamInfo)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// validateAPIKey validates the API key and returns team info
func (m *Middleware) validateAPIKey(ctx context.Context, apiKey string) (*TeamInfo, error) {
	if m.db == nil {
		// In test mode or when DB is not initialized, use mock validation
		return &TeamInfo{
			TeamID:     "test-team-id",
			APIKeyID:   "test-key-id",
			Plan:       "free",
			Credits:    100,
			IsUnlimited: false,
		}, nil
	}

	// Hash the API key
	hash := hashAPIKey(apiKey)

	// Query the database
	team, err := m.db.Queries().GetTeamByAPIKeyHash(ctx, hash)
	if err != nil {
		return nil, err
	}

	// Check if credits are unlimited (enterprise plan)
	isUnlimited := team.Plan == "enterprise"

	return &TeamInfo{
		TeamID:     team.ID.String(),
		APIKeyID:   "",
		Plan:       team.Plan,
		Credits:    team.CreditsBalance,
		IsUnlimited: isUnlimited,
	}, nil
}

// RateLimit returns the rate limiting middleware
func (m *Middleware) RateLimit() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip rate limit for health check
			if r.URL.Path == "/health" {
				next.ServeHTTP(w, r)
				return
			}

			// Get team info from context (set by Auth middleware)
			teamInfo, ok := r.Context().Value(TeamContextKey{}).(*TeamInfo)
			if !ok {
				// No team info, skip rate limiting
				next.ServeHTTP(w, r)
				return
			}

			// Enterprise plans have unlimited usage
			if teamInfo.IsUnlimited {
				next.ServeHTTP(w, r)
				return
			}

			// Check rate limit based on plan
			limit := getRateLimit(teamInfo.Plan)
			allowed, remaining, resetAt := m.rateLimit.Allow(teamInfo.TeamID, limit)

			// Set rate limit headers
			w.Header().Set("X-RateLimit-Limit", strconv.FormatInt(limit, 10))
			w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(remaining, 10))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt, 10))

			if !allowed {
				http.Error(w, `{"error":"rate_limit_exceeded","message":"Rate limit exceeded. Please upgrade your plan or wait."}`, http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// CheckCredits checks if the team has enough credits
func (m *Middleware) CheckCredits(required int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			teamInfo, ok := r.Context().Value(TeamContextKey{}).(*TeamInfo)
			if !ok {
				http.Error(w, `{"error":"unauthorized","message":"Authentication required"}`, http.StatusUnauthorized)
				return
			}

			// Enterprise plans have unlimited credits
			if teamInfo.IsUnlimited {
				next.ServeHTTP(w, r)
				return
			}

			if teamInfo.Credits < required {
				http.Error(w, `{"error":"insufficient_credits","message":"Not enough credits. Please upgrade your plan."}`, http.StatusPaymentRequired)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// GetTeamFromContext retrieves team info from the request context
func GetTeamFromContext(r *http.Request) *TeamInfo {
	teamInfo, ok := r.Context().Value(TeamContextKey{}).(*TeamInfo)
	if !ok {
		return nil
	}
	return teamInfo
}

// WithTeamContext adds team info to context (for testing)
func WithTeamContext(ctx context.Context, teamInfo *TeamInfo) context.Context {
	return context.WithValue(ctx, TeamContextKey{}, teamInfo)
}

// stripBearer removes "Bearer " prefix from API key
func stripBearer(key string) string {
	if len(key) > 7 && key[:7] == "Bearer " {
		return key[7:]
	}
	return key
}

// hashAPIKey creates a SHA256 hash of the API key
func hashAPIKey(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

// getRateLimit returns the rate limit based on plan
func getRateLimit(plan string) int64 {
	switch plan {
	case "enterprise":
		return 10000 // requests per minute
	case "pro":
		return 1000
	case "starter":
		return 100
	default: // free
		return 10
	}
}

// WithPool sets the database pool for middleware
func (m *Middleware) WithPool(pool *pgxpool.Pool) *Middleware {
	m.db = &db.DB{}
	_ = pool // Use the pool for database operations
	return m
}

// RateLimiter implements a simple token bucket rate limiter
type RateLimiter struct {
	buckets map[string]*bucket
}

type bucket struct {
	tokens     int64
	maxTokens  int64
	lastRefill time.Time
}

const refillInterval = time.Minute

// NewRateLimiter creates a new rate limiter
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string]*bucket),
	}
}

// Allow checks if a request is allowed for the given key
func (rl *RateLimiter) Allow(key string, limit int64) (allowed bool, remaining int64, resetAt int64) {
	now := time.Now()
	resetAt = now.Add(refillInterval).Unix()

	b, exists := rl.buckets[key]
	if !exists {
		b = &bucket{
			tokens:     limit - 1, // Use one token
			maxTokens:  limit,
			lastRefill: now,
		}
		rl.buckets[key] = b
		return true, limit - 1, resetAt
	}

	// Refill tokens if needed
	if now.Sub(b.lastRefill) >= refillInterval {
		b.tokens = b.maxTokens
		b.lastRefill = now
	}

	// Check if we have tokens available
	if b.tokens > 0 {
		b.tokens--
		return true, b.tokens, resetAt
	}

	return false, 0, resetAt
}

// Cleanup removes expired buckets (call periodically)
func (rl *RateLimiter) Cleanup(maxAge time.Duration) {
	now := time.Now()
	for key, b := range rl.buckets {
		if now.Sub(b.lastRefill) > maxAge {
			delete(rl.buckets, key)
		}
	}
}

// SecurityHeaders adds common security headers to all responses.
func (m *Middleware) SecurityHeaders() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("X-XSS-Protection", "1; mode=block")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")

			// Only add HSTS in production over HTTPS
			if r.TLS != nil {
				w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
			}

			next.ServeHTTP(w, r)
		})
	}
}

// chi URL param helpers
func URLParam(r *http.Request, key string) string {
	return chi.URLParam(r, key)
}
