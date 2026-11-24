# 移植交接摘要

本文件面向**接手继续做的人**。它只回答三件事：现在到哪一步、哪些能直接用、下一步从哪开始。

追踪产物都在本目录：

| 文件 | 用途 |
| --- | --- |
| `source-baseline.md` | 官方 v1.8.6 基线与 Studio 二开差异清点 |
| `api-data-map.md` | API / 数据表对照 |
| `feature-matrix.csv` | 53 项功能逐条状态（由脚本生成，路径逐条校验存在性） |
| `validation-log.md` | 每一轮的实现与验证记录（含失败与更正） |
| `release-readiness.md` | 发布就绪状态、未验证清单、上线门槛 |
| `runbook.md` | 迁移与切换操作手册 |

## 1. 分支与基线

- 工作分支：`codex/studio-world-model-port`，起点 `0fa00589e`（world-model）。
- 迁移版本：`CurrentSchemaVersion = 129`；主账本 + 独立 `yingce_schema_migrations` 两套。
- 二开迁移 v111–v117，上游缺口 v118–v129。

## 2. 已经可以直接用的部分

| 能力 | 入口 | 备注 |
| --- | --- | --- |
| 真实数据迁移 | `backend/cmd/migrate-studio`（inspect/plan/import/verify） | 真实 172 表副本已验证，169 表逐行 0 差异 |
| 邀请码 | `auth/invitations.go` + `handler/invitations.go` + 4 条管理路由 | 注册网关按 `CANVAS_INVITATION_REQUIRED` 生效 |
| 内容审核 | `app/moderation.go` + `handler/moderation.go` + 12 条路由 | 隔离同时阻断读取与上游交付；证据读取记事件 |
| 会员 | `app/membership.go` + `handler/membership.go` + 6 条路由 | 支付发放会员未移植 |
| 存储可靠性 | 原子写、磁盘准入、分片幂等头 | |
| 认证邮件限流 | IP 3 次/分、60 秒冷却、全站 100/时 1000/24 时 | |
| 图片用量计价 | `internal/imagebilling` | **纯库，尚未接线** |
| 画布节点模型 | 后端 v129 迁移 + 前端 `lib/canvas/migrate-canvas-node-model.ts` | 真实数据上为空操作 |

## 3. 下一步的推荐起点

按「价值 ÷ 风险」排序，三条互不依赖：

### A. MCP 领域包（U02，最大缺口）

- 已完成：`repository/mcp.go`、`repository/mcp_quota.go`（配额、模板级联作废、回执抢占）+ 8 个用例。
- 待移植：Studio `internal/integrations/mcp/`，约 1759 行，7 个文件
  （`service.go` 11.8K、`config.go` 13.5K、`execution.go` 11.9K、`client.go` 7.4K、`sanitize.go` 8.3K、`access.go` 4.0K、`admission.go` 1.7K），
  以及 `app/mcp.go` 的透传、`handler/mcp.go`、`outbound/mcp.go` 与 Agent 工具桥接。
- 注意：仓储层要求调用方**显式写入 `[]`/`{}` 这些 JSON 默认值**，否则创建与删除的配额增减不对称（已在日志记录）。

### B. 特邀计价接线（P3 最后一块）

- 已完成：`internal/imagebilling` 纯计算库。
- 待做：移植 `app/special_invited_pricing.go`（122 行），并**同时**接入四处：
  `finance.go` 两处计价、`model_catalog.go` 目录展示、`model_router_attempts.go` 路由尝试。
- **必须一起接**：只接展示会让特邀用户看到特邀价却被扣标准价；只接扣费会让用户看不到应付价。

### C. 前端页面与主题（P2/P5）

- **前置条件**：取回 Studio 的 `web/public`（1783 项，含 198 个 woff2 与主题 webp）。
  这批二进制资源不在本地快照里，缺了就无法完整移植主题包（`longying-ink`、`yunhe-xianguan`）与 `/welcome` 双片首页。

## 4. 接手前必须知道的三件事

1. **架构门禁在干净基线上就是红的**：22 处，全在 8 个 `cloud_agent_*` 文件，本分支未改动。
   别为了让门禁变绿而调高基线——规则只允许下调。
2. **本机 `core.autocrlf=true`**：`gofmt -l .` 会列出 2140 个文件、前端 13 个源码断言用例失败，
   这些在 LF 检出下都消失（已实测，见 `release-readiness.md` §4）。判断前先归一化换行。
3. **验证要读对信号**：`check-architecture-baseline` 失败时只打印发现项并以退出码 1 结束，
   输出里没有 `stale_baseline`/`new_violation` 字样。看退出码，不要 grep 关键字。

## 5. 环境事实（复现用）

- 真实生产 dump：`D:\open-ai-canvas\.local\archive\zaojing-open_ai_canvas-20261124T073810.dump`
  （PGDMP，34.9 MiB，pg_dump 17.11），本轮恢复到 `postgres:17-alpine` 验证后容器与数据卷已删除。
- PostgreSQL 模式启动**必须**配置 `REDIS_URL`，否则直接退出。
- 验证用的临时容器一律使用 localhost-only 端口并在结束后删除。
