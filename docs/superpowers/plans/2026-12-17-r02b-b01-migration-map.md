# R02b · B01 差异与迁移映射（基线 b76492c）

2026-12-17。配合 `F:\codex workspace\bashart-R02b-agent-worker-review-20261217.md` v1.1 的 D1–D5/B01–B14；复用 `.superpowers/sdd/master/agent-process-migration-inventory.md`，本文只补 HEAD 后差异、现有 HTTP 路由/接口对照、10 帧去向与双库测试映射。**迁移前旧 Go 路径仍是唯一写者。**

## 1　HEAD 差异（相对盘点基线 a2fb2d9）

- `1a28cbf`（E/R11）+ `7abc017`：`store.New` 必须有 `OwnerGate` 与 `RunOccupancy`；`AttachAgent` 注入 identity `TaskPrincipal` 活跃检查与 `Task.InFlight` 占用查询。
- 停用账号在 `SendFirst`（已提交幂等重放除外）/续聊/queue promote/resume/`ClaimQueuedMessage`/`CreateRun`/`StartRun*`/`MarkRunRunning`、Dispatcher 各 tick（skip 当前 owner、不阻塞其他 owner）拒绝；`tasklease` 的 claim/renew/fence 及所有 worker 写帧随之拒绝；重新激活可按原持久状态续派。
- E 后新增 `AgentRuntime.RunMaintenance`、`StoreControl.RetryPendingControlLeaseReleases`；`RunDispatchLoop` 首次 tick 即维护、默认 30s、失败 30s→60s→120s→240s→5m 退避且不阻断 dispatch；重启立即重扫。
- cleanup keyset 扫描、保留 live run/非终态 receipt/未决 approval/未匹配 released 的 control trace/`RunOccupancy` busy 或错误；abandoned 释放 8 次后保留待人工核对；Task/Billing 账务行不读不删、不新增退款写入。E3 的真实 `Task.InFlight` 适配器仍需迁移后跨进程对等证据。
- E 后 V1 复跑仍 PASS（`vm3-e-v1.log`），源快照为 `a2fb2d9` 的 V1 harness；E 后 12 张表 schema 未变（仍 00034–00038）。

## 2　实际挂载 HTTP 路由 ↔ 声明方法（保留兼容面）

现有 `capability/agent/api/contract.go` 的三个业务门面只在 `surface/http/handler.go`、`ops.go` 中按下列实际挂载暴露。**Node 新管理 API 对每个已挂载路径/方法保持方法、路径、DTO、错误类别、状态码和 SSE 可见事件；未挂载的声明方法仅是接口差距，不新增公网路由。**

| 已挂载方法/路径 | Go handler | 声明接口 | 迁移目标 Node 管理与持久化 |
|---|---|---|---|
| `POST /agent/conversations/messages` | `sendMessage` | `Messages.Send` | 首发/续聊、原子幂等 receipt（`agent_send_requests`/messages/queues）；首发响应无 RunID，重复同键回原结果 |
| `GET /agent/sessions/{sessionID}/queue` | `getQueue` | `Messages.Queue`（路径参数式） | owner+scope 读取队列/消息投影 |
| `POST/PATCH /agent/sessions/{sessionID}/queue` | `updateQueue` | `Messages.UpdateQueue` | revision CAS 暂停/恢复/显式提升；停用仅允许 pause |
| `PATCH /agent/sessions/{sessionID}/messages/{messageID}` | `editMessage` | `Messages.EditQueuedMessage` | 仅 queued 消息按 revision 修改 text/selection 等当前可编辑字段 |
| `DELETE /agent/sessions/{sessionID}/messages/{messageID}` 或 `POST .../withdraw` | `withdrawMessage` | `Messages.Withdraw` | 撤回 queued 消息与 queue revision CAS |
| `POST /agent/sessions/{sessionID}/archive` | `archiveSession` | `Sessions.Archive` | 归档；归档 Read 语义；不删除财务/回执证据 |
| `DELETE /agent/sessions/{sessionID}` | `deleteSession` | `Sessions.Delete` | 软删 + 立即尝试清理；未决证据保留 `cleanup_pending=true` |
| `GET /agent/sessions/{sessionID}/runs` | `listSessionRuns` | **未在 Sessions 接口声明**（已挂载） | owner 的 Run 列表分页，Run 不嵌事件 |
| `GET /agent/runs/{runID}` | `getRun` | `Runs.Get` | Run + Approvals 投影，不含事件数组 |
| `GET /agent/runs/{runID}/events` | `streamRunEvents` | `Runs.Subscribe`（SSE 传输） | Node 持久事件、`seq>after` / `after` / `after_seq` / `Last-Event-ID` 严格续读，终态关闭，内部事件不外发 |
| `POST /agent/runs/{runID}/cancel` | `cancelRun` | `Runs.Cancel` | 持久取消意图、可重试；快照/终态只有一个状态 |
| `POST /agent/approvals/{approvalID}/decide` | `decideApproval` | `Runs.Decide` | approve/deny + idempotency_key（或 Idempotency-Key 头），只 owner；成功响应 ApprovalView |

