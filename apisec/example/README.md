# apisec 闭环 demo

这个 demo 是一个完整闭环：

- 后端：Go（`main.go`）
- 前端：浏览器页面 + TypeScript 脚本（全部放在 `web/`）

覆盖流程：

1. 登录签发 `UserSecret`
2. `sign` 模式请求验签
3. 重放请求拦截
4. `encrypt` 模式请求（前端加密、后端解密）
5. Secret 轮换
6. 旧 Secret 1 分钟宽限验证
7. 公共接口（`uid=0`）调用

其中 `sign` 模式示例已改为：

- 业务参数放在 JSON body
- 签名元数据放在 Header（`X-ApiSec-*`）

## 运行步骤

### 1) 启动后端

```bash
go run ./apisec/example
```

后端默认监听：`http://127.0.0.1:18080`

### 2) 打开浏览器页面（推荐）

访问：

`http://127.0.0.1:18080/`

页面内已集成 WebCrypto（签名 + AES-GCM 加密），可直接点按钮跑完整闭环。

### 3) 运行前端(TypeScript 脚本，可选)

详见：

[`apisec/example/web/README.md`](/Users/mtgnorton/Coding/go/src/github.com/mtgnorton/k/apisec/example/web/README.md)
