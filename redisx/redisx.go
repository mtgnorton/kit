package redisx

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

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

	cli.AddHook(newRedisHook(slowThreshold, logger))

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
}

func newRedisHook(slowThreshold time.Duration, logger ContextLogger) *redisHook {
	return &redisHook{
		slowThreshold: slowThreshold,
		logger:        logger,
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
		return err
	}
}

func (r *redisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		startTime := time.Now()
		err := next(ctx, cmds)
		duration := time.Since(startTime)

		r.logCmd(ctx, duration, cmds, err)
		return err
	}
}

// logCmd 统一的结构化日志处理方法
func (r *redisHook) logCmd(ctx context.Context, duration time.Duration, cmds []redis.Cmder, err error) {
	// 准备结构化字段
	fields := map[string]interface{}{
		FieldCommand:  formatCmds(cmds),
		FieldDuration: duration.Milliseconds(),
	}

	switch {
	// redis.Nil 是正常业务情况 (Key不存在)，不作为错误记录
	case err != nil && !errors.Is(err, redis.Nil):
		fields[FieldError] = err.Error()
		r.logger.Log(ctx, LevelError, MsgRedisFailed, fields)
	case duration > r.slowThreshold && r.slowThreshold != 0:
		r.logger.Log(ctx, LevelWarn, MsgSlowRedis, fields)
	default:
		r.logger.Log(ctx, LevelDebug, MsgRedisExecuted, fields)
	}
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
