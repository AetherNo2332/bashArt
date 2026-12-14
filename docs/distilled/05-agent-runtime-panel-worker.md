# 支柱 5 业务逻辑蒸馏：Agent 运行时、统一面板、Skills 与 Pi Worker

> **旧仓坐标基线**：`D:/DevProjects/pr10-agent-sdk-v2`（HEAD `1b8377ae5`，只读查证）。  
> **新仓落点**：`contracts/agentprotocol/`、`agent/`、`foundation/toolapi`、`capability/{tools,skills,agent,agentcontext,agentmemory,agentprofiles,agentreceipt}`（Slice 4）。

---

## 一、旧仓覆盖范围参考

`internal/agent/**`（44,206 LOC）、`internal/agentmanagement`（566 LOC）、`agent/src`（3,735 LOC）、`internal/skills`（5,669 LOC）、`web/src/{sdk,services,components}/agent/`。

---

## 二、✅ 已验证的旧仓业务逻辑（默认沿用）

### 1. 边界条件
- **目录与工具字节预算**（`agent/capability/directory.go:14,25-63`）：`DirectoryVersion = 2`，单工具 `<= 12,000` 字节，全目录 `<= 128,000` 字节。
- **上下文与压缩预算**：
  - 模型步门禁（`agent/pi/model_gate.go:9-10`）：消息 `<= 500`，系统提示 `<= 128KB`；请求硬上限 `192KB`（`context/pressure.go:16`）。
  - 压缩阈值（`context/checkpoint.go:26-30`、`compaction_plan.go:9-10`）：触发阈值 `48KB` / `16` 条历史消息，检查点上限 `64KB`，单运行最多压缩 `4` 次，保留 `2` 对上下文。
  - Token 预算（`agent/budget/budget.go:14-173`）：默认窗口 `128,000`（范围 `[4096, 10_000_000]`）、输出 `16,384`、系统开销 4%（钳位 `[4096, 32768]`）、85% 压缩比；逻辑模型取各路由最小输入预算交集。
  - 工作历史（`context/working_history.go:10-11`）：`10` 轮 / `64,000` 字节；`PlanByteBudget` 优先全量纳入 `Required` 项，再按声明顺序整块纳入 `Optional` 项（不截断单项）。
- **执行与 Profile 上限**（`agent/limits/limits.go`、`runtime/call_limits.go`）：
  - 步输出 `[256, 131_072]`、单步超时 `[30, 3_600]s`、单步工具调用默认 `8`（上限 `64`）、写调用 `1/步`；
  - Profile YAML 基准：`drama.analysis`（`readOnly: true`, 积分 `20[1,200]`, 步数 `12/24`, 生成 `0`）；`canvas.default`（积分 `200[1,2000]`, 步数 `0/60`, 任务 `4/20`, 视频 `60/300s`）；`platform.default`（`readOnly: true`, 积分 `20[1,100]`, 步数 `12/24`）。
- **输入、队列 CAS、Skills 与 SSE 游标**：
  - M0 合同（`management/contracts.go:47-56`）：文本 `<= 16,000` runes、标题 `<= 120`、选择项 `<= 64`、分页 `<= 100`；插话/会话消息 `<= 4,000` runes；Native skill 读取上限 `12,000` runes（文件 `<= 512KB`）；工具参数 `<= 32,000` 字节；Skills 单包 `<= 20MB` / `<= 512` 文件 / 单文件 `<= 8MB`，集合 `<= 64`，在线编辑带 `baseVersionId` 乐观锁（`<= 256` ops），运行挂载上限 `1024` 文件 / `16MB` / 上下文 `512KB`。
  - 队列与撤回 CAS：更新消息队列校验 `revision = ?`；撤回消息（`repository/agent_management.go:458-506`）校验 `status='queued'` 与 `revision` 并发冲突返回 `ReasonQueueRevisionConflict`。
  - SSE `seq` 游标：管理端 `Subscribe` 按数字 `seq > after` 推进，每页 `100` 条；前端丢弃 `<= cursor` 的迟到事件。

### 2. 数据含义与幂等键
- **`AgentSession`**：以 conversation ID 为主键，按 `Owner + ScopeType + ScopeID + DefinitionID` 定位集合；首次进入显示空白草稿，**首次发送才原子建会话 + 队列 + 首条消息**。
- **幂等消息键**：首发 `v1f-<hash(account, scopeType, scopeID, key)>`，续聊 `v1c-<hash(account, sessionID, key)>`；同键异摘要报 `ReasonIdempotencyConflict`。
- **定义版本与目录冻结**：每次运行开始冻结定义版本、工具版本与 Schema 摘要、提供器清单及能力上限；权限可收回，冻结配置不扩大权限。

