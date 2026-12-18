# R02b · B02 冻结合同与租约接管条件（v1）

2026-12-17，基线 `d8c0973`。依据 `F:\codex workspace\bashart-R02b-agent-worker-review-20261217.md` v1.1（D1–D5/B01–B14）与 B01 映射。本文冻结 B03–B06 并行实现所需：**现有 Node/TS Pi Worker 接管 Agent 管理、编排与专属 12 表存储；Go 只保留公共 `/agent/*` 网关、可信 Identity/用户批准依据、Task/Billing/资产/模型/业务工具与上下文能力**。不新建 Go Agent daemon，不恢复旧 Go 目录合并。旧路径在 B11 迁移放行前仍是唯一生产写者；新路径实现先以独立端口/开关运行，禁止在同一用户数据上双写。

## 1　进程拓扑与版本

```text
客户端 → Go 公共入口 /agent/*（identity 登录态校验、限流）→ 私有 HTTP → Node agent 进程（管理 API + Pi 循环 + Agent 库）
                                                                      │ 受限平台调用（服务 token + 用户委托）
                                                                      ↓
                                                            Go 平台 v1 API → Identity/Task/Billing/Assets/模型/业务 tools/context
```

- **Node 进程**：现有 `agent/src/server.ts` 的单进程 HTTP 服务，含私有管理面与 Pi Worker 循环；多副本共享 Agent 数据库（PG schema 或 SQLite 独立文件），副本由 `BASHART_AGENT_WORKER_ID` 区分。首版切换接受短暂停写（D5）。Go 不启动 Node、不运行 Agent 调度器；Node 不可用由 Go 网关返回明确 `503 agent_unavailable`，不回落旧 Go loop。
- **Go 公共网关**：保留 `/agent/*` 路径、方法、DTO/错误/状态码与 SSE 语义（B01 §2）；只做登录态校验、基础请求限制、清除客户端伪造内部头、转发和 SSE 背压/断开处理。不写 Agent 表、不派生/领取 Run。
- **合同版本**：网关→Node 私有管理请求与 Node→Go 平台 API 请求都必须带 `X-Bashart-Agent-Contract-Version: 1`。缺失/非 `1` → HTTP `426`、错误码 `contract_version_unsupported`（Node 对直接入站同样拒绝；网关对无版本私有响应视为协议错误）。平台 API 路径固定 `/internal/platform/agent/v1/*`。版本升级必须另立版本，不双读猜测。
- **配置（环境，不得写日志）**：
  - Go：`BASHART_AGENT_WORKER_URL`（Node 私有管理基址，仅 Go 可达）、`BASHART_AGENT_PLATFORM_TOKEN`（Go 校验 Node 服务）、`BASHART_AGENT_DELEGATION_KEY`（签发/验证用户委托）、`BASHART_AGENT_APPROVAL_KEY`（签发/验证用户批准依据）；TTL：`BASHART_AGENT_DELEGATION_TTL_SECONDS`（默认 86400）、`BASHART_AGENT_CONTROL_LEASE_TTL_SECONDS`（默认 120）、`BASHART_AGENT_CLOCK_SKEW_MS`（默认 5000）。
  - Node：`BASHART_AGENT_PLATFORM_URL`、`BASHART_AGENT_PLATFORM_TOKEN`、`BASHART_AGENT_DELEGATION_KEY`、`BASHART_AGENT_PRIVATE_HOST/PORT`（管理 API 只监听 loopback/私网）、`BASHART_AGENT_WORKER_ID`、`BASHART_AGENT_DB_URL` 或 `BASHART_AGENT_SQLITE_PATH`（运行时角色仅 Agent 专属 schema/文件）、迁移角色变量仅在迁移命令使用、`BASHART_AGENT_MAINTENANCE_INTERVAL_MS`、`BASHART_AGENT_LEASE_RENEW_MS` 等。
  - 密钥不保存在 Agent 表、不返回客户端、不写日志；令牌只放请求头。Node 仅持久化当前会话的受限用户委托（用于重启后续跑，绝不下发客户端）。

## 2　网关 → Node 私有管理合同

