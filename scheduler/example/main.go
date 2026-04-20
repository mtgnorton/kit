package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	schedulerprom "gitlab.fx696.com/trade/kit/scheduler/prom"

	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
	"gitlab.fx696.com/trade/kit/scheduler"
)

type slogAdapter struct {
	logger *slog.Logger
}

func (s *slogAdapter) Log(ctx context.Context, level loglevel.Level, msg string, fields scheduler.LogFields) {
	attrs := []any{
		"scheduler", fields.Scheduler,
		"mode", fields.Mode,
		"job", fields.JobName,
		"spec", fields.Spec,
		"status", fields.Status,
		"duration_ms", fields.Duration,
		"lock_key", fields.LockKey,
		"slot_key", fields.SlotKey,
		"slot_id", fields.SlotID,
		"period_ms", fields.PeriodMs,
		"entry_id", fields.EntryID,
		"concurrent", fields.Concurrent,
		"error", fields.Error,
	}

	switch level {
	case loglevel.Debug:
		s.logger.DebugContext(ctx, msg, attrs...)
	case loglevel.Info:
		s.logger.InfoContext(ctx, msg, attrs...)
	case loglevel.Warn:
		s.logger.WarnContext(ctx, msg, attrs...)
	default:
		s.logger.ErrorContext(ctx, msg, attrs...)
	}
}

func main() {
	logger := &slogAdapter{
		logger: slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}

	s, err := scheduler.NewLocal(
		scheduler.WithName("demo-scheduler"),
		scheduler.WithLogger(logger),
		scheduler.WithMetrics(schedulerprom.DefaultMetrics(schedulerprom.WithNamespace("demo"))),
	)
	if err != nil {
		panic(err)
	}

	if err := s.Register(scheduler.Job{
		Name: "cache-refresh",
		Spec: "@every 5s",
		Handler: func(ctx context.Context) error {
			logger.logger.InfoContext(ctx, "refresh cache")
			return nil
		},
		Options: scheduler.NewJobOptions(
			scheduler.WithJobTimeout(2 * time.Second),
		),
	}); err != nil {
		panic(err)
	}

	if err := s.Trigger(context.Background(), "cache-refresh"); err != nil {
		panic(err)
	}

	manager := lifecycle.NewManager()
	manager.Register(s)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	if err := manager.Start(ctx); err != nil {
		panic(err)
	}
}
