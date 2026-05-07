package db

import (
	"context"
	"fmt"

	"github.com/robinxaix/zapspark/internal/db/gen"
)

// TeamsRepository 团队仓储
type TeamsRepository struct {
	db *DB
}

// NewTeamsRepository 创建团队仓储
func NewTeamsRepository(database *DB) *TeamsRepository {
	return &TeamsRepository{db: database}
}

// CreateTeam 创建新团队
func (r *TeamsRepository) CreateTeam(ctx context.Context, name string, creditsBalance int64) (*gen.Team, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	if creditsBalance < 0 {
		return nil, fmt.Errorf("credits balance cannot be negative")
	}

	team, err := r.db.queries.CreateTeam(ctx, gen.CreateTeamParams{
		Name:           name,
		CreditsBalance: creditsBalance,
	})
	if err != nil {
		return nil, fmt.Errorf("create team: %w", err)
	}

	return &team, nil
}

// GetTeamByID 获取团队
func (r *TeamsRepository) GetTeamByID(ctx context.Context, id string) (*gen.Team, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := r.db.queries.GetTeamByID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("get team: %w", err)
	}
	return &team, nil
}

// UpdateCreditsBalance 更新余额
func (r *TeamsRepository) UpdateCreditsBalance(ctx context.Context, id string, delta int64) (*gen.Team, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := r.db.queries.UpdateCreditsBalance(ctx, gen.UpdateCreditsBalanceParams{
		ID:             uid,
		CreditsBalance: delta,
	})
	if err != nil {
		return nil, fmt.Errorf("update credits: %w", err)
	}
	return &team, nil
}

// DeductCredits 扣除积分（原子操作）
func (r *TeamsRepository) DeductCredits(ctx context.Context, teamID string, amount int64) (*gen.Team, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	if amount <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	uid, err := stringToUUID(teamID)
	if err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := r.db.queries.DeductCredits(ctx, gen.DeductCreditsParams{
		ID:             uid,
		CreditsBalance: amount,
	})
	if err != nil {
		return nil, fmt.Errorf("deduct credits: %w", err)
	}
	return &team, nil
}