**路由**：Node 管理面按 B01 §2 的已挂载 `/agent/*` 方法/路径提供私有 HTTP 服务；Go 网关原样转发 method、path、query、JSON body。公开路径/状态码/错误体由 Node 与网关测试双向保证；Node 不增加未声明公网端点。Node 还必须提供仅网关可调用的内部审批读取：`GET /internal/agent/approvals/{approvalID}`（见 §4）。

**信任头（网关添加并覆写，客户端传入的必须丢弃）**：

| 头 | 值 | 校验 |
|---|---|---|
| `X-Bashart-Agent-Contract-Version` | `1` | 必须为 1；否则 426 |
| `X-Bashart-Agent-User-ID` | 登录主体 `UserID`，由 Identity session 解析 | 必填；Node 仅以此作为 owner/subject，不读 body 自报用户 |
| `X-Bashart-Agent-Session-ID` | 登录会话 ID（可为空，不代表 Agent session） | 可选，仅供审计关联 |
| `X-Bashart-Agent-Delegation` | 网关签发的用户委托令牌（§3） | HMAC 签名、`aud=agent-worker`、`v=1`、`exp` 未过期、`sub==User-ID`；失败 401 |
| `X-Bashart-Agent-Request-ID` | 网关生成的相关 ID | 仅日志/问题定位，不能决定授权 |
| `X-Bashart-Agent-Approval-Credential` | 仅网关在批准 `decide` 请求注入的 Go 批准凭证（§4） | Node 仅在 approve 请求持久化，不向客户端返回、不写日志 |

客户端 Cookie、原始登录凭据、渠道密钥、`X-Bashart-Agent-*` 不得转发到 Node。Node 私有监听不得暴露到公网；SSE 由网关逐块 flush，客户端断开即取消上游，Node 不维护第二套网关游标。

**用户委托令牌格式**：`base64url(header).base64url(payload).base64url(HMAC-SHA256(header.payload, DELEGATION_KEY))`。
- header `{"alg":"HS256","typ":"AgentDelegation","v":1}`
- payload `{"v":1,"aud":"agent-worker","sub":"<userID>","sid":"<loginSessionID>","scope":"agent","iat":<unix>,"exp":<unix>}`
- Node 校验签名字节等值、`v=1`、aud、exp（允许 ≤ `CLOCK_SKEW_MS` 的时钟偏差、签发时间不在未来超偏差）；失败统一 401，不回显令牌。Node 可持久化每会话最新有效委托以支持重启后续跑；委托过期则不再发起用户授权的新平台执行调用，直到有效请求刷新（fail-closed）。

**公开 SSE 语义**：`GET /agent/runs/{id}/events` 的 `snapshot`（无 id，带 Run 视图）+ 可见 worker 事件（`text_delta`/`tool_call`/`tool_result`/`status`）+ `terminal` 为最后事件并关闭；`after`/`after_seq`/`Last-Event-ID` 严格 `seq > after`；内部 `control_*`/`tool_batch`/`checkpoint`/release 行不进入公开流。Node 以持久事件序号生成 SSE，网关只转发换行/Flush。

## 3　Node → Go 平台 v1 API

**鉴权**：所有请求带 `Authorization: Bearer <PLATFORM_TOKEN>`（Go 常量时间比较，缺失/错误 401）、`X-Bashart-Agent-Contract-Version: 1`。除安全维护端点 `POST /owner/check`、`POST /control/release` 外，还必须带有效 `X-Bashart-Agent-Delegation`；body 中 `owner_user_id` 必须等于委托 `sub`，否则 403 `forbidden`。Go 当前验证服务身份和用户委托**两者不可互相替代**；服务 token 不授予读取用户数据/执行模型或工具的权限。

**错误包体**（所有非 2xx；HTTP 状态仅辅助，调用方按 `code` 分支）：
```json
{"error":{"code":"invalid|unauthorized|forbidden|not_found|conflict|idempotency_conflict|budget_exhausted|lease_lost|owner_inactive|scope_not_enabled|approval_required|approval_invalid|approval_expired|unavailable|timeout|duplicate_step_mismatch|contract_version_unsupported|internal","message":"不含凭据的短文案","retryable":true}}
```
已知旧错误可映射（`invalid_value→invalid`、`duplicate_id→duplicate_step_mismatch` 仅用于 step 异参、`run_not_found→not_found`）。handler 不得把渠道密钥、用户 token、数据库 DSN、私有图片 URL 放进 message/log。

