# S4 Agent SDK 2.0 · T01 旧仓基线核对

日期：2026-12-17 · 执行：lead（dsh）· 只读参考。

## 1. 参考源与取证方式

| 源 | 分支/提交 | 位置 | 说明 |
| --- | --- | --- | --- |
| 旧主参考 | `codex/agent-sdk-v2` @ `1b8377ae5` | `D:\DevProjects\pr10-agent-sdk-v2` | 统一面板管理链（M5 收口） |
| 旧验收 | `codex/agent-sdk-v2-m6` @ `aad27dc2b` | `D:\DevProjects\pr10-m6-acceptance` | M6 统一面板 + Worker 三块 |
| 旧 Git 元数据 | 同一仓库 | `F:\DevProjects\bashArt\.git`（`git worktree list` 确认两条路径指向旧分支） | 旧 worktree 的 `.git` 指向已不存在的 `D:\DevProjects\bashArt`，因此用 `--git-dir=F:\DevProjects\bashArt\.git --work-tree=<旧目录>` 取证 |

关键方法：两个旧 worktree 共享主仓索引，直接 `git diff <commit> -- <path>` 会因 skip-worktree/stat 缓存误报"整仓删除"。本次用临时索引（`GIT_INDEX_FILE=<tmp>` + `read-tree <commit>`）重新计算真实工作区差异，结论只信任该结果。

旧分支 tip（`git log --oneline -1`）：

- `codex/agent-sdk-v2-m0` `261b1fc7b` feat(agent): 统一面板 - 冻结管理合同与包边界
- `codex/agent-sdk-v2-m1` `b41e0e54f` fix(agent): 清理会话查询并加固迁移测试 DSN
- `codex/agent-sdk-v2-m2` `2c8d5f667` fix(agent): 恢复中断的会话删除清理
- `codex/agent-sdk-v2-m3` `01420a430` fix(agent): 收紧会话操作失败与历史恢复校验
- `codex/agent-sdk-v2-m4` `6ee38d624` feat(agent): 冻结运行启动并接入通用审批回执与提供器
- `codex/agent-sdk-v2-m5` `1b8377ae5` test(agent): 隔离 OpenAPI 管理端口夹具
- `codex/agent-sdk-v2-m6` `aad27dc2b` fix(agent): 保持 SSE 日志事件名为 agent_event

## 2. 旧工作区未提交差异（行为必须继承）

### 2.1 `pr10-agent-sdk-v2` @ 1b8377ae5

- 已跟踪文件相对 commit **零差异**（临时索引 `git diff --name-only` 结果 0）。
- 仅有未跟踪文件：`agent/src/active-branch.ts`（42 行，有效分支选择）、`agent/scripts/architecture-guard.mjs`、`agent/src/worker/{session,tools,model}.ts`、`agent/test/{architecture-guard,worker-layout}.test.ts` 等（这些在 m6 提交 `d9d98831c`/`60b8b083f` 落库）。**结论：以 m6 提交为准，同时核对 m6 工作区增量。**

### 2.2 `pr10-m6-acceptance` @ aad27dc2b 工作区（16 文件，+570 / -25，未提交）

临时索引 `read-tree aad27dc2b` 后 `git diff --stat` 实测。此行只在工作区，旧分支 commit 里没有；移植不得漏：

