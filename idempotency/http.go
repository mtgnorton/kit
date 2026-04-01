/*
核心功能：定义 idempotency 模块在 HTTP 场景下的协议常量。
系统定位：
  - HTTP Handler / Middleware 通过这些常量读取请求头。
  - 业务服务启动代码可复用这些常量声明 CORS 允许头。

调用链：HTTP 请求 -> [idempotency/http] -> 业务中间件 -> Service。
输入/输出：无输入；输出为稳定的 HTTP 协议常量。
*/
package idempotency

const (
	// HeaderKey 是客户端传递业务幂等键的 HTTP 请求头。
	HeaderKey = "Idempotency-Key"
)
