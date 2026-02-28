package chain

import "context"

// Job 定义业务逻辑规范
type Job func(context.Context) error

// Wrapper 输入一个 Job，返回一个新的 Job
type Wrapper func(Job) Job

type Chain struct {
	wrappers []Wrapper
}

func New(w ...Wrapper) Chain {
	return Chain{wrappers: w}
}

// Finally 构建并返回最终的可执行 Job
func (c Chain) Finally(target Job) Job {
	// 反向遍历注册，保证先注册的中间件先执行
	for i := range c.wrappers {
		target = c.wrappers[len(c.wrappers)-i-1](target)
	}
	return target
}
