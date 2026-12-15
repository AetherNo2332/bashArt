# L1 · task（capability/task）

> 映射：用户表 Batch 2B `capability/task`（配套 `capability/taskadapters`、`modules/workbench`、`assembly/workbench.go`、`cmd/server`）｜旧源码：`backend/internal/task`（91 个非测试 `.go` / 11,670 行：顶层 32、`application/` 44、`runtime/` 5、`canvasbinding/` 10）｜基线：pr10@1b8377ae5 ｜ 圣经：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.1、`docs/greenfield/05-gen2-impact-and-legacy-distillation.md`、`docs/distilled/02-task-generation-models.md`、`docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md`（TSK-01..05 / §8）

## 0. 结论卡（5–10 行）

- 旧 `task` 是**全局任务控制面 + 旧 application 用例层 + 媒体/回放/画布适配**的混合体：一边是带 Principal、幂等键、`TaskControlBinding`、租约与 `ResultSink` 的新控制面（`contract.go`/`controlplane.go`/`worker_delivery.go`），一边是仍被组合根大量使用的旧实现（`application/` 44 文件：`Runtime`/`CreationEffects`/`MediaRuntime`/worker/重放）。
- 它**拥有**：任务状态机与终态裁定权、任务行/控制绑定/幂等/文本增量/任务日志、提交授权顺序与单事务提交语义、worker 领取/围栏/租约、重试与取消入口、统一读面。
- 它**不拥有**：账单/余额/流水（billing）、模型调用与轮询策略（generation/provider）、模型目录与路由尝试（logicalmodel）、素材/对象存储/媒体交付（assets）、画布文档与写回（canvas）、工作台批次（workbench）。
- **最重要的 6 条业务不变量**：① 提交必须“先授权（TargetAuthorizer）→ 再路由/报价 → ProtectTaskSecrets → 单事务 Reserve+tasks+binding+idempotency+Wake”，顺序不可调换（TSK-01）；② 幂等唯一键 + 指纹；同键同指纹回放原 Handle、异指纹拒绝；③ worker 只能凭完整控制绑定与租约执行，围栏失败必须释放并中止（`FenceClaimed` 改判）；④ 重试上限 fail-closed（`ApplyRetryCap` 改判：缺记录/无上限/无有效账单都拒绝）；⑤ 终态“退款 vs uncertain”矩阵：未触达上游才退，已触达/上游成功/保存失败/结算失败→uncertain；⑥ 已退款任务的媒体恢复禁止自动二次扣费，只能管理员显式 `charge|waive`。
- **最危险的旧病**：新旧两层叠出 3 套提交（`ControlService.Submit` 无路由/报价/配额，`Runtime.SubmitTask/CreateTask` 有但用 `PlatformSubmission`，`SubmitLocalTask` 绕过计费）、3 套配额落库、2 套 worker 领取/围栏、2 套超时/配额公式；大量 fail-open（`FenceClaimed` 失败继续、`ApplyRetryCap` `return nil`）；依赖袋（`CreationEffects` 27 函数、`MediaEffects` 21、`ExecutionEffects` 12、`WorkerHost` 7 方法、`MediaStore` 24 方法）；task 直连 repository/gorm 与 canvas 命令/媒体版本；进程内锁/内存 map 多实例失效。
- **第一优先落地切片**：`api` 契约（四方法）→ `intake` 单门禁与单事务 → `execution` 租约围栏 + 终态 → `retry` fail-closed → `view.Snapshot` → `taskadapters` 的 worker runtime/ResultSink。`canvasbinding`、`application/`、`runtime/` 不搬。
- **规模判断**：91 文件不是业务量，而是**双轨 + 媒体/回放/画布迁移残留**造成的；绿地 `capability/task` 现有 12 个非测试源文件（api/intake/execution/retry/view/store/module/facade）已覆盖控制面主干。

## 1. 业务域与边界（Purpose & boundary）

**为谁解决什么问题**：所有“生成/处理类工作”的消费者（画布、工作台、Agent/短剧/任务中心）把“要做一件事”交给 `task`：`task` 负责授权与归属校验、幂等、配额与计费预留的提交事务、任务状态机、worker 领取与租约围栏、取消/重试、终态与退款/待核对决定、统一快照读面；并把结果按 `TaskControlBinding.ConsumerKind` 投递给消费者 `ResultSink`。

**入口**：
- HTTP：`POST /api/tasks` 按 `"tasks:"+user.ID` 限流 `TaskCreatePerMinute`/min、请求体上限 `16MB`；`GET /api/tasks/:id`、列表、取消、重试、日志等（`PR13 docs/distilled/02-task-generation-models.md:18`；旧 handler 不在本域建 L2）。
- Worker：`workerRuntime.start`（2s ticker + WakeChannel）、`ClaimNext`/`TaskForExecution`；旧 `WorkerClaim` 另有 legacy 轮询队列。
- 被其他域调用：`canvasbinding.Service.Submit`（画布）、`application` 的 `CreateTask/SubmitTask`（agent/admission、drama、workbench 等经组合根）、`RecoverTaskMedia`/`AdminRecoverTaskMedia`、`QueryFailedVideoTask` 等运维入口。

**子目录/子域分工**：
- 顶层（32）：新控制面（`contract.go`、`controlplane.go`、`control_binding.go`、`worker_claim.go`、`worker_delivery.go`）+ 生命周期与读投影（`creation.go`、`cancel.go`、`retry.go`、`output*.go`、`public_*.go`、`diagnostic.go`、`user_errors.go`）+ 文本回放入口与媒体模型。
- `application/`（44）：旧版用例层——创建/预检/路由（`creation*.go`、`request.go`、`input_rules.go`）、旧 worker 执行与终态（`worker*.go`、`execution*.go`、`storage_admission.go`、`transaction_admission.go`）、媒体恢复与交付（`media_*.go`、`provider_*.go`）、文本回放（`replay_*.go`）、取消对账（`cancellation_contracts.go`/`provider_cancellation.go`）、计费/遥测适配（`generation_ports.go`、`execution_metadata.go`）。**这是“旧应用层”而非新控制面的子包**。
- `runtime/`（5）：`BillingCoordinator`（计费状态与 review 判定）、`TerminalCoordinator`（终态矩阵，322 行大头）、`GenerationBilling` 适配、诊断、脱敏。旧注释称“任务链路的计费与终态归属”。
- `canvasbinding/`（10）：画布消费域的提交编排、binding/媒体版本/材料化/写回状态/表情合成/TS 代码生成——**应当属于 canvas 域**，是跨域塞进 task 的适配层。

**明确不是什么**：不是通用作业队列/调度平台（没有独立调度器，只有 lease + 状态）；不是计费账本（余额、流水、退款、40m 自动退款扫描归 billing）；不是媒体加工/存储服务（下载、暂存、对象存储、素材登记、同步归 assets）；不拥有画布/工作台文档。旧仓里曾把上述职责都拉进 `application/`，这是要拆掉的部分。

## 2. 业务对象、术语与不变量（Domain model）

