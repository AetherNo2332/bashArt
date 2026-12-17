# S4 Agent SDK 2.0 · T02 契约冻结与 A/B 依赖对应表

日期：2026-12-17 · 执行：lead（dsh）· 基线 `main@a34a36d`，隔离分支 `feat/s4-agent`。

## 1. 冻结的信任边界

| 事实 | 产生/验证方 | 模型（Worker）能提供的 |
| --- | --- | --- |
| 用户身份 `Caller` | Go：从已鉴权 HTTP 会话 / 签名 Worker token 铸造 | 不能（Worker 只传 Go 下发的 `lease`，`Caller` 由 Go 从租约绑定重建） |
| `definition_id` / `definition_version` | Go：`DefinitionResolver` 在 Run 创建时解析并冻结 | 只能给 `definition_id` 选项；不能声明版本/内容 |
| `lease_id` / `fence` / `lease_expires_at` | Go：Task 租约适配后生成 | 只能回传收到的值；过期/较低 fence 一律 `lease_lost` |
| `run_id` / `session_id` / `owner_user_id` | Go：服务端生成 | 只能引用，不可改写 |
| `seq`（事件序号） | Go：单写者、单调 | 只能带 `event_id` 去重，不能指定 seq |
| 工具名 / schema / 版本 / 审批策略 | Go：装配期冻结进 `Snapshot.tools` | 只能按已披露工具名调用，不能改 schema/策略/approval |
| 操作 ID（幂等） | Go：由 `(run_id, call_id, tool name, tool version)` 派生；Worker 传稳定 `call_id` | 只能提供 `call_id`（同一调用重试不变） |
| 费用 / 余额 / 结算 | Go `capability/billing` | 只能回传用量测量值，不能传金额作为结算依据 |

## 2. `toolapi` 与旧 SDK 类型 → 新契约

| 旧/现有类型 | 新契约位置 | 映射与收紧 |
| --- | --- | --- |
| `toolapi.Name`（`domain.resource.verb`） | `Snapshot.tools[].name` / `ToolCall.name` | 唯一全限定名；Worker 不维护第二份目录 |
| `toolapi.Spec` | `Snapshot.tools[]`（`agentprotocol.ToolSpec`） | name/version/input_schema/output_schema/write/approval/cost；装配期校验重复、保留名、缺执行器、无效策略 |
| `toolapi.Call` | Go 端由 `ToolBatch` 还原 | `Run` 来自已校验租约；`Caller` 由租约绑定重建；`Args` 只来自 Worker 的 `ToolCall.args`，须通过 `input_schema` 严格校验（未知字段拒绝） |
| `toolapi.Call.IdemKey` | Go 端派生 | 稳定操作 ID = `sha256(run_id + "\x00" + call_id + "\x00" + name + "\x00" + version)` 截断；Worker 不能自选幂等键 |
| `toolapi.Result{Content,Cost}` | `ToolResult{content,cost}` | `CostRecord{unit,amount,ledger}` 原样回传；账本仍由 `billing` 写，归属包只报 `Result.Cost` |
| `toolapi.ErrorClass`（invalid/denied/unavailable/rate_limited/internal） | `ToolError{class,...}` + 顶层 `error.class` | 工具级分类保持；顶层错误另有 `retryable|stop` 决策字段；禁止解析 message 字符串分流 |
| `toolapi.Provider` | `capability/agent/route` 只读路由 + `assembly/agent.go` 注册 | 运行期只按冻结目录查表；不新增第二份工具清单 |
| `toolapi.Spec.Approval`（none/always/by_policy） | `ToolBatch` 决策 `execute|pending_approval|denied` | 待批时 `tool-advance` 停在 `pending_approval`，批准后从 `next_index` 继续；已执行不重复 |
| old `sdk.Call(context, trusted Call, In)` | Go 内部执行器签名（不作为 wire） | `Call` 含可信主体/作用域/run/稳定操作 ID；模型只能填具名 `In`；typed `Execute[In,Out]` 见 T25/T26 |
| old `sdk.Definition` / `Snapshot` | `RunSnapshot`（T04 DTO） | 冻结 definition 版本/模型/工具目录/预算；恢复发现版本不匹配即停止 |
| old `sdk.Event` | `agentprotocol.Event`（seq 由 Go 分配） | Run DTO 不内嵌事件；SSE 是唯一事件源 |
| old `sdk.Approval` / `Decision` | `Run.approval` 投影 + `DecideRequest` | 审批键绑定 owner/run/operation/target/definition/tool version/call hash（T10） |
| old `sdk.ToolResult` | `agentprotocol.ToolResult` | 类型化内容 + 分类错误 + Cost |
| old holding / 冻结/置换 | 移除 | 每模型步标准 task + `billing.Reserve/Settle/Refund`，无 `cloud_agent_holding` |

