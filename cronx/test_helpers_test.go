package cronx

import (
	"context"
	"sync"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
	"gitlab.fx696.com/trade/kit/redislock"
)

type logCall struct {
	ctx    context.Context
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
	l.calls = append(l.calls, logCall{
		ctx:    ctx,
		level:  level,
		msg:    msg,
		fields: fields,
	})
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
	ctx      context.Context
	mode     Mode
	jobName  string
	status   string
	duration time.Duration
	err      error
}

type metricsRecorder struct {
	mu    sync.Mutex
	calls []metricCall
}

func (m *metricsRecorder) Fn(ctx context.Context, mode Mode, jobName string, status string, duration time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, metricCall{
		ctx:      ctx,
		mode:     mode,
		jobName:  jobName,
		status:   status,
		duration: duration,
		err:      err,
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

type fakeLock struct {
	unlockErr error
}

func (l *fakeLock) Unlock(ctx context.Context) error {
	return l.unlockErr
}

func (l *fakeLock) ErrChan() <-chan error {
	ch := make(chan error)
	close(ch)
	return ch
}

type fakeMutex struct {
	lockFn   func(ctx context.Context, key string, expireTime time.Duration, opts ...redislock.Option) (redislock.Lock, error)
	existsFn func(ctx context.Context, key string) (bool, error)
}

func (m *fakeMutex) Lock(ctx context.Context, key string, expireTime time.Duration, opts ...redislock.Option) (redislock.Lock, error) {
	if m.lockFn == nil {
		return nil, nil
	}
	return m.lockFn(ctx, key, expireTime, opts...)
}

func (m *fakeMutex) Exists(ctx context.Context, key string) (bool, error) {
	if m.existsFn == nil {
		return false, nil
	}
	return m.existsFn(ctx, key)
}
