package prom

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"gitlab.fx696.com/trade/kit/scheduler"
)

func TestDefaultMetrics(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := DefaultMetrics(WithRegistry(registry))

	metrics(context.Background(), scheduler.ModeLocal, "order-sync", scheduler.StatusSuccess, 120*time.Millisecond, nil)
	metrics(context.Background(), scheduler.ModeClustered, "order-sync", scheduler.StatusError, 50*time.Millisecond, errors.New("boom"))
	metrics(context.Background(), scheduler.ModeClustered, "order-sync", scheduler.StatusTimeout, 80*time.Millisecond, context.DeadlineExceeded)

	assertCounter(t, registry, "scheduler_job_runs_total", map[string]string{
		"mode":   string(scheduler.ModeLocal),
		"job":    "order-sync",
		"status": scheduler.StatusSuccess,
	}, 1)
	assertCounter(t, registry, "scheduler_job_runs_total", map[string]string{
		"mode":   string(scheduler.ModeClustered),
		"job":    "order-sync",
		"status": scheduler.StatusError,
	}, 1)
	assertCounter(t, registry, "scheduler_job_errors_total", map[string]string{
		"mode":       string(scheduler.ModeClustered),
		"job":        "order-sync",
		"error_kind": "unknown",
	}, 1)
	assertCounter(t, registry, "scheduler_job_errors_total", map[string]string{
		"mode":       string(scheduler.ModeClustered),
		"job":        "order-sync",
		"error_kind": "timeout",
	}, 1)
	assertHistogramCount(t, registry, "scheduler_job_duration_seconds", map[string]string{
		"mode":   string(scheduler.ModeClustered),
		"job":    "order-sync",
		"status": scheduler.StatusTimeout,
	}, 1)
}

func assertCounter(t *testing.T, registry *prometheus.Registry, name string, labels map[string]string, want float64) {
	t.Helper()

	mf := mustMetricFamily(t, registry, name)
	for _, metric := range mf.Metric {
		if labelsMatch(metric.Label, labels) {
			if got := metric.GetCounter().GetValue(); got != want {
				t.Fatalf("%s%v = %v, want %v", name, labels, got, want)
			}
			return
		}
	}

	t.Fatalf("metric %s with labels %v not found", name, labels)
}

func assertHistogramCount(t *testing.T, registry *prometheus.Registry, name string, labels map[string]string, want uint64) {
	t.Helper()

	mf := mustMetricFamily(t, registry, name)
	for _, metric := range mf.Metric {
		if labelsMatch(metric.Label, labels) {
			if got := metric.GetHistogram().GetSampleCount(); got != want {
				t.Fatalf("%s%v count = %d, want %d", name, labels, got, want)
			}
			return
		}
	}

	t.Fatalf("metric %s with labels %v not found", name, labels)
}

func mustMetricFamily(t *testing.T, registry *prometheus.Registry, name string) *dto.MetricFamily {
	t.Helper()

	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("Gather returned error: %v", err)
	}
	for _, family := range families {
		if family.GetName() == name {
			return family
		}
	}
	t.Fatalf("metric family %s not found", name)
	return nil
}

func labelsMatch(labels []*dto.LabelPair, expected map[string]string) bool {
	if len(labels) != len(expected) {
		return false
	}
	for _, label := range labels {
		if expected[label.GetName()] != label.GetValue() {
			return false
		}
	}
	return true
}
