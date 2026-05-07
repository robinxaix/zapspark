package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/robinxaix/zapspark/internal/db/gen"
)

// JobsRepository 任务仓储
type JobsRepository struct {
	db *DB
}

// NewJobsRepository 创建任务仓储
func NewJobsRepository(database *DB) *JobsRepository {
	return &JobsRepository{db: database}
}

// CreateJobParams 创建任务参数
type CreateJobParams struct {
	ID       string
	TeamID   string
	Type     string
	Status   string
	URL      string
	Options  []byte
	Priority int
}

func stringToUUID(s string) (pgtype.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return pgtype.UUID{}, err
	}
	return pgtype.UUID{Bytes: id, Valid: true}, nil
}

// CreateJob 创建新任务
func (r *JobsRepository) CreateJob(ctx context.Context, params CreateJobParams) (*gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	id := params.ID
	if id == "" {
		id = uuid.New().String()
	}

	teamID, err := stringToUUID(params.TeamID)
	if err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	job, err := r.db.queries.CreateJob(ctx, gen.CreateJobParams{
		TeamID:   teamID,
		Type:     params.Type,
		Status:   params.Status,
		Url:      pgtype.Text{String: params.URL, Valid: params.URL != ""},
		Options:  params.Options,
		Priority: int32(params.Priority),
	})
	if err != nil {
		return nil, fmt.Errorf("create job: %w", err)
	}

	return &job, nil
}

// GetJobByID 获取任务
func (r *JobsRepository) GetJobByID(ctx context.Context, id string) (*gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid job ID: %w", err)
	}

	job, err := r.db.queries.GetJobByID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("get job: %w", err)
	}
	return &job, nil
}

// GetJobsByTeamID 获取团队的任务列表
func (r *JobsRepository) GetJobsByTeamID(ctx context.Context, teamID string, limit, offset int) ([]gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	tid, err := stringToUUID(teamID)
	if err != nil {
		return nil, fmt.Errorf("invalid team ID: %w", err)
	}

	jobs, err := r.db.queries.GetJobsByTeamID(ctx, gen.GetJobsByTeamIDParams{
		TeamID: tid,
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, fmt.Errorf("get jobs: %w", err)
	}
	return jobs, nil
}

// UpdateJobStatus 更新任务状态
func (r *JobsRepository) UpdateJobStatus(ctx context.Context, id, status string) (*gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid job ID: %w", err)
	}

	job, err := r.db.queries.UpdateJobStatus(ctx, gen.UpdateJobStatusParams{
		ID:     uid,
		Status: status,
	})
	if err != nil {
		return nil, fmt.Errorf("update status: %w", err)
	}
	return &job, nil
}

// StartJob 开始处理任务
func (r *JobsRepository) StartJob(ctx context.Context, id string) (*gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid job ID: %w", err)
	}

	job, err := r.db.queries.StartJob(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("start job: %w", err)
	}
	return &job, nil
}

// CompleteJob 完成任务
func (r *JobsRepository) CompleteJob(ctx context.Context, id string, result []byte) (*gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid job ID: %w", err)
	}

	job, err := r.db.queries.CompleteJob(ctx, gen.CompleteJobParams{
		ID:     uid,
		Result: result,
	})
	if err != nil {
		return nil, fmt.Errorf("complete job: %w", err)
	}
	return &job, nil
}

// FailJob 任务失败
func (r *JobsRepository) FailJob(ctx context.Context, id string, errMsg string) (*gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	uid, err := stringToUUID(id)
	if err != nil {
		return nil, fmt.Errorf("invalid job ID: %w", err)
	}

	job, err := r.db.queries.FailJob(ctx, gen.FailJobParams{
		ID:    uid,
		Error: pgtype.Text{String: errMsg, Valid: errMsg != ""},
	})
	if err != nil {
		return nil, fmt.Errorf("fail job: %w", err)
	}
	return &job, nil
}

// GetPendingJobs 获取待处理任务
func (r *JobsRepository) GetPendingJobs(ctx context.Context, limit int) ([]gen.Job, error) {
	if r.db == nil || r.db.queries == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	jobs, err := r.db.queries.GetPendingJobs(ctx, int32(limit))
	if err != nil {
		return nil, fmt.Errorf("get pending jobs: %w", err)
	}
	return jobs, nil
}

// CountJobsByTeamAndStatus 统计团队某种状态的任务数
func (r *JobsRepository) CountJobsByTeamAndStatus(ctx context.Context, teamID string, status string) (int64, error) {
	if r.db == nil || r.db.queries == nil {
		return 0, fmt.Errorf("database not initialized")
	}

	tid, err := stringToUUID(teamID)
	if err != nil {
		return 0, fmt.Errorf("invalid team ID: %w", err)
	}

	count, err := r.db.queries.CountJobsByTeamAndStatus(ctx, gen.CountJobsByTeamAndStatusParams{
		TeamID: tid,
		Status: status,
	})
	if err != nil {
		return 0, fmt.Errorf("count jobs: %w", err)
	}
	return count, nil
}