### 2.1 任务状态与字段
- 状态枚举（控制面契约）：`queued | running | succeeded | failed | cancelled | submission_uncertain`；终态=`succeeded|failed|cancelled|submission_uncertain`（`backend/internal/task/contract.go:35-42,113-120`）。另有不进契约枚举的 `TaskStatusTextReplay`（model 层；`textreplay.go` 使用），以及 `Stage`/`Progress` 作为过程事实（进度只在图片/视频类型由上游回报，`worker_policy.go:35-37`）。
- 任务行关键字段：`owner_kind/user_id/target_kind/target_id/consumer_kind/grant_id/control_epoch`（控制身份）；`type/operation/model/provider/logical_model_id/logical_model_revision_id/route_id/channel_model_id/route_run`（路由冻结）；`billing_order_id/provider_request_id/provider_cancel_status`（计费/上游事实）；`media_recovery_json/media_stage`（媒体恢复）；`input_json/result_json`（输入/结果，输入经 ProtectSecrets 脱敏）；`lease_owner/lease_expires_at`（worker 租约）；`attempts`（尝试计数）。绿地 `tasks` 列见 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:90`。
- `TaskControlBinding`（控制权威）：`task_id PK, owner_kind, owner_id, target_kind, target_id, consumer_kind, grant_id, grant_subject, capabilities_json, epoch, grant_expires_at, idempotency_key_hash, resolution_version`（04:91）。构造必须同时校验 owner/target/grant（read+write）/clock（`control_binding.go:31-80`）。
- `ExecutionLease`：`TaskID, Owner, WorkerID, Target, GrantID, Capabilities, Epoch, ExpiresAt`；`Validate` 要求全部非空、epoch>0、`now.Before(ExpiresAt)`（`contract.go:255-287`）。`LeaseFromTask` 取 `min(grantExpiresAt, task.leaseExpiresAt)`，缺字段一律 `ErrLeaseBinding`；身份未齐不得从 task 行“推”出来（`worker_delivery.go:34-68`）。

### 2.2 幂等、键与指纹
- 控制面 KeyHash（8 段）＝ `sha256(ownerKind\0ownerID\0consumer\0targetKind\0targetID\0subject\0clientID\0operationID)`（`controlplane.go:465-473`）；Fingerprint 覆盖 owner/subject/kind/target/consumer/spec（`:475-486`）。同键异指纹经 repository `ErrTaskControlFingerprintMismatch` 拒收；并发时以已存行决定回放/冲突（`:159-171,420-432`）。
- 业务幂等键 `SubmissionKey`：显式 `IdempotencyKey` → `clientOperationID` → `input.metadata.clientOperationId`，上限 **160 runes**（`idempotency.go:13-31`）；指纹＝sha256(ProjectID,Type,Operation,Prompt,Provider,Model,LogicalModelID,lower(RouteKind),Input)（`:47-64`）。
- 旧仓有**两套键空间**：`task_idempotency`（控制面，唯一键 `key_hash`，含回放与授权上限）与 `PlatformSubmission`（user+application+key+objectID，业务归属 + `MaxCharge`），同一提交事务写两张，**回放以 `TaskIdempotency` 为准**（`creationplatform-decommission…:433-444`）。TSK-02 已改判合并（`04:92,101`）。
- 证据边界：`PlatformSubmission` 表不迁不删（存量审计）；`task_idempotency` 增 `max_charge_set/max_charge_microcredits/application/business_ref/actor/client_id/operation_id`（04:92）。

### 2.3 配额与准入硬阈值
- 活跃任务：`ActiveTaskCountForUser` 计入 `status IN ('queued','running','submission_uncertain') AND operation NOT IN AgentInternalTaskOperations`；`admitQueue` 拒绝 `>= ActiveTaskLimit` 或携带内联 `data:image/`、`data:video/`、`data:audio/`（distilled/02:22；`creation.go:149-174,177-195`）。Agent 内部操作不占用户并发（据蒸馏台账，SQL 在 repository，未在本包复核）。
- 存储：`stored + pending >= limit` 拒绝（`application/storage_admission.go:77-82`）；结构化=AssetBytes+CanvasBytes 与数量（AssetCount/CanvasCount）；任务历史条数 TaskCount 与 `TaskBytes+incoming > TaskDataGB`；上游日志条数 APICallLogCount 与同 GB 增长（`quota.go:12-77`）；`DailyUploadMB - daily <= GeneratedFileMB` 拒“当天额度不足一个最大生成文件”（`application/storage_admission.go:68-74`）；`stored+pending >= limit` 与结构化 `>`、条数 `>=` 的严格性如上。
- 类型：`text, canvas_text, canvas_image, canvas_video, canvas_audio` 与任意非空 `video_*`；其余拒绝（`input.go:29-41`）。`WorkbenchKind` 仅 `metadata.source=="workbench"` 且 `mode==kind`（image 只 `canvas_image`；video 只 `canvas_video`/`video_*`）（`input.go:113-133`）。
- 内联媒体：入队前拒绝任意 `data:image/|video/|audio/` 字符串；`canvasSnapshot` 持久化前把 `data:` 字符串清空（`creation.go:177-195`；`input.go:136-157`）。
- 文本回放上限：单条 delta **64KiB**，任务 **2MiB**，用户 **64MiB**，任务 **4096** 事件（`application/replay_contracts.go:11-16`）；成功保留 **24h**、失败/取消 **7d**（`replay_service.go:101-112`，provider/text 常量；蒸馏 02:30），`LoadReplay` 上限 1000 条。

### 2.4 租约、后台循环与超时（数字）
| 项 | 值 | 证据 |
|---|---|---|
| 控制面领取租约默认 | **2m** | `controlplane.go:101-104` |
| worker 任务领取租约 / 续租 | **45s** / 每 **15s** | `application/worker_execution.go:29-47`；`application/worker.go:66` |
| 全局槽续租 / RunLoop ticker | 随任务租约 / **2s** | `application/worker.go:15` |
| Sink 终态投递超时 | **30s** | `worker_delivery.go:180` |
| 上游取消对账 | 5s ticker；租约 **1m**；最多 **41** 次；失败重试 30s，未定 15s | `application/provider_cancellation.go:14-15,17-41,100-143` |
| 人工恢复租约 | **10m**（`manual-recovery:` 前缀） | `application/provider_recovery.go:23,191-199,401-413` |
| 媒体自动恢复窗口 | **4** 次，`[15s, 1m, 3m, 10m]` + `0..5s` jitter；总窗 **20m**；并发槽 2（满则 5s 后再查） | `application/media_recovery.go:48-50,205,242-256` |
| 媒体手动恢复 | 最多 **3** 次、间隔 **≥1 分钟**；管理员恢复重置自动窗口 | `application/media_recovery_admission.go:55-66` |
| 媒体检查点 | `1..32` 项；mode∈image/video/audio；URL **≤16,384B**；暂存预算 **512MiB**、TTL 24h、被引用保留 **7d** | `media_recovery.go:52-65,88-102`；`application/media_storage.go:28-37` |
| 执行超时 | video `max(VideoTimeoutMinutes, 5m)`；image/audio/text=各自分钟；timeline 转写 **20m**/渲染 **60m**；Agent 单步 `AgentStepTimeoutSeconds` | `worker_policy.go:13-32`；`application/worker_polling.go:119-142` |
| 分离式回查总上限 | `DetachedProviderTaskMaxAge`（蒸馏：48h，按队列长度 15s..2m 退避）；NewAPI Channel2 同步 **5m** | `application/worker_polling.go:16-17,56-70,104-113` |
| 日志/错误截断 | 退款/待核对原因 1000 runes；用户错误 240；诊断 240；日志 payload 4000 字节（UTF-8 安全） | `runtime/billing.go:88,96`；`user_errors.go:133`；`runtime/diagnostic.go:26`；`application/execution.go:136-145` |

### 2.5 计费终态矩阵（最不能丢的业务精度）
来源 `runtime/terminal.go:105-327`、`runtime/billing.go:129-158`、蒸馏 02:54-59：
- **准备失败**：未触达上游→退款；`billingUncertain` 或已有提交证据→`uncertain`（`terminal.go:105-128`）。
- **执行失败**：`providerSucceeded` 或 `BillingFailureRequiresReview`（524/timeout/超时/deadline/连接重置/EOF/broken pipe；订单不可读/uncertain/已有成功计费调用）→`uncertain`；否则退款（`terminal.go:163-195`、`billing.go:129-158`）。注意“上游明确终态（`TerminalFailure`）”时即使文案含 timeout 也不算连接中断（`billing.go:133-138`）。
- **取消**：queued 且无 ProviderRequestID→立即退款；有 ProviderRequestID→异步请求/对账；running 且无 ID→uncertain（可能已发上游）；已取消但上游返回结果→丢弃结果 + uncertain（`cancel.go:108-124`、`terminal.go:210-219`）。
- **结果保存失败**：上游已成功但本地没保存→`uncertain`（`terminal.go:223-249`）。
- **成功结算**：视频处理按秒/音频按实测时长（按秒订单缺时长→错误→uncertain）；结算失败→`uncertain`；产物登记失败只记日志/报错不回滚成功（`terminal.go:259-327`）。
- **投递/日志/回放失败不回滚终态**（蒸馏 02:59；`FinishClaimed` join error 不改终态，`worker_delivery.go:155-189`）。

### 2.6 媒体恢复（已退款禁自动二次扣费）
- 检查点加密存 `media_recovery_json`；`RefundedBilling` 取 `""|"charge"|"waive"`（`media.go:11-39`）。
- 已退款订单：用户恢复直接拒“不会自动重新扣费”（`media_recovery_admission.go:25-27`）；管理员恢复必须显式 `charge` 或 `waive`（`:42-48`）；交付成功时 `refundedMediaSettlement`：`charge`→恢复结算（Restore→Settle），`waive`→不扣，空→只告警不自动补扣（`media_recovery.go:438-470`）。**PR13 锁定**（distilled/02:58；04:106）。
- 恢复失败不退款、不重新生成，只按退避重试/进 `ResultPersistenceFailure`（`media_recovery.go:261-264`）；保存成功后先写 checkpoint 持久化 resourceId 再删暂存（`:176-188`）；失败重试次数/窗口见 2.4。

## 3. 文件地图（按角色聚类）

> 根目录与各子目录相对 `backend/internal/task/`；链接为 L2。**91 文件全覆盖**（32+44+5+10）。

**A. 契约 / 身份 / 幂等 / 策略（根，9）**
[contract.go](../L2/task/contract.go.md)（公共契约+状态+租约+SinkRouter）、[controlplane.go](../L2/task/controlplane.go.md)（控制面 6 入口，旧 Submit）、[control_binding.go](../L2/task/control_binding.go.md)、[store.go](../L2/task/store.go.md)（读/取消端口）、[idempotency.go](../L2/task/idempotency.go.md)、[input.go](../L2/task/input.go.md)、[route_kind.go](../L2/task/route_kind.go.md)、[doc.go](../L2/task/doc.go.md)、[lifecycle_rules.go](../L2/task/lifecycle_rules.go.md)。

**B. 创建前置 / 准入 / 配额（根，5）**
[creation.go](../L2/task/creation.go.md)（Creator.Preflight）、[admission.go](../L2/task/admission.go.md)、[mentions.go](../L2/task/mentions.go.md)、[quota.go](../L2/task/quota.go.md)、[persist.go](../L2/task/persist.go.md)。

**C. 读面 / 对外投影 / 诊断 / 安全（根，10）**
[output.go](../L2/task/output.go.md)（Summary/ClientContext/BillingSummary）、[output_preview.go](../L2/task/output_preview.go.md)、[output_resource.go](../L2/task/output_resource.go.md)、[public_task.go](../L2/task/public_task.go.md)、[public_media.go](../L2/task/public_media.go.md)、[user_errors.go](../L2/task/user_errors.go.md)、[diagnostic.go](../L2/task/diagnostic.go.md)、[writeback_diagnostic.go](../L2/task/writeback_diagnostic.go.md)、[agent_read.go](../L2/task/agent_read.go.md)、[service.go](../L2/task/service.go.md)。

**D. 取消 / 重试 / 文本回放 / 媒体模型（根，5）**
[cancel.go](../L2/task/cancel.go.md)、[retry.go](../L2/task/retry.go.md)、[textreplay.go](../L2/task/textreplay.go.md)、[media.go](../L2/task/media.go.md)、[media_assets.go](../L2/task/media_assets.go.md)。

**E. Worker 顶层（根，3）**
[worker_claim.go](../L2/task/worker_claim.go.md)（control/legacy 切换）、[worker_delivery.go](../L2/task/worker_delivery.go.md)（FenceTask/FenceClaimed/FinishClaimed/DeliverTerminal）、[worker_policy.go](../L2/task/worker_policy.go.md)（超时/进度语义）。

**F. application：提交契约 / 创建 / 路由（19）**
[core_contracts.go](../L2/task/application/core_contracts.go.md)（依赖袋+Runtime）、[request.go](../L2/task/application/request.go.md)、[creation.go](../L2/task/application/creation.go.md)、[creation_preflight.go](../L2/task/application/creation_preflight.go.md)、[creation_route.go](../L2/task/application/creation_route.go.md)、[creation_route_rules.go](../L2/task/application/creation_route_rules.go.md)、[creation_system_options.go](../L2/task/application/creation_system_options.go.md)、[creation_system_route.go](../L2/task/application/creation_system_route.go.md)、[creation_system_selection.go](../L2/task/application/creation_system_selection.go.md)、[system_selection.go](../L2/task/application/system_selection.go.md)、[idempotency.go](../L2/task/application/idempotency.go.md)、[input_rules.go](../L2/task/application/input_rules.go.md)、[grantor_func.go](../L2/task/application/grantor_func.go.md)、[local_submission.go](../L2/task/application/local_submission.go.md)、[lifecycle.go](../L2/task/application/lifecycle.go.md)、[project_log.go](../L2/task/application/project_log.go.md)、[transaction_admission.go](../L2/task/application/transaction_admission.go.md)、[storage_admission.go](../L2/task/application/storage_admission.go.md)、[wire_request.go](../L2/task/application/wire_request.go.md)。

**G. application：worker / 执行 / 取消对账 / 人工恢复（13）**
[execution.go](../L2/task/application/execution.go.md)（processTask + RouteExecutor）、[execution_contracts.go](../L2/task/application/execution_contracts.go.md)、[execution_metadata.go](../L2/task/application/execution_metadata.go.md)、[worker.go](../L2/task/application/worker.go.md)（含 FenceClaimed 放行）、[worker_execution.go](../L2/task/application/worker_execution.go.md)、[worker_policy.go](../L2/task/application/worker_policy.go.md)、[worker_polling.go](../L2/task/application/worker_polling.go.md)、[worker_result.go](../L2/task/application/worker_result.go.md)、[generation_ports.go](../L2/task/application/generation_ports.go.md)、[provider_submission.go](../L2/task/application/provider_submission.go.md)、[provider_cancellation.go](../L2/task/application/provider_cancellation.go.md)、[provider_recovery.go](../L2/task/application/provider_recovery.go.md)、[video_poll_policy.go](../L2/task/application/video_poll_policy.go.md)。

**H. application：媒体恢复 / 交付 / 文本回放 / 取消契约（12）**
[media_contracts.go](../L2/task/application/media_contracts.go.md)、[media_recovery.go](../L2/task/application/media_recovery.go.md)、[media_recovery_admission.go](../L2/task/application/media_recovery_admission.go.md)、[media_runtime.go](../L2/task/application/media_runtime.go.md)（桥/别名）、[media_storage.go](../L2/task/application/media_storage.go.md)、[media_download_checkpoint.go](../L2/task/application/media_download_checkpoint.go.md)、[media_errors.go](../L2/task/application/media_errors.go.md)、[media_assets.go](../L2/task/application/media_assets.go.md)（同步/镜像/交付）、[replay_service.go](../L2/task/application/replay_service.go.md)、[replay_contracts.go](../L2/task/application/replay_contracts.go.md)、[replay_cache.go](../L2/task/application/replay_cache.go.md)、[cancellation_contracts.go](../L2/task/application/cancellation_contracts.go.md)。

**I. runtime：计费 / 终态 / 诊断 / 脱敏（5）**
[billing.go](../L2/task/runtime/billing.go.md)、[terminal.go](../L2/task/runtime/terminal.go.md)、[generation_billing.go](../L2/task/runtime/generation_billing.go.md)、[diagnostic.go](../L2/task/runtime/diagnostic.go.md)、[redaction.go](../L2/task/runtime/redaction.go.md)。

**J. canvasbinding：画布消费适配（10，全部建议迁 canvas）**
[service.go](../L2/task/canvasbinding/service.go.md)、[contracts.go](../L2/task/canvasbinding/contracts.go.md)、[active_target.go](../L2/task/canvasbinding/active_target.go.md)、[structured.go](../L2/task/canvasbinding/structured.go.md)、[previs.go](../L2/task/canvasbinding/previs.go.md)、[emotion.go](../L2/task/canvasbinding/emotion.go.md)、[emotion_context.go](../L2/task/canvasbinding/emotion_context.go.md)、[materializer.go](../L2/task/canvasbinding/materializer.go.md)、[materialization_status.go](../L2/task/canvasbinding/materialization_status.go.md)、[generate/main.go](../L2/task/canvasbinding/generate/main.go.md)（TS 代码生成）。

**门面/内脏判断**：对外门面是 `contract.go`（ControlPlane）、`service.go`（读）、`runtime.TerminalCoordinator`（终态）；真正的内脏是 `application/*` 的 Runtime/MediaRuntime/worker；旧架构“病灶薄壳”是 `application/media_runtime.go`（var 别名桥）、`application/creation_preflight.go`（把 Runtime 包成 host 再回传）、`canvasbinding/materializer.go`（转手画布引擎）、`application/wire_request.go`（死 DTO）。

## 4. 主要业务流程

### 4.1 任务提交（两条旧路径 → 绿地一条 `SubmitForPrincipal`）
**旧路径 A（控制面 `ControlService.Submit`，轻）**：`ready` → `validatePrincipal`（Owner/Actor 非空）→ `Submission.Validate` → `owner.Kind==user` → `normalizeSubmission` → `submissionFingerprint` → 组 task/binding/idempotency → `repo.SubmitTaskControlPlane(... authorize)`（authorize 回调在事务内再鉴权 target）→ 同键同指纹回放 / 异指纹拒 → `Handle{queued}`（`controlplane.go:116-172`）。**没有路由、报价、配额、扣费、Wake，生产零调用**（PR13 §8.1；decommission:377-401）。
**旧路径 B（`Runtime.SubmitTask/CreateTask`，重）**：`SubmissionKey` → `submitResolved`（Draining 检查→decode input→Agent 限制→Fingerprint→`effects.SubmitResolved` 以 `PlatformSubmission` 做幂等）→ `PrepareTask`（`Creator.Preflight` 完整路由/能力/配额/存储，或 `createTask` 直接建）→ `TaskBillingOrderRaw` → `applyAdmissionCeiling`（Agent：报价 ≤ MaxCharge，设 ChargeLimit）→ `persistTask`（`ProtectSecrets` → `createWithinQuota`：`StorageLock`→`CommitTransactionTask` 校验 TaskCount/增长→`CreateAdmittedTask` 写 task+order+PlatformSubmission+effect(控制绑定)`→Wake → 记录活动/日志）（`application/idempotency.go:13-46`、`application/creation.go:12-184`）。
**TSK-01 锁定顺序（绿地）**：① `validatePrincipal`（Owner.Kind=="user"，actor/owner 非空）；② `TargetAuthorizer.Authorize`/铸 Grant（**先于路由与计价**，防越权探测价格）；③ `Preflight`（generation 规格校验 + logicalmodel 路由 + billing 报价与授权上限）；④ `ProtectTaskSecrets`；⑤ **单事务** `billing.OrderManager.Reserve` + 插 `tasks` + `task_control_bindings` + `task_idempotency`（同键同指纹回放原 Handle，异指纹 `ErrFingerprintMismatch`）+ `Wake`（`PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`）。新仓 `intake.Submit` 已实现该顺序（先校验、Authorization、`CheckIdempotency`、`Prepare`、`ChargeMicrocredits>0` 与 `<= MaxCharge`、`internal.ProtectJSON` 脱敏 InputJSON/PlanJSON、`Store.Submit`、`Wake`；Wake 失败只影响延迟，不改变持久结果）。

### 4.2 领取 → 围栏 → 执行 → 终态
1. worker：`claim` →（旧 `WorkerClaim`）签名 worker grant →`ControlService.ClaimNext`（校验 grant、consumer 非空、租约 2m、worker 身份一致）→ `TaskForExecution(lease)`（owner/target/epoch/worker + grant/caps 完全一致）；legacy 模式回退 `store.ClaimNextTask` 拿无绑定任务（**要删**）。
2. 执行：`processClaimedTask`：3s 取 Policy→执行 ctx=超时→15s 续租（全局槽 + `RenewTaskLease(...,45s)`，失败→`leaseLost` 并 cancel）→重读取消→timeline 本地→媒体恢复分支→解密 Input→`enforceClaimedTaskFeaturePolicy/ChannelPolicy`（未提交才能因策略关闭失败；已 accepted/unknown 保持轮询）→`dispatchClaimed`（进度→`BeginTaskRouteAttempt`→`MarkBillingRunning`→`ExecuteRoute`）（`application/worker_execution.go:14-151`）。
3. `RouteExecutor.Execute`：`MarkRouteAttemptDispatching`→带 SubmissionKey 执行 provider→`RefreshTaskProviderState`→`MediaRecoveryError` 视为 provider 成功且不换路由→`FinishTaskRouteAttempt`→失败按 `NextRouteAttemptAfterFailure` 切备用路由（只在上游未创建任务）循环（`application/execution.go:70-114`）。
4. 收尾：`finishExecution`：成功→持久化结果/角色定稿→重读取消→`SaveTaskCompletionWithinStorageQuota`（配额+素材/项目登记同事务）→`HandleSuccess`（登记产物+计费结算）；失败→`finishExecutionError`（defer 回查/超时文案/`HandleExecutionFailure` 退款或 uncertain）；媒体恢复错误→`FinishMedia`（`application/worker_result.go:17-117`）。
5. 终态后：`FinishClaimed` 重读 latest 终态 + binding → `DeliveryLeaseFromTask` → `ResultSink.Deliver`（30s 超时；失败仅 log + join error，不回滚）（`worker_delivery.go:155-189`）。

### 4.3 取消与上游取消对账
- 用户取消：`Canceller.Cancel`：来源白名单→读 owner task→queued/running（已 cancelled 幂等）→`HydrateProviderRequestID`→用户取消且 `UpstreamSubmitted` 拒→诊断→CAS `CancelTaskIfStatus`→写 cancelled/CompletedAt/来源→`CancelActiveTask`→回放归并→计费：有 ProviderRequestID 请求上游取消，否则 queued 立即退款 / running 置 uncertain（`cancel.go:36-124`）。
- 对账：`provider_cancellation.start` 每 5s 以 `provider-cancel:<workerID>` 租约 1m 领取；`request` 发取消（无 ID/不支持/失败→uncertain）；`reconcile` 查上游，按 `provider.CancellationActionFor(outcome)`：Confirmed→Refund；Settle→结算（失败→uncertain）；Failed→Refund+uncertain；未定→15s 后重试；≥41 次→uncertain（`application/provider_cancellation.go:17-164`）。取消状态/退款与终端终态互斥由 DB CAS 保证。

### 4.4 媒体恢复（保存失败→恢复）
- 触发：provider 已出媒体，但下载/入库/登记失败：`recoverProtocolMedia` 条件（running、refs 1..32、URL≤16KB、mode 合法）→是否已有 checkpoint→是否浏览器直传计划→组 checkpoint（内联 dataURL 先落暂存）→`materializeTaskMedia`（2 并发槽、按 uploadKey 复用 resource、先持久化 resourceId 再删暂存）→结果组装（`application/media_recovery.go:79-202`）。
- 失败：`handleMediaRecoveryFailure`（要求仍是本 worker 的 running）→busy 且 <20m→5s 延后；可重试且 attempts<4 且 <20m→`[15s,1m,3m,10m][attempts]+jitter`→`DeferRunningTaskForProviderPoll`；否则 `ResultPersistenceFailure`（不退款/不重生成）（`:224-264`）。
- 手动：用户 `RecoverTaskMedia`（failed、有 checkpoint、项目有效、订单归属一致且非 refunded、3 次/1min）→重置自动窗口→重新排队（`:266-309`）；管理员 `AdminRecoverTaskMedia`（RequireAdmin、按 log→task 校归属、refunded 需 charge/waive、重置 attempts、audit）（`:314-384`）。
- 完成：`FinalizeTurnaround`→`SaveMediaCompletion`→`refundedMediaSettlement`（charge→Restore+Settle；waive→不扣；空→告警不扣）→清暂存→`MediaSuccess`（`:412-470`）。

### 4.5 读面与重试（失败/补偿边界）
- 读：`PublicTask` 脱敏（清 Route/ChannelModel/Revision，input 白名单，结果媒体链接剥离，错误用户化，`CanRecoverMedia`）；`SummaryOf` 加 BillingSummary/Preview；`Diagnostic`/`SnapshotFor` 旧两套口径 → TSK-04 单一 `Snapshot(ctx, principal, taskID)`（Execution{Status,Stage,Progress}、Billing{Status,Amount,Charged,Refunded}、Resources[]、Actions[]）（04:103）。
- 重试：`Retryer.Retry`（draining→状态→`CheckRetryEligibility`→审核失败禁重试→特性/逻辑路由/自定义渠道→`CappedRetryBillingOrder`→活跃上限→项目→CAS 重新入队）；`ValidateRetryState` 拒 submission_uncertain / 有 mediaRecovery / Agent / CreationSubmissionID / ProviderCancel requested（`retry.go:55-139`）。**费用上限**是 CP 的 `ApplyRetryCap`（见 §6/§8），绿地改为 `retry.ApplyRetryCap` fail-closed。

## 5. 包与包之间的连接（Connections）

**入边（谁调用 task）**
- `handler/` HTTP：`/api/tasks`（限流 + 16MB）→ app 生命周期 → `task.Service`/`Canceller`/`Retryer`/`Runtime.CreateTask`；任务中心/画布/Agent 读诊断 → `PublicTask`/`Diagnostic`/`agent_read`。
- `canvas`（旧 `canvasbinding`）：`canvasbinding.Service.Submit` 在画布事务中调 `TaskSubmitter.Prepare/Commit`（旧两段式）→ `application.Runtime`；读回执/材料化状态/重试。
- `workbench`：`workbench/tasks.go` 旧用 CP 的 `TaskType/capability/ReferenceGroupKey/DeriveVideoOperation`（decommission §1.3），提交走 `Runtime.CreateTask` 或 HTTP `/api/workbench/tasks`；读列表/摘要用 `Summary`。
- `agent`/`drama`/`shortplay`/`taskcenter`：`Admission`（Agent 配额/审批）、`TaskForControlOwner` 列表、`ControlService` 授权；`taskadapters` 提供 `TargetAuthorizer`/`ResultSink` 适配。
- worker runtime/旧 `worker_claim`：claim、续租、终态投递。
- 管理员：`media_recovery`/`provider_recovery` 的人工恢复、`AdminTextReplayStats`。

**出边（task 依赖）**
- `billing`：`OrderManager.Reserve`（提交预留）、`MarkBillingRunning`、`SettleBilling`（含按音频时长）、`RestoreRefundedBilling`、`RefundBilling`、`MarkBillingUncertain`、`CheckRetryEligibility`、账单/成功调用查询。表：`billing_orders`（BillingOrderID）。
- `assets`：媒体下载/暂存/入库/资源登记/素材同步/镜像/清理/交付 key；`assets.FileURL`、`GenerationOutputID`、`MediaDescriptor`、`MediaSyncRule`、`Preset`；表：`resources`/`assets`/`task_media_state` 等（属 assets）。
- `logicalmodel`：`IntentFromTaskInput`、`ResolveTaskLogicalModelRaw/DecodeRoutedState`、`Access.AllowsChannel`、`PriceTierForIntent`、`RouteAttempt` 状态机（`BeginTaskRouteAttempt/MarkDispatching/NextRouteAttemptAfterFailure/Finish`）。表：`logical_models`/`routes`/`route_attempts`（属 logicalmodel）。
- `generation`：能力规格/默认值/图片参数求解（`ModelCapabilityConfig`/`CapabilitySpec`/`Canonical*`/`ResolveImageParameterValues`）、执行（`ProcessGeneration`/`ExecutionMetadata`/`ProgressFromResponse`）、轮询（`polling.Policy`/`ExecutionFromContext/Lifecycle`）、`BillingHooks`。表：无（或 `generation_capability_cache`）。
- `provider`/`protocol`：`provider.Text/TaskResultText`、`HTTPError`、`StatePendingError`、`CancellationActionFor`、`SafeLogError`、`MediaReference`、`legacymedia.RecoverProtocolMedia`（要删）。
- `channeladmin`/`platform`：`FeatureVideoWorkbench/FeatureImageWorkbench`、`AcquireChannelSlot`/`RecordChannelResult`、`ChannelProxy`、`RuntimeResourcePolicy/RuntimeTaskPolicy`、`SystemChannel`/`ChannelModelState`、`ModelChannel`。
- `identity`/`authz`：`Principal`、`OwnerScope`、`Grant`、`ValidateGrant`、`CapabilitySet`、`TaskWorkerAuthorizer`（签名 worker grant）、`TargetAuthorizer`。
- `repository`：任务/绑定/幂等/文本增量/任务日志，`ActiveCanvasTaskBindings`、`CanvasTaskBinding`、`CanvasMaterialization`（canvas 表），`CanvasProjectForUser/ProjectForUser/EcommerceProject`，`TaskStorageUsage`、`APICallLog`、`RouteAttempts`。**绿地全部收拢为 task 自己的 `store` 端口；跨域读经对方 api**。
- `audit`（人工恢复审计）、`policysettings`（阈值/Policy）、`kernel`（ID/错误/截断）、`redact`。

**数据所有权（绿地一域一表）**
| owner | 表 |
|---|---|
| task | `tasks`, `task_control_bindings`, `task_idempotency`, `task_text_deltas`, `task_logs`（`migrations/00009_task.sql`） |
| billing | `billing_orders`（及流水）；task 只存 `billing_order_id`，不写账单表 |
| assets | `resources`, `assets`, 任务媒体同步/状态、素材版本（media assets 归 assets） |
| logicalmodel | `logical_models`, `logical_model_revisions`, `routes`, `route_attempts` |
| channeladmin | `channel_models`, `model_channel*`, `channel_model_price_tiers` |
| canvas | 文档、`canvas_task_bindings`、材料化 job、媒体版本、`canvas_task_resources` |
| workbench | `workbench_tools/presets/submissions` |
无跨域外键（G6）；旧 `PlatformSubmission` 不迁不删（审计证据）；`task_idempotency` 吸收其 `max_charge_*`/`application`/`business_ref` 字段。

**时序/事件**：提交事务成功后 `Wake`（失败不影响持久结果）；worker 周期 2s + wake；执行 15s 续租；取消→DB CAS→异步 provider cancel→refund/uncertain；媒体恢复→defer→worker resume；账单 15m 巡检/40m 自动退款（billing 域，RECONCILE）。旧 `Subscribe` 未实现（`ErrSubscribeUnavailable`），事件流由读面轮询/SSE 替代。

## 6. 旧实现的架构病灶（反面教材与反思，逐条有证据）

1. **双轨叠层（91 文件膨胀主因）**：顶层 `task`（contract/controlplane/creation/retry/cancel/worker_claim/worker_delivery，32 文件）与 `application/`（44 文件，`Runtime`+`CreationEffects`(27 函数)/`MediaRuntime`+`MediaEffects`(21)）并行；`Runtime.CreateTask/SubmitTask` 与 `ControlService.Submit` 都能“提交”；`application` 的 `CreationHost`（`application/creation_preflight.go:12-126`）把 Runtime 包成 14 方法再喂给顶层 `task.Creator`（`creation.go:45-60`）——同一业务在两层各实现一次。若不拆：谁写状态/谁写账单无法判定，修一处坏另一处。
2. **提交门禁不完整**：`ControlService.Submit` 只写 task+binding+idempotency，没有路由/报价/配额/扣费；而 `Runtime.SubmitTask` 的 `PlatformSubmission` 幂等不在控制面、`Control` 可空（`application/idempotency.go:83-85`），`local_submission` 又可 `order=nil` 进 `CommitTask`。PR13 已裁定 **单一 `SubmitForPrincipal`**、`ControlService` 只留读/取消/重试/claim/grant（`creationplatform-decommission…:418-431`）。若不改：无授权/无报价即可建 queued 任务，或相反重复扣费。
3. **`FenceClaimed` 失败放行（安全漏洞）**：返回 `(lease, fenced bool, error)`；无绑定/`IsMissing`/nil 都 `(false,nil)`（`worker_delivery.go:129-148`）；`application/worker.go:92-105` 收到 `fenced=false` 只释放租约并记日志，仍然调用 `processClaimedTask` 执行；`FinishClaimed` 仅跳过投递。PR13 04:105 锁定：失败必须释放租约并返回错误，不得继续；新仓 `execution.FenceClaimed` 已 `(Lease,error)`。
4. **`ApplyRetryCap` fail-open（计费漏洞）**：实现在 CP（`creationplatform/application/generation_runtime.go:166-179`）：读不到 `PlatformSubmission` 或 `MaxChargeSet==false` → `return nil`；`order==nil` → `return nil`。即“查不到授权上限就无上限重试”。PR13 04:101 锁定 fail-closed（缺记录/无上限/无有效账单都报错）；旧 task 的 `retry.go` 只做到 `CheckRetryEligibility`/`CappedRetryBillingOrder`，上限检查借道 `taskadapters/lifecycle/hosts.go:29`。
5. **Legacy 无绑定领取**：`WorkerClaim` 有 `legacy` 模式；control 领取 `ErrNoTaskAvailable` 后回落 legacy（`worker_claim.go:152-154,177-191`）；`application/worker.go:64-73` 无 `WorkerClaimSource` 时直接 `store.ClaimNextTask` 拿无绑定任务（`Controlled=false`）。PR13 04:106 已取消该模式；这是第 3 条漏洞的入口。
6. **进程内状态/单机假设**：`Runtime.activeCancels map[string]context.CancelFunc` + `sync.Mutex`（`application/core_contracts.go:104-116,165-182`）；`StorageLock sync.Locker`（`:66-69`）串行化创建；`mediaStagingMu` 全局 + `dataDir` 本地暂存（`application/media_storage.go:39-95`）；worker `slots chan`；`SinkRouter` 只是进程内注册表。多实例部署下取消跨实例失效、配额可被并发突破、暂存只在本节点。绿地全部落 DB/Redis。
7. **依赖袋/上帝对象**：`CreationEffects` 27 个函数字段（`core_contracts.go:70-95`）；`MediaEffects` 21 个（`application/media_contracts.go:80-102`），`MediaStore` 24 方法（`:27-51`）；`ExecutionEffects` 12 个（`application/execution_contracts.go:39-52`）；`WorkerHost` 7 方法（`:26-38`）；`CreationHost` 14 方法（`creation.go:45-60`）；`ControlPlaneRepository` 8 方法（`controlplane.go:52-61`）；`Runtime` 聚四子运行时。违反 G4“≥5 函数字段依赖袋”。
8. **跨域直连 / import 方向倒挂**：task `application` 直接依赖 `repository.Repository`（`retry.go:44-50`、`cancel.go:25-33`、`media_assets.go:18-21`），`media_assets.go:9` import `gorm.io/gorm` 判 `ErrRecordNotFound`；`diagnostic.go:8-9` import `canvas/commands`、`canvas/mediaversions` 并读画布文档；`canvasbinding/**` import `canvas/commands` + `repository`；`retry.go`/`worker_claim.go` 直接 `repository.*` 错误。与 `doc.go:1-6` 自称的边界相反。
9. **规则双实现、数值漂移风险**：`ExecutionTimeoutWithPolicy`（`worker_policy.go:13-32`）与 `ExecutionTimeout`（`application/worker_polling.go:119-142`）两份；配额公式 `quota.go` 与 `application/storage_admission.go:77-108` 两份（结构化为 `>` 但 Stored 为 `>=`，需核对统一）；创建落库三份 `PersistAdmitted`（`persist.go:48-76`）/`createWithinQuota`（`storage_admission.go:109-122`）/`CommitTransactionTask`（`transaction_admission.go:19-34`）；终态矩阵与 `worker_result.go` 两处。
10. **用字符串/类型猜业务**：`CapabilityFromTaskType` 用 `strings.Contains` 猜能力、`"agent"`→text（`output_resource.go:11-22`）；`OutputMediaType` 非视频→image（`:25-30`）；可取消阶段白名单是中文 stage 文案（`lifecycle_rules.go:28-39`）；`BillingFailureUncertain` 靠 `"timeout"/"524"` 等子串（`runtime/billing.go:148-158`）；`project_asset_image` 作为 JSON 文本里的开关（`storage_admission.go:172-175`）；`CapabilityFromTaskType` 同时被回放服务用（`replay_service.go:76`）。
11. **错误/计费语义分散且互相吞**：取消终态在 `cancel.go`、`application/lifecycle.go`、`application/provider_cancellation.go` 三处；`TerminalCoordinator` 322 行 5 个入口（准备失败/执行失败/取消/保存失败/成功）混日志/回放/产物/结算；`application/media_recovery_admission.go:14` 对 `ErrMediaBillingReview` 直接跳过继续（uncertain 订单可能被允许用户恢复，见 §8）；`CappedRetryBillingOrder` 与 `ApplyRetryCap` 两张“上限”各管一段。
12. **兼容桥/别名面**：`application/media_runtime.go` 用 `var MediaStageLabel=…`/`MediaUploadKey=…`/`Error` 别名导出内部函数与常量、一堆 `*Raw` 包装（`:131-170`）；`application/wire_request.go` 是死 DTO 仅被旧 `service` 别名层再导出；`application/creation_preflight.go` 是跨层翻译壳。这类桥使内部实现无法重构、测试面膨胀。
13. **任务核心懂消费域**：`output.go` 的 `ClientContextOf` 硬编码 `short-drama-chapter-storyboard`、`chapter_character_breakdown`、workbench 批次校验 import `workbench.ValidTaskBatch`（`output.go:156-221`）；`public_task.go:59-281` 重写 workbench 参数/引用/批次；`canvasbinding/*` 全部是 canvas 协议。绿地下消费域参数 schema 不回灌 task。
14. **旧仓做对了什么（必须保留）**：owner 只从 Principal 推导、跨 owner 统一 not found（`controlplane.go:175-189,436-493`）；绑定/租约/身份“无一项即拒”（`contract.go:255-287`、`worker_delivery.go:34-68`）；`SinkRouter` 未知 consumer fail-closed（`contract.go:369-422`）；终态失败矩阵与不自动二次扣费；结果保存失败→uncertain、租约丢失优先于 deadline（`worker_result.go:62-70`）；确定性素材 ID/幂等重放（`media_assets.go:125-131`）；安全文案/诊断脱敏（`diagnostic.go:239-279`、`runtime/diagnostic.go:15-27`）；`CreateTextReplay` 不排 worker；准入在写库前拒绝内联媒体/超限。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 新包形状（以新仓现状为底，不搬运旧实现）
新仓 `backend/capability/task/` 现有（Slice 2 在途）：
```text
capability/task/
├── api/ contract.go deps.go errors.go contracttest/contracttest.go   # 唯一公共契约：ControlPlane 四方法 + Store/Authorizer/Preparer/Orders/Wake
├── intake/ intake.go internal/rules.go                              # 提交唯一门禁：授权→Preflight→secret→单事务→Wake；QuoteTask
├── execution/ execution.go (+_test)                                 # ClaimNext / FenceClaimed(Lease,error) / MarkAccepted / CompleteClaimed / FailClaimed
├── retry/ retry.go                                                    # ApplyRetryCap fail-closed
├── view/ view.go                                                      # Snapshot：Execution+Billing+Resources+Actions，owner 校验
├── store/ store.go (+_sqlite_test)                                    # 单事务 Submit/CheckIdempotency/ReadTask/ClaimNext/LoadExecution/MarkAccepted/FinishTask/ReleaseLease/LoadRetry/TaskFactForOrder
├── module.go                                                          # 唯一 New(deps api.Deps)；薄方法转发
└── facade.go                                                          # 仅类型别名
```
（`surface/http` 按 ARCHITECTURE 约定留给对外 HTTP 投影，当前未建；`taskadapters` 另包：worker runtime、canvas/workbench 的 ResultSink 与 TargetAuthorizer 适配、调用生成/计费的适配。）

**旧文件 → 新落点映射（摘）**：`contract.go`→`api/contract.go`；`controlplane.go`/`control_binding.go`/`idempotency.go`/`input.go`/`creation*.go`→`intake`（提交、幂等、preflight、授权键）；`worker_claim.go`/`worker_delivery.go`/`worker_*.go`/`runtime/terminal.go`→`execution`；`retry.go`→`retry`；`output*.go`/`public_*.go`/`diagnostic.go`/`user_errors.go`/`service.go`→`view`（+surface 的错误文案）；`quota.go`/`storage_admission.go` 的规则→`intake/internal`；`runtime/billing.go` 的裁定→`execution`/`retry` 通过 `billing` api；`media_recovery*` 的状态机→`execution`（媒体下载入库→`assets`）；`application/*` 其余与 `canvasbinding/*` **不迁**。

### 7.2 表与数据所有权（`migrations/00009_task.sql`）
- `tasks`（owner/target/consumer/grant/control_epoch/workbench_kind/application/business_ref/authorized_charge_microcredits/type/status/stage/progress/operation/logical_model_id/logical_model_revision_id/route_id/channel_model_id/route_run/billing_order_id/provider_request_id/provider_cancel_status/media_recovery_json/input_json/result_json/lease_owner/lease_expires_at/attempts/…，04:90）。
- `task_control_bindings`（PK task_id；`idempotency_key_hash`；`resolution_version`；epoch/grant/caps，04:91）。
- `task_idempotency`（`key_hash` 唯一 + `fingerprint`，合并 `PlatformSubmission` 的 `max_charge_set/max_charge_microcredits/application/business_ref/actor/client_id/operation_id`，04:92）。
- `task_text_deltas`（`(task_id, sequence)` 唯一）、`task_logs`（04:93）。
- 归属声明 `ownership.txt`；无跨域 FK；`billing_orders`/`resources`/`canvas_task_bindings` 等不在 task 写。
- 唯一索引部分索引（空串不互撞）按 ARCHITECTURE 约定（`WHERE key_hash <> ''`）；PG/SQLite 双路径语句级测试。

### 7.3 必须保留的内核（✅/🛠️ 归类）
| 规则 | 处置 | 说明 |
|---|---|---|
| TSK-01 顺序（先授权后报价→ProtectSecrets→单事务→Wake） | ✅ 强制 | `04:95-100`；新仓 `intake.Submit` 已实现 |
| 幂等：唯一键+指纹；同键同指纹回放、异指纹拒 | ✅ | 键范围见 §8 ❓（旧 8 段 vs 新 user+key） |
| `FenceClaimed` 失败→释放租约 + error，不继续 | 🛠️ 改判 | `04:105`；新仓已 `(Lease,error)` |
| `ApplyRetryCap` 缺记录/无上限/无有效账单 fail-closed | 🛠️ 改判 | `04:101`；新仓 `retry.ApplyRetryCap` 已实现（+已退款/媒体恢复拒绝） |
| 6 状态闭集 + 终态含 submission_uncertain | ✅ | `contract.go:35-42,113-120` |
| 租约：2m 控制/45s-15s worker/30s 投递/1m-41 取消/10m 人工恢复 | ✅+🔁 | 数值保留；调度落 worker runtime/DB |
| 终态退款 vs uncertain 矩阵 | ✅ | 需补进新仓 `execution`（见 §8 ❓） |
| 媒体恢复窗口 `[15s,1m,3m,10m]`、4 次、20m、32 项、URL≤16384、手动 3 次/1min | ✅+🔁 | 状态机留在 task execution；下载/入库归 assets |
| 已退款媒体恢复禁自动二次扣费，管理员 charge|waive | ✅ 圣经锁定 | `distilled/02:58`、`04:106` |
| 配额边界（ActiveTask/存储/结构化/日上传/任务历史） | ✅ | 规则纯函数；多实例靠 DB 条件/锁 |
| `TypeForCapability` 唯一命名、`Snapshot`、`QuoteTask` | 🛠️ 新增 | `04:102-104`；新仓已有 |
| 公共错误/诊断脱敏、owner-only 读 | ✅ | `view`/surface |
| Legacy 领取/回退、`CreationGeneration` 回调、`PlatformSubmission` 双真相、ecommerce/自定义渠道 | 🛠️ 退役 | `04:106` 等 |

### 7.4 接入 assembly（窄注入，不做 Host）
- `api.Deps{Store, Authorizer, Preparer, Billing, Wake, Now, NewID}`（5 个接口 + 2 个函数字段，符合 G4）；`Store` 由 `capability/task/store` 实现（SQL 适配 + 真实 SQLite 迁移测试）；`Authorizer` 由 `assembly` 把 `identity.api.TargetAuthorizer`/控制 Grant 适配为 `api.Authorizer`（不将 identity/worker 类型带进 task）；`Preparer` 由 assembly 组合 `capability/generation`（规格校验/能力）、`logicalmodel`（路由/价档）、`billing`（报价）为一次 `Prepare`（`api.PrepareRequest→Prepared`）；`Orders` 接 `billing` api（Reserve/MarkRunning/Settle/Refund/Review）；`Wake` 接 worker runtime（`assembly/workbench.go`）。
- worker runtime 与结果投递在 `capability/taskadapters`：`ClaimNext`→`FenceClaimed`→执行（provider task）→`MarkAccepted`/`CompleteClaimed`/`FailClaimed`→`ResultSink`（canvas/workbench 实现 Deliver，自己重验 lease/epoch/owner）；不再有 task 内的 `WorkerHost`/`slots`/`RunLoop`。
- 不需要：`capability/task` 的 `surface/http` 之外自建 handler；不要 `Host` 依赖袋/全局 registry/`init`；不 import `modules/`；跨域只 `→ 对方/api`（G2）。`generation`/`logicalmodel` 的调用在 `Preparer` 适配内完成，`task` 域不 import 它们（除 `api`）。
- 守卫相关：G1（api ≤40 符号/≤12 interface、禁导出函数；子包根 ≤10 符号/≤3 导出方法/≤1 interface/恰一 `New`）；G4（无 init、包级 var 只 `Err*`、禁 `sync.Once`/后置注入、依赖袋 ≤4 函数字段）；G5（`internal/` 禁 `database/sql`/`net/http`/日志；不变量子包必须有 `<sub>_test.go`；struct 字段禁兄弟具名类型）；G6（迁移归属）；G7（逐包 build+race）。

### 7.5 推荐实施顺序与最小回归
1. `api` 契约四方法 + `intake`（含 QuoteTask）→ 契约测试：`Authorizer` 先于 `Preparer`，价格 ≤ MaxCharge，同键回放/异指纹拒。
2. `store` 单事务 + `execution` 领取/围栏/终态：`FenceClaimed` 四类失败都 error 且清租约；epoch/worker/过期；重复领取互斥。
3. 终态/计费矩阵：`CompleteClaimed` 结算；`FailClaimed` + 退款/uncertain 判定（见 §8 ❓）；媒体恢复（退款禁自动扣）。
4. `view.Snapshot`：owner-only/not-found、Billing 重读、Resources/Actions、金额字段（Charged 只有 settled 才有）。
5. `retry.ApplyRetryCap`：缺记录、`!maxChargeSet`、无订单、订单不属于任务、已退款非媒体恢复、超上限/超订单 ChargeLimit → 各自错误；已退款媒体恢复专门错误。
6. `taskadapters`：worker runtime (claim/fence/execute/complete)、`ResultSink`（canvas/workbench 自持）、取消/上游取消对账（1m/41 次/结果矩阵）、人工恢复（10m 租约/审计）。
7. 切换消费者：`canvas`（删除 canvasbinding 旧路径）→ `SubmitForPrincipal`；`workbench`（`workbench_submissions` 同批同序幂等）；`agent`（新幂等键/预算，删除 Admission 特例）；删除 CP `PlatformSubmission`/`CreationGeneration` 回调；`text_replay` 另立项。
8. 验收：`contracttest`；`store` 真实 SQLite 迁移 + 唯一约束/并发测试；`go test -race ./...`；多实例（两 store 实例共享）测试：同键并发只建一任务、配额/租约不超卖；`check.ps1` 全绿。

## 8. 开放问题 / 冲突 / legacy-main 对照

**❓ 待确认（编码/验收前必须核对）**
1. **幂等 KeyHash 作用域**：旧控制面 8 段（owner+consumer+target+subject+client+operation）把不同 consumer/target 的同 key 隔离；新仓 `intake/internal` 的 `KeyHash(userID, idempotencyKey)` 只按用户+key。若保留旧作用域需把 consumer/target 纳入；否则同一用户跨消费域复用同 key 会互相回放/冲突。需产品/架构裁定并写进测试（`intake/internal/rules.go`）。
2. **终态矩阵在新仓的落点**：新仓 `FailClaimed` 注释为“不结算，账单留在 40 分钟自动退款扫描”，`CompleteClaimed` 结算；旧 `TerminalCoordinator` 有“准备失败未触达→退款”“有 ProviderRequestID 的取消→uncertain”“结果保存失败→uncertain”“providerSucceeded→uncertain”“结算失败→uncertain”。需确认 billing 的 40m 自动退款是否等价覆盖这些分支；不等价则须在 `execution` 保留细分（圣经 distilled/02:54-58）。**不能在“简化”名义下丢失 refund→uncertain 的分界。**
3. **`media_recovery_admission.go:14` 忽略 `ErrMediaBillingReview`**：用户恢复对 `uncertain` 订单是否真的允许继续保存？现状是只拒 `refunded`，可能让 uncertain 跳过人工核对。需核对业务意图；绿地倾向 uncertain 拒绝或要求管理员。
4. **`OutputMediaType` 非视频→image、`CapabilityFromTaskType` contains/agent→text**：若仍被任何消费域/回放/管理端使用，先改调用方为显式 capability；`TypeForCapability` 的反向映射（type→capability）需给出完整表。
5. **`ActiveTaskCountForUser` 的 SQL 口径**：`status IN ('queued','running','submission_uncertain') AND operation NOT IN AgentInternalTaskOperations`（蒸馏 02:22）在 repository 层，本次未在 task 包内复核其 `AgentInternalTaskOperations` 列表；绿地需在 `store` 测试中固化（Agent 内部步骤不计入用户并发）。
6. **`ResultJSON` 自由形状 vs 结构化 `resources[]`**：旧 `output_preview`/`output_resource`/`public_media`/`public_task` 都从任意 JSON 猜 key；绿 `Snapshot.Resources[]` 必须由执行层结构化产出并回填旧行；迁移/兼容策略待定（旧数据存量）。
7. **`TaskStatusTextReplay` 与文本回放**：不在 6 状态契约、也不在 Slice 2；`definition` 与「独立跟进（decommission §10.5）」由谁承接需主控登记。
8. **`worker grant` 10m TTL / 5 分钟未验签**（蒸馏 02:26）在 identity 层，不在本包源码；本 L1 只能引圣经数值，未见 task 内实现，需在 identity/worker 适配处核对。
9. **`WorkerClaim` 的 legacy 回退在旧仓是否真实启用**：`WorkerClaimMode` 由组合根选；需查 bootstrap（本次未读）确认生产是否 `control`。无论是否启用，PR13 已决定删除。

**圣经 vs 旧码冲突（已按圣经记 🛠️，不得恢复）**
- `FenceClaimed` 失败 `fenced=false` 继续执行 → 必须释放租约并返回错误（04:105；distilled/02:75；decommission §8.6 修项2）。
- `ApplyRetryCap` `return nil` → fail-closed（04:101；decommission:412-416）。
- `PlatformSubmission` 双表双真相 / `CreationGeneration.SubmitResolved` 回调 / `Admission`(Agent ID/审批) → 废除，统一 `SubmitForPrincipal`（04:100-101；decommission §8.7、:433-444）。
- `Legacy` 无绑定领取与回调 → 取消（04:106）。
- `ecommerce`/`workbench` 旧 `PrepareEcommerce*`、`ownedEcommerce`、电商项目分支 → 退役（PR13 README §三）；`workbench` 成为零电商 `modules/workbench`。
- `custom_channel`/`workflow` 路由与 `/api/ai/custom` → W1 只落 `logical_model + system_channel`；`/api/platform/v1`、`CreationRun` 不重建（README §三；04:78-80）。
- 文本回放/ canvasbinding / 媒体交付属独立/消费域能力 → 不塞回 `capability/task` 核心（04:88-108 只列 task/taskadapters 职责）。
- `ApplyRetryCap` 旧实现把“智能创作重做/`CreationSubmissionID`”当重试特例（`retry.go:126-131`）→ 随 CP 退役；新重试需新授权/新幂等键与预算（旧 `ValidateRetryState` 对 Agent 的来源规则保留）。

**legacy-main 对照（按 00 §3.1/§6.1）**
- `legacy-main` 的 `backend/internal/task` 非测试 Go 约 36 个（本次只读列目录）：有 `admission/cancel/creation/diagnostic/doc/idempotency/input/lifecycle_rules/media*/mentions/output*/persist/quota/retry/service/textreplay/worker_policy`、`application` 无、`runtime/{billing,diagnostic,redaction,terminal}`、`canvasbinding/`（含 `media_versions.go`、`uncertainty.go`，但无 `service` 之外的细节差）。
- `legacy-main` **没有** `contract.go`、`controlplane.go`、`control_binding.go`、`worker_claim.go`、`worker_delivery.go`、`store.go`，也没有 `application/`（44 文件）、`media_recovery.go`、`provider_recovery.go`、`replay_*`、`provider_cancellation.go`、`execution*.go`、`generation_ports.go`。即：**Principal/控制绑定/8 段幂等/ExecutionLease/ResultSink/SinkRouter/FenceClaimed 这一整套是 pr10 分支后来新增的，不在 legacy-main**；按 00 §6.1，`TargetAuthorizer`/`ResultSink`/`SinkRouter`/5m 未验签 TaskGrant 不是 legacy-main 的回补清单，不能互证。
- 结论：本域文档以 pr10 为准；legacy-main 同名文件更早、更少，结构与语义不可逐行互推。legacy-main 中不存在的 `application/*` 说明 44 文件旧叠层是 pr10 的中间态（“迁移到一半”），不该被当作“旧业务必须有”的依据。
- 不做：本 L1 未修改任何源码、未运行旧仓编译/测试（按 01 §7）；`_inventory/task-files.tsv` 与 91 篇 L2 已按 `source-files.tsv` 全量对齐（91 篇、非空、6 节齐全）。
