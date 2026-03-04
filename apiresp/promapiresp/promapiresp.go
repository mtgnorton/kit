package promapiresp

import (
	"context"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gitlab.fx696.com/trade/kit/apiresp"
	"gitlab.fx696.com/trade/kit/apperr"
)

// Options 配置内置 Prometheus 指标的行为
type Options struct {
	Namespace string             // 指标命名空间前缀，如 "myapp"
	Subsystem string             // 指标子系统名，默认 "api"
	Registry  prometheus.Registerer // 自定义注册器，默认使用 promauto (全局 DefaultRegisterer)
}

// Option 配置函数
type Option func(*Options)

// WithNamespace 设置指标命名空间前缀
func WithNamespace(ns string) Option {
	return func(o *Options) { o.Namespace = ns }
}

// WithSubsystem 设置指标子系统名
func WithSubsystem(sub string) Option {
	return func(o *Options) { o.Subsystem = sub }
}

// WithRegistry 设置自定义 Prometheus 注册器
func WithRegistry(reg prometheus.Registerer) Option {
	return func(o *Options) { o.Registry = reg }
}

// DefaultMetrics 返回一个预配置的 apiresp.MetricsFunc，包含以下内置指标：
//   - api_responses_total{code, http_status, status}  — 响应计数 (Counter)
//
// 其中 status 标签为 "ok" 或 "error"，便于快速计算成功率/错误率。
//
// PromQL 示例：
//
//	# 成功率
//	sum(rate(api_responses_total{status="ok"}[5m])) / sum(rate(api_responses_total[5m]))
//
//	# 各业务错误码占比
//	sum(rate(api_responses_total[5m])) by (code) / ignoring(code) sum(rate(api_responses_total[5m]))
//
// 调用方式：
//
//	renderer := apiresp.NewRenderer(
//	    apiresp.WithMetrics(promapiresp.DefaultMetrics()),
//	)
func DefaultMetrics(opts ...Option) apiresp.MetricsFunc {
	o := &Options{
		Subsystem: "api",
	}
	for _, opt := range opts {
		opt(o)
	}

	var responsesTotal *prometheus.CounterVec

	counterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "responses_total",
		Help:      "API 响应计数，按业务错误码和 HTTP 状态码分组",
	}

	if o.Registry != nil {
		responsesTotal = prometheus.NewCounterVec(counterOpts, []string{"code", "http_status", "status"})
		o.Registry.MustRegister(responsesTotal)
	} else {
		responsesTotal = promauto.NewCounterVec(counterOpts, []string{"code", "http_status", "status"})
	}

	return func(_ context.Context, code apperr.Code, httpStatus int, err error) {
		status := "ok"
		if err != nil {
			status = "error"
		}
		responsesTotal.WithLabelValues(
			strconv.Itoa(int(code)),
			strconv.Itoa(httpStatus),
			status,
		).Inc()
	}
}
