package chain_test

import (
	"context"
	"errors"
	"fmt"

	"gitlab.fx696.com/trade/kit/chain"
)

// key 用于 context 的键，防止冲突
type key string

const userKey key = "user_name"

// ExampleChain_Finally 演示了如何构建包含日志记录和权限校验的中间件链
func ExampleChain_Finally() {
	// --- 定义中间件 ---

	// 1. 日志中间件：记录执行轨迹和错误
	loggingMiddleware := func(next chain.Job) chain.Job {
		return func(ctx context.Context) error {
			fmt.Println("[Log] start")
			err := next(ctx)
			if err != nil {
				fmt.Printf("[Log] error: %v\n", err)
			} else {
				fmt.Println("[Log] success")
			}
			return err
		}
	}

	// 2. 鉴权中间件：检查 Context 中是否有用户信息
	authMiddleware := func(next chain.Job) chain.Job {
		return func(ctx context.Context) error {
			user := ctx.Value(userKey)
			if user == nil {
				fmt.Println("[Auth] 🚫 拒绝访问")
				return errors.New("unauthorized")
			}
			fmt.Printf("[Auth] ✅ 用户 %s 通过\n", user)
			return next(ctx)
		}
	}

	// --- 定义核心业务 ---

	saveData := func(ctx context.Context) error {
		fmt.Println("   >>> 💾 正在保存数据...")
		return nil
	}

	// --- 构建链路 ---

	// 注册顺序：Log (最外层) -> Auth (内层)
	pipeline := chain.New(loggingMiddleware, authMiddleware)
	execute := pipeline.Finally(saveData)

	// --- 场景 1: 正常流程 (Context 中包含用户) ---
	fmt.Println("--- Case 1: 正常流程 ---")
	ctxSuccess := context.WithValue(context.Background(), userKey, "Admin")
	_ = execute(ctxSuccess)

	// --- 场景 2: 错误流程 (Context 中无用户，被 Auth 拦截) ---
	fmt.Println("\n--- Case 2: 鉴权失败 ---")
	ctxFail := context.Background()
	_ = execute(ctxFail)

	// Output:
	// --- Case 1: 正常流程 ---
	// [Log] start
	// [Auth] ✅ 用户 Admin 通过
	//    >>> 💾 正在保存数据...
	// [Log] success
	//
	// --- Case 2: 鉴权失败 ---
	// [Log] start
	// [Auth] 🚫 拒绝访问
	// [Log] error: unauthorized
}