**超时/重试**：Go 平台 HTTP server 写操作默认 10s（模型步另设 ≥ 上游超时 + 结算预算的 server timeout；Node 客户端对模型步不设短于 Go 的硬超时，断线后以相同 step ID 查回/重试）；非幂等控制/工具调用必须带稳定操作键，客户端只对 `retryable:true` 或网络不明且语义幂等的请求重试。未知上游/业务结果不得当“未执行”自动重放。

### 3.1 端点清单（v1）

#### `POST /internal/platform/agent/v1/owner/check`
请求 `{"owner_user_id":"..."}`；响应 `{"active":true,"status":"active"}`。服务 token 即可（维护/调度可调用）；Identity 实时查账号，不读 Agent 表。错误 `owner_inactive`（403）或 `not_found`。

#### `POST /internal/platform/agent/v1/profile`
需委托；请求 `{"owner_user_id":"...","scope":{"type":"asset|drama|drama_episode","id":"..."}}`。
响应：
```json
{"owner_active":true,"scope_enabled":true,
 "models":[{"id":"<text logical model code>","capability":"text","context_window":131072}],
 "limits":{"max_steps":12,"max_tokens_per_step":4096,"max_cost_microcredits":50000,"context_window":131072},
 "tools":[{"name":"critique.report.read","version":1,"description":"","input_schema":{},"output_schema":null,
           "write":false,"approval":"none","cost":{"unit":"none","per_call":0},
           "surfaces":["agent"],"scopes":["asset"]}]}
```
- Go 只返回**当前允许**的模型（enabled text，按 `code` 排序）、政策上限和该 scope 下已注册的 live 工具规格（Critique 8 + Drama 4 中允许的；不因请求放宽）；工具名、版本、schema、审批/写属性、cost 与离线 `TOOL_SCHEMA.json` 对等。未知 scope 由 Node 以 `scope_not_enabled` 拒；Go `profile` 对不支持 scope 也可返回 `scope_enabled:false`。`owner_active=false` 时 Node 不得新发送/派发。
- Node 依此冻结 Profile/Skill/Tool/Model 引用与版本；Node 的内部静态默认 profile（`platform.agent@1`、系统提示、max steps/cost/token）属于 Node 代码；Go 不返回任意系统提示。Node 只能缩小 Go 允许的工具/模型集合，超权声明拒绝。

#### `POST /internal/platform/agent/v1/control/submit`
需委托；请求 `{"owner_user_id":"...","run_id":"...","idempotency_key":"agent.run:<runID>"}`。
响应 `{"task_id":"...","run_id":"...","owner_user_id":"..."}`。
Go 经 `Task.SubmitControlLease` 提交 unbilled `agent.run` 控制 Task（target `agent:<owner>`、BusinessRef=run_id、OperationID=`run`），同幂等键返回同一 task；owner 停用返回 `owner_inactive`，异参/同键不同 run 返回 `idempotency_conflict`。

#### `POST /internal/platform/agent/v1/control/claim`
请求 `{"worker_id":"...","slots_free":1}`。响应 `{"claim":null,"retry_after_ms":1000}` 或
```json
{"claim":{"task_id":"...","lease_id":"...","fence":7,"run_id":"...","owner_user_id":"...",
          "expires_at":"2026-12-17T...Z","cancel_requested":false},"retry_after_ms":0}
```
`task_id==lease_id`（旧 Task 映射），`fence` 为不可复用执行代次（Task epoch）；`expires_at` 是 Task 真实租约到期（UTC RFC3339Nano），`cancel_requested` 来自 Task。Claim 仅限 `agent.run` 控制任务；未通过 owner/target 授权或已撤销的 lease 不发放。Node 取得 claim 后必须按 §6 在 Agent 库登记成功，才可执行。

