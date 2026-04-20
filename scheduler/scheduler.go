package scheduler

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
)

type Scheduler struct {
	cfg  Config
	cron *cron.Cron

	mu   sync.RWMutex
	jobs map[string]*jobEntry

	runMu       sync.RWMutex
	scheduleCtx context.Context

	stopCh chan struct{}

	started      atomic.Bool
	shutdownOnce sync.Once

	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc

	wg sync.WaitGroup
}

var (
	_ lifecycle.Runnable = (*Scheduler)(nil)
	_ lifecycle.Cleaner  = (*Scheduler)(nil)
)

func validateConfig(cfg *Config) error {
	switch cfg.mode {
	case ModeLocal, ModeClustered:
	default:
		return ErrInvalidMode
	}

	if cfg.mode == ModeClustered && cfg.mutex == nil {
		return ErrMutexRequired
	}
	if cfg.clusterRunLockTTL <= 0 {
		cfg.clusterRunLockTTL = defaultClusterRunLockTTL
	}
	if cfg.clusterLockAcquireTimeout <= 0 {
		cfg.clusterLockAcquireTimeout = defaultClusterLockAcquireDelay
	}
	if cfg.shutdownTimeout <= 0 {
		cfg.shutdownTimeout = defaultShutdownTimeout
	}
	if strings.TrimSpace(cfg.clusterRunLockPrefix) == "" {
		cfg.clusterRunLockPrefix = defaultClusterRunLockPrefix
	}
	return nil
}

func newScheduler(cfg *Config) (*Scheduler, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}

	cronEngine := cron.New(
		cron.WithLocation(cfg.location),
		cron.WithParser(cfg.parser),
	)

	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())

	return &Scheduler{
		cfg:            *cfg,
		cron:           cronEngine,
		jobs:           make(map[string]*jobEntry),
		stopCh:         make(chan struct{}),
		shutdownCtx:    shutdownCtx,
		shutdownCancel: shutdownCancel,
	}, nil
}

func (s *Scheduler) Name() string {
	return s.cfg.name
}

func (s *Scheduler) Register(job Job) error {
	name := strings.TrimSpace(job.Name)
	spec := strings.TrimSpace(job.Spec)

	if name == "" {
		return ErrJobNameRequired
	}
	if spec == "" {
		return ErrSpecRequired
	}
	if job.Handler == nil {
		return ErrHandlerRequired
	}

	options := job.Options
	localConcurrency := normalizeLocalConcurrency(options.LocalConcurrency)
	if localConcurrency == "" {
		return ErrInvalidLocalConcurrency
	}
	if options.scheduledDedupSet && options.ScheduledDedupWindow <= 0 {
		return ErrScheduledDedupWindowInvalid
	}
	if options.ScheduledDedupWindow < 0 {
		return ErrScheduledDedupWindowInvalid
	}
	if options.ScheduledDedupWindow > 0 && s.cfg.mode != ModeClustered {
		return ErrScheduledDedupRequiresClustered
	}

	entry := &jobEntry{
		name:                  name,
		spec:                  spec,
		handler:               job.Handler,
		timeout:               options.Timeout,
		localConcurrency:      localConcurrency,
		clusterRunLockKey:     normalizeClusterRunLockKey(options.ClusterRunLockKey, s.cfg.clusterRunLockPrefix, name),
		clusterRunLockTTL:     normalizeDuration(options.ClusterRunLockTTL, s.cfg.clusterRunLockTTL),
		scheduledDedupWindow:  options.ScheduledDedupWindow,
		scheduledDedupLockTTL: normalizeScheduledDedupTTL(options.ScheduledDedupLockTTL, options.ScheduledDedupWindow),
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.jobs[name]; exists {
		return ErrJobAlreadyExists
	}

	cronID, err := s.cron.AddFunc(spec, func() {
		s.executeJob(entry)
	})
	if err != nil {
		return err
	}

	entry.cronEntryID = cronID
	s.jobs[name] = entry

	fields := entry.baseFields(s.cfg)
	fields.EntryID = int64(entry.cronEntryID)
	s.cfg.logger.Log(context.Background(), loglevel.Info, MsgJobRegistered, fields)
	return nil
}

func (s *Scheduler) Remove(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrJobNameRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.jobs[name]
	if !ok {
		return ErrJobNotFound
	}

	delete(s.jobs, name)
	s.cron.Remove(entry.cronEntryID)

	fields := entry.baseFields(s.cfg)
	fields.EntryID = int64(entry.cronEntryID)
	s.cfg.logger.Log(context.Background(), loglevel.Info, MsgJobRemoved, fields)
	return nil
}

func (s *Scheduler) Jobs() []JobInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	jobs := make([]JobInfo, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobs = append(jobs, job.info())
	}
	return jobs
}

func (s *Scheduler) Run(ctx context.Context) error {
	if !s.started.CompareAndSwap(false, true) {
		return ErrAlreadyStarted
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.runMu.Lock()
	s.scheduleCtx = ctx
	s.runMu.Unlock()

	s.cron.Start()
	s.cfg.logger.Log(ctx, loglevel.Info, MsgSchedulerStarted, LogFields{
		Scheduler: s.cfg.name,
		Mode:      string(s.cfg.mode),
	})

	select {
	case <-ctx.Done():
	case <-s.stopCh:
	}

	s.shutdown()
	s.cfg.logger.Log(ctx, loglevel.Info, MsgSchedulerStopped, LogFields{
		Scheduler: s.cfg.name,
		Mode:      string(s.cfg.mode),
	})
	return nil
}

func (s *Scheduler) Cleanup(_ context.Context) error {
	s.shutdown()
	return nil
}

func (s *Scheduler) Shutdown() {
	s.shutdown()
}

func (s *Scheduler) shutdown() {
	s.shutdownOnce.Do(func() {
		close(s.stopCh)
		s.shutdownCancel()
		s.cron.Stop()

		done := make(chan struct{})
		go func() {
			s.wg.Wait()
			close(done)
		}()

		timer := time.NewTimer(s.cfg.shutdownTimeout)
		defer timer.Stop()

		select {
		case <-done:
		case <-timer.C:
		}
	})
}

func (s *Scheduler) scheduleContext() context.Context {
	s.runMu.RLock()
	defer s.runMu.RUnlock()

	if s.scheduleCtx != nil {
		return s.scheduleCtx
	}
	return context.Background()
}
