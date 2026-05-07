package quota

import (
	"testing"
)

func TestPlanLimits(t *testing.T) {
	tests := []struct {
		plan         Plan
		wantCredits  int64
		wantRate     int64
		wantFeatures int
	}{
		{PlanFree, 100, 10, 2},
		{PlanStarter, 1000, 100, 4},
		{PlanPro, 10000, 1000, 6},
		{PlanEnterprise, -1, 10000, 8},
	}

	for _, tt := range tests {
		limits := GetPlanLimits(tt.plan)
		if limits.Credits != tt.wantCredits {
			t.Errorf("GetPlanLimits(%v).Credits = %v, want %v", tt.plan, limits.Credits, tt.wantCredits)
		}
		if limits.RateLimit != tt.wantRate {
			t.Errorf("GetPlanLimits(%v).RateLimit = %v, want %v", tt.plan, limits.RateLimit, tt.wantRate)
		}
		if len(limits.Features) != tt.wantFeatures {
			t.Errorf("GetPlanLimits(%v).Features count = %v, want %v", tt.plan, len(limits.Features), tt.wantFeatures)
		}
	}
}

func TestHasFeature(t *testing.T) {
	tests := []struct {
		plan    Plan
		feature string
		want    bool
	}{
		{PlanFree, "scrape", true},
		{PlanFree, "crawl", false},
		{PlanStarter, "crawl", true},
		{PlanPro, "extract", true},
		{PlanEnterprise, "agent", true},
		{PlanEnterprise, "nonexistent", false},
	}

	for _, tt := range tests {
		got := HasFeature(tt.plan, tt.feature)
		if got != tt.want {
			t.Errorf("HasFeature(%v, %q) = %v, want %v", tt.plan, tt.feature, got, tt.want)
		}
	}
}

func TestManager_CheckCredits_NoDB(t *testing.T) {
	m := NewManager(nil)
	_, err := m.CheckCredits(nil, "team-123", 10)
	if err == nil {
		t.Error("CheckCredits() should fail with nil database")
	}
}

func TestManager_DeductCredits_NoDB(t *testing.T) {
	m := NewManager(nil)
	err := m.DeductCredits(nil, "team-123", 10)
	if err == nil {
		t.Error("DeductCredits() should fail with nil database")
	}
}

func TestManager_DeductCredits_InvalidAmount(t *testing.T) {
	m := NewManager(nil)
	err := m.DeductCredits(nil, "team-123", 0)
	if err == nil {
		t.Error("DeductCredits() should fail with zero amount")
	}
	err = m.DeductCredits(nil, "team-123", -1)
	if err == nil {
		t.Error("DeductCredits() should fail with negative amount")
	}
}

func TestManager_RefundCredits_NoDB(t *testing.T) {
	m := NewManager(nil)
	err := m.RefundCredits(nil, "team-123", 10)
	if err == nil {
		t.Error("RefundCredits() should fail with nil database")
	}
}

func TestManager_GetUsage_NoDB(t *testing.T) {
	m := NewManager(nil)
	_, err := m.GetUsage(nil, "team-123")
	if err == nil {
		t.Error("GetUsage() should fail with nil database")
	}
}

func TestManager_RecordUsage_NoDB(t *testing.T) {
	m := NewManager(nil)
	err := m.RecordUsage(nil, "team-123", OpScrape, 1)
	if err == nil {
		t.Error("RecordUsage() should fail with nil database")
	}
}

func TestCreditCosts(t *testing.T) {
	costs := DefaultCosts
	if costs.Scrape != 1 {
		t.Errorf("DefaultCosts.Scrape = %v, want 1", costs.Scrape)
	}
	if costs.Search != 5 {
		t.Errorf("DefaultCosts.Search = %v, want 5", costs.Search)
	}
	if costs.Extract != 10 {
		t.Errorf("DefaultCosts.Extract = %v, want 10", costs.Extract)
	}
}