| 行为 | 落点 | 说明 |
| --- | --- | --- |
| janitor 立即扫描 + 指数退避 + 停靠 | `backend/internal/agentmanagement/delete_janitor.go`（+130 行区） | `Run` 先执行一次 `Step`；失败进入 `deleteBackoff{failures,next,lastErr}`，base 30s / max 30m，`MaxAttempts=8` 后停靠 `DeadLetterFor=24h`；成功后 `forget`；停靠/失败经 `report` 上报 |
| janitor principal 与生命周期 | `backend/cmd/server/domain_routes.go` | 清理改用 `cleanupPrincipal(repo)`（不依赖停用用户重新授权）；`startDeleteJanitor` 持有 cancel，`Close` 停 goroutine |
| pause/claim 线性化修复 | `backend/internal/repository/agent_message_queue.go` | `ClaimAgentPanelMessage` 在**同一事务**读 `AgentConversationQueue`；`queue.Paused && !claimed.DispatchRequested` → `ErrAgentQueuePaused`；显式提升（`DispatchRequested`）才放行；与 `UpdateQueue` 共享账号写保留 |
| `queue_paused` 原因分类 | `backend/internal/apierr/reasons_http.go` | 新增 `spec("queue_paused","agent/management",true,...)`，HTTP 失败可按原因分支 |
| 队列编辑的 legacy scope 守卫 | `backend/internal/handler/agent_message_queue.go` | 仅 legacy 分支走 `authorizeLegacyQueueEditScope`；managed 会话由 management 服务按持久会话绑定授权（`scope_not_enabled` 不能挡 SDK-only 业务） |
| 队列路由/契约同步 | `backend/cmd/server/agent_management.go`、`internal/agent/management/contracts.go`、`internal/handler/agent.go`、`web/src/sdk/agent/contract.ts` | 传 `scope` 端口、契约字段、SSE 日志名保留为 `agent_event` |
| 会话/队列测试 | `agent_management_test.go`、`delete_janitor_test.go`、`agent_management_queue_test.go`、`agent_sessions_test.go` | pause/claim 竞争、停靠退避、清理 principal、跨账号等回归用例 |

### 2.3 旧 worker 入口与布局（m6 提交 + 未跟踪）

- 入口链（验收单给出）：`agent/src/server.ts:124` → `worker/session.ts:131` → `worker-runtime.ts:31` → `runner.ts:764` → `session.prompt()`。
- `d9d98831c` 把 `worker/{session,tools,model}.ts` 三块收口并加架构守卫；`60b8b083f` 补守卫负例并接入 CI；`f377ba383` 接通 Pi Worker 管理执行链；`b00c5f754` 是真实 Compose 链路验收；`ad00053a2` 修压缩路由、调度关闭、账户校验；`94013152b` 确定性上下文提供器失败即停；`78d201945` 面板队列编辑与暂停；`799012383` 删除清道夫 + 未启用作用域原因；`540ef1d65` 运行投影与 SSE 终态快照；`dea15cfe8`/`aad27dc2b` SSE 跨账号拒绝与事件名。
- Pi 依赖：`@earendil-works/pi-agent-core|pi-ai|pi-coding-agent@0.87.1`、`typebox@1.3.27`、`typescript@5.9.3`、`@types/node@22.19.19`；`engines.node >=22.19.0`。

## 3. M0–M6 行为 → 新任务/处置

| 旧阶段 | 行为（可观察） | 新任务 | 处置 |
| --- | --- | --- | --- |
| M0 合同（261b1fc7b） | 管理三门面 DTO/游标/错误、包边界冻结 | T02/T03/T04 | 重写为 `capability/agent/api` + `contracts/agentprotocol`；旧 `internal/agent/management` 不迁 |
| M1 会话（b41e0e54f） | 会话/消息/队列 v123 表；首发送事务；同 scope 多会话；历史游标 | T05/T06/T07 | 新 schema 重建；保留"首发无 Run、首条消息才落库、幂等"语义 |
| M2 管理层（2c8d5f667） | 会话查询、删除清道夫、恢复中断删除 | T06/T29 | 保留 janitor 行为（含 2.2 未提交退避/停靠/cleanup principal）；表按新域前缀 |
| M3 恢复/校验（01420a430） | 历史恢复校验、操作失败分类 | T06/T16/T20 | 恢复不追加真人消息、冻结版本不匹配拒绝 |
| M4 运行（6ee38d624） | Run 启动冻结、通用审批/回执、ProviderTurn | T09/T10/T11/T17/T19/T27 | 重写为 DB 级 ApprovalLedger/ReceiptJournal；holding 丢弃；每模型步 task+billing |
| M5 面板（1b8377ae5） | 管理 HTTP、OpenAPI、SSE、运行投影 | T28 | 归 `capability/agent/surface/http`；SSE 数字 seq、终态关闭、跨账号拒绝 |
| M6a 持久审批回执/Worker/调度 | DB 审批回执、worker session/tools/model、dispatcher | T13–T21/T35 | Worker 三块结构可迁布局；内核 Go 状态重写；旧 `bootstrap.Host`/`sdkapp` 不迁 |
| M6b 短剧只读 adapter/兼容历史 | 短剧只读工具、旧会话回退 | T32（只读部分） | 只读剧集可重写；shortplay、旧会话兼容/回退一律丢弃 |
| M6c 面板/SSE/队列/清理 | 队列编辑暂停、删除清道夫、scope_not_enabled 原因、终态快照 | T28/T29/T33 | 重写进新包；未提交 janitor/pause-claim 修复必须继承（见 2.2） |
| 丢弃 | `cloud_agent_holding`、CreationRun、ecommerce/shortplay surface、materializer、旧 `canvas/agentadapter` | — | 不建、不迁、不挂 |

