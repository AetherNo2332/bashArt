# R02b S5 — 可部署旧版本留存与恢复清单

日期：2026-12-17。范围：仅隔离环境与本地 Git 历史；**未删除旧数据、未操作生产、未推送/合 main**。本清单是 [04-r02b-agent-worker-process-migration.md](04-r02b-agent-worker-process-migration.md) 的 S5 配套记录。

## 1. 可回退版本与冻结坐标

| 版本 | 提交 | 用途 |
|---|---|---|
| 迁移前基线 | `b76492c` | R02b 实施前最后基线（E + V1 + 台账；旧 Go Agent 运行时/store 完整） |
| 旧 Go 最后可部署版本 | `9349844` | B11 完成、B12/B13 退役前；含 `BASHART_AGENT_RUNTIME_MODE=legacy|worker`、默认 `legacy`、旧 Go `capability/agent/store/runtime/http`；适合作为回退二进制源码坐标 |
| 当前 Node-worker-only 版本 | `b741f79`（运行时代码 `be59973`） | B12–B14：旧 Go Agent 运行时/路由/包已移除，Go 仅网关 + 平台端口 |

已核对 Git 对象：`9349844` 含 `backend/capability/agent/store/store.go`、`backend/assembly/agent_runtime.go` 与 `runtimeMode = "legacy"`；当前 HEAD 已不存在这两个文件（`git cat-file -e` 返回 128）。旧版本仍可从本仓库 Git 对象在隔离目录重建，不需要保留旧代码在当前工作树。

## 2. 回退前停止与证据冻结（必须先做）

1. 停止新 Node worker 领取与执行（发送 SIGTERM 并等待 drain；确认无 scheduler/维护循环继续写 Agent DB）；停止新 Go 实例的公共写入入口（维护窗口/摘流）。
2. 记录并核对：Agent 库每 Run 的 `latest_seq`/终态/`control_release_state`、未决 receipt（`intent`/未知）、pending approval、Go Task 控制租约与 `agent_platform_operations`、未结 billing order/ledger、Redis 仅作通知/缓存。确认没有仍在执行的旧/新写者后才允许切换；禁止同一 Agent DB 同时挂旧 Go 与 Node 两个写者。
3. 保存现场：平台 DB（PG dump/隔离快照或 SQLite 文件）、Agent DB（SQLite 文件或 PG schema dump）、当前部署配置和二进制 commit 记录；日志不得包含 DSN、令牌、委托或批准凭据。

## 3. 选择回退路径

### A. 切换后尚未产生新写入（首选直接回退）

1. 停止新 Go/Node 进程；确认无在途任务/未决 receipt；按 B11 S2/S3 备份恢复平台 DB 与 Agent DB 的切换前快照（保持审批与计费记录，不覆盖其它 worktree/生产数据）。
2. 在隔离目录构建 `9349844` 的 Go 二进制（`backend/cmd/server`），以 `BASHART_AGENT_RUNTIME_MODE=legacy` 与旧 `BASHART_AGENT_WORKER_TOKEN` 启动；旧 Go 使用平台 DB 内的历史 `agent_*` 表；**不启动 Node Agent worker**。
3. 按旧 V1/旧回归冒烟验证管理路由、`/internal-agent/*` 与事件；观察无新写入冲突后再开放写入。

### B. 切换后已产生新写入

1. **流程约束禁止恢复旧备份覆盖新数据**：B11 S4 已验证旧备份不含新写入，并在新建恢复库上先恢复旧备份再 upsert 增量；**没有自动“拒绝覆盖”守卫/屏障**。先保持停写，核对新增行与状态。
2. 若增量仅为旧 Go schema 可表示的记录（例如 B11 演练中的 `agent_memories` 新增行），按 B11 S4 的增量导出 + upsert 反向同步到恢复副本，并重新验证租约/审批/billing 关联。
3. 若存在 Node 专属控制语义的新增状态（新的 `control_*`/lease 字段、approved credential、Node-only 表/迁移版本、未知回执/结算证据），旧 Go 二进制不能安全表示：**维持停写、前向修复**（在当前 Node-worker 版本或新修复版本上完成/核对），不得用旧版本强行接管或回滚旧备份。B11 演练覆盖可表示的 memory 增量；其它新状态属于明确未自动化边界。

## 4. 恢复后核验清单

- 单写确认：只有一个 Agent 写者在运行；旧 Go 与 Node 未同时写同一 Agent DB。
- 租约/终态：终态 Run 的控制 Task release 已 `released`（或已按 8 次退避保留 `abandoned` 待人工核对）；无旧 fence 续写；无 `lease_held` 绕过。
- 回执/审批：`intent` receipt 与未知结果保持可定位；pending/expired approval 不自动执行；旧 approved 无有效 Go 凭证不得触发写。
- 账务：每个 model-step 账单 settled 一次，ledger 有唯一 `order_settle`；余额差与 `tasks`/流水一致；无二次 settle/refund。
- 迁移：B11 双库演练与 V1/V2 证据见 `.superpowers/sdd/master/vm3-b11-drill-sqlite.log`、`vm3-b11-drill-pg.log`、`vm3-b13b-v1.log`、`vm3-b13b-v2.log`、`vm3-b12-v2-ext.log`。

## 5. 环境/配置坐标

- 旧版（`9349844`）：`BASHART_AGENT_RUNTIME_MODE=legacy`（或省略）、`BASHART_AGENT_WORKER_TOKEN`、`BASHART_AGENT_ENDPOINT/TOKEN/WORKER_ID` 供旧 Node Pi 调 `/internal-agent/*`；迁移/恢复使用隔离备份。
- 新版（当前）：Go `BASHART_AGENT_WORKER_URL`、`BASHART_AGENT_PLATFORM_TOKEN`、`BASHART_AGENT_DELEGATION_KEY`、`BASHART_AGENT_APPROVAL_KEY`（+可选 TTL/限额）；Node 平台/私网/独立 Agent DB/委托/批准键按 `04-r02b-agent-worker-process-migration.md` §3 与 `agent/src/scheduler/config.ts`。
- 2026-12-18 方案 A：当前树已删除旧 `00034–00038_agent.sql` 与 `backend/capability/agent/doc.go`；旧可部署坐标 `9349844`（含这些文件与 legacy 运行时）仍保留用于回退恢复；Node 自身迁移历史（0001/0002 等）保留。
