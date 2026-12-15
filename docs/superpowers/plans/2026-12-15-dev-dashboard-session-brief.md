# 开发看板 · 本会话简报（2026-12-15）

> 给"基于架构规划图的开发看板"用的单页：这个会话在负责什么、做到哪里、下一步等谁。

## 一句话

**本会话负责 Slice 1 后端（`audit / policysettings / identity / assets / billing`）的业务逻辑回补施工。**
当前阶段 **W0「可启动 + 管理面/计费面鉴权 + 启动迁移」已完成，等主控 review**；W1–W5 未开始。

## 在架构总图中的位置

- 总图：`docs/greenfield/00-overall-construction-map.md` 的 **Slice 1**（Day 0 骨架 + 零豁免守卫 + W1-A 基础能力层）。
- 节点：`capability/{audit,policysettings,identity,assets,billing}`、`foundation/*`、`assembly/`、`cmd/server/`、`migrations/`、`scripts/arch/`；工作目录 `F:\bashart\backend`。
- 入口规格：`docs/greenfield/01-slice-day0-and-w1a-spec.md`；缺口底账：`s1-greenfield-business-logic-gap-2026-12-15.md`。
- ⚠️ 命名注意：本会话计划里的 **W0–W5** 是"回补波次"，不是总图的 W1-A/W1-B/W1-C 分片。对应关系：回补 W0–W5 都在总图的 **Slice 1** 内，不越到 Slice 2。
- 本会话 **不负责**：Slice 2 的 task/generation/logicalmodel/channeladmin/provider/workbench；**web 重写/移植（另一个会话）**；Slice 3–5。

## 当前状态（看板节点）

| 节点 | 内容 | 状态 |
|---|---|---|
| **W0** | 可启动 + `/admin/*` `/billing/*` 鉴权 + `migrations.ApplyDialect` 启动调用 | **完成，待主控 review**（0.1–0.4 已独立评审 Spec ✅/Approved；0.5 总门禁通过） |
| W1 | billing 账实一致：usage 分档、ChargeLimit/差额/补扣、订单读模型、Restore、原子写、回调/对账、自动退款、返佣 | 未开始（开工前先展开详细计划） |
| W2 | identity：注册验证闭环、MailSender、reauth、OIDC ID Token+Cookie、会话 CAS | 未开始 |
| W3 | assets：配额账、目录写侧、chunk 完整性、probe/转码、HTTP 入口 | 未开始 |
| W4 | 治理 + 运行时：审计同事务、policysettings 校验/CAS/key 目录、配置生效、maintenance | 未开始 |
| W5 | S1→S2 契约：订单读模型、控制 Grant、事务 seam、assets 读模型/字节入库 | 未开始 |

**W0 的 4 个实现节点（均已 review）**：
- `0.1` Billing.Provider 注入（env `BASHART_BILLING_PROVIDER` 缺省 disabled；main 注入；no-provider 负例）— ✅ Reviewed
- `0.2` migration runner：PG `$n` rebind + advisory lock/concurrency + SQLite 冲突重读 + main 启动调用 — ✅ Reviewed（G2 cmd→migrations 守卫批准修正）
- `0.3` `/admin/audit` + `/admin/settings` 管理員会话鉴权（Authorize 必填、session actor、忽略 `X-Actor-Id`/body actor）— ✅ Reviewed
- `0.4` billing HTTP 挂载 + `UserID`/`AdminActor` 鉴权矩阵（ledger self-only、orders admin、notify 公开）— ✅ Reviewed
- `0.5` 总门禁 + 本 progress 文档 — ✅ 完成

## 最新验收（真实结果）

- `go test -race -count=1 ./...` → **exit 0 · 79 ok / 0 FAIL / 0 SKIP / 0 DATA RACE**
- `go run ./scripts/arch` → **`arch: OK (0 findings, no baseline, no exemptions)`**（G1–G7 全 0）
- `go vet ./...` exit 0；`go build ./...` exit 0
- 变更：**22 文件 = 15 modified + 7 added，0 deleted**；`go.mod`/`go.sum` 未变、无新依赖
- 全量 diff：`F:\bashart\.superpowers\sdd\slice1-w0\w0-full.diff`（199KB）；逐 Task 评审：`task-0{1..4}-review.md`
- 进度/验收记录：`docs/superpowers/plans/2026-12-15-slice1-w0-progress.md`