#### `POST /internal/platform/agent/v1/control/renew`
请求 `{"worker_id":"...","run_id":"...","lease_id":"...","fence":7}`；响应同上 `claim` 对象（续租后的同 task/lease/fence 与新的 `expires_at`、`cancel_requested`；续租不改变持有者）。服务 token 即可或委托可选（兼容重启后安全续租需节点持有有效租约）；`lease_lost`（409）表示过期/被接管/epoch 不符，Node 立即停写。Node 续租不得把 `write_expires_at` 延到新 `expires_at - skew` 之外，且仅在旧 `write_expires_at` 前成功更新本地租约行。

#### `POST /internal/platform/agent/v1/control/release`
请求 `{"worker_id":"...","run_id":"...","lease_id":"...","fence":7,"status":"succeeded|failed|canceled","reason":"..."}`。服务 token 即可；响应 `{"converged":true,"already":false}`（已终态/已失租也视为收敛 `already:true`，HTTP 200；非收敛错误 `retryable`）。Go 仅经 Task `CompleteClaimed`/`FailClaimed` 结束未计费控制 task，绝不结算/退款；失租不覆盖 Task。Node 在 terminal 事务中先记 pending release（E2），再重试此端点；8 次耗尽保留 `abandoned` 证据，人工/结果核对后才能清理。

`control/fence` 不单独暴露：**每次用户范围执行调用（model-step/tools.invoke）都携带 control 三元组并由 Go 重新 Task Fence + owner/target 实时校验**；读路径（profile/owner）不授予执行权。 

#### `POST /internal/platform/agent/v1/model-step`
需委托；请求：
```json
{"owner_user_id":"...","run_id":"...","step_id":"ms_<stable>","step_index":0,
 "model_id":"agent-text","max_output_tokens":4096,
 "control":{"worker_id":"...","lease_id":"...","fence":7},
 "request":{"messages":[{"role":"user","content":"..."}],"system":"...","tools":["..."],"max_output_tokens":4096}}
```
`request` 为规范模型请求（canonical content/tool_call 按现有 TS content 格式，由 Node 生成）；Go 对 control 做 Task 实时 Fence + 委托/owner/target 校验，再走现有 Task `agent.model_step`（幂等 `agent.model_step:<runID>:<stepID>`，规范输入指纹、预算预留/结算、资产授权解析、上游凭据与错误分类；不足预算在 intake 拒绝零上游零扣费；未知结果不自动重放；结算后 Task 写失败重试只补状态）。响应与旧 `model-step.result` 的 payload 相同：
```json
{"step_id":"ms_...","status":"completed",
 "message":{"text":"...","tool_calls":[{"call_id":"...","name":"...","args":{}}]},
 "usage":{"input_tokens":12,"output_tokens":5,"cached_tokens":0,"cache_write_tokens":0},
 "stop_reason":"stop|tool_use|length","cost_microcredits":17}
```
同 step 同参重放返回原结果/原扣费；同 step 异参 `duplicate_step_mismatch`；`lease_lost`/`budget_exhausted`/`forbidden`/`unavailable`/`timeout` 按错误包体。Node 不接触渠道密钥、账本或上游；不把 `cost_microcredits` 自行改写。

#### `POST /internal/platform/agent/v1/tools/invoke`
需委托；请求：
```json
{"owner_user_id":"...","run_id":"...","operation_id":"tb_<batch>:0","idem_key":"op_<stable>",
 "control":{"worker_id":"...","lease_id":"...","fence":7},
 "tool_name":"critique.review.cancel","tool_version":1,"args":{"review_id":"..."},
 "scope":{"type":"asset","id":"..."},
 "approval":{"credential":"<Go 签发的批准凭证>"}}
```
`approval` 对 `write=true` 或 `approval!=none` 的工具必填；只读 `none` 工具省略。Go 校验 control Fence、委托/owner、当前工具目录 name+version、冻结/输入 schema 与策略（`by_policy` 无规则需显式批准，绝不自动放行），重新校验当前账号与目标域授权；对写工具必须验证批准凭证（§4）绑定 owner/run/operation_id/tool/version/args 摘要/scope/def id+version 且未过期。调用业务 Provider 时以可信 `Caller.UserID=owner`、`Run{RunID, LeaseID, Surface:"agent", ScopeID=scope.id}`、稳定 `IdemKey` 构造 `toolapi.Call`；业务域独立执行授权、幂等与真实副作用。请求/结果不向客户端回显批准凭证或密钥。

