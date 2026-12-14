# Nastool Remake

极简、低占用的个人影音自动化与追番管理平台（Go 单二进制 + React 内嵌重构版）。

## 开发环境运行

1. 构建前端并同步到 Go 内嵌目录：

   ```powershell
   cd web
   npm.cmd install
   npm.cmd run build:embed
   ```

2. 启动后端服务（默认监听 `http://127.0.0.1:3000`）：

   ```powershell
   cd ..
   go run ./cmd/server
   ```

3. 前端热更新联调（可选）：同时开启后端后，在 `web/` 下运行 `npm.cmd run dev`，访问 `http://127.0.0.1:5173`。

## 环境变量

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `PORT` | `3000` | HTTP 服务端口 |
| `DATA_DIR` | `./config`（容器内 `/config`） | 配置与 SQLite 数据目录 |
| `DISABLE_LOCAL_LOGIN` | `false` | 设为 `true` 时禁用本地账密登录，仅允许 Authentik |

## 进度路线

详见 [PLAN.md](./PLAN.md)。