### 3. 权限、审批绑定与安全门禁
- **面板鉴权**：`management.DecodeSendRequest` 严拒请求体自带 `userId/ownerId/principal`；服务端从登录态铸造 `Principal` 并通过 `TargetAuthorizer` 核对目标作用域授权（如 `platform/self`、`drama` 等）。
- **Worker 内部路由 `/internal-agent`**：`CANVAS_AGENT_INTERNAL_TOKEN < 32` 字符时不挂载任何路由；强校验协议版本头（不匹配回 `426`）与实时 `RunGrant` + `workerID` 匹配（失租回 `403 agent_lease_lost`）。
- **审批绑定与参数防篡改**：绑定 `Owner/RunID/OperationID/DefinitionID&Version/ToolName&Version/Target/CallHash`（`json.Compact` 规范化参数 SHA-256），改选、版本漂移、参数变动或跨运行复用均拒绝。

### 4. 定时任务与失败处理
- **TS Pi Worker（`agent/src`）**：每 `5s` 拉 `/internal-agent/config` 与采样 RSS/事件循环延迟；每 `15s` 上报容量并续约（对应 Go `LeaseDuration = 45s`）；SSE 订阅 + `5s` 兜底唤醒，最多 `16` 个并发 claim 循环（上限 `64` 常驻会话）。对 `408/409/425/429/5xx` 触发 `/runs/:id/recovery`（指数退避最多 `5` 次，未知结果标 `needs_review`）；`4xx` 致命错误调 `failRun`；语义压缩失败回退服务端检查点。
- **Go Watchdog**：每 `1m` 清理退役 subagent、Worker 恢复限 `10m` 内 `5` 次、卡死 `>270s`、未领取 `>30m`、待结算/待取消任务。
- **首发释放与回执去重**：建 Run 前失败释放消息 claim 保留重试；工具回执先写 `ReceiptPending`，重放命中 `ReceiptCommitted` 直接返回缓存结果不重执行。

---

## 三、❓ 待确认的假设
1. Subagent 派发与运行中 `interject` 插话在 `sdk` + TS Pi Worker 桥接路径上的全部状态机约束（待 Slice 4 结合 [02-slice4-agent-sdk-v2-alignment.md](../greenfield/02-slice4-agent-sdk-v2-alignment.md) 定型）。
2. `agentmemory/document` 用户策展文档在默认 `memoryPolicy: "off"` 下的实际开放时机。
3. 运行中动态切换 `permission` 模式与 `director-preview` 回调（Canvas 2.0 已放弃 `director` 节点）在 Slice 4 的最终去留。

---

## 四、🛠️ 明确改变与绿地重写裁决（Slice 4 执行基线）

1. **彻底弃用 `cloud_agent_holding` 占位置换机制**：
   - 用户已锁定裁决：废除旧仓创建 Run 扣 `cloud_agent_holding` + Step 1 `SwapCloudAgentHoldingForFirstStep`；改为**按每个 LLM 步预算直接走标准 `task`/`billing` 预留与结算**。
2. **承接 `canvascommand` 的运行时编排与审批闸门（PR12 §9.4）**：
   - `canvascommand` 的 `plan`/`execute`/`gate` 运行时状态、审批闸门与断线恢复从画布域移至 **`agent` 侧**；仅产出普通画布 `op` 通过 `modules/canvas` 的 `Write.Apply(Surface=agent)` 下发。
3. **一次性修净旧仓 M5/M6 暴露的全部 7 处断裂**：
   - 注册全业务作用域（解决仅绑定 `library` 致 `canvas`/`drama`/`platform` `definition_unavailable`）；
   - 统一执行引擎契约与 Run DTO（补齐 `approval`/`events`/`model`/`skills`/`permissionMode`/`cleanupPending`/`eventSeqBase`/`eventsTruncated` 等字段），SSE 补齐 `run_snapshot` 且终态自动关闭；
   - 统一消息队列与 `PATCH .../queue*`（清除 `kind <> 'panel'` 过滤割裂），支持 `interject` 与 `AwaitingQuestionID`；
   - 消除 `agentmanagement.Runtime` 硬编码覆盖 Profile 配置的 bug；
   - `ApprovalLedger` 与 `ReceiptJournal` **Day 0 即落 DB 持久化 + 多实例可恢复**，淘汰进程内存态；
   - `skills` 同步 worker 强制加 Redis 分布式锁（对齐 `inspirations` 15m 锁口径）；
   - `contracts/agentprotocol/` 作为 Go 与 TS Pi Worker 唯一共享 JSON Schema 契约，配合 `cmd/export-agent-tool-schema` CI 锁定。
