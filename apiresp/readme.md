
## 错误处理最佳实践
### 使用第三方库 "github.com/cockroachdb/errors",以下errors除非直接说明,否则就是指"github.com/cockroachdb/errors" 

### 核心原则
 - 尽早返回（Guard Clauses）： 遇到错误立即返回，避免嵌套。
 - 处理一次（Handle Once）： 错误要么被记录（Log），要么被返回（Return）。禁止 Log 后再 Return，这会导致日志重复。
 
### 场景与创建

1. 简单错误（自动携带堆栈）
  - 直接使用库函数，创建时即捕获当前堆栈。
  - 代码：`return errors.New("错误信息")`
  
2. Sentinel Error（少而精）
  - 定义： 使用标准库定义全局变量（堆栈在此时并不重要）。
  - `var ErrNotFound = errors.New("not found")`
  - 使用（关键）： 返回时使用 `errors.WithStack` 标记发生的上下文。
  - 代码：`return errors.WithStack(ErrNotFound)`
  - 匹配： 调用方依然使用 `errors.Is(err, ErrNotFound)`。
  
3. 需要携带结构化信息
    - 方案 A (推荐)： 使用自定义 error type（用于逻辑判断字段）
  调用方需获取字段（如 ID, Path
      ```go
      type OpError struct {
          Op   string
          Err  error
      }
      func (e OpError) Error() string { return e.Op + ": " + e.Err.Error() }
      func (e OpError) Unwrap() error { return e.Err }
      
      // 使用错误
      // return errors.WithStack(&OpError{Op: "read", Err: err})
      ```
    - 方案 B (仅用于打印日志)： 使用 `errors.WithDetail` 附加键值对信息（仅在打印日志时显示，无法通过代码提取字段）。
  代码：`return errors.WithDetail(err, "file_id", "123")`

4. 多个并列错误
  - 使用 `errors.CombineErrors(err1, err2)`。
  - 它兼容标准库 `errors.Join`，但对堆栈打印的支持更好。
  
### 传递 (Propagation)
- 不添加上下文：
  - 直接 `return err`。由于底层已经有了堆栈，这里不需要额外操作。
- 添加上下文：
  - 使用 `errors.Wrap(err, "上下文信息")` 或 `errors.Wrapf(err, "ID %d: fail", id)`。
  
### 处理 (Handling)
在业务边界层（Handler/Controller）统一处理：
1. 逻辑判断：
 依然使用 `errors.Is(err, target)` 和 `errors.As(err, &target)`。
 该库完全兼容标准库的解包逻辑。
2. 响应与日志（关键差异点）：
 对外响应： 根据 Is/As 结果映射 HTTP 状态码/错误码。
 日志记录： 必须使用 `%+v` 格式化动词。
 效果： `%+v` 会打印出 verbose 模式，包含完整的调用堆栈 (Stack Trace)、源码行号以及每一层 Wrap 的上下文消息。

### 代码速查模板

```go
import  "github.com/cockroachdb/errors"
func Repo() error {
    // 1. 产生错误：自动带堆栈
    return errors.New("db error")
}
func Service() error {
    err := Repo()
    if err != nil {
        // 2. 包装上下文：自动保留堆栈并追加信息
        return errors.Wrap(err, "service query failed")
    }
    // 3. 返回 Sentinel：附加当前堆栈
    return errors.WithStack(ErrNotFound)
}
func Handler() {
    err := Service()
    if err != nil {
        if errors.Is(err, ErrNotFound) {
            // handle 404
            return
        }
        // 4. 统一打印：使用 %+v 输出完整堆栈详情
        log.Printf("Internal Error: %+v", err)
        // handle 500
    }
}
```