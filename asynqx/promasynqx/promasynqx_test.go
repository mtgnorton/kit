package promasynqx

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"gitlab.fx696.com/trade/kit/asynqx"
)

func TestDefaultMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := DefaultMetrics(WithRegistry(reg))

	metrics(context.Background(), asynqx.OperationEnqueue, "mail:send", "critical", 120*time.Millisecond, nil)
	metrics(context.Background(), asynqx.OperationProcess, "mail:send", "critical", 80*time.Millisecond, errors.New("boom"))
	metrics(context.Background(), asynqx.OperationProcess, "mail:send", "critical", 20*time.Millisecond, asynq.SkipRetry)
	metrics(context.Background(), asynqx.OperationProcess, "mail:send", "critical", 20*time.Millisecond, asynq.RevokeTask)
	metrics(context.Background(), asynqx.OperationEnqueue, "mail:send", "critical", 20*time.Millisecond, asynq.ErrDuplicateTask)
	metrics(context.Background(), asynqx.OperationEnqueue, "mail:send", "critical", 20*time.Millisecond, asynq.ErrTaskIDConflict)
	metrics(context.Background(), asynqx.OperationProcess, "mail:send", "critical", 20*time.Millisecond, context.DeadlineExceeded)
	metrics(context.Background(), asynqx.OperationProcess, "mail:send", "critical", 20*time.Millisecond, context.Canceled)

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather returned error: %v", err)
	}
	if len(mfs) == 0 {
		t.Fatal("expected non-empty metrics")
	}

	var hasTotal bool
	var hasDuration bool
	var hasErrors bool
	for _, mf := range mfs {
		switch mf.GetName() {
		case "asynq_tasks_total":
			hasTotal = true
		case "asynq_task_duration_seconds":
			hasDuration = true
		case "asynq_task_errors_total":
			hasErrors = true
		}
	}
	if !hasTotal || !hasDuration || !hasErrors {
		t.Fatalf("missing metrics: hasTotal=%v hasDuration=%v hasErrors=%v", hasTotal, hasDuration, hasErrors)
	}

	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationProcess,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "retryable",
	}, 1)
	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationProcess,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "skip_retry",
	}, 1)
	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationProcess,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "revoke_task",
	}, 1)
	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationEnqueue,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "duplicate_task",
	}, 1)
	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationEnqueue,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "task_id_conflict",
	}, 1)
	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationProcess,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "timeout",
	}, 1)
	assertCounterValue(t, mfs, "asynq_task_errors_total", map[string]string{
		"operation":  asynqx.OperationProcess,
		"task_type":  "mail:send",
		"queue":      "critical",
		"error_kind": "canceled",
	}, 1)
}

func assertCounterValue(t *testing.T, mfs []*dto.MetricFamily, metricName string, labels map[string]string, want float64) {
	t.Helper()
	got, ok := findCounterValue(mfs, metricName, labels)
	if !ok {
		t.Fatalf("metric %s with labels %+v not found", metricName, labels)
	}
	if got != want {
		t.Fatalf("metric %s labels %+v got=%v want=%v", metricName, labels, got, want)
	}
}

func findCounterValue(mfs []*dto.MetricFamily, metricName string, labels map[string]string) (float64, bool) {
	for _, mf := range mfs {
		if mf.GetName() != metricName {
			continue
		}
		for _, m := range mf.GetMetric() {
			if !matchLabels(m.GetLabel(), labels) {
				continue
			}
			return m.GetCounter().GetValue(), true
		}
	}
	return 0, false
}

func matchLabels(pairs []*dto.LabelPair, labels map[string]string) bool {
	if len(pairs) != len(labels) {
		return false
	}
	for _, p := range pairs {
		v, ok := labels[p.GetName()]
		if !ok || v != p.GetValue() {
			return false
		}
	}
	return true
}
