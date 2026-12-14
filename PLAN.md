# Nastool Remake 重构计划书

> **项目定位**：基于现有 `nas-tools-new` 的核心能力重新打造的**极简、低占用、高颜值**个人影音自动化与追番管理平台。  
> **新项目目录**：`c:\Users\richa\Downloads\nastool-remake`  
> **老项目参考目录（只读借鉴逻辑）**：`c:\Users\richa\Downloads\nas-tools-new`

---

## 一、核心原则与目标

1. **新旧彻底隔离**：独立开新目录与新 Git 仓库；在新项目打磨完成并验证稳定前，原有 `nas-tools-new` 继续在生产环境正常运行。
2. **抛弃历史包袱**：不迁就旧版 `config.yaml` 与混乱的 `user.db` 老表结构，采用干净现代的数据库模型与精简配置（新项目会提供更完善的一键备份与恢复）。
3. **极致的轻量化**：
   - **Go 单二进制后端 + 内嵌前端静态资源（`embed.FS`）**，单 Docker 容器、单端口（默认 `3000`）运行；
   - 目标待机内存 **20 ~ 50 MB**，Docker 镜像体积 **20 ~ 40 MB**，冷启动 **< 1 秒**。
4. **逻辑精准移植，不做无效重复造轮子**：
   - 文件名解析、季集偏移、Mikan 规则、AI 识别、qBittorrent 断线 15 分钟冷却重连、备份热快照等已验证好用的业务思路，**直接参考老项目对应模块重写为 Go 实现**，同时大幅简化历史补丁。

---

## 二、技术栈选型

| 层级 | 选型方案 | 说明 |
| :--- | :--- | :--- |
| **后端语言** | **Go 1.22+** | 原生高并发协程、极低内存、无外部运行时依赖 |
| **Web 框架** | **Gin** 或 **Chi** + 原生 `net/http` | 轻量路由、中间件体系成熟、支持 SSE 实时日志/进度推送 |
| **数据库** | **SQLite（开启 WAL 模式）** | 推荐使用纯 Go 驱动 `modernc.org/sqlite`（免 CGO，方便 GitHub Actions 交叉编译 `amd64`/`arm64`） |
| **文件监听 & 定时** | `fsnotify` + `robfig/cron` | 负责目录实时同步（备用）与订阅/扫库定时调度 |
| **前端框架** | **React + TypeScript + Vite** | 现代生态成熟，开发体验与长期可维护性最佳 |
| **样式与组件** | **Tailwind CSS + shadcn/ui + Lucide Icons** | 参考 Overseerr / MoviePilot v2 的深色海报墙与毛玻璃卡片审美 |
| **数据请求与状态** | **TanStack Query (React Query)** | 自带异步加载、骨架屏状态、后台自动刷新与请求去重 |
| **打包交付** | **多阶段 Docker + Go `embed.FS`** | 前端 build 后直接打进 Go 二进制，无需单独部署前端容器 |

---

## 三、功能边界清单（保留 vs 裁剪）

### ✅ 保留并升级体验的核心功能

1. **认证与单人安全模式**
   - 单管理员账号体系（无多用户管理页面）。
   - **原生 Authentik (OIDC + PKCE) 绑定登录**：设置页一键绑定/解绑，校验唯一标识 `sub`，仅本人绑定的 Authentik 账号可登录。
   - **Docker 环境变量强制禁用本地登录**：`DISABLE_LOCAL_LOGIN=true` 时，登录页隐藏账密框且后端禁用密码登录接口，仅允许 Authentik。
2. **媒体服务器联动（接口抽象，首期实现 `Emby` + `Jellyfin`）**
   - 首页仪表盘**异步独立加载**：「我的媒体库」、「正在观看」、「最新入库」、数量统计与存储空间（媒体服务器休眠/离线时页面依然秒开，顶部展示在线绿灯/离线红灯）。
   - 内网海报安全中转代理 + **带 TTL 与大小上限的统一内存缓存**（不写硬盘、防内存暴涨）。
   - 整理入库完成后通知刷新媒体库；支持接收 Emby/Jellyfin Webhook 事件。
3. **下载器联动（接口抽象，首期实现 `qBittorrent`）**
   - 移植**断线 15 分钟冷却自动重连**逻辑（基于单调时钟），手动「测试连通」成功立即清除冷却，增加**一键手动重连**与明确中文离线提示。
   - 实时查看下载任务与上下行速率、下载模板管理（标签/分类/保存目录/暂停添加）。
4. **Mikan 动漫追番**
   - 原生油猴脚本一键推送（API Key 认证，页面内一键生成与复制安装脚本）。
   - Mikan RSS 解析、快捷预设 + 自定义正则过滤、TMDB 绑定、季集偏移（`offset`）与智能偏移。
   - 海报墙、追番日历、完结自动归档历史记录（默认 **120 分钟** 自动巡检一次）。
   - **新增体验**：**缺失集数检测**（直观对比 TMDB 总集数 vs 已下载记录 vs 媒体服务器已有集数，缺集高亮提醒）。
