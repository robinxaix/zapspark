// Package quota provides credit/quota management functionality
package quota

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/robinxaix/zapspark/internal/db/gen"
)

// Plan represents a subscription plan
type Plan string

const (
	PlanFree       Plan = "free"
	PlanStarter    Plan = "starter"
	PlanPro        Plan = "pro"
	PlanEnterprise Plan = "enterprise"
)

// PlanLimits defines the limits for each plan
type PlanLimits struct {
	Name             string
	Credits          int64   // Monthly credits (-1 = unlimited)
	RateLimit        int64   // Requests per minute
	MaxConcurrency   int     // Max concurrent jobs
	MaxURLsPerBatch  int     // Max URLs in batch scrape
	MaxDepth         int     // Max crawl depth
	Features         []string // Available features
}

// Plan definitions
var Plans = map[Plan]PlanLimits{
	PlanFree: {
		Name:            "Free",
		Credits:         100,
		RateLimit:       10,
		MaxConcurrency:  1,
		MaxURLsPerBatch: 10,
		MaxDepth:        5,
		Features:        []string{"scrape", "map"},
	},
	PlanStarter: {
		Name:            "Starter",
		Credits:         1000,
		RateLimit:       100,
		MaxConcurrency:  2,
		MaxURLsPerBatch: 50,
		MaxDepth:        10,
		Features:        []string{"scrape", "map", "crawl", "search"},
	},
	PlanPro: {
		Name:            "Pro",
		Credits:         10000,
		RateLimit:       1000,
		MaxConcurrency:  5,
		MaxURLsPerBatch: 500,
		MaxDepth:        20,
		Features:        []string{"scrape", "map", "crawl", "search", "extract", "batch"},
	},
	PlanEnterprise: {
		Name:            "Enterprise",
		Credits:         -1, // Unlimited
		RateLimit:       10000,
		MaxConcurrency:  20,
		MaxURLsPerBatch: 10000,
		MaxDepth:        100,
		Features:        []string{"scrape", "map", "crawl", "search", "extract", "batch", "agent", "custom"},
	},
}

// CreditCost defines the credit cost for each operation
type CreditCost struct {
	Scrape        int64
	CrawlPerPage  int64
	Search        int64
	Extract       int64
	BatchScrape   int64 // Per URL
	Map           int64
}

// Default credit costs
var DefaultCosts = CreditCost{
	Scrape:       1,
	CrawlPerPage: 1,
	Search:       5,
	Extract:      10,
	BatchScrape:  1,
	Map:          1,
}

// Manager handles quota operations
type Manager struct {
	queries *gen.Queries
	costs   CreditCost
}

// NewManager creates a new quota manager
func NewManager(queries *gen.Queries) *Manager {
	return &Manager{
		queries: queries,
		costs:   DefaultCosts,
	}
}

// WithCosts sets custom credit costs
func (m *Manager) WithCosts(costs CreditCost) *Manager {
	m.costs = costs
	return m
}

// CheckCredits checks if a team has enough credits
func (m *Manager) CheckCredits(ctx context.Context, teamID string, required int64) (bool, error) {
	if m.queries == nil {
		return false, fmt.Errorf("database not initialized")
	}

	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return false, fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := m.queries.GetTeamByID(ctx, teamUUID)
	if err != nil {
		return false, fmt.Errorf("get team: %w", err)
	}

	// Enterprise has unlimited credits
	limits, ok := Plans[Plan(team.Plan)]
	if ok && limits.Credits == -1 {
		return true, nil
	}

	return team.CreditsBalance >= required, nil
}

// DeductCredits deducts credits from a team's balance
func (m *Manager) DeductCredits(ctx context.Context, teamID string, amount int64) error {
	if m.queries == nil {
		return fmt.Errorf("database not initialized")
	}

	if amount <= 0 {
		return fmt.Errorf("amount must be positive")
	}

	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := m.queries.GetTeamByID(ctx, teamUUID)
	if err != nil {
		return fmt.Errorf("get team: %w", err)
	}

	// Enterprise has unlimited credits
	limits, ok := Plans[Plan(team.Plan)]
	if ok && limits.Credits == -1 {
		return nil // No deduction needed
	}

	// Check balance
	if team.CreditsBalance < amount {
		return fmt.Errorf("insufficient credits: have %d, need %d", team.CreditsBalance, amount)
	}

	// Deduct
	newBalance := team.CreditsBalance - amount
	_, err = m.queries.UpdateCreditsBalance(ctx, gen.UpdateCreditsBalanceParams{
		ID:             teamUUID,
		CreditsBalance: newBalance,
	})
	if err != nil {
		return fmt.Errorf("update balance: %w", err)
	}

	return nil
}