**声明但当前未挂载（不新建公网入口）**：`Sessions.List`、`Sessions.Get`、`Sessions.History`、`Sessions.Rename`。Node 内部可提供必要存储查询，但 Go 网关不对外新增这些路由；未来若启用需另案合同。

**内部/保留路由**： `GET /agent/runs/{runID}/events` SSE 的 `snapshot`（无 id，首帧，带 Run 视图）与后续命名事件；公开 SSE 仅 worker `text_delta`/`tool_call`/`tool_result`/`status` + `terminal`（内部 `control_task`/`tool_batch`/`checkpoint`/`control_lease_release` 不外发）；`event: terminal` 是最后事件并关闭流。错误状态映射与 DTO 字段以当前 `handler.go`/`ops.go`/`dto.go` 为准，Node 按同一响应结构测试。

## 3　旧 `/internal-agent/*` 十帧 → Node 新所有权与 Go 平台边界

| 旧帧 | 旧 Go 实现 | Node 新职责 | Go 仍需保留的权威/接口 | 迁移验收/B01 依据 |
|---|---|---|---|---|
| `claim`、`renew` | `workerhttp.Service` + `tasklease` + `Task` 控制租约 | 调度器用 Task 限定领取；Node 库登记持有者、Task 代次/fence、到期时间；本地任一写事务校验 | Task 签发/续租/撤销/隔离/完成/释放 `agent.run` 控制租约；服务身份+用户委托；mTLS/签名内部调用 | 双实例争领仅一个生效；旧代次写入 0；失租中断；沿用 R03–05、E 门禁 |
| `snapshot` | `workerhttp.Snapshot` + `snapshot.Takeover` | 读 Node 独占冻结快照、确认事件、批次/回执与检查点，在 Node 库投影同一/新 Run | 无（Go 不读 Agent 表）；资产/模型参考来自 Go 授权端口 | 同 Run 接管不重注、不重放已完成工具；199/200/201；失效检查点 fail-closed |
| `cancel` | `workerhttp.Cancel` + store.CancelRun + Task release | 持久化取消意图，条件更新唯一终态，随后释放 control 租约（可重试） | Task 撤销执行权/取消未完成步骤；Go 外部副作用调用前实时校验 | 取消与完成仅一终态；旧持租者拒绝；E1 停用保留证据 |
| `model-step` | `workerhttp.ModelStep` + `assembly/agent_billing.go` | 稳定 step ID/规范输入、调用平台受限模型执行并持久使用量/费用结果；不持渠道密钥 | Go 模型执行：Task `agent.model_step` 报价/预留/claim/fence/上游、资产授权、Billing 结算、结果查询、未知结果停派 | 预算不足零上游；同 step 重放零新增扣费；同 ID 异参拒绝；结算后写失败恢复；V1 两步各一次结算 |
| `tool-batch`、`tool-advance` | `workerhttp.ToolService` + `assembly/agent_tools.go` + route/approval/store | Node 保存冻结工具批次、顺序、审批等待、恢复位置与真实回执；凭 Go 批准依据请求业务执行 | 授权上限/工具目录；用户批准依据的独立验证（可撤销/过期）；业务域最终授权与真实原子副作用/操作查回；工具结果按稳定 op key 查询 | 待批暂停→批准续跑；TTL/撤权/篡改/旧批准的负例；业务成功回执前中断查回；未知停派；12 项基线 |
| `compaction`、`events` | `workerhttp.Compaction/Events` + store runtime/checkpoint | Node 事务写检查点/事件/确认序号；未确认事件不推进恢复；分配唯一单调 seq；事件是恢复权威 | 无平台业务写入；Go 仅转发 SSE 并处理断开/背压 | 检查点真实 entry id；199/200/201；事件 seq>after、断线重连续读；终态后内部 release trace 不进入公开 SSE |
| `terminal` | `workerhttp.Terminal` + `FinishRunTerminal` + release trace | Node 事务持久化唯一终态、usage/终态事件与待释放记录；事件与状态同事务；重试只补释放不重复结算 | Go Task 幂等完成控制 task；释放失败可重试收敛；停用/清理仍保留未决证据 | 取消/完成竞争一终态；旧租约不能覆盖；释放 pending→released/abandoned 可定位；V1/V2 |