5. **影视订阅与通用 RSS（无冗余推荐榜单）**
   - 直接通过「添加订阅」手动/TMDB 匹配添加电影或电视剧订阅，展示媒体库入库状态与逐集缺失情况。
   - **通用/自定义 RSS 订阅**（XML/JSON RSS 定时巡检，默认 **120 分钟**；匹配识别与过滤规则后推送 qBittorrent；保留清晰接口，后续若需接 Jackett/Prowlarr 可平滑扩展）。
6. **媒体识别、AI 增强与文件整理**
   - 借鉴老项目核心电影/剧集文件名解析规则 + 中文数字转换（如 `第十二集` → `12`）+ 自定义识别词。
   - **AI 识别引擎**：支持 OpenAI / Claude / Gemini / 本地兼容接口（Ollama 等）+ 联网搜索/Tavily 回退 + 智能季集偏移 + 合集结构 `.txt` 说明文件生成。
   - 文件转移（硬链接、软链接、复制、移动）+ 二级分类规则 + 手动识别（未识别列表处理）+ 转移历史记录 + NFO/海报刮削。
7. **目录同步（备用保留）**
   - 基于 `fsnotify` 的轻量目录变动监听 + 定时扫描兜底，按目录规则自动识别并整理入库。
8. **消息通知**
   - 首期支持 **ntfy / Telegram / 自定义 Webhook**，**支持下载器离线通知防刷屏去重**（同一离线故障在冷却期内不重复轰炸）。
9. **系统运维与迁移备份**
   - **一键备份与恢复**：可选开关「包含历史记录」、SQLite 原生在线热备份、恢复前 Zip 安全校验（防路径穿越）与**自动恢复前快照**。
   - 实时日志流（SSE 实时滚动、支持按级别筛选）与定时任务控制台（可查看下次执行时间、手动立即触发）。

### ❌ 明确砍掉的历史冗余（不移植）

- 所有 **PT 站点相关功能**：站点签到、刷流任务、自动删种、站点统计、Cookie/验证码/OCR、加密 `user.sites.bin` 与闭源 `.so/.pyd`；
- 多用户系统、权限分配、插件市场；
- `rclone` / `fuse3` 网盘挂载、`redis` / `pymongo` / `influxdb`、Plex / Transmission（下载器与媒体服务器保留接口抽象，以后想加再加）。

---

## 四、老项目核心逻辑参考地图（移植对照）

开发时可直接查阅 `c:\Users\richa\Downloads\nas-tools-new` 中的下列已验证实现，将核心业务逻辑转写为 Go：

| 新模块 | 老项目参考位置 | 重点借鉴逻辑 |
| :--- | :--- | :--- |
| Authentik OIDC + 禁用本地登录 | `web/backend/authentik.py`, `web/main.py` | Discovery 缓存、PKCE `S256`、`state`/`nonce`、单 `sub` 绑定校验、`NASTOOL_DISABLE_LOCAL_LOGIN` |
| 下载器重连冷却 & qB | `app/downloader/downloader.py`, `app/downloader/client/qbittorrent.py` | 15 分钟单调时钟冷却、离线不缓存失败客户端、手动测试清冷却 |
| Emby / Jellyfin 客户端 | `app/mediaserver/client/emby.py`, `jellyfin.py` | Views / Resume / Latest / 剧集存在性检查 / 刷新路径逻辑 |
| Mikan 追番 & 油猴 | `app/mikan.py` | RSS 订阅项字段、规则匹配、TMDB 绑定、集数记录与偏移 |
| AI 辅助识别 & 联网 | `app/helper/openai_helper.py` | OpenAI/Claude/Gemini/本地接口统一适配、联网回退、Prompt 结构 |
| 识别与整理刮削 | `app/media/`, `app/filetransfer/`, `app/sync/` | 命名规则占位符、硬链接/移动逻辑、二级分类策略、NFO 刮削 |
| 备份与恢复 | `web/action.py` (`backup`, `__restory_backup`) | 可选历史表裁剪、`VACUUM`、Zip 校验、自动恢复前快照 |

---

## 五、分阶段开发路线（Milestone 0 ~ 6）

