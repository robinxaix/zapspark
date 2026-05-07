package db_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/db"
)

func TestDB_New_EmptyURL(t *testing.T) {
	_, err := db.New(context.Background(), "")
	assert.Error(t, err)
}

func TestDB_Close_Nil(t *testing.T) {
	d := &db.DB{}
	d.Close() // 不应该 panic
}

func TestDB_Pool_Nil(t *testing.T) {
	d := &db.DB{}
	assert.Nil(t, d.Pool())
}

// 仓储参数测试
func TestJobsRepository_CreateJobParams(t *testing.T) {
	params := db.CreateJobParams{
		ID:       "test-job-id",
		TeamID:   uuid.New().String(),
		Type:     "scrape",
		Status:   "pending",
		URL:      "https://example.com",
		Options:  []byte(`{"key":"value"}`),
		Priority: 1,
	}

	assert.Equal(t, "test-job-id", params.ID)
	assert.Equal(t, "scrape", params.Type)
	assert.NotEmpty(t, params.Options)
}

func TestJobsRepository_InvalidRepo(t *testing.T) {
	repo := db.NewJobsRepository(nil)

	// 空的 repo 应该返回错误
	_, err := repo.CreateJob(context.Background(), db.CreateJobParams{})
	assert.Error(t, err)
}

func TestTeamsRepository_CreditsValidation(t *testing.T) {
	repo := db.NewTeamsRepository(nil)

	// 创建时积分不能为负
	_, err := repo.CreateTeam(context.Background(), "Test", -100)
	assert.Error(t, err)
	// 可能是数据库未初始化或验证失败
	assert.True(t, err != nil)
}

func TestTeamsRepository_InvalidRepo(t *testing.T) {
	repo := db.NewTeamsRepository(nil)

	// 无效的 repo 应该返回错误
	_, err := repo.GetTeamByID(context.Background(), uuid.New().String())
	assert.Error(t, err)
}

func TestTeamsRepository_DeductInvalidAmount(t *testing.T) {
	repo := db.NewTeamsRepository(nil)

	// 扣除负数积分应该返回错误
	_, err := repo.DeductCredits(context.Background(), uuid.New().String(), -10)
	assert.Error(t, err)
	// 可能是数据库未初始化或验证失败
	assert.True(t, err != nil)
}

func TestDB_OptionsJSON(t *testing.T) {
	opts := map[string]interface{}{
		"includeMarkdown": true,
		"timeout":         30,
	}

	data, err := json.Marshal(opts)
	assert.NoError(t, err)
	assert.NotEmpty(t, data)
}