业务结果响应 HTTP 200：
```json
{"status":"ok|denied|error","content":[{"kind":"text|json","text":"..."}],
 "error":{"class":"denied|invalid|unavailable|rate_limited|internal","message":"...","retryable":false},
 "cost":[{"unit":"...","amount":0,"ledger":"..."}]}
```
`status=error/denied` 是真实工具结果（可写回执）；验证失败/失租等平台错误仍用非 2xx 错误包体。Go 必须按 `idem_key` 写持久平台操作记录（先 intent，后 succeeded/failed 与结果），见 §3.2；同 `idem_key` 异参拒绝；重试返回已存结果；未知结果不重放副作用。

#### `POST /internal/platform/agent/v1/tools/result`
需委托；请求 `{"owner_user_id":"...","run_id":"...","operation_id":"...","idem_key":"op_..."}`；响应 `{"found":true,"status":"intent|succeeded|failed","result":{...ToolResult 同上...}}` 或 `{"found":false}`。Node 在业务成功但回执未确认/进程重启时按稳定 op ID 查回；`intent` 继续等/停派，不自动重发；`found=false` 才可依据 Node 自身持久 intent 规则决定是否首次调用（见 B09/B10）。跨 owner 返回 not_found。

#### `POST /internal/platform/agent/v1/context/fetch`
需委托；请求 `{"owner_user_id":"...","scope":{"type":"...","id":"..."},"selections":[{"id":"...","kind":"...","ref":"..."}]}`。
响应（Go 只负责逐 Provider 读取/权限；顺序、预算、裁剪、合并、去重归 Node）：
```json
{"providers":[{"name":"critique","requirement":"optional","fragments":[{"id":"...","key":"...","provider":"critique","title":"...","text":"...","tokens":12}],"error":null},
              {"name":"drama","requirement":"optional","fragments":[],"error":{"code":"invalid|denied|unavailable","message":"..."}}]}
```
Go 调业务域 Provider（Critique/Drama）真实读取，owner 来自委托且与 body 一致；选择只作定位、不授权；不得泄露跨账号标题/正文。Node 按固定顺序/账号隔离/预算/去重执行：required provider 错误/空/超预算 → 该步在任何模型调用前停；optional 记录 omitted 并继续。工具目录/profile/上下文路径均不得新增未启用高权限工具。

### 3.2 Go 平台操作记录（工具幂等/查回）
B06 在 Go 新平台能力中增加专属操作账本（新迁移，表中不放渠道密钥/批准凭证），主键 `(owner_user_id, idem_key)`，至少：`run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status(intent|succeeded|failed), result_json, error_json, created_at, updated_at`。进入业务 Provider 调用前同事务/临界区写/确认 intent；成功/失败回填真实结果；同 idem_key 同参重试只返回原结果；异参 `idempotency_conflict`；`intent` 未知只返回 intent 不重复派发。事务/回滚/并发用 SQLite 与 PG17 测试。这是 Go 的“执行事实/查回”权威，不替代 Agent 的 `agent_receipts`（Node 保存其批次意图/视图）；不得直接使用/迁移 Agent 12 表。

## 4　用户批准依据（D4）

