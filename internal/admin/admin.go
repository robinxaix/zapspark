// Package admin provides admin-level operations: team management, API key management, system stats.
package admin

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/robinxaix/zapspark/internal/apikey"
	"github.com/robinxaix/zapspark/internal/db"
	"github.com/robinxaix/zapspark/internal/db/gen"
)

// AdminService handles all admin-level operations.
type AdminService struct {
	db     *db.DB
	keyMgr *apikey.Manager
}

// New creates a new AdminService.
func New(database *db.DB, keyMgr *apikey.Manager) *AdminService {
	return &AdminService{db: database, keyMgr: keyMgr}
}

// ============================================================================
// Team Management
// ============================================================================

// Team represents a team in the admin view.
type Team struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Plan           string    `json:"plan"`
	CreditsBalance int64     `json:"credits_balance"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CreateTeam creates a new team.
func (s *AdminService) CreateTeam(ctx context.Context, name, plan string, creditsBalance int64) (*Team, error) {
	if s.db == nil || s.db.Queries() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	row, err := s.db.Queries().CreateTeam(ctx, gen.CreateTeamParams{
		Name:           name,
		Plan:           plan,
		CreditsBalance: creditsBalance,
	})
	if err != nil {
		return nil, fmt.Errorf("create team: %w", err)
	}

	return &Team{
		ID:             row.ID.String(),
		Name:           row.Name,
		Plan:           row.Plan,
		CreditsBalance: row.CreditsBalance,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}, nil
}

// ListTeams returns all teams.
func (s *AdminService) ListTeams(ctx context.Context) ([]Team, error) {
	if s.db == nil || s.db.Pool() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	rows, err := s.db.Pool().Query(ctx,
		`SELECT id, name, plan, credits_balance, created_at, updated_at
		 FROM teams ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list teams: %w", err)
	}
	defer rows.Close()

	var teams []Team
	for rows.Next() {
		var t Team
		if err := rows.Scan(&t.ID, &t.Name, &t.Plan, &t.CreditsBalance, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan team: %w", err)
		}
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

// GetTeam returns a single team by ID.
func (s *AdminService) GetTeam(ctx context.Context, teamID string) (*Team, error) {
	if s.db == nil || s.db.Queries() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	var tid pgtype.UUID
	if err := tid.Scan(teamID); err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	row, err := s.db.Queries().GetTeamByID(ctx, tid)
	if err != nil {
		return nil, fmt.Errorf("get team: %w", err)
	}

	return &Team{
		ID:             row.ID.String(),
		Name:           row.Name,
		Plan:           row.Plan,
		CreditsBalance: row.CreditsBalance,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}, nil
}

// UpdateTeam updates a team's plan and credits.
func (s *AdminService) UpdateTeam(ctx context.Context, teamID, plan string, creditsBalance *int64) (*Team, error) {
	if s.db == nil || s.db.Queries() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	var tid pgtype.UUID
	if err := tid.Scan(teamID); err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	// Update credits if provided
	if creditsBalance != nil {
		_, err := s.db.Queries().UpdateCreditsBalance(ctx, gen.UpdateCreditsBalanceParams{
			ID:             tid,
			CreditsBalance: *creditsBalance,
		})
		if err != nil {
			return nil, fmt.Errorf("update credits: %w", err)
		}
	}

	// Update plan if provided (direct query — no sqlc query for this)
	if plan != "" {
		_, err := s.db.Pool().Exec(ctx,
			`UPDATE teams SET plan = $1, updated_at = NOW() WHERE id = $2`,
			plan, tid)
		if err != nil {
			return nil, fmt.Errorf("update plan: %w", err)
		}
	}

	return s.GetTeam(ctx, teamID)
}

// DeleteTeam deletes a team and all associated data.
func (s *AdminService) DeleteTeam(ctx context.Context, teamID string) error {
	if s.db == nil || s.db.Pool() == nil {
		return fmt.Errorf("database not initialized")
	}

	var tid pgtype.UUID
	if err := tid.Scan(teamID); err != nil {
		return fmt.Errorf("invalid team ID: %w", err)
	}

	_, err := s.db.Pool().Exec(ctx, `DELETE FROM teams WHERE id = $1`, tid)
	if err != nil {
		return fmt.Errorf("delete team: %w", err)
	}
	return nil
}

// ============================================================================
// API Key Management
// ============================================================================

// KeyInfo represents an API key in admin view.
type KeyInfo struct {
	ID         string     `json:"id"`
	TeamID     string     `json:"team_id"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	CreatedAt  time.Time  `json:"created_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// CreateKey creates a new API key for a team and returns the full key once.
func (s *AdminService) CreateKey(ctx context.Context, teamID, name, role string) (*KeyInfo, string, error) {
	if s.keyMgr == nil {
		return nil, "", fmt.Errorf("key manager not initialized")
	}

	if role == "" {
		role = "user"
	}

	key, fullKey, err := s.keyMgr.Create(ctx, teamID, name, apikey.KeyTypeSecret)
	if err != nil {
		return nil, "", fmt.Errorf("create key: %w", err)
	}

	// Set role via direct SQL (generated CreateAPIKey doesn't support role column yet)
	if s.db != nil && s.db.Pool() != nil {
		var kid pgtype.UUID
		if err := kid.Scan(key.ID); err == nil {
			s.db.Pool().Exec(ctx, `UPDATE api_keys SET role = $1 WHERE id = $2`, role, kid)
		}
	}

	return &KeyInfo{
		ID:        key.ID,
		TeamID:    key.TeamID,
		Name:      name,
		Role:      role,
		CreatedAt: key.CreatedAt,
	}, fullKey, nil
}

// ListKeys returns all API keys for a team.
func (s *AdminService) ListKeys(ctx context.Context, teamID string) ([]KeyInfo, error) {
	if s.db == nil || s.db.Pool() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	rows, err := s.db.Pool().Query(ctx,
		`SELECT id, team_id, name, COALESCE(role, 'user') as role,
		        created_at, revoked_at, last_used_at
		 FROM api_keys WHERE team_id = $1 ORDER BY created_at DESC`, teamID)
	if err != nil {
		return nil, fmt.Errorf("list keys: %w", err)
	}
	defer rows.Close()

	var keys []KeyInfo
	for rows.Next() {
		var k KeyInfo
		if err := rows.Scan(&k.ID, &k.TeamID, &k.Name, &k.Role, &k.CreatedAt, &k.RevokedAt, &k.LastUsedAt); err != nil {
			return nil, fmt.Errorf("scan key: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// ListAllKeys returns all active API keys across all teams.
func (s *AdminService) ListAllKeys(ctx context.Context) ([]KeyInfo, error) {
	if s.db == nil || s.db.Pool() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	rows, err := s.db.Pool().Query(ctx,
		`SELECT id, team_id, name, COALESCE(role, 'user') as role,
		        created_at, revoked_at, last_used_at
		 FROM api_keys WHERE revoked_at IS NULL ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, fmt.Errorf("list all keys: %w", err)
	}
	defer rows.Close()

	var keys []KeyInfo
	for rows.Next() {
		var k KeyInfo
		if err := rows.Scan(&k.ID, &k.TeamID, &k.Name, &k.Role, &k.CreatedAt, &k.RevokedAt, &k.LastUsedAt); err != nil {
			return nil, fmt.Errorf("scan key: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// RevokeKey revokes an API key.
func (s *AdminService) RevokeKey(ctx context.Context, keyID string) error {
	if s.keyMgr == nil {
		return fmt.Errorf("key manager not initialized")
	}
	return s.keyMgr.Revoke(ctx, keyID)
}

// ============================================================================
// System Stats
// ============================================================================

// SystemStats represents system-wide statistics.
type SystemStats struct {
	TotalTeams int64 `json:"total_teams"`
	TotalKeys  int64 `json:"total_keys"`
	TotalJobs  int64 `json:"total_jobs"`
	ActiveJobs int64 `json:"active_jobs"`
	JobsToday  int64 `json:"jobs_today"`
}

// GetStats returns system-wide statistics.
func (s *AdminService) GetStats(ctx context.Context) (*SystemStats, error) {
	if s.db == nil || s.db.Pool() == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	stats := &SystemStats{}

	queries := []struct {
		desc  string
		query string
		dest  *int64
	}{
		{"total teams", `SELECT COUNT(*) FROM teams`, &stats.TotalTeams},
		{"total keys", `SELECT COUNT(*) FROM api_keys WHERE revoked_at IS NULL`, &stats.TotalKeys},
		{"total jobs", `SELECT COUNT(*) FROM jobs`, &stats.TotalJobs},
		{"active jobs", `SELECT COUNT(*) FROM jobs WHERE status IN ('pending','processing','queued','running')`, &stats.ActiveJobs},
		{"jobs today", `SELECT COUNT(*) FROM jobs WHERE created_at > NOW() - INTERVAL '1 day'`, &stats.JobsToday},
	}

	for _, q := range queries {
		if err := s.db.Pool().QueryRow(ctx, q.query).Scan(q.dest); err != nil {
			return nil, fmt.Errorf("get %s: %w", q.desc, err)
		}
	}

	return stats, nil
}