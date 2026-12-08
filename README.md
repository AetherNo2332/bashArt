<p align="center">
  <img src="web/public/logo.svg" width="80" alt="bashArt logo">
</p>

<h1 align="center">bashArt</h1>

<p align="center">开源 AI 影视、短剧、无限画布与云端 Agent 创作平台</p>

<p align="center">
  <a href="https://github.com/AetherNo2332/bashArt">仓库主页</a> ·
  <a href="docs/content/docs/user-guide/getting-started.mdx">快速入门</a> ·
  <a href="docs/content/docs/overview/features.mdx">功能清单</a> ·
  <a href="docs/content/docs/backend/code-map.mdx">代码功能地图</a> ·
  <a href="SECURITY.md">安全策略</a>
</p>

> 项目处于快速迭代期，API、数据结构与模块边界持续演进。默认面向本地、个人或受控内网环境自部署；公开部署前请务必完成管理员账号、CORS、密钥与代理安全配置。

---

## 核心能力

- **小说到短剧自动化流水线与独立工作台**：支持文本分集拆解、角色/道具/场景资产提取、结构化分镜规划、逐段或并行视频生成（含首尾帧续接）、精修画布回写，以及剪映草稿与资产包导出（[短剧工作台](docs/content/docs/user-guide/short-drama.mdx)）。
- **无限画布与 3D 预演台**：提供多模态节点工作流（文本 / 图片 / 视频 / 音频 / 3D 预演）、姿势库、长表分镜编辑、时间线剪辑与成片合成导出；支持画布镜头进入 3D 场景摆场、机位编排、导出白模及深度参考图（[画布手册](docs/content/docs/user-guide/canvas.mdx) · [3D 预演台](docs/content/docs/user-guide/previs-editor.mdx)）。
- **双脑协同云端 Agent**：由独立 Node Pi Worker（`agent/`）承担会话树、上下文压缩与工具调用循环；Go 后端持有权威提交、权限/审批、额度计费、渠道路由与画布持久化校验（[Agent 使用说明](docs/content/docs/user-guide/agent.mdx)）。
- **电商视觉工作台与技能/插件中心**：内置商品分析、选品规划与详情生成链路（[电商工作台](docs/content/docs/user-guide/ecommerce.mdx)），支持通过插件包接入多类文本/图片/视频/音频模型与支付协议，并支持技能包管理与导入（[插件系统](docs/content/docs/plugins/plugin-system.mdx)）。
- **自部署管理后台与任务控制面**：涵盖多渠道模型接入与分组/分时/上下文 Token 计价、异步任务调度与日志追踪、本地/阿里云 OSS/腾讯云 COS 对象存储、系统公告与在线更新。

完整能力矩阵与约束以 [功能清单](docs/content/docs/overview/features.mdx) 为准。

---

## 仓库结构

```text
bashArt/
├── web/              # 前端：React 19 + TypeScript + Vite + Ant Design + Zustand + TanStack Query
├── backend/          # 后端：Go 1.25 + Gin + GORM（SQLite 本地 / PostgreSQL + Redis 部署）
├── agent/            # 云端 Agent 运行时：独立 Node Pi Worker 服务
├── plugin-packages/  # 模型、支付等可插拔协议扩展包
├── docs/             # 文档站：同域 /docs 构建与内容源
├── scripts/          # 本地启动、部署、校验与测试分片脚本
└── docker-compose*.yml
```

架构细化与后端源码映射见 [代码功能地图](docs/content/docs/backend/code-map.mdx) 与 [本地开发文档](docs/content/docs/backend/local-development.mdx)。

---

## 快速开始

### 环境要求

