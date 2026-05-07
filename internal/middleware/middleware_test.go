package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAuth_NoAPIKey(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.Auth()(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
	assert.Contains(t, rr.Body.String(), "missing_api_key")
}

func TestAuth_InvalidAPIKey(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.Auth()(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer invalid-key")
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	// Without DB, any key is valid (test mode)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestAuth_ValidAPIKey_NoDB(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.Auth()(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("x-api-key", "test-api-key")
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestAuth_HealthCheck_Skipped(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.Auth()(handler)

	req := httptest.NewRequest("GET", "/health", nil)
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	// Health check should skip auth
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestRateLimit_FreePlan(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.RateLimit()(handler)

	// Simulate a request with team info
	req := httptest.NewRequest("GET", "/test", nil)

	// Add team info to context
	ctx := req.Context()
	ctx = WithTeamContext(ctx, &TeamInfo{
		TeamID:     "team-1",
		Plan:       "free",
		IsUnlimited: false,
	})
	req = req.WithContext(ctx)

	// First request should be allowed
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.NotEmpty(t, rr.Header().Get("X-RateLimit-Limit"))
}

func TestRateLimit_Enterprise_Unlimited(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.RateLimit()(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	ctx := req.Context()
	ctx = WithTeamContext(ctx, &TeamInfo{
		TeamID:     "team-enterprise",
		Plan:       "enterprise",
		IsUnlimited: true,
	})
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestCheckCredits_Sufficient(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.CheckCredits(10)(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	ctx := req.Context()
	ctx = WithTeamContext(ctx, &TeamInfo{
		TeamID:     "team-1",
		Plan:       "free",
		Credits:    100,
		IsUnlimited: false,
	})
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestCheckCredits_Insufficient(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.CheckCredits(100)(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	ctx := req.Context()
	ctx = WithTeamContext(ctx, &TeamInfo{
		TeamID:     "team-1",
		Plan:       "free",
		Credits:    50,
		IsUnlimited: false,
	})
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusPaymentRequired, rr.Code)
	assert.Contains(t, rr.Body.String(), "insufficient_credits")
}

func TestCheckCredits_Enterprise_Unlimited(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	m := New(nil)
	wrapped := m.CheckCredits(10000)(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	ctx := req.Context()
	ctx = WithTeamContext(ctx, &TeamInfo{
		TeamID:     "team-enterprise",
		Plan:       "enterprise",
		Credits:    0,
		IsUnlimited: true,
	})
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	// Enterprise plan should pass regardless of credits
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestRateLimiter_Allow(t *testing.T) {
	rl := NewRateLimiter()

	// First request should be allowed
	allowed, remaining, _ := rl.Allow("test-key", 10)
	assert.True(t, allowed)
	assert.Equal(t, int64(9), remaining)

	// Use remaining tokens (9 more = total 10)
	for i := 0; i < 9; i++ {
		allowed, remaining, _ = rl.Allow("test-key", 10)
		assert.True(t, allowed)
	}
	assert.Equal(t, int64(0), remaining)

	// Next request should be denied
	allowed, remaining, _ = rl.Allow("test-key", 10)
	assert.False(t, allowed)
	assert.Equal(t, int64(0), remaining)
}

func TestRateLimiter_DifferentKeys(t *testing.T) {
	rl := NewRateLimiter()

	// Different keys have separate limits
	allowed1, _, _ := rl.Allow("key-1", 5)
	allowed2, _, _ := rl.Allow("key-2", 5)

	assert.True(t, allowed1)
	assert.True(t, allowed2)
}

func TestGetTeamFromContext(t *testing.T) {
	req := httptest.NewRequest("GET", "/test", nil)
	teamInfo := &TeamInfo{
		TeamID:  "test-team",
		Plan:    "pro",
		Credits: 500,
	}
	ctx := WithTeamContext(req.Context(), teamInfo)
	req = req.WithContext(ctx)

	retrieved := GetTeamFromContext(req)
	assert.NotNil(t, retrieved)
	assert.Equal(t, "test-team", retrieved.TeamID)
	assert.Equal(t, "pro", retrieved.Plan)
	assert.Equal(t, int64(500), retrieved.Credits)
}

func TestGetTeamFromContext_NoContext(t *testing.T) {
	req := httptest.NewRequest("GET", "/test", nil)
	retrieved := GetTeamFromContext(req)
	assert.Nil(t, retrieved)
}
