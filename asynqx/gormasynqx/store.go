package gormasynqx

import (
	"context"
	"strings"
	"time"

	"gitlab.fx696.com/trade/kit/asynqx"
	"gorm.io/gorm"
)

type config struct {
	now func() time.Time
}

type Option func(*config)

func withNow(nowFn func() time.Time) Option {
	return func(c *config) {
		if nowFn != nil {
			c.now = nowFn
		}
	}
}

// Store 是基于 gorm 的默认任务状态持久化实现。
//
// 建议传入通过 gormx.Open 初始化得到的 *gorm.DB。
type Store struct {
	db  *gorm.DB
	now func() time.Time
}

var _ asynqx.TaskStateStore = (*Store)(nil)

// NewStore 创建状态存储。
func NewStore(db *gorm.DB, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, ErrNilDB
	}
	cfg := &config{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return &Store{
		db:  db,
		now: cfg.now,
	}, nil
}

// AutoMigrate 自动迁移默认任务状态表。
func AutoMigrate(db *gorm.DB) error {
	if db == nil {
		return ErrNilDB
	}
	return db.AutoMigrate(&TaskRecord{})
}

func (s *Store) MarkQueued(ctx context.Context, in asynqx.MarkQueuedInput) error {
	bizID := strings.TrimSpace(in.Ref.BizID)
	if bizID == "" {
		return ErrEmptyBizID
	}
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return ErrEmptyTaskID
	}

	queuedAt := normalizeTime(in.QueuedAt, s.now)
	updates := map[string]any{
		"task_id":    taskID,
		"task_type":  normalizeTaskType(in.TaskType),
		"queue_name": normalizeQueue(in.Queue),
		"status":     string(asynqx.TaskStateQueued),
		"queued_at":  queuedAt,
		"updated_at": s.now(),
	}

	tx := s.db.WithContext(ctx).
		Model(&TaskRecord{}).
		Where("biz_id = ? AND status = ?", bizID, string(asynqx.TaskStateCreated)).
		Updates(updates)
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return ErrTaskRecordNotFound
	}
	return nil
}

func (s *Store) MarkRunning(ctx context.Context, in asynqx.MarkRunningInput) error {
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return ErrEmptyTaskID
	}

	runningAt := normalizeTime(in.RunningAt, s.now)
	tx := s.db.WithContext(ctx).
		Model(&TaskRecord{}).
		Where("task_id = ? AND status IN ?", taskID, []string{string(asynqx.TaskStateQueued), string(asynqx.TaskStateRunning)}).
		Updates(map[string]any{
			"status":     string(asynqx.TaskStateRunning),
			"running_at": gorm.Expr("COALESCE(running_at, ?)", runningAt),
			"updated_at": s.now(),
		})
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return ErrTaskRecordNotFound
	}
	return nil
}

func (s *Store) MarkSuccess(ctx context.Context, in asynqx.MarkSuccessInput) error {
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return ErrEmptyTaskID
	}

	finishedAt := normalizeTime(in.FinishedAt, s.now)
	tx := s.db.WithContext(ctx).
		Model(&TaskRecord{}).
		Where("task_id = ? AND status IN ?", taskID, []string{string(asynqx.TaskStateRunning), string(asynqx.TaskStateSuccess)}).
		Updates(map[string]any{
			"status":      string(asynqx.TaskStateSuccess),
			"finished_at": gorm.Expr("COALESCE(finished_at, ?)", finishedAt),
			"updated_at":  s.now(),
		})
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return ErrTaskRecordNotFound
	}
	return nil
}

func (s *Store) MarkFailed(ctx context.Context, in asynqx.MarkFailedInput) error {
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return ErrEmptyTaskID
	}

	finishedAt := normalizeTime(in.FinishedAt, s.now)
	tx := s.db.WithContext(ctx).
		Model(&TaskRecord{}).
		Where("task_id = ? AND status IN ?", taskID, []string{string(asynqx.TaskStateRunning), string(asynqx.TaskStateFailed)}).
		Updates(map[string]any{
			"status":         string(asynqx.TaskStateFailed),
			"last_error":     strings.TrimSpace(in.LastError),
			"last_failed_at": finishedAt,
			"finished_at":    gorm.Expr("COALESCE(finished_at, ?)", finishedAt),
			"updated_at":     s.now(),
		})
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return ErrTaskRecordNotFound
	}
	return nil
}

func normalizeTime(ts time.Time, now func() time.Time) time.Time {
	if ts.IsZero() {
		return now()
	}
	return ts
}

func normalizeQueue(queue string) string {
	queue = strings.TrimSpace(queue)
	if queue == "" {
		return "default"
	}
	return queue
}

func normalizeTaskType(taskType string) string {
	return strings.TrimSpace(taskType)
}