- Node `agent_approvals` 保存 pending/approved/denied/expired 状态、绑定字段、call digest 与业务凭证引用；**只有经 Go 网关认证的用户决定才能改变审批**。Node 无法单凭本地标记触发需要批准的工具。
- Go 公共 `POST /agent/approvals/{approvalID}/decide`（Bearer/cookie 会话）：
  1. 网关认证调用者，建用户委托，向 Node 私有 `GET /internal/agent/approvals/{approvalID}` 读取绑定（带 contract/委托；不是公开路由）；
  2. 校验审批归属 `owner_user_id==caller`、状态/有效期；不匹配按旧契约返回 404/403/409；
  3. `decision=approve` 时由 Go 用 `APPROVAL_KEY` 签批准凭证（HMAC-SHA256 JWT-like，header `typ:AgentApproval`，payload）：
     `{"v":1,"aud":"agent-platform","approval_id","owner_user_id","run_id","operation_id","target":{"type","id"},"definition_id","definition_version","tool_name","tool_version","call_digest","iat","exp"}`
     `exp <= approval.expires_at`，且不超过当前时间+批准最长 TTL；把凭证通过内部头 `X-Bashart-Agent-Approval-Credential` 附着到转发给 Node 的 `decide` 请求。`deny` 不签发；Node 必须清除旧凭证。
  4. Node 事务保存决定 + 幂等（owner+idempotency_key 唯一）并保存批准凭证（仅内部列/表，不出现在 API/日志；拒绝决定清除凭证）；同键同参重复返回原结果（网关可重签同绑定有效凭证），同键异参拒绝。
- Node 在 `tool-advance` 恢复时需 approval 状态 approved **且有有效凭证**；过期/拒绝/撤权/凭证缺失或与 call 绑定不符永不调用 Go 写工具。Node 自身 TTL 过期/策略复检为 fail-closed。
- Go `tools/invoke` 是最终执行闸：验证凭证签名、`v/aud/exp`、所有绑定字段与 `args` 规范 digest、当前账户/目标授权与工具 live 目录；任何不符返回 `approval_invalid`/`approval_required`/`approval_expired`/`forbidden`，不调用业务 Provider。已批准凭证也不能绕过业务域最终校验或幂等；重复同 op 请求只返回已存结果。撤权以当前 Identity/业务域实时校验为准；旧批准重放被工具版本/args/目标/有效期绑定拒绝。 

## 5　事务与持久化归属（Node 与 Go）

- **Node 独占 Agent 库**：12 张既有表（`agent_sessions`, `agent_session_queues`, `agent_messages`, `agent_send_requests`, `agent_runs`, `agent_run_snapshots`, `agent_run_events`, `agent_run_checkpoints`, `agent_approvals`, `agent_approval_decisions`, `agent_receipts`, `agent_memories`）+ Node 自有迁移账本/调度租约字段/凭证列。B03 建立 Node 迁移（兼容 00034–00038 结构，历史旧迁移不改）、PG 独立 schema+运行时/迁移分离角色、SQLite 独立文件；Node 运行时仅访问专属 schema/文件，不读平台表。
- **Go 独占**：Task/billing/credit/identity/grants/assets/业务域表、平台操作账本（§3.2）、网关索引/审计所需表（若有）。Go 网关联不直连 Agent 表（迁移工具在独立迁移角色/进程，不在 Go/Node 运行时角色）；Node 不访问平台表、不持渠道密钥/用户登录凭据。
- **凭证持久化**：Node 可在 Agent 专属表保存当前会话的受限用户委托与审批凭证引用（绝不返回公开 API/日志）；B03 DDL 说明新增列/表、双库兼容与降级。审批表凭证字段缺失/过期时按未批准；重新请求批准，不默认放行。

## 6　跨库租约接管条件（B08/B02 前置，必须由双实例 V2 证明）

**事实**：Task 执行租约（Go）与 Agent 写版本（Node 库）分属两个事务域；禁止用一次先查后写宣称原子。设 Node 收到 control claim 的 Task 代次 `fence`、`expires_at`；Node 库对每个 Run 同步保存当前持有者/代次/两个到期字段（具体列/表由 B03 双库 DDL 定义），且所有 Node 写事务（建/更新 Run、事件、检查点、回执、审批决定、终态）都条件检查 `run_id + holder = self + fence = current + now < write_expires_at + run 非终态`，否则 `lease_lost` 且零变更。

