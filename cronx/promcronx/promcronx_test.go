package promcronx

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"gitlab.fx696.com/trade/kit/cronx"
)

func TestDefaultMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := DefaultMetrics(WithRegistry(reg))

	metrics(context.Background(), cronx.ModeLocal, "order-sync", cronx.StatusSuccess, 120*time.Millisecond, nil)
	metrics(context.Background(), cronx.ModeRedisLock, "order-sync", cronx.StatusError, 50*time.Millisecond, errors.New("boom"))
	metrics(context.Background(), cronx.ModeRedisLock, "order-sync", cronx.StatusTimeout, 80*time.Millisecond, context.DeadlineExceeded)

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather returned error: %v", err)
	}
	if len(mfs) == 0 {
		t.Fatal("expected non-empty metrics")
	}

	assertCounterValue(t, mfs, "cron_job_runs_total", map[string]string{
		"mode":   string(cronx.ModeLocal),
		"job":    "order-sync",
		"status": cronx.StatusSuccess,
	}, 1)
	assertCounterValue(t, mfs, "cron_job_runs_total", map[string]string{
		"mode":   string(cronx.ModeRedisLock),
		"job":    "order-sync",
		"status": cronx.StatusError,
	}, 1)
	assertCounterValue(t, mfs, "cron_job_errors_total", map[string]string{
		"mode":       string(cronx.ModeRedisLock),
		"job":        "order-sync",
		"error_kind": "unknown",
	}, 1)
	assertCounterValue(t, mfs, "cron_job_errors_total", map[string]string{
		"mode":       string(cronx.ModeRedisLock),
		"job":        "order-sync",
		"error_kind": "timeout",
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
