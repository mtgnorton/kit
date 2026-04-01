# apisec 前端（web）

本目录包含所有前端相关内容：

- `index.html`：浏览器交互页面（推荐）
- `frontend.ts`：TypeScript 闭环脚本（可选）
- `package.json` / `tsconfig.json`：前端脚本运行配置

说明：`default/protected/sign` 已采用“body 业务参数 + `X-ApiSec-*` Header 签名元数据”模式。

## 浏览器页面

1. 启动后端：

```bash
go run ./apisec/example
```

2. 访问：

`http://127.0.0.1:18080/`

## TypeScript 脚本（可选）

推荐（Node 22+，无需安装依赖）：

```bash
node --experimental-strip-types apisec/example/web/frontend.ts
```

或在本目录使用 `tsx`：

```bash
cd apisec/example/web
npm install
npm run client
```
