# Nastool Remake

极简、低占用的个人影音自动化与追番订阅平台（Go 单二进制 + React 内嵌重构版）。

## 核心功能

- **认证安全**：单管理员体系 + 原生 Authentik OIDC (`PKCE S256`) 绑定 + `DISABLE_LOCAL_LOGIN` 一键禁用密码登录。
- **媒体服务器与下载器**：支持 Emby / Jellyfin 仪表盘展示与内存限制海报中转；支持 qBittorrent 断线 15 分钟冷却与手动一键重连。
- **智能识别与文件整理**：规则解析 + 中文数字处理 + 自定义识别词 + AI 识别兜底（OpenAI / Claude / Gemini / Ollama + Tavily，支持自动拉取可用模型）+ 硬链接/移动/刮削 NFO 海报 + 合集 AI《文件夹内容说明.txt》+ `fsnotify` 目录监控。
- **影视订阅、Mikan 订阅与订阅日历**：支持直接手动/TMDB 匹配订阅、自定义巡检间隔（默认 120 分钟）、Mikan 油猴脚本一键推送、三方缺失集数检测，以及聚合电视剧/Mikan 首播日程的独立订阅日历。
- **运维与服务控制**：独立「服务」调度控制台、ntfy / Telegram / Webhook 通知（含下载器离线 15 分钟防刷屏去重）、在线 SQLite 热备份与校验恢复（可选含/不含历史，自动保留恢复前快照）、右下角 SSE 实时日志流与自定义 WEB 服务端口。

## Docker Compose 部署（推荐）

直接使用仓库根目录的 [docker-compose.yml](./docker-compose.yml)：

```bash
# 使用 GitHub Actions 发布的多架构镜像：
docker compose up -d

# 或在本地直接源码构建镜像：
docker compose up -d --build
```

启动后访问 `http://<你的NAS-IP>:3000` 完成首次管理员初始化即可。

> **提示**：如在网页「系统设置 -> 基础设置」中修改了 **WEB 服务端口**，请同步调整 `docker-compose.yml` 中的端口映射（或使用 `network_mode: host`）后重启容器。

## 开发环境运行

1. 构建前端并同步到 Go 内嵌目录：

   ```powershell
   cd web
   npm.cmd install
   npm.cmd run build:embed
   ```

2. 运行测试并启动后端服务（默认监听 `http://127.0.0.1:3000`）：

   ```powershell
   cd ..
   go test -count=1 ./...
   go run ./cmd/server
   ```

3. 前端热更新联调（可选）：同时开启后端后，在 `web/` 下运行 `npm.cmd run dev`，访问 `http://127.0.0.1:5173`。

## 环境变量

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `PORT` | `3000` | HTTP 监听端口（若在网页设置中保存过自定义 WEB 端口则以设置优先） |
| `DATA_DIR` | `./config`（容器内 `/config`） | 配置与 SQLite 数据、自动快照目录 |
| `DISABLE_LOCAL_LOGIN` | `false` | 设为 `true` 时禁用本地账密登录，仅允许 Authentik |

## 开发路线

详见 [PLAN.md](./PLAN.md)。
