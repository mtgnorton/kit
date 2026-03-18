package gormasynqx

import (
	"time"

	"gitlab.fx696.com/trade/kit/asynqx"
)

// TaskRecord 默认任务状态表模型。
//
// 说明：
// 1) CREATED 由调用方在业务事务内插入。
// 2) asynqx 在投递/消费生命周期内推进后续状态。
type TaskRecord struct {
	ID uint64 `gorm:"primaryKey;autoIncrement"`

	// BizID 为调用方业务侧唯一标识（建议与业务主键或幂等键绑定）。
	BizID string `gorm:"size:64;not null;uniqueIndex:uk_asynqx_tasks_biz_id"`
	// TaskID 为 asynq 任务 ID，入队成功后写入。
	TaskID *string `gorm:"size:64;uniqueIndex:uk_asynqx_tasks_task_id"`

	TaskType  string `gorm:"size:128;not null;index:idx_asynqx_tasks_type_status,priority:1"`
	QueueName string `gorm:"size:64;not null;default:default;index:idx_asynqx_tasks_queue_status,priority:1"`

	Status string `gorm:"size:16;not null;index:idx_asynqx_tasks_status_created_at,priority:1;index:idx_asynqx_tasks_status_updated_at,priority:1"`

	LastError string `gorm:"type:text"`

	CreatedAt    time.Time `gorm:"not null;index:idx_asynqx_tasks_status_created_at,priority:2"`
	QueuedAt     *time.Time
	RunningAt    *time.Time
	LastFailedAt *time.Time
	FinishedAt   *time.Time
	UpdatedAt    time.Time `gorm:"not null;index:idx_asynqx_tasks_status_updated_at,priority:2"`
}

func (TaskRecord) TableName() string {
	return "asynqx_tasks"
}

// NewCreatedRecord 返回一个 CREATED 状态的默认记录。
func NewCreatedRecord(bizID, taskType, queue string) TaskRecord {
	queue = normalizeQueue(queue)
	taskType = normalizeTaskType(taskType)
	return TaskRecord{
		BizID:     bizID,
		TaskType:  taskType,
		QueueName: queue,
		Status:    string(asynqx.TaskStateCreated),
	}
}
