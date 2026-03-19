// errors.go — cronx 包的哨兵错误定义。
//
// 核心功能：集中定义所有可导出的错误常量，供调用方通过 errors.Is 进行判断。
// 系统定位：被 [cronx.Scheduler] 的 New / Register / Remove / Run 方法返回，调用方据此做分支处理。
//
// 错误分类：
//   - 配置校验类：ErrInvalidMode、ErrMutexRequired
//   - 注册校验类：ErrJobNameRequired、ErrSpecRequired、ErrHandlerRequired、ErrJobAlreadyExists、ErrStrictPeriodMode、ErrStrictPeriodSize
//   - 运行时类：ErrJobNotFound、ErrAlreadyStarted
package cronx

import "errors"

var (
	ErrInvalidMode      = errors.New("cronx: invalid mode")                                  // 传入了未知的 Mode 值
	ErrMutexRequired    = errors.New("cronx: redislock mutex is required in redislock mode") // redislock 模式下没有提供 Mutex 实现
	ErrJobNameRequired  = errors.New("cronx: job name is required")                          // Register/Remove 时 name 为空
	ErrSpecRequired     = errors.New("cronx: cron spec is required")                         // Register 时 cron 表达式为空
	ErrHandlerRequired  = errors.New("cronx: job handler is required")                       // Register 时 handler 为 nil
	ErrJobAlreadyExists = errors.New("cronx: job already exists")                            // 同名任务重复注册
	ErrJobNotFound      = errors.New("cronx: job not found")                                 // Remove 时任务名不存在
	ErrStrictPeriodMode = errors.New("cronx: strict period mode requires redislock mode")    // 严格周期模式需配合 ModeRedisLock 使用
	ErrStrictPeriodSize = errors.New("cronx: strict period requires period > 0")             // 严格周期值必须为正
	ErrAlreadyStarted   = errors.New("cronx: scheduler already started")                     // Run 被重复调用
)
