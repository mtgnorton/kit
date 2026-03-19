package asynqx

import (
	"context"
	"fmt"

	"gitlab.fx696.com/trade/kit/loglevel"
)

// asynqLoggerAdapter 将 asynq.Logger 适配为 asynqx.ContextLogger
type asynqLoggerAdapter struct {
	logger    ContextLogger
	component string
}

func newAsynqLoggerAdapter(logger ContextLogger, component string) *asynqLoggerAdapter {
	return &asynqLoggerAdapter{
		logger:    normalizeLogger(logger),
		component: component,
	}
}

func (l *asynqLoggerAdapter) Debug(args ...interface{}) {
	l.log(loglevel.Debug, args...)
}

func (l *asynqLoggerAdapter) Info(args ...interface{}) {
	l.log(loglevel.Info, args...)
}

func (l *asynqLoggerAdapter) Warn(args ...interface{}) {
	l.log(loglevel.Warn, args...)
}

func (l *asynqLoggerAdapter) Error(args ...interface{}) {
	l.log(loglevel.Error, args...)
}

func (l *asynqLoggerAdapter) Fatal(args ...interface{}) {
	l.log(loglevel.Error, args...)
}

func (l *asynqLoggerAdapter) log(level loglevel.Level, args ...interface{}) {
	ctx := context.Background()
	l.logger.Log(ctx, level, fmt.Sprint(args...), withTraceFields(ctx, LogFields{
		Component: l.component,
		Operation: "internal_log",
	}))
}
