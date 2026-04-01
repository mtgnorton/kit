// Package main 演示在 go-zero 风格分层架构中如何正确使用 apperr / apiresp 处理错误。
//
// go-zero 典型分层：
//
//	errs（错误核心模块）← 所有层共享
//	model（数据访问层）→ logic（业务逻辑层）→ handler（HTTP 传输层）
//	svc（服务上下文 / 依赖注入容器）
//	独立领域模块（如 finance）→ 被 logic 调用
//
// 每层的错误处理规则：
//   - model 层：返回原始错误或用 errors.Wrap 添加上下文，不打业务码
//   - 独立模块：只依赖 apperr，用自己的错误码，不依赖 apiresp
//   - logic 层：用 apperr.New / apperr.Wrap 打上业务错误码，或用 errs 便捷方法
//   - handler 层：调用 apiresp.Result 渲染响应，不自己处理错误逻辑
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/cockroachdb/errors"
	"gitlab.fx696.com/trade/kit/apiresp"
	"gitlab.fx696.com/trade/kit/apperr"
)

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// errs 模块 —— 内聚的错误核心（实际项目中是独立的 internal/errs 包）
//
// 职责：
//   1. 定义项目所有业务错误码常量
//   2. 定义项目 Catalog（错误码 → 展示文案的映射）
//   3. 提供高频错误的便捷构造函数，减少 logic 层的样板代码
//
// 依赖：只依赖 apperr + apiresp，被 logic/handler 层引用
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

// ---- 业务错误码（注册模式：一行同时绑定 Code + MessageKey）----

var BizCatalog = apiresp.MapCatalog{}

func defineBiz(code int, msgKey string) apperr.Code {
	c := apperr.Code(code)
	BizCatalog[c] = apiresp.Descriptor{MessageKey: msgKey}
	return c
}

var (
	CodeUserNotFound        = defineBiz(404001, "user_not_found")       // 用户不存在
	CodeOrderExpired        = defineBiz(400002, "order_expired")        // 订单已过期
	CodeBalanceInsufficient = defineBiz(400003, "balance_insufficient") // 余额不足
	CodeAmountNegative      = defineBiz(400004, "amount_negative")      // 金额为负
	CodeAmountOverflow      = defineBiz(400005, "amount_overflow")      // 金额溢出
)

// FullCatalog 合并通用 + 业务 Catalog，在启动时一次性构建
var FullCatalog = apiresp.MergeCatalogs(apiresp.CommonCatalog, BizCatalog)

// ---- 便捷构造函数（减少 logic 层样板代码）----

func WrapDB(err error, msg string) error {
	return apperr.Wrap(apiresp.CodeDBError, errors.Wrap(err, msg))
}

func WrapCache(err error, msg string) error {
	return apperr.Wrap(apiresp.CodeCacheError, errors.Wrap(err, msg))
}

func WrapExternal(err error, msg string) error {
	return apperr.Wrap(apiresp.CodeExternalService, errors.Wrap(err, msg))
}

// HandleModelErr 快捷处理 model 的查询错误：
// 如果是 ErrNotFound，返回指定的业务错误码；
// 如果是其他错误，包装为 DB 系统错误。
func HandleModelErr(err error, notFoundCode apperr.Code) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return apperr.New(notFoundCode)
	}
	// 依赖自动附带的堆栈信息（cockroachdb/errors），无需手写附加 msg
	return apperr.Wrap(apiresp.CodeDBError, err)
}

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// finance 模块 —— 独立的领域模块（实际项目中是 internal/finance 包）
//
// 特点：
//   - 自包含：有自己的校验逻辑、计算规则
//   - 只依赖 apperr，不依赖 apiresp（不关心 HTTP）
//   - 返回带 code 的 error，调用方无需再包装
//   - logic 层直接透传 finance 返回的 error 即可
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

// Amount 表示金额（单位：分），避免浮点精度问题
type Amount int64

const MaxAmount Amount = 100_000_000_00 // 1 亿元上限

// NewAmount 创建金额，带校验。
func NewAmount(cents int64) (Amount, error) {
	if cents < 0 {
		return 0, apperr.New(CodeAmountNegative)
	}
	if Amount(cents) > MaxAmount {
		return 0, apperr.New(CodeAmountOverflow)
	}
	return Amount(cents), nil
}

// Add 金额相加，检查溢出。
func (a Amount) Add(b Amount) (Amount, error) {
	result := a + b
	if result > MaxAmount {
		return 0, apperr.New(CodeAmountOverflow)
	}
	return result, nil
}

// DeductBalance 扣减余额。
// balance 和 cost 都是分。
func DeductBalance(balance, cost Amount) (Amount, error) {
	if cost > balance {
		// ✅ 模块内的业务判定：余额不足，直接返回业务码
		return 0, apperr.New(CodeBalanceInsufficient)
	}
	remaining, err := NewAmount(int64(balance - cost))
	if err != nil {
		return 0, err // 透传校验错误
	}
	return remaining, nil
}

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// model 层 —— 数据访问
//
// go-zero 的 model 层在查无记录时返回 ErrNotFound（类似 sql.ErrNoRows），
// 而不是返回 nil。logic 层需要区分“查无记录”和“系统异常”。
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

// ErrNotFound 模拟 go-zero 的 model.ErrNotFound
var ErrNotFound = errors.New("record not found")

type UserModel struct{}

type User struct {
	Name    string
	Balance Amount // 余额（分）
}