## 4. 旧用例 → 新验收映射（保留/替换/退役）

| 旧用例（`agent/test` 或 Go 侧） | 新落点 | 处置 |
| --- | --- | --- |
| `bridge-wire-contract.test.ts`、`tool-contracts.test.ts`、`harness-sync.test.ts` | T03/T13/T22 共享 examples + schema 字节比对 | 保留语义，帧集重写 |
| `runner.test.ts`、`session-history.test.ts`、`system-prompt.test.ts`、`prompt-contract.test.ts`、`user-instructions.test.ts` | T16/T17 | 保留行为；输入改为新 Snapshot |
| `native-skills.test.ts`、`capability-directory.test.ts`、`tool-disclosure.test.ts` | T23/T19 | 目录/披露保留；工具全限定名授权上限重写 |
| `pi-stream.test.ts`、`bridge-usage.test.ts`、`resource-budget.test.ts`、`native-compaction.test.ts`、`pi-compaction.test.ts` | T18/T20 | 流适配/用量/预算/压缩保留，落 Go model-step |
| `worker-slot.test.ts`、`worker-runtime.test.ts`、`runtime-config.test.ts`、`event-scheduler.test.ts` | T14/T15 | 调度/slot/error boundary 保留 |
| `sdk-claim-retry.test.ts`、`sdk-claim-retry.ts` | T14/T15 | 领取失败归还预占、丢租停止 |
| `raw-tool-calls.test.ts`、`interjection.test.ts`、`retired-recovery.test.ts` | T19/T17 | 原始工具调用/插话保留；退役兼容用例退役 |
| `worker-layout.test.ts`、`architecture-guard.test.ts` | 新仓 arch/守卫 | 规则重写，不搬旧目录 |
| 旧 Go `agentmanagement`/handler 测试（会话、队列 pause/claim、janitor、SSE 跨账号） | T05–T12/T28/T29/T35 | 行为保留，SQL 双库重新取证 |
| 旧短剧只读真实链路 / Compose 验收（ebaa84039/b00c5f754） | T30/T35/T36 | 只复用"真实跨进程"思路，环境改 VM3；旧 compose 事实不引用 |

## 5. 结论与依赖事实

- 旧树只读，未改任何旧文件。
- 新基线 `main@a34a36d`：有 `foundation/toolapi`、identity/billing/generation；**无 `capability/task`、无 `modules/**`、无根 `agent/`、无 `contracts/`**。
- `feat/s2b@3e293e8`（工作树 `F:\bashart-s2b`）只有 Task 控制面：`api.ControlPlane{SubmitForPrincipal,QuoteTask,Snapshot,TypeForCapability}`；具体 `*task.Module` 另有 `ClaimNext/FenceClaimed/MarkAccepted/CompleteClaimed/FailClaimed`；`api.Store` 有 `ClaimNext/FinishTask/ReleaseLease`，**无 renew/heartbeat**，亦无 `api/` 级 worker 租约端口。因此即使引入 s2b，也不能证明支持 Agent 领取/续租/结算；该缺口归 S2 Task（见 T02 对应表）。
- `pr15-canvas-demo@186e139`（`F:\bashart-canvas-demo`）有 `modules/canvas/api` 的 `Read/Write/Subscribe`，但该分支未入 main、非冻结基线，依赖 B 阻塞 T31/T34 与相关验收。