## 需要主控现在做的事（阻塞点）

**Review W0**（已按你的要求停在这）：看 `w0-full.diff` 或 `task-0{1..4}-review.md`；通过后才开始 W1 (billing)。
下一步（不是现在）：先写 `docs/superpowers/plans/2026-12-15-slice1-w1-billing.md` 详细计划（usage 结算矩阵 / G1 预算等），再派子代理。

## 已锁定决策（供看板标注）

- **D2**：按旧仓分模式 — token `ChargeLimit` 截断（差额退、`supplement` 从 available 补扣）、`per_second` 超限报错→uncertain、fixed 按订单金额。
- **D3**：自动退款候选按旧仓条件（reserved/uncertain 免 40m 但需 failed/cancelled 证据；running 满 40m；排除 media recovery / result_persistence_failed）。
- **D5**：支付运行面归 S1（通知重试 15s×20、关单、对账、导出等）；真 `yingce.payment/v1` 插件仍延后。
- **D6**：方案 A 整笔退；caller 幂等键；Restore 仅 admin；`settled` 后不再 Refund；差额退款计 Refunded 并写 `order_refund` 流水。
- 其余 D1/D4/D7–D12 按计划默认（S1.1 加法修改；Seedance 15000ms/1024×1024；审计同事务优先；构造期 key 目录；控制 Grant 24h；商品 storage 权益保留；资产入库归 assets；user storage history 待定）。

## 已知非阻塞项（W0 minores，不阻塞 review）

- 真实 PostgreSQL 连接未跑（PG 分支用 fake driver/语句级测试；brief 留给 CI/本地 PG）。
- 匿名 admin-only `/billing/orders` action 取 401（brief 未钉）；坏 body 先解码后鉴权；`actor_user_id` 字段保留兼容但未读。
- 其他：dead-store admin 覆盖变窄、未显式测非 GET/trailing slash、Bearer 无效→cookie 未测、session 过期未集成、ARCHITECTURE 旧措辞一行、rebind 非字面量感知等。

## 本会话交付物 / 链接

- 总计划：`docs/superpowers/plans/2026-12-15-slice1-business-backfill-master.md`
- 确认总览：`docs/superpowers/plans/2026-12-15-slice1-backfill-overview.md`
- 缺口报告：`s1-greenfield-business-logic-gap-2026-12-15.md`（+ `.s1-gap/*.md` 5 份底稿）
- D6 细则：`docs/superpowers/plans/2026-12-15-slice1-d6-refund-restore.md`
- 本轮 ledger：`F:\bashart\.superpowers\sdd\slice1-w0\progress.md`
- 基线快照：`F:\bashart\.s1-w0-baseline\backend`（`sha256-manifest.txt`）
- 全量 diff：`F:\bashart\.superpowers\sdd\slice1-w0\w0-full.diff`
- 前端标准（不属于本会话）：2026-12-15「移植优先」改判已回退作废（存档 `docs/greenfield/04-frontend-port-first-amendment-2026-12-15.md`），恢复 2026-12-14 版《全新项目前端施工单》；web 交接背景 `docs/superpowers/plans/2026-12-15-web-rewrite-handoff-background.md`

## 可粘贴的机器可读摘要

```json
{
  "session": "slice1-backend-backfill",
  "owner": "lead",
  "goal": "Slice 1 backend business-logic backfill (audit/policysettings/identity/assets/billing)",
  "phase": "W0 complete — awaiting user review",
  "waves": {
    "W0": "done-pending-review",
    "W1": "not-started",
    "W2": "not-started",
    "W3": "not-started",
    "W4": "not-started",
    "W5": "not-started"
  },
  "w0": ["0.1 reviewed", "0.2 reviewed", "0.3 reviewed", "0.4 reviewed", "0.5 gate done"],
  "acceptance": {
    "go_test_race": "79 ok / 0 fail / 0 skip / 0 data race",
    "arch": "0 findings, no baseline, no exemptions",
    "files_changed": "22 (15 modified, 7 added, 0 deleted)",
    "dependencies_changed": false
  },
  "blocked_on": "user review of W0",
  "next": "after review: expand W1 billing detailed plan, then implement W1",
  "out_of_scope": ["Slice 2-5", "web rewrite (separate session)"]
}
```