func (m *UserModel) FindOne(ctx context.Context, id int64) (*User, error) {
	switch id {
	case 404:
		return nil, ErrNotFound
	case 500:
		return nil, errors.New("connection refused: mysql:3306")
	case 1:
		return &User{Name: "张三", Balance: 5000}, nil // 50 元
	case 2:
		return &User{Name: "李四", Balance: 100_000}, nil // 1000 元
	default:
		return &User{Name: fmt.Sprintf("user_%d", id), Balance: 10000}, nil
	}
}

type OrderModel struct{}

type Order struct {
	Status string
	Price  Amount // 价格（分）
}

func (m *OrderModel) FindByUserID(ctx context.Context, userID int64) (*Order, error) {
	switch userID {
	case 1:
		return &Order{Status: "active", Price: 9999}, nil // 99.99 元，超过余额
	case 2:
		return &Order{Status: "active", Price: 5000}, nil // 50 元
	case 3:
		return nil, errors.New("redis timeout")
	default:
		return &Order{Status: "active", Price: 1000}, nil
	}
}

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// svc 层 —— 服务上下文（依赖注入容器）
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

type ServiceContext struct {
	UserModel  *UserModel
	OrderModel *OrderModel
	Renderer   *apiresp.Renderer
}

func NewServiceContext() *ServiceContext {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))

	renderer := apiresp.NewRenderer(
		apiresp.WithCatalog(FullCatalog),
		apiresp.WithUnknownError(apiresp.CodeInternal, http.StatusInternalServerError, "server error"),
		apiresp.WithLoggerCaller(true),
		apiresp.WithLogger(func(ctx context.Context, event apiresp.LogEvent) {
			if event.Success || !event.System {
				return
			}
			logger.ErrorContext(ctx, "system error",
				slog.Int("code", int(event.Code)),
				slog.Int("http_status", event.HTTPStatus),
				slog.String("msg", event.Msg),
				slog.String("caller", event.Caller),
				slog.String("error", fmt.Sprintf("%+v", event.Err)),
			)
		}),
	)

	return &ServiceContext{
		UserModel:  &UserModel{},
		OrderModel: &OrderModel{},
		Renderer:   renderer,
	}
}

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// logic 层 —— 业务逻辑
//
// 调用 model（数据）和 finance（领域模块），编排业务流程
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

type PayOrderLogic struct {
	ctx    context.Context
	svcCtx *ServiceContext
}

func NewPayOrderLogic(ctx context.Context, svcCtx *ServiceContext) *PayOrderLogic {
	return &PayOrderLogic{ctx: ctx, svcCtx: svcCtx}
}

// PayOrderResult 支付结果
type PayOrderResult struct {
	UserName  string `json:"user_name"`
	OrderCost string `json:"order_cost"`
	Remaining string `json:"remaining"`
}

func (l *PayOrderLogic) PayOrder(userID int64) (*PayOrderResult, error) {
	// 1. 查询用户
	user, err := l.svcCtx.UserModel.FindOne(l.ctx, userID)
	if err != nil {
		// ✅ 用 errs 提供的高阶函数，一行搞定"查无记录"和"系统异常"的分发，无需拼接错误字符串
		return nil, HandleModelErr(err, CodeUserNotFound)
	}

	// 2. 查询订单
	order, err := l.svcCtx.OrderModel.FindByUserID(l.ctx, userID)
	if err != nil {
		return nil, HandleModelErr(err, CodeOrderExpired)
	}

	// 3. 调用 finance 模块扣减余额
	//    ✅ finance 模块返回的 error 已经带了正确的 code，logic 层直接透传
	remaining, err := DeductBalance(user.Balance, order.Price)
	if err != nil {
		return nil, err // ← 直接透传，不需要再 Wrap
	}

	return &PayOrderResult{
		UserName:  user.Name,
		OrderCost: fmt.Sprintf("%.2f 元", float64(order.Price)/100),
		Remaining: fmt.Sprintf("%.2f 元", float64(remaining)/100),
	}, nil
}

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// handler 层 —— HTTP 层
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

func PayOrderHandler(svcCtx *ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := int64(2) // 模拟
		l := NewPayOrderLogic(r.Context(), svcCtx)
		data, err := l.PayOrder(userID)
		status, resp := apiresp.Result(svcCtx.Renderer, r.Context(), data, err)
		fmt.Printf("  HTTP %d | code=%d msg=%q data=%+v\n",
			status, resp.Code, resp.Msg, resp.Data)
	}
}

// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
// main —— 启动 & 演示
// ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

func main() {
	svcCtx := NewServiceContext()

	fmt.Println("=== go-zero 风格错误处理示例（含 finance 领域模块）===")

	scenarios := []struct {
		name   string
		userID int64
	}{
		{"支付成功（李四，余额充足）", 2},
		{"余额不足（张三，50元 < 99.99元）", 1},
		{"用户不存在", 404},
		{"数据库异常", 500},
		{"缓存异常（订单查询）", 3},
	}

	for _, s := range scenarios {
		fmt.Printf("\n>>> %s (userID=%d)\n", s.name, s.userID)

		l := NewPayOrderLogic(context.Background(), svcCtx)
		data, err := l.PayOrder(s.userID)

		status, resp := apiresp.Result(svcCtx.Renderer, context.Background(), data, err)
		fmt.Printf("  HTTP %d | code=%d msg=%q data=%+v\n",
			status, resp.Code, resp.Msg, resp.Data)
	}

	fmt.Println("\n=== 结束 ===")
}
