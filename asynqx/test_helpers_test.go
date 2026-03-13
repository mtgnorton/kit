package asynqx

import (
	"context"
	"sync"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
)

type logCall struct {
	level  loglevel.Level
	msg    string
	fields LogFields
}

type recordLogger struct {
	mu    sync.Mutex
	calls []logCall
}

func (l *recordLogger) Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, logCall{level: level, msg: msg, fields: fields})
}

func (l *recordLogger) Count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.calls)
}

func (l *recordLogger) Last() (logCall, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.calls) == 0 {
		return logCall{}, false
	}
	return l.calls[len(l.calls)-1], true
}

type metricCall struct {
	operation string
	taskType  string
	queue     string
	duration  time.Duration
	err       error
}

type metricsRecorder struct {
	mu    sync.Mutex
	calls []metricCall
}

func (m *metricsRecorder) Fn(ctx context.Context, operation string, taskType string, queue string, duration time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, metricCall{
		operation: operation,
		taskType:  taskType,
		queue:     queue,
		duration:  duration,
		err:       err,
	})
}

func (m *metricsRecorder) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *metricsRecorder) Last() (metricCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return metricCall{}, false
	}
	return m.calls[len(m.calls)-1], true
}