**新边界（B02 冻结）**：Node 对 Agent 12 表拥有唯一写权；Go 网关不写 Agent 表、不调度、不执行业务编排。Go 的平台端口以服务身份+用户委托调用，不得暴露任意 SQL/URL 代理/泛用账务写；Node 不持渠道密钥、用户 Cookie/原登录凭据或任意写平台表权限。Task 执行租约与 Agent 写版本分属两个事务域，**B02 必须先定义并证明接管时序/保守截止/跨库撤销屏障；未证明前不能把“先查一次租约再写”当原子性**（评审稿 §5.1）。

## 4　双库与测试映射（迁移对等/复用）

现有证据目录 `.superpowers/sdd/master/`；旧 Go 路径在迁移验证前保留，V1/V2 新边界验证需另建或改造 harness（B12）。

| 迁移面 | 现有 Go SQLite/race 证据 | 现有真实 PG17 证据 | Node 迁移后对等要求 |
|---|---|---|---|
| 12 表 schema/迁移 | `backend/migrations/00034–00038_agent.sql`；`store/store_*_sqlite_test.go`、`vm3-e-agent-store-race-2.log` | `vm3-e-agent-pg-live.log` 19/19，`store.New` 双库 schema + 唯一/CAS/事务 | `agent/migrations` 新版本账本（兼容 12 表），SQLite 与 PG 分别空库/历史导入/重复迁移/回滚负例；`agent_role` 仅专属 schema 权限，迁移角色分离 |
| 会话/队列/首发幂等 | `TestAgentMessageSend*`、`store_lifecycle_test.go`、http/workerhttp `-race` | `TestPG_Live_AgentSendFirstAndQueueCAS`、`SendFirstConcurrent...` | Node 同键同参一次、异参拒绝；暂停/提升串行；停用拒绝但 pause 允许；分页/owner 404 |
| Run/事件/检查点/恢复 | `store_runtime_sqlite_test.go`、`snapshot/takeover_test.go`、`workerhttp/takeover_test.go`、`recovery_continuation_test.go`、`vm3-e-assembly-race.log` | `TestPG_Live_AgentRunEventsSSEAndCleanup`、`AgentRunEvents`、`AgentRecoveryReads...` | Node 自事务：latest_seq/confirmed_seq 单调、事件去重、终态唯一、checkpoint 真实 entry、199/200/201、接管/旧代次拒绝 |
| 审批/回执/工具 | `store_approval_receipt_sqlite_test.go`、`assembly/agent_tools_sqlite_test.go`、`vm3-next-go-race.log` | `vm3-next-go-pg-live.log`、`vm3-e-agent-pg-live.log` 的 approval/receipt 并发用例 | Node 审批/回执表真实事务 + Go 用户批准凭据/业务查回；TTL/撤权/同键异参/未知/旧批准拒；两域工具调用一次副作用 |
| 停用/清理/维护 E1–E3 | `store_lifecycle_test.go`、`workerhttp/service_lifecycle_test.go`、`dispatch_lifecycle_test.go`、`http/lifecycle_test.go`、`assembly/agent_lifecycle*_test.go` | `TestPG_Live_AgentCleanupRetainsUnresolvedEvidenceAndScansPastIt`、`AgentRunEventsSSEAndCleanup` | Node 停用阻断 dispatch/领取/写帧；E2 启动重试释放→清理、30s..5m 退避、8 次 exhausted 证据保留；E3 真实 `Task.InFlight`→RunOccupancy→清理 跨进程对等 |
| 执行链 V1/V2 | `vm3-agent-v1.log`/`vm3-e-v1.log`（旧路径基线，2.17s，upstreamCalls=2，balanceDelta=39，seq1..10） | PG17 单独 store；V2 未做 | B12 新边界 V1：真实 Go 网关 + 独立 Node 管理面/Pi + 受控模型 + 真实 Critique；证明 Go 未调度/未写 Agent 表；V2 两 Go+两 Node 共享隔离 PG/Redis，故障点见评审稿 §8 |

本文作为 B01 完成物；B02 合同冻结后将另行写入共享 `contracts/` 与实施文档。D09 单独保留，不阻塞进程边界；未授权推送/合 main/生产/Canvas 约束不变。
