package asynqx

import "errors"

var (
	ErrNilRedisConnOpt = errors.New("asynqx: redis connection option is required")
	ErrNilHandler      = errors.New("asynqx: handler is required")
	ErrNilTask         = errors.New("asynqx: task is required")
	ErrNilClient       = errors.New("asynqx: client is required")
)