### 2.1 错误类别（冻结）

- `retryable`（可重试，带 `retry_after_ms` 可选）：`unavailable`、`rate_limited`、`timeout`、`stream_interrupted`。
- `stop`（必须停止本地工作并上报/退出）：其余全部，含 `invalid_frame`、`unknown_field`、`unsupported_version`、`unauthenticated`、`forbidden`、`run_not_found`、`lease_lost`、`canceled`、`duplicate_step_mismatch`、`approval_pending`、`budget_exhausted`、`scope_not_enabled`、`definition_mismatch`、`permission_denied`、`internal`。
- 语义：`stream_interrupted` 必须带 `step_id`，Worker 重试**同一** `step_id`；`lease_lost` 必停；`duplicate_step_mismatch` 表示同 `step_id` 不同请求体（必停）；相同请求体重放返回原结果，不重复计费。

## 3. `contracts/agentprotocol` 帧集（T03）

`protocol = "agentprotocol/v1"`，每帧带 `type` 与 `protocol`，严格 JSON（未知字段拒绝，Do NOT ignore）。

| 帧 | 方向 | 要点 |
| --- | --- | --- |
| `claim.request` / `claim.result` | W→G / G→W | 请求 `{worker_id, slots_free}`；结果 `{claim:{run_id,lease_id,fence,lease_expires_at}\|null, retry_after_ms}`；无配置 Worker 不调用 |
| `renew.request` / `renew.result` | W→G / G→W | 请求 `{lease}`；结果 `{lease_expires_at, cancel_requested}`；丢租返回 `error{lease_lost}` |
| `cancel.request` / `cancel.result` | W→G / G→W | 请求 `{lease, reason}`；结果 `{status}`；与完成竞争仅一个终态 |
| `snapshot.request` / `snapshot.result` | W→G / G→W | 请求 `{lease}`；结果 `{snapshot}`（冻结定义、工具、预算、历史、cancel 标志） |
| `model-step.request` / `model-step.result` | W→G / G→W | 请求 `{lease, step_id, step_index, request}`；结果 `{step_id, status, message{text,tool_calls}, usage, stop_reason}`；断流 `error{stream_interrupted, step_id}` |
| `tool-batch.request` / `tool-batch.result` | W→G / G→W | 请求 `{lease, batch_id, step_id, calls[{call_id,name,args}]}`；结果 `{batch_id, decisions[{call_id,status,approval_id?,reason?}], next_index}` |
| `tool-advance.request` / `tool-advance.result` | W→G / G→W | 请求 `{lease, batch_id, after_index}`；结果 `{batch_id, status, results[], next_index, approval?}`；待批停步 |
| `compaction.request` / `compaction.result` | W→G / G→W | 请求 `{lease, compaction_id, reason, checkpoint{summary,replaces_through_index,tokens_before,tokens_after}}`；结果 `{compaction_id, status, checkpoint_id?}` |
| `events.request` / `events.result` | W→G / G→W | 请求 `{lease, events[{event_id,kind,...}]}`；结果 `{accepted, latest_seq}`；Worker 只报增量，seq 由 Go 分配 |
| `terminal.request` / `terminal.result` | W→G / G→W | 请求 `{lease, status:"succeeded\|failed\|canceled", final_text?, error?, usage?}`；结果 `{status, duplicate}`；晚到/旧租约拒绝 |
| `error` | 双向 | `{code, class:"retryable\|stop", message, step_id?, retry_after_ms?}` |

Schema 唯一真源：`contracts/agentprotocol/agentprotocol.schema.json`；共用正反例 `contracts/agentprotocol/examples/cases.json`。Go 严格解码器位于 `backend/foundation/agentprotocol`，TS 严格校验器位于 `agent/src/protocol.ts`，两者用同一份 cases 断言（含未知字段、错版本、旧租约、重复步、断流、终态）。样例以 doc 为准。

## 4. A / B 真实接口对应表（开工时复核）