// RefundCredits refunds credits to a team's balance
func (m *Manager) RefundCredits(ctx context.Context, teamID string, amount int64) error {
	if m.queries == nil {
		return fmt.Errorf("database not initialized")
	}

	if amount <= 0 {
		return fmt.Errorf("amount must be positive")
	}

	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := m.queries.GetTeamByID(ctx, teamUUID)
	if err != nil {
		return fmt.Errorf("get team: %w", err)
	}

	// Refund
	newBalance := team.CreditsBalance + amount
	_, err = m.queries.UpdateCreditsBalance(ctx, gen.UpdateCreditsBalanceParams{
		ID:             teamUUID,
		CreditsBalance: newBalance,
	})
	if err != nil {
		return fmt.Errorf("update balance: %w", err)
	}

	return nil
}

// GetUsage returns usage statistics for a team
func (m *Manager) GetUsage(ctx context.Context, teamID string) (*UsageStats, error) {
	if m.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	team, err := m.queries.GetTeamByID(ctx, teamUUID)
	if err != nil {
		return nil, fmt.Errorf("get team: %w", err)
	}

	// Get current month usage
	month := time.Now().Format("2006-01")

	usage, err := m.queries.GetUsageByTeamAndMonth(ctx, gen.GetUsageByTeamAndMonthParams{
		TeamID: teamUUID,
		Month:  month,
	})
	if err != nil {
		// No usage record yet
		usage = gen.UsageRecord{}
	}

	limits, ok := Plans[Plan(team.Plan)]
	if !ok {
		limits = Plans[PlanFree]
	}

	return &UsageStats{
		TeamID:       teamID,
		Plan:         team.Plan,
		CreditsUsed:  usage.CreditsUsed,
		CreditsLimit: limits.Credits,
		CreditsRemaining: func() int64 {
			if limits.Credits == -1 {
				return -1 // Unlimited
			}
			return limits.Credits - usage.CreditsUsed
		}(),
		ScrapeCount: usage.ScrapeCount,
		CrawlCount:  usage.CrawlCount,
		SearchCount: usage.SearchCount,
	}, nil
}

// RecordUsage records usage for billing/statistics
func (m *Manager) RecordUsage(ctx context.Context, teamID string, op Operation, count int) error {
	if m.queries == nil {
		return fmt.Errorf("database not initialized")
	}

	teamUUID := pgtype.UUID{}
	if err := teamUUID.Scan(teamID); err != nil {
		return fmt.Errorf("invalid team ID: %w", err)
	}

	month := time.Now().Format("2006-01")

	// Try to get existing record
	_, err := m.queries.GetUsageByTeamAndMonth(ctx, gen.GetUsageByTeamAndMonthParams{
		TeamID: teamUUID,
		Month:  month,
	})
	if err != nil {
		// Create new record
		_, err = m.queries.CreateUsageRecord(ctx, gen.CreateUsageRecordParams{
			TeamID:       teamUUID,
			Month:        month,
			ScrapeCount:  0,
			CrawlCount:   0,
			SearchCount:  0,
			CreditsUsed:  0,
		})
		if err != nil {
			return fmt.Errorf("create usage record: %w", err)
		}
	}

	// Update usage
	switch op {
	case OpScrape:
		_, err = m.queries.IncrementScrapeCount(ctx, gen.IncrementScrapeCountParams{
			TeamID:      teamUUID,
			Month:       month,
			ScrapeCount: int32(count),
		})
	case OpCrawl:
		_, err = m.queries.IncrementCrawlCount(ctx, gen.IncrementCrawlCountParams{
			TeamID:     teamUUID,
			Month:      month,
			CrawlCount: int32(count),
		})
	case OpSearch:
		_, err = m.queries.IncrementSearchCount(ctx, gen.IncrementSearchCountParams{
			TeamID:      teamUUID,
			Month:       month,
			SearchCount: int32(count),
		})
	}

	return err
}

// Operation represents an operation type
type Operation string

const (
	OpScrape Operation = "scrape"
	OpCrawl  Operation = "crawl"
	OpSearch Operation = "search"
)

// UsageStats represents usage statistics
type UsageStats struct {
	TeamID           string
	Plan             string
	CreditsUsed      int64
	CreditsLimit     int64
	CreditsRemaining int64
	ScrapeCount      int32
	CrawlCount       int32
	SearchCount      int32
}

// GetPlanLimits returns the limits for a plan
func GetPlanLimits(plan Plan) PlanLimits {
	limits, ok := Plans[plan]
	if !ok {
		return Plans[PlanFree]
	}
	return limits
}

// HasFeature checks if a plan has a specific feature
func HasFeature(plan Plan, feature string) bool {
	limits := GetPlanLimits(plan)
	for _, f := range limits.Features {
		if f == feature {
			return true
		}
	}
	return false
}