1. **写权限上界**：`write_expires_at = control_expires_at - CLOCK_SKEW_MS`（`CLOCK_SKEW_MS` 默认 5s；若 `write_expires_at <= now` 不得执行）。Node 本地写权限**永不晚于**对应 Task 租约到期；Task 续租后按新 `expires_at - skew` 更新，且仅在旧 `write_expires_at` 之前成功更新。Node 内部时钟偏差按 `CLOCK_SKEW_MS` 保守扣减。
2. **登记先于执行**：Node Task claim 返回后，必须在同一事务锁/条件更新 Run 行登记 `task_id, lease_id, fence, worker_id, control_expires_at, write_expires_at`；登记成功前不读快照/不执行/不发 Go 调用。若 Run 终端，释放 claim；若已有**旧持有者未过期的 `write_expires_at`**，新 claim 不得登记/开始（释放或等旧写权到期后再领取/续租），直至旧写权过期或旧持有者已在 Node 库显式封停。崩溃接管因此总等旧写权到期才执行。
3. **计划内交接**：先让旧 Node 停止写并在 Agent 库把旧 `write_expires_at` 封停/结束（或等其到期），再由 Go `control/release` 释放旧 Task 租约，之后新 Node claim/登记；旧写者之后任何带旧 fence 的 Node 写均失败，Go 外部调用因旧 Task fence/epoch 失效被拒。不得先释放 Go 租约再让旧 Node 继续写。
4. **旧持有者/失租**：Task `renew` 返回 `lease_lost`/`cancel_requested` 或 Node 写检查失败，立即终止本地工作并停发新的 Go 调用；不自动重派已完成工具。旧代次 Node 写为零；Go 对每次 model-step/tools.invoke 实时 Fence + 当前 owner/target 授权，旧 fence 即使到达也被拒（`lease_lost`）。Go 对在途外部效果无法撤回，必须在 Node 先写 intent/稳定 op ID，业务成功但回执缺失由 tools/result 查回、未知停派（不重复副作用/结算）；V2 必须记录并验证这些交错。
5. **撤销屏障边界**：首版不宣称“Go 吊销瞬间两库都即时拒写”。Task 到期接管由 `write_expires_at` 保守上界保证；计划内交接按 3 先封停旧写权再释放；若 Go 强制提前吊销/重绑定旧 Task 租约而旧 `write_expires_at` 未过期，新持有者按 2 等旧写权到期后才登记执行（Node 不会在旧写权未过期时启动新持有者），期间任务可续租/排队。评审稿 §5.1 要求的严格即时跨库撤销（如需要）另需证明撤销屏障/单事务权威，不在首版偷偷当作成立；V2 覆盖撤销/在途写入交错并记录该边界。
6. **终态释放**：Node 在唯一终态事务同时写终态事件/Run 终态 + `release pending`；之后调 Go `control/release`（失败按 E2 重试，指数退避、8 次后 `abandoned` 保留待人工核对）。不得因释放失败把 Run 回滚成 running；不得重复终态或二次结算。Claim 到已终态 Run 只做释放收敛，不执行。

## 7　B03–B06 并行分界与交付

| 线 | 独占路径/交付 | 必须按本合同实现与测试 |
|---|---|---|
| B03 数据 | `agent/src/store/**`, `agent/migrations/**`, 相关测试/依赖脚本；Node 双库存储与迁移 | 12 表兼容基线、版本账本、PG 独立 schema/角色/迁移角色、SQLite 文件；队列/首发/CAS/事件/审批/回执/清理/租约字段的事务与幂等；历史数据导入/校验/回退基础 |
| B04 Go 网关/授权 | 新 Go 网关与授权实现路径（不与 B05/B06 文件重叠）、测试；公共 `/agent/*` 代理与 SSE、用户委托、审批凭证、`/owner/check`、服务鉴权 | 伪造/缺委托/过期委托/错误 owner/旧批准/私有头清除测试；未知版本 426；Node 不可用明确 503；确认 Go 不写 Agent 表 |
| B05 Go 执行 | 新 Go 平台执行实现路径、测试；`/control/*`, `/model-step`, Task/模型/资产/预算查回 | 限定领取/续租/fence/release、预算不足零调用、重放零扣费、同 step 异参、结算后写失败、未知不重放；可以复用旧 assembly 平台逻辑但不得保留旧 Go Agent 循环作为新路径执行者 |
| B06 Go 业务能力 | 新 Go 工具/上下文/操作记录实现路径、测试；`/tools/invoke`, `/tools/result`, `/context/fetch`, 工具目录/profile | 12 项工具基线、schema/version/approval 校验、用户批准凭证、业务域授权/幂等/查回、两域 context 真实读取、跨账号/同键异参/撤权负例；工具不因迁移新增启用 |

