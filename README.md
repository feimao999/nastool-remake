<div align="center">
  <img src="./web/public/icon-512.png" alt="Nastool Remake" width="120" height="120" />
  <h1>Nastool Remake</h1>
  <p><strong>轻量、低占用的个人影音自动化与追番订阅平台</strong></p>

  <p>
    <a href="https://github.com/feimao999/nastool-remake/releases/latest">
      <img src="https://img.shields.io/github/v/release/feimao999/nastool-remake?style=flat-square&color=4f46e5&label=最新版本" alt="Latest Release" />
    </a>
    <a href="https://github.com/feimao999/nastool-remake/pkgs/container/nastool-remake">
      <img src="https://img.shields.io/badge/GHCR-amd64%20%7C%20arm64-0ea5e9?style=flat-square&logo=docker&logoColor=white" alt="Docker Multi-Arch" />
    </a>
  </p>
</div>

---

## ✨ 为什么选择 Nastool Remake

- **极低资源占用**：专为家用 NAS 与小主机常驻运行打造，启动快、内存占用极低，开箱即用。
- **更懂追番与合集的智能整理**：内置多规则解析与 AI 辅助识别，支持联网补充最新番剧信息，可应对复杂多季合集、分拆季（Part 2 / 下半季）、跨季集数偏移以及 OVA / 剧场版自动归入 `Specials (Season 0)`。
- **一站式追番与影视订阅**：深度适配 Mikan（蜜柑计划）与电影/剧集订阅，配套油猴脚本一键添加、字幕组与清晰度快捷过滤、实时 RSS 预览、三方缺集统计及可视化的订阅日历。
- **清爽现代的交互体验**：支持浅色/深色主题、可自定义首页看板模块、实时日志导出、海报图文推送通知以及在线一键备份与恢复，迁移设备省心省力。

---

## 🧩 核心功能

### 🎬 媒体库与下载器联动
- **媒体服务器**：支持接入 **Emby / Jellyfin**，在首页直观查看「正在观看」与「最新入库」，支持整理完成后**立即刷新**或**按每日指定时间定时刷新**媒体库。
- **下载器管理**：支持配置多个 **qBittorrent** 实例，提供下载完成自动监控转移、按标签隔离转移、仅拉取指定标签任务以降低负载，以及下载器离线后的自动冷却与重连机制。

### 🤖 智能识别与媒体整理
- **多层识别体系**：本地规则解析 + 中文数字兼容 + 自定义识别词 + AI 识别（支持 OpenAI / Claude / Gemini / Ollama，可自动获取模型列表），并可配合 Tavily 联网搜索减少冷门或新番误判。
- **复杂合集整体规划**：自动分析包含多季子目录、别名季、OVA / OAD 与剧场版的合集文件夹，精准匹配 TMDB 季集与 `Season 0` 特别篇，并自动在目录内生成易读的《文件夹内容说明.txt》。
- **灵活整理与刮削**：支持硬链接、移动、复制等多种转移方式，支持自动刮削 NFO 与海报、本地可调过期时间的 TMDB 识别缓存、未识别队列手动修正及目录实时监控同步。

### 📺 Mikan 追番、影视订阅与日历
- **Mikan 订阅**：支持自定义镜像域名、内置油猴脚本一键安装与推送、「仅订阅 / 订阅和下载」双模式、字幕组与画质快捷过滤、过滤结果实时预览、已下/会下/跳过/失败分类筛选。
- **影视订阅与通用 RSS**：支持按名称搜索并订阅电影或剧集、内置公开站点索引器、常用字幕组历史胶囊快捷填入、自定义 RSS 任务与推送记录管理。
- **自动核对与订阅日历**：支持每 6 天自动核对新番 TMDB 总集数（手动修改后自动锁定），并通过独立的「订阅日历」直观查看每日剧集与番剧首播安排。

### 🔔 消息通知与便捷运维
- **多渠道推送**：支持 **Telegram / ntfy / Webhook**，提供「海报图文」与「精简文本」两种风格，支持带海报效果的测试发送，以及下载器离线 15 分钟防刷屏提醒。
- **服务与日志**：独立「服务」控制台可查看各定时任务的准确执行时间并一键手动触发；实时日志支持按模块筛选（含精简 AI 日志开关）与一键导出排查文件。
- **备份恢复与安全登录**：支持一键导出配置与数据备份（可自选是否包含历史记录），恢复前自动留存快照；清爽单管理员账号体系，支持绑定 **Authentik** 单点登录并可关闭本地密码登录。

---

## 🚀 快速部署（Docker Compose）

在你的 NAS 或服务器上新建 `docker-compose.yml`（或直接使用本仓库根目录自带的 [docker-compose.yml](./docker-compose.yml)）：

```yaml
services:
  nastool-remake:
    image: ghcr.io/feimao999/nastool-remake:latest
    container_name: nastool-remake
    restart: unless-stopped
    ports:
      - "3000:3000"
    environment:
      - TZ=Asia/Shanghai
      - PORT=3000
      - DATA_DIR=/config
      # 设为 true 时禁用本地账号密码登录，仅允许已绑定的 Authentik 登录
      - DISABLE_LOCAL_LOGIN=false
    volumes:
      - ./config:/config
      # 按实际路径挂载下载目录与媒体库目录
      # - /path/to/downloads:/downloads
      # - /path/to/media:/media
```

### 启动与更新

```bash
# 1. 启动服务
docker compose up -d

# 2. 更新到最新版本
docker compose pull && docker compose up -d
```

启动后在浏览器访问 `http://<你的设备IP>:3000`，按页面引导设置管理员账号密码即可开始使用。

> **小提示**：
> - 如需修改访问端口，请同时调整 `docker-compose.yml` 中的 `PORT` 环境变量与 `ports` 映射后重启容器。
> - 如需使用「硬链接」实现零额外空间占用整理，请确保下载目录与媒体库目录位于宿主机同一存储池/挂载点下。

---

## ⚙️ 环境变量说明

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `TZ` | `Asia/Shanghai` | 容器时区（影响定时任务与日志时间显示） |
| `PORT` | `3000` | Web 服务监听端口 |
| `DATA_DIR` | `/config` | 配置、数据库与自动快照存放目录 |
| `DISABLE_LOCAL_LOGIN` | `false` | 设为 `true` 时关闭本地密码登录，仅保留 Authentik 登录 |
