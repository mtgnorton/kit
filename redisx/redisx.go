package redisx

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gitlab.fx696.com/trade/kit/loglevel"
)

// MetricsFunc 记录 Redis 命令指标。
// cmd: 命令名 (GET, SET 等); duration: 执行时长; err: 错误 (成功时为 nil, redis.Nil 不算错误)。
type MetricsFunc func(ctx context.Context, cmd string, duration time.Duration, err error)

const maxLogLength = 500

// Options 定义 Redis 客户端配置
type Options struct {
	Addr          string
	Password      string
	DB            int
	MaxRetries    int
	UserName      string
	SlowThreshold time.Duration // 慢查询阈值，推荐 100ms
	Logger        ContextLogger // 可选，默认使用 NoopLogger
	Metrics       MetricsFunc   // 可选，指标回调
}

// NewRedisClient 创建 Redis 客户端
func NewRedisClient(opt *Options) (*redis.Client, error) {
	cli := redis.NewClient(&redis.Options{
		Addr:       opt.Addr,
		Username:   opt.UserName,
		Password:   opt.Password,
		DB:         opt.DB,
		MaxRetries: opt.MaxRetries,
	})

	// 设置默认慢查询阈值
	slowThreshold := opt.SlowThreshold
	if slowThreshold == 0 {
		slowThreshold = time.Millisecond * 100
	}

	// 设置默认 Logger
	logger := opt.Logger
	if logger == nil {
		logger = NoopLogger{}
	}

	cli.AddHook(newRedisHook(slowThreshold, logger, opt.Metrics))

	// Ping 检测连接
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*3)
	defer cancel()
	if err := cli.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	return cli, nil
}

type redisHook struct {
	slowThreshold time.Duration
	logger        ContextLogger
	metrics       MetricsFunc
}

func newRedisHook(slowThreshold time.Duration, logger ContextLogger, metrics MetricsFunc) *redisHook {
	return &redisHook{
		slowThreshold: slowThreshold,
		logger:        logger,
		metrics:       metrics,
	}
}

func (r *redisHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return next(ctx, network, addr)
	}
}

func (r *redisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		startTime := time.Now()
		err := next(ctx, cmd)
		duration := time.Since(startTime)

		r.logCmd(ctx, duration, []redis.Cmder{cmd}, err)
		r.recordMetrics(ctx, duration, []redis.Cmder{cmd}, err)
		return err
	}
}

func (r *redisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		startTime := time.Now()
		err := next(ctx, cmds)
		duration := time.Since(startTime)

		r.logCmd(ctx, duration, cmds, err)
		r.recordMetrics(ctx, duration, cmds, err)
		return err
	}
}

// logCmd 统一的结构化日志处理方法
func (r *redisHook) logCmd(ctx context.Context, duration time.Duration, cmds []redis.Cmder, err error) {
	// 准备结构化字段
	fields := LogFields{
		Command:  formatCmds(cmds),
		Duration: duration.Milliseconds(),
	}

	switch {
	// redis.Nil 是正常业务情况 (Key不存在)，不作为错误记录
	case err != nil && !errors.Is(err, redis.Nil):
		fields.Error = err.Error()
		r.logger.Log(ctx, loglevel.Error, MsgRedisFailed, fields)
	case duration > r.slowThreshold && r.slowThreshold != 0:
		r.logger.Log(ctx, loglevel.Warn, MsgSlowRedis, fields)
	default:
		r.logger.Log(ctx, loglevel.Debug, MsgRedisExecuted, fields)
	}
}

// recordMetrics 调用指标回调
func (r *redisHook) recordMetrics(ctx context.Context, duration time.Duration, cmds []redis.Cmder, err error) {
	if r.metrics == nil {
		return
	}

	// redis.Nil 是正常业务情况，不算错误
	metricsErr := err
	if errors.Is(err, redis.Nil) {
		metricsErr = nil
	}

	// 为每个命令单独记录指标
	for _, cmd := range cmds {
		r.metrics(ctx, extractCmdName(cmd), duration, metricsErr)
	}
}

// extractCmdName 从 Cmder 提取命令名 (如 GET, SET, HGET 等)
func extractCmdName(cmd redis.Cmder) string {
	return strings.ToUpper(cmd.Name())
}

// formatCmds 辅助函数：格式化并截断命令
func formatCmds(cmds []redis.Cmder) string {
	var sb strings.Builder
	for i, cmd := range cmds {
		if i > 0 {
			sb.WriteString("; ")
		}
		sb.WriteString(cmd.String())
		if sb.Len() > maxLogLength {
			sb.WriteString("... (truncated)")
			return sb.String()
		}
	}
	return sb.String()
}