主控冻结 B02 并负责共享装配、网关路由接入、Node 管理/运行集成、迁移演练、V1/V2/V3 与最终提交。B03–B06 的 Go/TS 合同测试共享 `contracts/agentworker/v1/cases.json` 的版本/错误/未知版本/委托/批准/租约字段正反例（实现后由主控/B04/B07 补齐并核对）；**任何一方不得改写本合同字段含义**，确需变更先回报主控升版本。

## 8　实施补记（B10–B13 落地记录，2026-12-17）

- 共享合同正反例已落 `contracts/agentworker/v1/cases.json`（版本/错误/委托/批准/租约/幂等），Go 侧由 `assembly.TestAgentWorkerContractCasesFile` 固定；B04/B07 的 token/错误/批准/租约测试覆盖同一矩阵。`/internal/platform/agent/v1` 的 `owner/check` 等平台路径与本版本保持；原十帧已全部退役，不存在旧 `/internal-agent/*` 路由。
- **E3 扩展端点**：新增 `POST /internal/platform/agent/v1/control/inflight`，服务 token（可选委托且须同 owner）鉴权、`{"owner_user_id","run_id"}` → `{"in_flight":bool}`，只读 Task `InFlight` 公共 DTO；Node `PlatformClient.taskInFlight` 用于删除会话清理占用判断。属于 B02 §3 的增量只读端口，不改变任何既有操作语义。
- **租约/接管实现参数**：B05 control 租约默认 TTL 120s、时钟偏差 5s；Node `BASHART_AGENT_CLOCK_SKEW_MS` 默认 5000（V2 可配 500）；`write_expires_at = expires_at - skew` 与 §6 一致；计划内交接首版未新增 Go seal 端点，按到期接管（边界见 `04-r02b-agent-worker-process-migration.md`）。B03 拒绝复用已持写权代次（必须新 Task fence）；`decideApproval` 新决定需当前 live guard，纯幂等 replay 除外。
- **Node 私有管理面内部审批读取**：`GET /internal/agent/approvals/{id}` 走网关签发的可信头校验，返回 B04 约定绑定对象（无凭证）；B04 在 approve 时签发 `X-Bashart-Agent-Approval-Credential`，deny/冲突重放不签发；客户端同名头始终被网关剥离。
- **运行模式**：B10 期间临时用 `BASHART_AGENT_RUNTIME_MODE=legacy|worker` 做单写切换；**B13 已删除 legacy 分支与 `BASHART_AGENT_WORKER_TOKEN` 旧鉴权**。`cmd/server` 现无模式开关，始终装配 `AttachAgentWorker`；Go 必需 env 为 `BASHART_AGENT_WORKER_URL`、`BASHART_AGENT_PLATFORM_TOKEN`、`BASHART_AGENT_DELEGATION_KEY`、`BASHART_AGENT_APPROVAL_KEY`（numeric env 见 `assembly.AgentWorkerWiringConfigFromEnv`）。回退只能通过 B11 已验证的备份/恢复流程与前一版本二进制，不能在同一进程同时挂旧/新写者。
- **B13 退役**：删除 `capability/agent`（仅留无代码 `doc.go` 作 G6 历史迁移归属标记）、`capability/agentcontext`、`capability/tools/toolbox`、`capability/agentmemory`、`capability/agentprofiles`、`capability/agentreceipt`、旧 assembly Agent 运行时/存储/路由/帧与旧测试、`foundation/agentprotocol` 帧校验（仅保留 B05 所需 11 个错误码为 assembly 常量）。中性契约移至 `foundation/toolcatalog`、`foundation/turncontext`；Go 模型步类型收敛为 `assembly` 内 neutral 类型。
