package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/robinxaix/zapspark/internal/db"
)

// AdminKeyContextKey is the context key for admin info.
type AdminKeyContextKey struct{}

// AdminMiddleware checks if the request comes from an admin API key.
type AdminMiddleware struct {
	db *db.DB
}

// NewAdminMiddleware creates a new admin middleware.
func NewAdminMiddleware(database *db.DB) *AdminMiddleware {
	return &AdminMiddleware{db: database}
}

// RequireAdmin is middleware that requires an admin API key.
func (m *AdminMiddleware) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey := extractBearer(r.Header.Get("Authorization"))
		if apiKey == "" {
			apiKey = r.Header.Get("x-api-key")
		}
		if apiKey == "" {
			writeError(w, http.StatusUnauthorized, "missing_api_key", "Admin API key is required")
			return
		}

		// Check if this is an admin key
		adminInfo, err := m.validateAdminKey(r.Context(), apiKey)
		if err != nil {
			writeError(w, http.StatusForbidden, "admin_required", "Valid admin API key required: "+err.Error())
			return
		}

		ctx := context.WithValue(r.Context(), AdminKeyContextKey{}, adminInfo)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// AdminInfo holds admin authentication info.
type AdminInfo struct {
	KeyID  string
	TeamID string
	Name   string
}

func (m *AdminMiddleware) validateAdminKey(ctx context.Context, key string) (*AdminInfo, error) {
	// Check prefix
	if !strings.HasPrefix(key, "zf_") {
		return nil, &authError{"invalid key format"}
	}

	if m.db == nil || m.db.Pool() == nil {
		return nil, &authError{"database not available"}
	}

	// Hash the key
	hash := sha256.Sum256([]byte(key))
	keyHash := hex.EncodeToString(hash[:])

	// Look up key and check admin role
	var info AdminInfo
	err := m.db.Pool().QueryRow(ctx,
		`SELECT ak.id, ak.team_id, ak.name
		 FROM api_keys ak
		 WHERE ak.key_hash = $1
		   AND ak.revoked_at IS NULL
		   AND ak.role = 'admin'`,
		keyHash,
	).Scan(&info.KeyID, &info.TeamID, &info.Name)

	if err != nil {
		return nil, &authError{"not an admin key or key not found"}
	}

	return &info, nil
}

type authError struct {
	msg string
}

func (e *authError) Error() string { return e.msg }

// extractBearer strips "Bearer " prefix.
func extractBearer(key string) string {
	if len(key) > 7 && strings.EqualFold(key[:7], "Bearer ") {
		return key[7:]
	}
	return key
}

// GetAdminFromContext retrieves admin info from request context.
func GetAdminFromContext(r *http.Request) *AdminInfo {
	info, ok := r.Context().Value(AdminKeyContextKey{}).(*AdminInfo)
	if !ok {
		return nil
	}
	return info
}