### Phase 0：开发机准备与工程骨架（第 1 步）
- **前提检查**：当前机器已有 `Node v26.15.0`，尚未安装 `Go`（启动新对话时先安装 Go 1.22+，或准备 Docker Buildx）。
- 初始化 `nastool-remake` 目录结构：
  ```text
  nastool-remake/
  ├── cmd/server/          # 程序入口，内嵌前端 dist 并启动 HTTP + 调度器 + 目录监控
  ├── internal/
  │   ├── config/          # 环境变量 + SQLite 系统配置加载
  │   ├── db/              # SQLite WAL 初始化、迁移脚本、数据模型
  │   ├── auth/            # 本地登录、JWT/Session Cookie、Authentik OIDC
  │   ├── media/           # Emby / Jellyfin 统一接口与实现、海报 TTL 缓存代理
  │   ├── downloader/      # Downloader 接口与 qBittorrent 实现（含 15 分钟重连冷却）
  │   ├── mikan/           # Mikan 追番、油猴脚本、缺集检测
  │   ├── subscribe/       # TMDB 探索/搜索、电影/电视剧/通用 RSS 订阅
  │   ├── recognizer/      # 规则解析 + 中文数字 + AI 多服务商识别
  │   ├── transfer/        # 文件整理、二级分类、刮削、目录同步 (fsnotify)
  │   ├── notify/          # ntfy / Telegram / Webhook 通知与离线去重
  │   ├── backup/          # Zip 热备份与校验恢复
  │   └── api/             # REST API 路由 + SSE 实时日志/进度
  ├── web/                 # React + TypeScript + Vite + Tailwind + shadcn/ui 前端源码
  ├── Dockerfile           # 多阶段构建（Node build -> Go build -> alpine 极简镜像）
  ├── docker-compose.yml   # 生产部署模板
  └── PLAN.md              # 本计划书
  ```
- 验收标准：Go 编译出单文件可同时吐出 `/api/health` 与前端 Hello 页面。

### Phase 1：数据库底座 + 认证体系 + 前端框架外壳
- 完成 SQLite WAL 数据库初始化与自动迁移。
- 实现单管理员账密 + `DISABLE_LOCAL_LOGIN` 环境变量开关 + Authentik OIDC 登录与绑定解绑。
- 搭建现代 UI 外壳：深色/浅色主题切换、桌面侧边栏 + 手机端底部导航 + PWA Manifest、设置页分 Tab 骨架。

### Phase 2：Emby / Jellyfin + qBittorrent + 首页仪表盘
- 接入 Emby & Jellyfin 客户端、海报 TTL 缓存中转代理、顶部在线状态指示。
- 接入 qBittorrent（含 15 分钟冷却自动重连与一键重连）。
- 完成首页仪表盘：异步骨架屏展示媒体库、正在观看、最新入库、下载速度与磁盘空间。

### Phase 3：媒体识别（规则 + AI）+ 文件整理 + 目录同步
- 实现规则解析 + AI 识别引擎（OpenAI / Claude / Gemini / Ollama + 联网回退）。
- 实现硬链接/软链接/复制/移动、二级分类、刮削（NFO + 海报）、手动识别页、整理历史页。
- 接入 `fsnotify` 目录同步备用功能。

### Phase 4：Mikan 动漫追番 + 缺失集数检测 + 影视订阅与通用 RSS
- 实现 Mikan 追番（新版油猴脚本与 API Key、快捷/自定义规则过滤、智能季集偏移、追番日历、**TMDB 总集数 vs 已下/已入库缺集高亮**，默认 120 分钟巡检）。
- 实现影视订阅与通用 RSS 订阅管理（通过「添加订阅」添加电影/电视剧订阅与通用 RSS 定时巡检，对比媒体库存在性与缺集后自动推送下载）。

### Phase 5：通知中心 + 备份恢复 + 实时日志 + UI 抛光
- 实现 ntfy / Telegram / Webhook 通知（含下载器离线防刷屏去重）。
- 实现一键备份恢复（可选历史、恢复前校验与快照）。
- 右下角悬浮实时日志/任务进度条（SSE）与移动端交互细节打磨。

### Phase 6：测试、Docker 镜像与 GitHub CI 发布
- 补全 Go 单元测试 + 前端构建检查。
- 配置 `.github/workflows` 自动构建多架构 `ghcr.io` 镜像并发布 Release，配合 `docker-compose.yml` 正式上线替换。

---

## 六、新对话快速召唤模板（复制即可用）

等你新开一个对话（建议在 IDE 里直接打开 `c:\Users\richa\Downloads\nastool-remake` 文件夹），把下面这段话发过去即可：

> 请先阅读当前目录下的 `PLAN.md`（需要查阅老项目逻辑时参考 `c:\Users\richa\Downloads\nas-tools-new`）。  
> 现在开始执行 **Phase 0**：请先帮我检查/确认本机 Go 和 Node 环境，然后初始化完整的 Go + React(Vite + Tailwind + shadcn/ui) 项目骨架、`go.mod`、`Dockerfile`、`docker-compose.yml` 以及内嵌前端静态资源的最小可运行服务，并验证编译通过。我们每完成一个 Phase 再推进下一个。
