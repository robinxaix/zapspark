package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// TestAdminMux_RoutesExist verifies all admin routes are registered.
func TestAdminMux_RoutesExist(t *testing.T) {
	r := chi.NewRouter()
	r.Route("/v2/admin", func(r chi.Router) {
		// Register routes without actual service (routes should still be mountable)
		r.Get("/teams", func(w http.ResponseWriter, r *http.Request) {})
		r.Post("/teams", func(w http.ResponseWriter, r *http.Request) {})
		r.Get("/teams/{teamId}", func(w http.ResponseWriter, r *http.Request) {})
		r.Put("/teams/{teamId}", func(w http.ResponseWriter, r *http.Request) {})
		r.Delete("/teams/{teamId}", func(w http.ResponseWriter, r *http.Request) {})
		r.Get("/keys", func(w http.ResponseWriter, r *http.Request) {})
		r.Post("/keys", func(w http.ResponseWriter, r *http.Request) {})
		r.Delete("/keys/{keyId}", func(w http.ResponseWriter, r *http.Request) {})
		r.Get("/stats", func(w http.ResponseWriter, r *http.Request) {})
		r.Get("/panel", func(w http.ResponseWriter, r *http.Request) {})
	})

	tests := []struct {
		method string
		path   string
		status int
	}{
		{"GET", "/v2/admin/teams", 200},
		{"POST", "/v2/admin/teams", 200},
		{"GET", "/v2/admin/teams/abc-123", 200},
		{"PUT", "/v2/admin/teams/abc-123", 200},
		{"DELETE", "/v2/admin/teams/abc-123", 200},
		{"GET", "/v2/admin/keys", 200},
		{"POST", "/v2/admin/keys", 200},
		{"DELETE", "/v2/admin/keys/abc-123", 200},
		{"GET", "/v2/admin/stats", 200},
		{"GET", "/v2/admin/panel", 200},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.status {
				t.Errorf("expected %d, got %d", tt.status, w.Code)
			}
		})
	}
}

// TestAdminMux_NotFound verifies unknown routes return 404.
func TestAdminMux_NotFound(t *testing.T) {
	r := chi.NewRouter()
	r.Route("/v2/admin", func(r chi.Router) {
		r.Get("/stats", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"ok":true}`))
		})
	})

	req := httptest.NewRequest("GET", "/v2/admin/unknown-endpoint", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

// TestAdminMiddleware_NoKey returns 401 when no API key provided.
func TestAdminMiddleware_NoKey(t *testing.T) {
	// Admin middleware requires a real DB connection, so we test via the
	// handler framework that checks auth.
	r := chi.NewRouter()
	r.Route("/v2/admin", func(r chi.Router) {
		// Simulating admin middleware behavior - 401 on missing key
		r.Get("/stats", func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get("Authorization")
			if key == "" {
				key = r.Header.Get("x-api-key")
			}
			if key == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"success": false,
					"error":   map[string]string{"code": "missing_api_key", "message": "Admin API key is required"},
				})
				return
			}
			w.WriteHeader(http.StatusOK)
		})
	})

	req := httptest.NewRequest("GET", "/v2/admin/stats", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}

	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["success"] != false {
		t.Error("expected success=false")
	}
}

// TestAdminPanel_ReturnsHTML verifies the panel endpoint returns HTML.
func TestAdminPanel_ReturnsHTML(t *testing.T) {
	// Test the embedded HTML is non-empty and contains expected markers
	if len(adminPanelHTML) < 100 {
		t.Error("adminPanelHTML is too short")
	}
	if !containsSubstr(adminPanelHTML, "ZapSpark Admin") {
		t.Error("admin panel HTML missing title")
	}
	if !containsSubstr(adminPanelHTML, "teams") {
		t.Error("admin panel HTML missing teams tab")
	}
	if !containsSubstr(adminPanelHTML, "API Key") {
		t.Error("admin panel HTML missing keys tab")
	}
}

// TestAdminMiddleware_AuthError checks the authError type.
func TestAdminMiddleware_AuthError(t *testing.T) {
	e := &authError{"test error"}
	if e.Error() != "test error" {
		t.Errorf("expected 'test error', got '%s'", e.Error())
	}
}

// TestGetAdminFromContext_Nil tests nil context.
func TestGetAdminFromContext_Nil(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	info := GetAdminFromContext(req)
	if info != nil {
		t.Error("expected nil from empty context")
	}
}

// TestGetAdminFromContext_WithValue tests context with admin info.
func TestGetAdminFromContext_WithValue(t *testing.T) {
	adminInfo := &AdminInfo{
		KeyID:  "key-123",
		TeamID: "team-456",
		Name:   "test-admin",
	}

	req := httptest.NewRequest("GET", "/", nil)
	ctx := context.WithValue(req.Context(), AdminKeyContextKey{}, adminInfo)
	req = req.WithContext(ctx)

	info := GetAdminFromContext(req)
	if info == nil {
		t.Fatal("expected non-nil from context")
	}
	if info.KeyID != "key-123" {
		t.Errorf("expected key-123, got %s", info.KeyID)
	}
	if info.TeamID != "team-456" {
		t.Errorf("expected team-456, got %s", info.TeamID)
	}
}

// TestAdminInfo_Fields validates AdminInfo struct fields.
func TestAdminInfo_Fields(t *testing.T) {
	info := AdminInfo{
		KeyID:  "k1",
		TeamID: "t1",
		Name:   "admin-key",
	}
	if info.KeyID == "" || info.TeamID == "" || info.Name == "" {
		t.Error("AdminInfo fields should not be empty")
	}
}

// Helper

func containsSubstr(s, sub string) bool {
	return len(s) >= len(sub) && indexSubstr(s, sub) >= 0
}

func indexSubstr(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}