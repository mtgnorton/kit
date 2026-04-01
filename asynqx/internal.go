package asynqx

import (
	"context"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/internal/callerx"
	oteltrace "go.opentelemetry.io/otel/trace"
)

const (
	defaultQueueName  = "default"
	defaultServerName = "asynq-worker"
	componentClient   = "client"
	componentServer   = "server"
)

var asynqCallerSkipPrefixes = []string{
	"gitlab.fx696.com/trade/kit/asynqx",
	"gitlab.fx696.com/trade/kit/lifecycle",
	"github.com/hibiken/asynq",
}

func normalizeSerializer(s Serializer) Serializer {
	if s == nil {
		return defaultSerializer
	}
	return s
}

func normalizeLogger(logger ContextLogger) ContextLogger {
	if logger == nil {
		return NoopLogger{}
	}
	return logger
}

func queueFromOptions(opts []asynq.Option) string {
	queue := defaultQueueName
	for _, opt := range opts {
		if opt == nil || opt.Type() != asynq.QueueOpt {
			continue
		}
		name, ok := opt.Value().(string)
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name != "" {
			queue = name
		}
	}
	return queue
}

func queueFromContext(ctx context.Context) string {
	if queue, ok := asynq.GetQueueName(ctx); ok {
		queue = strings.TrimSpace(queue)
		if queue != "" {
			return queue
		}
	}
	return defaultQueueName
}

func taskIDFromContext(ctx context.Context) string {
	taskID, _ := asynq.GetTaskID(ctx)
	return taskID
}

func retryMetaFromContext(ctx context.Context) (retried int, maxRetry int) {
	retried, _ = asynq.GetRetryCount(ctx)
	maxRetry, _ = asynq.GetMaxRetry(ctx)
	return retried, maxRetry
}

func normalizeQueueLabel(queue string) string {
	queue = strings.TrimSpace(queue)
	if queue == "" {
		return defaultQueueName
	}
	return queue
}

func cloneOptions(opts []asynq.Option) []asynq.Option {
	if len(opts) == 0 {
		return nil
	}
	cloned := make([]asynq.Option, len(opts))
	copy(cloned, opts)
	return cloned
}

func mergeOptions(base []asynq.Option, extra []asynq.Option) []asynq.Option {
	if len(base) == 0 && len(extra) == 0 {
		return nil
	}
	merged := make([]asynq.Option, 0, len(base)+len(extra))
	merged = append(merged, base...)
	merged = append(merged, extra...)
	return merged
}

func callMetrics(metrics MetricsFunc, ctx context.Context, operation, taskType, queue string, duration time.Duration, err error) {
	if metrics == nil {
		return
	}
	metrics(ctx, operation, taskType, normalizeQueueLabel(queue), duration, err)
}

func withTraceFields(ctx context.Context, fields LogFields) LogFields {
	if ctx == nil {
		return fields
	}
	spanCtx := oteltrace.SpanContextFromContext(ctx)
	if spanCtx.HasTraceID() {
		fields.TraceID = spanCtx.TraceID().String()
	}
	if spanCtx.HasSpanID() {
		fields.SpanID = spanCtx.SpanID().String()
	}
	return fields
}

func captureCallerIfEnabled(enable bool) string {
	if !enable {
		return ""
	}
	return callerx.FirstOutside(0, asynqCallerSkipPrefixes...)
}

func withRuntimeFields(ctx context.Context, fields LogFields, fallback string, enableCaller bool) LogFields {
	fields = withTraceFields(ctx, fields)
	if enableCaller {
		fields.Caller = captureCallerIfEnabled(true)
		if fields.Caller == "" {
			fields.Caller = fallback
		}
	}
	return fields
}
