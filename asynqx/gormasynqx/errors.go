package gormasynqx

import "errors"

var (
	ErrNilDB              = errors.New("asynqx/gormasynqx: db is required")
	ErrEmptyBizID         = errors.New("asynqx/gormasynqx: biz_id is required")
	ErrEmptyTaskID        = errors.New("asynqx/gormasynqx: task_id is required")
	ErrTaskRecordNotFound = errors.New("asynqx/gormasynqx: task record not found or state transition not allowed")
)