| 依赖 | 真实可用接口（main） | 现状 | 缺失签名 / 归属 | 消费者 |
| --- | --- | --- | --- | --- |
| S1 Identity | `capability/identity/api`：`Principal`、`TargetAuthorizer`、`PrincipalIssuer` 等（main 已有） | 可用 | 无（Agent 在 assembly 适配成自有 `Caller`） | T09/T12/T28 |
| S1 Billing | `capability/billing/api`：`Quoter.Quote`、`OrderManager`（Reserve/…）、`Wallet` | 可用，需按步报价 | 每模型步 token 计价映射（T27 归 agent+billing 适配） | T27 |
| S2 Generation | `capability/generation`（main 已有，来自 s2a） | 可用 | 无 | T18/T27 |
| S2 Task | main **无**；`feat/s2b@3e293e8` 有 `capability/task/api`：`ControlPlane{SubmitForPrincipal,QuoteTask,Snapshot,TypeForCapability}`；具体 `*task.Module` 另有 `ClaimNext/FenceClaimed/MarkAccepted/CompleteClaimed/FailClaimed` | **未合入 main**；即便 s2b 也只有具体方法，不在 `api/` | 缺 `api` 级 Worker 租约端口：`Claim(ctx, worker, slots)→(Claim,error)`、`Renew(ctx, Lease)→(Lease,error)`、`Release/Fence`、`Cancel` 或等价的 fenced 续租；归属 S2 Task；`task api.Store` 有 `ClaimNext/FinishTask/ReleaseLease` 但无 renew | T05–T12/T15/T27/T30/T35 |
| S2 Task 计费路径 | s2b `api.ReserveRequest/Orders.Reserve/Settle`、`CompleteClaimed` 结算 Usage | 仅 s2b | Agent 每模型步 task 类型/授权需要 Task 所有者确认；`ControlPlane` 无按步创建/取消接口 | T27 |
| S3 Canvas | main **无**；`pr15-canvas-demo@186e139`（未合入）有 `modules/canvas/api` 的 `Read/Write/Subscribe`，但为 demo 分支 | **未合入、未冻结** | 冻结 `Read/Write/Subscribe` + 授权/回执（`Write.Apply(Surface=agent)`、`changes[]`/`conflicts[]`）；归属 S3 Canvas | T31/T34（读、写装配、验收） |
| S3 Canvas 工具面 | `modules/canvas/surface/agent/tools` 不存在于 main 或 demo | 未建 | 依赖 B 解锁 | T31 |
| 观察 | `modules/drama`、`modules/critique` 均不存在于 main | 未建 | T32/T33 属本波新域（不复用旧树） | T32/T33/T34 |

### 4.1 开工时依赖判定（阻塞口径）

- 依赖 A = Identity + Billing + Generation + **可用 Task Worker 租约/结算**。当前 main 缺 Task ⇒ **T05–T12、T27、T30、T35（及其依赖链）阻塞**。按 02 §12 只推进契约/设计/测试骨架，**不写生产占位**伪造 claim 或租约。
- 依赖 B = S3 Canvas `Read/Write` 冻结可注入 ⇒ T31、T34 及相关验收阻塞。
- 无 A 也能推进：T01–T04、T13–T21（Worker 只经 bridge 端口，用 fake bridge 单测）、T22（离线 catalog 导出）、T23（skills/profiles 纯校验）、T24 的 `agentcontext` 唯一 runner 部分（memory 需 store，等 T05）。
- 不因缺 A 而降低硬门：租约/审批/回执/计费/双库/恢复的验收不能以 fake 代替真实验收，只可作为单元测试替身。

## 5. T04 最小测试替身（单元测试专用，不进生产装配）

| 端口 | 最小替身 | 说明 |
| --- | --- | --- |
| `Sessions` | `fakeSessions`（内存 map：按 Caller.UserID + Scope 隔离） | 只用 api DTO；越权返回 `ErrNotFound` 或 `ErrDenied`，绝不返回他人会话 |
| `Messages` | `fakeMessages`（内存队列 + revision） | 首发 `RunID==""`；重放返回原 `SendResult` |
| `Runs` | `fakeRuns`（`Subscription` 由 slice 驱动） | `Next` 严格 seq 递增、终态后 `io.EOF`；`Run` 无事件字段 |
| `DefinitionResolver` | 表驱动 fake：`scope`/`definition_id` → `RunDefinition` | 未启用 scope 返回 `ErrScopeNotEnabled`；版本不匹配返回 `ErrDefinitionMismatch` |
| `ScopeGate` | 固定 enabled 集合 | 未启用返回 `ErrScopeNotEnabled` |
| `Authorizer` | 记录 action+target，按 owner 判定 | 断言 action/target 来自可信 Caller |
| `Leases` | 内存 `LeaseGrant` + fence 递增；可注入 `ErrLeaseLost` | 不伪装真实 task 表；真实验收接 Task 后另行做（依赖 A） |
| `Now` / `NewID` | 可控时钟、确定性 id 序列 | 测试幂等/过期/CAS 确定可重复 |
| `Wake` | 计数/通道 | 断言回滚不唤醒、提交后唤醒 |
| `CanvasReviewSource`（critique） | `fakeReviewSource`：固定 `ReviewSnapshot` + `InputFingerprint` | 变化输入构造 stale 用例，不 import canvas |
| `CritiqueStore`（critique） | `fakeCritiqueStore`（内存，append-only 版本） | 不允许覆盖既有版本；跨 Caller 返回 `ErrNotFound` |

缺 A 时这些替身只证明端口可实现与契约形状；T10/T11/T27/T30/T35 的硬门仍须真实实现（DB/双库/真实 Worker）后验收。