- [Go 1.25](https://go.dev/)：后端服务
- [Bun](https://bun.sh/)：前端、插件依赖与文档站
- Docker Compose：仅在使用容器化开发/部署时需要

### 宿主机启动

```bash
git clone https://github.com/AetherNo2332/bashArt.git
cd bashArt

# 使用 Git 忽略目录保存本地调试数据与 Go 构建缓存
mkdir -p .local/project-workbench-debug .local/cache/go-build .local/cache/go-mod

# 终端一：启动 Go 后端（默认监听 127.0.0.1:8080）
cd backend
CANVAS_BACKEND_ADDR=127.0.0.1:8080 \
CANVAS_BACKEND_DATA_DIR=../.local/project-workbench-debug \
GOCACHE=../.local/cache/go-build \
GOMODCACHE=../.local/cache/go-mod \
go run ./cmd/server

# 终端二：启动 Web 前端（默认监听 3000 并代理 /api -> 127.0.0.1:8080）
cd ../web
bun install --frozen-lockfile
bun run dev
```

Windows PowerShell 可直接在仓库根目录运行一键开发脚本：

```powershell
.\scripts\start-local.ps1
```

启动后访问 <http://localhost:3000>，首次进入请注册管理员账号并在后台配置上游模型渠道。如需调整前端 API 代理目标，可设置环境变量 `VITE_API_PROXY_TARGET`。

### Docker 本地构建与热更新

```bash
# 源码热更新开发模式（web: 3000, backend: 8080）
LOCAL_UID=$(id -u) LOCAL_GID=$(id -g) \
  docker compose -f docker-compose.dev.yml up --build

# 本地构建并试运行 release 镜像（仅暴露 web 3000）
docker compose -f docker-compose.local.yml up -d --build
```

端口冲突时可通过 `CANVAS_WEB_HOST_PORT` / `CANVAS_BACKEND_HOST_PORT` 调整；详细说明见 [Docker 部署](docs/content/docs/overview/docker.mdx)。

---

## 服务器部署

`bashArt` 发布独立命名空间镜像（`ghcr.io/aetherno2332/bashart-{backend,web,agent,docs}`，仓库迁移细则见 [MIGRATION.md](MIGRATION.md)）。

```bash
CANVAS_RELEASE=vX.Y.Z
curl -fsSL "https://raw.githubusercontent.com/AetherNo2332/bashArt/${CANVAS_RELEASE}/scripts/install-server-image.sh" \
  | sudo env CANVAS_IMAGE_TAG="${CANVAS_RELEASE}" REPOSITORY_REF="${CANVAS_RELEASE}" bash
```

如需基于自行修改的源码直接构建部署（不包含在线更新器 Host Updater）：

```bash
curl -fsSL https://raw.githubusercontent.com/AetherNo2332/bashArt/main/scripts/install-server.sh | sudo bash
```

部署拓扑（PostgreSQL、Redis、Agent Worker、`migrate` 与 Nginx 反向代理）及升级回退要求见 [生产部署](docs/content/docs/backend/production-deployment.mdx) 与 [系统更新文档](docs/content/docs/backend/system-update.mdx)。

---

## 安全边界

- 完成首个管理员注册后，公网环境应保持 `CANVAS_REGISTRATION_ENABLED=false`。
- 配置明确的 `CANVAS_CORS_ORIGINS`，避免公网使用通配符 `*`，并启用 HTTPS 与可信代理头。
- 后端默认拦截本机、内网与链路本地模型上游地址；开发调试时请仅通过 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 放行明确主机。
- 不要在 URL、日志或公开 Issue 中暴露用户 API Key、Cookie、数据库文件或 `.settings-key`。
- 后端 `8080` 端口应保留在容器/内网内部，仅通过反向代理对外暴露 Web 入口。

安全漏洞报告流程见 [`SECURITY.md`](SECURITY.md)。

---

## 文档导航与最小验证

### 文档导航

- [快速入门](docs/content/docs/user-guide/getting-started.mdx) · [功能清单](docs/content/docs/overview/features.mdx)
- [代码功能地图](docs/content/docs/backend/code-map.mdx) · [本地开发](docs/content/docs/backend/local-development.mdx)
- [数据库结构](docs/content/docs/backend/backend-database.mdx) · [HTTP API 合同](docs/content/docs/backend/http-api.mdx)
- [生产部署](docs/content/docs/backend/production-deployment.mdx) · [文档站部署](docs/content/docs/backend/docs-deployment.mdx)
- [待测试清单](docs/content/docs/progress/pending-test.mdx) · [更新日志](CHANGELOG.md) · [贡献指南](CONTRIBUTING.md)

### 验证命令

```bash
# 前端
cd web && bun run lint && bun run typecheck && bun run build

# 后端
cd backend && go test ./...

# 文档站
cd docs && bun run types:check
```

---

## 许可证

本项目基于 [MIT](LICENSE) 协议开源。历史起源与仓库迁移说明详见 [MIGRATION.md](MIGRATION.md)。
