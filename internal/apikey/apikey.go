// Package apikey provides API key management functionality
package apikey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/robinxaix/zapspark/internal/db/gen"
)

// Prefix for all Zapfetch API keys
const KeyPrefix = "zf_"

// KeyType represents the type of API key
type KeyType string

const (
	KeyTypeSecret  KeyType = "secret"  // Secret key (full permissions)
	KeyTypePublic  KeyType = "public"  // Public key (read-only)
)

// APIKey represents an API key with metadata
type APIKey struct {
	ID        string
	TeamID    string
	KeyHash   string
	Name      string
	Type      KeyType
	CreatedAt time.Time
	RevokedAt *time.Time
	LastUsedAt *time.Time
}

// Manager handles API key operations
type Manager struct {
	queries *gen.Queries
}

// NewManager creates a new API key manager
func NewManager(queries *gen.Queries) *Manager {
	return &Manager{queries: queries}
}

// Generate creates a new API key
// Returns: (full_key, key_hash, error)
// The full_key should be returned to the user ONCE and never stored
// The key_hash should be stored in the database
func Generate() (fullKey string, keyHash string, err error) {
	// Generate 32 random bytes
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", "", fmt.Errorf("generate random bytes: %w", err)
	}

	// Create the full key: zf_<random_hex>
	randomHex := hex.EncodeToString(bytes)
	fullKey = KeyPrefix + randomHex

	// Hash the full key for storage
	hash := sha256.Sum256([]byte(fullKey))
	keyHash = hex.EncodeToString(hash[:])

	return fullKey, keyHash, nil
}

// Create creates a new API key for a team
func (m *Manager) Create(ctx context.Context, teamID, name string, keyType KeyType) (*APIKey, string, error) {
	if m.queries == nil {
		return nil, "", fmt.Errorf("database not initialized")
	}

	// Generate the key
	fullKey, keyHash, err := Generate()
	if err != nil {
		return nil, "", err
	}

	// Convert team ID to UUID
	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return nil, "", fmt.Errorf("invalid team ID: %w", err)
	}

	// Store in database
	dbKey, err := m.queries.CreateAPIKey(ctx, gen.CreateAPIKeyParams{
		TeamID:  teamUUID,
		KeyHash: keyHash,
		Name:    pgtype.Text{String: name, Valid: name != ""},
	})
	if err != nil {
		return nil, "", fmt.Errorf("create API key: %w", err)
	}

	return &APIKey{
		ID:        dbKey.ID.String(),
		TeamID:    dbKey.TeamID.String(),
		KeyHash:   dbKey.KeyHash,
		Name:      dbKey.Name.String,
		Type:      keyType,
		CreatedAt: dbKey.CreatedAt.Time,
	}, fullKey, nil
}

// Validate checks if an API key is valid and returns the associated team
func (m *Manager) Validate(ctx context.Context, fullKey string) (*APIKey, error) {
	if m.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	// Check prefix
	if len(fullKey) < len(KeyPrefix) || fullKey[:len(KeyPrefix)] != KeyPrefix {
		return nil, fmt.Errorf("invalid key format")
	}

	// Hash the key
	hash := sha256.Sum256([]byte(fullKey))
	keyHash := hex.EncodeToString(hash[:])

	// Look up in database
	dbKey, err := m.queries.GetAPIKeyByHash(ctx, keyHash)
	if err != nil {
		return nil, fmt.Errorf("invalid or revoked API key")
	}

	// Check if revoked
	if dbKey.RevokedAt.Valid {
		return nil, fmt.Errorf("API key has been revoked")
	}

	// Update last used (async, ignore error)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = m.queries.UpdateLastUsedAt(ctx, dbKey.ID)
	}()

	return &APIKey{
		ID:        dbKey.ID.String(),
		TeamID:    dbKey.TeamID.String(),
		KeyHash:   dbKey.KeyHash,
		Name:      dbKey.Name.String,
		CreatedAt: dbKey.CreatedAt.Time,
	}, nil
}

// Revoke revokes an API key
func (m *Manager) Revoke(ctx context.Context, keyID string) error {
	if m.queries == nil {
		return fmt.Errorf("database not initialized")
	}

	keyUUID := pgtype.UUID{}
	if err := keyUUID.Scan(keyID); err != nil {
		return fmt.Errorf("invalid key ID: %w", err)
	}

	_, err := m.queries.RevokeAPIKey(ctx, keyUUID)
	if err != nil {
		return fmt.Errorf("revoke API key: %w", err)
	}

	return nil
}

// List returns all API keys for a team
func (m *Manager) List(ctx context.Context, teamID string) ([]*APIKey, error) {
	if m.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	dbKeys, err := m.queries.GetAPIKeysByTeamID(ctx, teamUUID)
	if err != nil {
		return nil, fmt.Errorf("list API keys: %w", err)
	}

	keys := make([]*APIKey, len(dbKeys))
	for i, dbKey := range dbKeys {
		keys[i] = &APIKey{
			ID:        dbKey.ID.String(),
			TeamID:    dbKey.TeamID.String(),
			KeyHash:   dbKey.KeyHash,
			Name:      dbKey.Name.String,
			CreatedAt: dbKey.CreatedAt.Time,
			}
	}

	return keys, nil
}

// HashKey returns the SHA256 hash of an API key
func HashKey(fullKey string) string {
	hash := sha256.Sum256([]byte(fullKey))
	return hex.EncodeToString(hash[:])
}
