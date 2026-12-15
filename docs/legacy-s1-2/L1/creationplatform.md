# L1 · creationplatform（绿地不建此包：拆归 task / generation / billing / modules/workbench / Canvas 2.0 / Agent SDK 2.0 / modules/critique）

> 映射：`backend/internal/creationplatform/**`（41 个非测试 `.go` / 5,184 非空行）→ **拆除**，不建同名 capability | 基线：pr10@1b8377ae5 | 圣经：PR13 `docs/README.md §三`、`docs/greenfield/04-slice2-w1bc-spec.md` §1.4/§2.1、`docs/greenfield/05-gen2-impact-and-legacy-distillation.md` §二、`docs/distilled/02-task-generation-models.md` §四、`docs/distilled/04-drama-workbench-ark-retired.md` §三、`docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md`（TSK-01..05、GEN-01..03、§8–§10；原稿与 greenfield 冲突处以 greenfield 为准）

## 0. 结论卡

- **它是什么**：旧系统的“平台总壳/中央协调层”。一套合同同时承载 `/api/platform/v1`（10 方法 / 10 路由）与 `/api/creation-runs`（11 用例 / 15 路由），并为 workbench、drama、task 自身提供 `SubmitResolved` 提交桥；把 task 提交、generation 载荷/操作推导、billing 报价、logicalmodel 目录、canvas 文档校验、workbench 批次与 CreationRun 会话全部收进一个包。
- **它不是什么**：不是独立能力域，没有自己独有的核心不变量。规则分别属于 `task`（提交/幂等/授权/快照）、`generation`（能力/参考/操作/冻结）、`billing`（报价）、`logicalmodel`（目录）、`workbench`（批次）、`canvas`（文档写核）、Agent SDK（会话/审批）。**绿地不建 `creationplatform`、不建 `Platform`、不建 `GenerationRuntime`、不建 `CreationRun`、不建 `/platform/v1` 与 `/api/creation-runs`。**
- **为什么不可持续**：41 文件 / 5,184 行要同时满足 39 个 importer 文件（`02-domain-connection-map.md:100-101`；decommission R1 按消费点计为 41 个外部消费文件：A 12 / B 7 / C 16 / D 6）；`task↔creationplatform`、`workbench↔creationplatform`、`task→workbench→creationplatform→task` 三条环互相牵制；`PlatformSubmission` 与 `TaskIdempotency` 双表双真相；提交链存在“Prepare 带 Control、Commit 传空 authority”的静默丢绑定；重试上限 `ApplyRetryCap` 三处 fail-open。
- **最值得继承的内核（✅）**：① 执行/资源/费用**三轴互不推导**的快照投影（“交付失败 ≠ 生成失败”、`charged` 未知不填 0、无订单=free）；② 服务端给动作 + 门禁（上游已提交不能 cancel、`pending_review`/审核失败/取消中不 retry、已退款不自动 `recover_media`）；③ 参考素材“不信任客户端 URL/data”、越权与不存在统一 `reference_unavailable`；④ 幂等回放/异指纹冲突、并发回放赢家、报价不落库不冻结；⑤ 批次键 `workbench:<batchID>:<index>` 与同批同序回放/冲突；⑥ 错误类别（配额 403、并发 429 retryable、价格过期 409、待核对 409）。
- **最危险的旧病（🛠️/反例）**：见 §6——授权顺序缺失（幂等查重先于授权/报价）、`ApplyRetryCap` 三处放行、控制绑定静默丢失、两套幂等/两套指纹/两套报价哈希、CP 反向拥有 canvas 写核与 workbench 规则、`RunStore` 22 方法跨 10+ 表、进程内 `sync.Locker` 与 45s 协作式租约、错误码三次转译。
- **第一优先落地切片**：① `generation` 的 GEN-01..03 + 能力匹配 fail-closed + 冻结快照；② `task` 的 `TypeForCapability`、幂等归一、`ApplyRetryCap` fail-closed；③ `task/intake.SubmitForPrincipal` + `QuoteTask` + 统一 `Snapshot`；④ `modules/workbench` 直接走 task（零 ecommerce）；⑤ Canvas 2.0 / Agent SDK 2.0 承接文档写核与会话审批；⑥ 删壳、删路由、删别名。
- **三分法速览**：✅ 快照三轴、动作门禁、引用归属/就绪、幂等回放、报价绑定、批次幂等、错误分类；🛠️ `/platform/v1`、`/api/creation-runs`、`CreationRun`、`PlatformSubmission`、`SubmitResolved`、`ApplyRetryCap` 旧实现、`ecommerce`/`shortplay`、`registeredApplications`（含 `ecommerce`/`test`）、`cloud_agent_holding`；❓ 事件流/7d 游标、10m vs 5m 报价 TTL、两套 QuoteHash、账单汇总来源、新仓动作面/免费任务口径、输入安全校验等价性。

## 1. 业务域与边界（Purpose & boundary）

**为谁解决什么问题**：给“画布、工作台、短剧、任务中心”等生成类消费者提供一套统一入口——声明一次生成意图（模型/提示词/参数/参考/费用上限），拿回任务快照、事件游标、余额与账单汇总；同时给 `CreationRun` 产品面提供“建会话 → 存状态 → 提案 → 批准 → 对每个执行项报价 → 批准提交项 → 恰好一次执行 → 画布快照/提交”的完整会话编排。

**旧入口**：
- HTTP ①：`/api/platform/v1` 的 10 条路由（models/quote/generations/tasks/events/cancel/retry/recover-media/balance/billing-aggregate），全部 `currentUser` 鉴权，`handler/creation_platform.go:17-155`；契约 `ports.go:11-23`。
- HTTP ②：`/api/creation-runs` 的 15 条路由（列表/创建/读/保存 + claim/heartbeat/release/proposal-approve/proposal-invalidate + submissions prepare/approve/refresh + execute + canvas/canvas-snapshot/canvas-commit），`handler/creation.go:74-87`；请求体上限 2MB。
- Go 编排：`WorkbenchPort`（`handler/workbench_ports.go` → `CreateWorkbenchTask`）；`task`/`drama`/`workbench` 的 `SubmitResolved`（`adapters/task_ports.go:83-110`）；`task` 的重试上限回调 `ApplyRetryCap`（`cmd/server/bootstrap/task_lifecycle.go:35-41`）；`canvas` 的故事板/画布校验反向调用（§5）。

**包内分工**：

| 子层 | 文件组 | 旧职责 |
|---|---|---|
| 合同/纯规则根 | 根 9 文件：`contract.go` `errors.go` `ports.go` `rules.go` `gateway.go` `service.go` `facts.go` `operation.go` `references.go` | 外部合同、错误码、端口、报价规则、Submit/Quote/Models、快照/事件/动作、操作推导、参考规则 |
| 会话应用层 | `application/application.go` `application_api.go` `application_contract.go` `application_legacy_1..4.go` `run_actions.go` | CreationRun 11 用例、报价/审批/执行、45s 租约与提案状态机 |
| 画布/校验/回写 | `application_projection.go` `canvas_decode.go` `canvas_diff.go` `canvas_raw.go` `submission_scope.go` `task_intent_validation.go` `validation_api.go` `result_metadata.go` | 画布文档严格解/模板/批准基线、批准方案 diff、输入校验、结果回写校验 |
| 生成运行时 | `generation_contract.go` `generation_errors.go` `generation_runtime.go` `generation_runtime_rules.go` `model_catalog.go` | `GenerationRequest→TaskRequest`、`SubmitResolved`、报价/费用上限、`ApplyRetryCap`、目录、`PlatformSubmission` 记录 |
| 工作台适配 | `workbench.go` `workbench_adapter.go` `workbench_api.go` | 工作台任务创建/列表、ecommerce 门槛、批次键、参数/槽位转换 |
| task 桥 + 存储 | `adapters/task_ports.go`；`store/control.go` `creation_store.go` `errors.go` `facts.go` `generation.go` `platform_reads.go` | Prepare/Commit 适配、正向/反向提交桥；读模型、事实映射、CreationRun 持久化与画布写入 |
| 别名 | `application/contract_aliases.go` | 36 个根包符号别名 |

**明确不是本域的能力**：授权与任务状态机（`task`+`identity`）；能力匹配/轮询（`generation`）；金额与退款（`billing`）；目录（`logicalmodel`）；工具/预设/槽位（`workbench`）；画布节点声明、字段写核与 outputs（`canvas`）；会话/审批/租约（Agent SDK 2.0）。`BusinessRef` 自注释“不是授权凭证，归属由适配器验证”（`contract.go:53`），正说明它只是标签。

## 2. 业务对象、术语与不变量（Domain model）

| 对象 | 真实语义 / 约束 | 证据 |
|---|---|---|
| `GenerationRequest` | 合同版本 `1`；能力仅 `text/image/video/audio`；模型二选一（只 `logicalModelId`，或 `channelId+modelKey` 同时给）；`prompt` 非空；`idempotencyKey` 1..160；`cost.maxMicrocredits >= 0`；参考 `kind ∈ {image,video,audio}` | `contract.go:17,22-35,85-126` |
| `Quote` | 金额整数微积分；`Estimated` 仅 token；`QuoteHash` 绑定“价格签名+规格指纹”；`QuoteTTL=10m` | `contract.go:156-161`；`rules.go:11-12,44-57,59-83` |
| `TaskSnapshot` 三轴 | `ExecutionState`（queued/running/succeeded/failed/cancelled/uncertain，**uncertain 非终态**）；`ResourceState`（none/delivering/ready/failed）；`BillingState`（free/reserved/running/settled/refunded/pending_review）；`ChargedMicrocredits *int64` 仅 settled 给值；`Action` 仅 `cancel/retry/recover_media` | `contract.go:163-216` |
| `PlatformSubmission` | 业务归属 + 授权上限：`userID/application(key)/objectID/fingerprint/` `maxChargeSet/maxChargeMicrocredits`；CP 用 `(user, application, key)` 回放 | `ports.go:29-33`；`generation_runtime_rules.go:227-238`；decommission §8.7 |
| `TaskIdempotency` | task 控制面幂等（owner+consumer+target+key 的 8 段哈希 + 指纹）；与 `PlatformSubmission` 同时存活、键空间不同 | `PR13 docs/distilled/02-task-generation-models.md:38-40`；`02-domain-connection-map.md:35` |
| `CreationRun` / `CreationSubmission` | 会话：`clientKey` 幂等（≤120，同 hash 回放/异 hash 409）、`revision` CAS、状态白名单、`executionOwner/epoch` + 45s 租约；提交项：`itemKey`（≤160）、`proposalVersion/hash`、5 分钟报价、`TaskID` 唯一指针 | `application_legacy_1.go:141-172`；`run_actions.go:38-65`；`application_legacy_2.go:45-120`；`models_creation.go:6-42` |
| 批准方案 | `ops` 1..100，仅 `add_node/update_node/connect_nodes/select_nodes`；批准时撤销旧提交项并冻结 `update_node` 字段基线；新版本才重算 | `application_legacy_3.go:31-70,90-129`；`run_actions.go:66-122` |
| 参考资源 | 只按稳定 `resourceId` 引用；归属/`ready`/kind 不符统一 `reference_unavailable`；`mask` 独立槽；`first-frame/first_frame → first_frame`；物化时删 `url/dataUrl`、`storageKey` 必须 `resource:` 前缀 | `references.go:30-50,99-160` |
| 任务类型/操作 | `TaskType(capability) = "canvas_"+capability`（无效能力→空串）；`ReferenceGroupKey(kind)` 仅按 kind；视频操作优先级 video > 非首尾帧图 > 首尾帧 > 仅音频 > 无 | `operation.go:9-30,37-64` |
| 工作台批次 | `batch.id` 8..64 `[A-Za-z0-9_-]`、`1<=count<=20`、`0<=index<count`；key `workbench:<id>:<index>`，请求 key `workbench:req:<key>`；非法批次旧实现静默回退 | `application/workbench.go:38-45`；`backend/internal/workbench/tasks.go:40-54` |
| 事件 | `MaxEventPageLimit=200`（也是默认）；`EventRetention=7d`；`after < prunedBefore` 或读中清理越过起始游标 → `ResyncRequired=true`、`NextCursor=current`、空事件 | `service.go:10-15,95-145` |

**硬事实（带数值/顺序，均可回源码核对）**：

1. 合同版本只接受 `1`；能力白名单 4 种；模型选择严格二选一；幂等键 1..160；参考 kind 3 种（`contract.go:17,22-35,85-126`）。
2. 创作 JSON 上限 **1<<20（1MB）**，递归拒绝 `apikey/secretkey/authorization/cookie/headers/baseurl/token/accesstoken/refresh_token` 非空值、`data:` 开头、`X-Amz-Signature=`/`X-Tos-Signature=`；`ClientKey` 1..120，`ItemKey` 1..160，`ItemKey` 不得以 `requote:` 开头（`application_legacy_1.go:101-140,141-172`；`application_legacy_2.go:47-51`）。
3. 两套报价时间与哈希并存：平台 `QuoteTTL=10m` + `sha256(json([priceSignature, specFingerprint]))`；CreationRun 报价 `5m` + `sha256(json([signature, mode, quantity, amount, options]))`，**同名 `QuoteHash` 不可互认**（`rules.go:11-12,44-57`；`application_legacy_1.go:274-293`；`application_legacy_2.go:114-118`）。
4. CreationRun 边界：批准项 1..20；方案 op 1..100；执行租约 45s（`claim` 递增 epoch、写 owner 与 `now+45s`；`heartbeat` 续 45s，`release` 清空；`claim` **不检查旧租约是否过期**）（`application_legacy_2.go:215-217`；`application_legacy_3.go:31-34`；`run_actions.go:13-65`）。
5. 两套幂等作用域并存：CP `(user, application, key)` + `Fingerprint`（清 `TraceID`、trim key/prompt，**含 Cost/Business**）；task 为 `sha256(ownerKind\0ownerID\0consumer\0targetKind\0targetID\0subject\0clientID\0operationID)` + 指纹。旧路径同一事务写两张表，回放口径各认一张（`contract.go:130-140`；`gateway.go:33-38`；`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md:433-444`）。
6. `Events`：单页上限/默认 200，保留 7 天；`after=0` 且有清理水位也会触发 resync；读前后各取一次水位（`service.go:10-15,111-145`）。
7. 快照投影：`mediaDelivering = MediaRecoveryPending && !MediaStageCompleted`；`running|failed` 且交付中 → `execution=succeeded`；`failed` 且交付中 → `resource=failed`（交付失败≠生成失败）；账单未知/`uncertain` → `pending_review` 且 `charged` 为 nil；无订单 → `free`；`queued/running` 且未提交上游才给 `cancel`（`facts.go:69-99,115-166`）。
8. 动作门禁：`failed/cancelled` 且资源 `failed` → 仅 `failed` 且账单非 `refunded` 给 `recover_media`；否则（资源非 failed）遇到 `pending_review`、`ProviderCancelRequested`、`ContentModerationFailure` 不给 retry，其余给 `retry`；`refunded`+资源失败无任何动作（`facts.go:144-166`）。
9. 错误表 17 个 `ErrorCode`；默认仅 `active_task_limit`(429)、`media_delivery_failed`(409)、`unavailable`(503)、`internal`(500) 可重试；`taskError` 又把 `internal` 的 `Retryable` 强制为 false（`errors.go:8-67`；`facts.go:188-205`）。
10. `ApplyRetryCap` 三处 fail-open：`PlatformSubmission` 查不到（误用 `ErrReferenceNotFound`）、`MaxChargeSet==false`、`order==nil` 都 `return nil`；只有“有上限且 `amount > max`”才报 `cost_limit_exceeded`（`application/generation_runtime.go:166-186`）。🛠️ 圣经 TSK-02 改判为三者任一成立都 fail-closed。

## 3. 文件地图（按角色聚类，41/41 覆盖）

> 迁移判断取自 [creationplatform-files.tsv](../_inventory/creationplatform-files.tsv)（明确退役 22、收敛合并 14、改判修订 3、仅作反例 2）；**“收敛合并”不等于迁入新包**，指业务规则归位到对应域后旧文件拆除。

### 3.1 合同 / 纯规则根（9）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `contract.go` | 平台根合同（请求/报价/快照/事件）；三轴/未知不填 0 归 `task/api`，能力归 `generation/api`，金额归 `billing/api`；外部合同整体退役 | [contract.go.md](../L2/creationplatform/contract.go.md) |
| `errors.go` | 17 错误码 + HTTP 映射 → 各域 `api/errors.go` + `surface/http` + `foundation/errclass`；保留类别，删 `Code*` | [errors.go.md](../L2/creationplatform/errors.go.md) |
| `facts.go` | 执行/资源/费用/动作投影（TSK-04 核心）→ `capability/task/view` | [facts.go.md](../L2/creationplatform/facts.go.md) |
| `gateway.go` | Submit/Quote/Models 门面 → `task/intake`、`task.QuoteTask`、`logicalmodel`；幂等回放/并发回补保留，授权须前置 | [gateway.go.md](../L2/creationplatform/gateway.go.md) |
| `operation.go` | `TaskType`/`ReferenceGroupKey`/视频操作 → `task` + `generation/operation`；GEN-01 增 allowed 校验 | [operation.go.md](../L2/creationplatform/operation.go.md) |
| `ports.go` | `Platform` 10 方法 + 5 组读/控制端口；随壳退役；读面并入 `task.Snapshot`/`billing` 读面 | [ports.go.md](../L2/creationplatform/ports.go.md) |
| `references.go` | 归属/就绪/物化/角色归一/绑定回填 → `generation/reference` + `task/intake` + `assets` + `canvas`；`resource:`/URL 剥离保留 | [references.go.md](../L2/creationplatform/references.go.md) |
| `rules.go` | 报价 TTL/QuoteHash/application 白名单/上限判定 → `task` + `billing`；`ecommerce`/`test` 白名单删除 | [rules.go.md](../L2/creationplatform/rules.go.md) |
| `service.go` | 快照/事件游标/动作门禁/余额汇总 → `task/view` + `billing` + `task` 控制；事件流落点待定（§8） | [service.go.md](../L2/creationplatform/service.go.md) |

### 3.2 CreationRun 会话用例（8）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `application/application.go` | `Application` 外壳/请求外观/脱敏/hydrate → 整体退役；JSON 安全守卫交 canvas/task | [application.go.md](../L2/creationplatform/application/application.go.md) |
| `application/application_api.go` | 11 个用例入口 → `/api/creation-runs` 退役；语义交 Agent SDK + Canvas + critique | [application_api.go.md](../L2/creationplatform/application/application_api.go.md) |
| `application/application_contract.go` | `RunTx`(17)/`RunStore`(22) 巨型端口与重复的 `TaskRequest/Admission/PreparedTask` → 删除；类型归 `task/api` | [application_contract.go.md](../L2/creationplatform/application/application_contract.go.md) |
| `application/application_legacy_1.go` | 校验/哈希/Guard/创建/准备/生成内部报价 → 退役；守卫与 safeConfig 精神交 canvas/task | [application_legacy_1.go.md](../L2/creationplatform/application/application_legacy_1.go.md) |
| `application/application_legacy_2.go` | 报价→批准→执行主链（1..20/5m/`requote:`）→ 退役；QuoteTask/SubmitForPrincipal 保留语义对照 | [application_legacy_2.go.md](../L2/creationplatform/application/application_legacy_2.go.md) |
| `application/application_legacy_3.go` | 方案 op/批准基线/建画布/画布 diff → 退役；Canvas 2.0 字段级 LWW 取代 | [application_legacy_3.go.md](../L2/creationplatform/application/application_legacy_3.go.md) |
| `application/application_legacy_4.go` | 结果回写入口/递归查找 → 退役；“写回须溯源真实成功任务/资源”保留 | [application_legacy_4.go.md](../L2/creationplatform/application/application_legacy_4.go.md) |
| `application/run_actions.go` | 会话动作/45s 租约/提案批准 → 退役；epoch/revision CAS、精确重放留作回归点 | [run_actions.go.md](../L2/creationplatform/application/run_actions.go.md) |

### 3.3 画布文档 / 审批范围 / 结果回写（8）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `application/application_projection.go` | 空画布模板/批准基线/文本参考上限/报价包装 → canvas + generation + task/billing | [application_projection.go.md](../L2/creationplatform/application/application_projection.go.md) |
| `application/canvas_decode.go` | 画布对象/文档/新增节点解码包装 → canvas；严格 JSON 纪律保留 | [canvas_decode.go.md](../L2/creationplatform/application/canvas_decode.go.md) |
| `application/canvas_diff.go` | 批准方案约束的整文档 diff（手工编辑/连线/结果回写）→ 🛠️ 退役，Canvas 2.0 取代 | [canvas_diff.go.md](../L2/creationplatform/application/canvas_diff.go.md) |
| `application/canvas_raw.go` | `UseNumber`+禁尾随的严格解码 → canvas；`id` 唯一/数字保真保留 | [canvas_raw.go.md](../L2/creationplatform/application/canvas_raw.go.md) |
| `application/submission_scope.go` | 批准意图范围（prompt/model/规格/参考图）→ 退役；审批摘要对照 Agent SDK | [submission_scope.go.md](../L2/creationplatform/application/submission_scope.go.md) |
| `application/task_intent_validation.go` | 受管模型/类型-模式一致/单产物/参考图一致/规格一致 → `task/intake` + `generation/submission` | [task_intent_validation.go.md](../L2/creationplatform/application/task_intent_validation.go.md) |
| `application/validation_api.go` | 5 个画布校验导出包装（生产调用极少）→ 删除，canvas 自己拥有校验 | [validation_api.go.md](../L2/creationplatform/application/validation_api.go.md) |
| `application/result_metadata.go` | 回写字段白名单/提交项↔任务↔资源↔资产归属 → 退役；真实来源原则留 `modules/critique`/outputs | [result_metadata.go.md](../L2/creationplatform/application/result_metadata.go.md) |

### 3.4 生成网关 / 目录 / 重试上限（5）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `application/generation_contract.go` | `GenerationCommitter/Store/ModelCatalogPort/ResolvedSubmission/WorkbenchPort` → 退役；`ResolvedSubmission` 私有钩子消除 | [generation_contract.go.md](../L2/creationplatform/application/generation_contract.go.md) |
| `application/generation_errors.go` | 生成/仓储错误 → CP Error 归一 → 各域 `Err*` + surface；类别对照保留 | [generation_errors.go.md](../L2/creationplatform/application/generation_errors.go.md) |
| `application/generation_runtime.go` | `GenerationRuntime`：目录/准备/提交/`ApplyRetryCap` → 拆分；`ApplyRetryCap` 归 `task/retry` 并 fail-closed | [generation_runtime.go.md](../L2/creationplatform/application/generation_runtime.go.md) |
| `application/generation_runtime_rules.go` | 参数白名单/`SubmitResolved`/费用授权/`PlatformSubmission` 记录 → `task/intake` + `generation/submission` + `billing` | [generation_runtime_rules.go.md](../L2/creationplatform/application/generation_runtime_rules.go.md) |
| `application/model_catalog.go` | 模型目录投影（系统渠道+逻辑模型+功能位）→ `logicalmodel` 目录 + `channeladmin` | [model_catalog.go.md](../L2/creationplatform/application/model_catalog.go.md) |

### 3.5 工作台适配（3）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `application/workbench.go` | 工作台任务创建/列表、批次键、ecommerce 门槛 → `modules/workbench` + `task.SubmitForPrincipal`；批次语义保留 | [workbench.go.md](../L2/creationplatform/application/workbench.go.md) |
| `application/workbench_adapter.go` | 直接持 repository/电商门/任务列表的 `WorkbenchPort` 实现 → 删除；catalog/batch/views/governance 归 workbench | [workbench_adapter.go.md](../L2/creationplatform/application/workbench_adapter.go.md) |
| `application/workbench_api.go` | 只投影不提交的两个导出 wrapper → 删除；预览走 workbench + `task.QuoteTask` | [workbench_api.go.md](../L2/creationplatform/application/workbench_api.go.md) |

### 3.6 task 桥与持久化（7）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `adapters/task_ports.go` | Prepare/Commit 适配 + `SubmitResolved` 反向桥 + 空 authority 丢绑定 → 删除；TSK-01 取代 | [task_ports.go.md](../L2/creationplatform/adapters/task_ports.go.md) |
| `store/control.go` | `TaskControl` 3 动作 + Wake 转发 → 归 `task` 控制面；4xx 压成 `action_not_allowed` 的问题修正 | [control.go.md](../L2/creationplatform/store/control.go.md) |
| `store/creation_store.go` | `RunTx` 持久化 + 画布命令直调 + 第二套任务落库 → 不迁；CreationRun 已改判退役 | [creation_store.go.md](../L2/creationplatform/store/creation_store.go.md) |
| `store/errors.go` | gorm/仓储 → CP 哨兵映射（三层错误词表）→ 仅反例；`errclass` + 各域 `Err*` | [errors.go.md](../L2/creationplatform/store/errors.go.md) |
| `store/facts.go` | 持久化行 → 合同事实（状态/脱敏/结果提取）→ `task/view` + `task/store` + `assets` | [facts.go.md](../L2/creationplatform/store/facts.go.md) |
| `store/generation.go` | 价格签名/任务/提交记录读口 → `task/retry`（读 `task_idempotency`）+ 各域 store | [generation.go.md](../L2/creationplatform/store/generation.go.md) |
| `store/platform_reads.go` | 提交/任务/事件/账户/资源读适配 → 各域 store；`BillingAggregate` 口径待定 | [platform_reads.go.md](../L2/creationplatform/store/platform_reads.go.md) |

### 3.7 别名放大（1）

| 文件 | 旧角色 → 绿地处置 | L2 |
|---|---|---|
| `application/contract_aliases.go` | 36 个根包符号别名（含可变包级 var）→ 删除；各域只从自己的 `api` 导出 | [contract_aliases.go.md](../L2/creationplatform/application/contract_aliases.go.md) |

## 4. 主要业务流程（含失败/补偿）

### 4.1 `/platform/v1/generations` 提交（旧壳主链；🛠️ 授权顺序需颠倒）

1. `POST /api/platform/v1/generations` → `handler/creation_platform.go` → `Service.Submit`（`gateway.go:21-52`）。
2. `RequireCaller`（空 user → `unauthorized`）→ `GenerationRequest.Validate()`（版本/能力/模型二选一/prompt/幂等键/上限/参考 kind）→ `NormalizeApplication`（只许 `canvas/drama/ecommerce/test`，`rules.go:15-17,28-34`）。
3. `ExistingSubmission(user, application, key, Fingerprint())`：按 `(user,application,key)` 查 `PlatformSubmission`；同指纹→读快照回放（`Replayed=true`），异指纹→`idempotency_conflict`（`service.go:33-51`）。
4. `GenerationGateway.PrepareSubmission` → `platformTaskRequest`：参数严格白名单（未知参数→`invalid_request`；`maxTokens→maxOutputTokens`；text 默认 `stream=true`）；逻辑模型才写 `capabilityOptions`；`MaterializeReferences` 做归属/就绪/kind 校验、`mask` 单槽、`url/dataUrl` 剥离、首尾帧 metadata；视频写 `metadata.videoEditOperation`（`generation_runtime_rules.go:13-63`）。
5. `prepareResolvedTask` → `TaskPorts.PrepareCreationTask` → `taskapp.Runtime.PrepareTask`（此时 `Control=CanvasControl("")` 为空、无 admission；路由、订单草稿、上限预检在 task）；`applyCostAuthorization`：`amount > MaxMicrocredits`→`cost_limit_exceeded`（不建任务/不冻结）；`QuoteHash` 不匹配→`quote_expired`（`generation_runtime_rules.go:155-183`；`adapters/task_ports.go:50-64`）。
6. `ProtectTaskSecretsRaw` 脱敏 InputJSON → `CommitCreationPlatformTask` → `runtime.CommitTask(..., SubmissionAuthority{})`（**空 authority，Control 被丢**）→ 事务内写任务/订单/`PlatformSubmission`（`generation_runtime_rules.go:132-144,200-238`；`adapters/task_ports.go:66-80`）。
7. 成功后再 `snapshot` 返回 `SubmitReceipt{Snapshot}`（`gateway.go:47-51`）。失败时 `replayAfterConflict` 再查一次幂等：并发赢家同指纹→回放、异指纹→冲突、无赢家→原错误（`gateway.go:88-95`）；未装配网关→`unavailable`（fail closed，`gateway.go:39-41`）。
8. **缺口（🛠️ TSK-01）**：整条链没有 `TargetAuthorizer`，幂等查重还在授权/报价之前；`BusinessRef` 只是字符串标签。绿地必须 `validatePrincipal → TargetAuthorizer/grant → Preflight(generation+logicalmodel+billing) → ProtectTaskSecrets → 单事务 Reserve+tasks+binding+idempotency → Wake`（`PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`）。

### 4.2 `/api/creation-runs` 提案 → 报价 → 批准 → 执行（旧会话主链；🛠️ 整体退役）

1. **建会话**：`POST /api/creation-runs` → `createCreationRun`：`ClientKey` 非空且 ≤120；`validateCreationJSON(State)`（1MB+密钥/内嵌媒体/临时签名扫描）；`CanvasID` 非空须归属本人；`CreateHash=sha256([canvasID,state])`；按 `(user,clientKey)` 查旧记录同 hash 回放、异 hash 409；`ValidateCreationStorage`（计入 `canvas` 配额桶）→ 建 `CreationRun{Revision:1,Status:"idle"}`（`application_legacy_1.go:141-172`；`store/creation_store.go:176-190`）。
2. **保存/提案**：`PATCH /:id`（action=`save`）要求 `req.Revision==run.Revision`、状态在 `idle|running|waiting_answer|waiting_proposal|waiting_canvas|waiting_payment|waiting_task|paused|completed|cancelled`、已 `cancelled` 不得复活；`proposal-approve` 校验 revision/proposalVersion、`ops` 1..100 与类型白名单（`add_node/update_node/connect_nodes/select_nodes`）、`update_node` patch 键仅 `title|position|width|height|metadata`、资源 `storageKey` 必须 `resource:` 且 owned+ready；**撤销该会话全部提交项**并写 `ApprovedOperationsJSON`、`ApprovedProposalVersion/Hash`、`update_node` 字段旧值基线；同版本+同 hash 的精确重放直接返回、不递增 revision（`run_actions.go:48-135`；`application_legacy_3.go:31-129`）。
3. **准备提交项**：`POST /:id/submissions/prepare`：`run.Status ∈ paused/cancelled/completed` 拒；媒体任务必须 `ProjectID==run.CanvasID` 且已批准当前版本；`nodeId` 必须落在 `ApprovedOperationsJSON` 的 `add_node/update_node` 中并通过 `validateApprovedCreationIntent`（prompt/model/规格/参考图节点一致，`auto/any/空` 质量等价，禁视频/音频参考）；`ItemKey ≤160` 且非 `requote:`；`prepareCreationTask` 重算（受管模型、safeConfig 白名单、画布参考图 `type=image && status=success && storageKey` 一致、解析规格须等于请求规格）→ 生成 **5 分钟**报价；同 `ItemKey`+同 `RequestHash`+同 `ProposalVersion` 回放，改内容/改版本 409；按差量校验 `canvas` 配额（`application_legacy_2.go:11-98`；`submission_scope.go`；`task_intent_validation.go`）。
4. **刷新报价**：`refresh` 生成后继 `requote:<oldID>`；旧项已提交/已撤销则拒；在事务中 **标记旧项 `RevokedAt=now` + 保存新项**（旧报价/批准不可变），幂等重投返回后继（`application_legacy_2.go:122-213`）。
5. **批准**：`approve` 仅 1..20 项；先在事务外逐项重算当前价并比对 `QuoteHash`，再在事务内复核未撤销/未过期、scope、proposal hash、`CreationPriceSignature`；写 `ApprovedAt`（不递增 revision）（`application_legacy_2.go:215-288`）。
6. **执行（恰好一次）**：`execute` 若 `item.TaskID != nil` 直接返回旧任务；否则重算并比价、`ProtectTaskSecrets`、`CreationSubmissionID` 回链、写 `BillingOrderID`；事务内 guard + 重读 + 复核批准/未撤销/未过期/scope/hash/价格签名 → `CommitCreationTask`（`ValidateTaskQuota` + `CreateTaskWithCreditReservation` 或 `CreateTaskWithActiveLimit`）→ `item.TaskID=task.ID` 保存；`TaskID` 唯一索引兜底（`application_legacy_2.go:289-380`；`store/creation_store.go:204-217`）。
7. **执行权**：`claim` 先于 guard，要求 `Owner` 非空 ≤120、`ExpectedEpoch==run.ExecutionEpoch` 后 `epoch+1`、`owner` 落库、`LeaseExpiresAt=now+45s`；`heartbeat` 续 45s；`release` 清空；其余动作先 `validateCreationGuard`（owner 相等、epoch 相等、租约未过期）再执行。失败语义：guard/revision/approval 冲突 409，报价过期/撤销 409，参数/范围 400；会话事务失败整体回滚（`run_actions.go:13-47`；`application_legacy_1.go:95-100`）。
8. **🛠️ 改判**：这一整条含 `/api/creation-runs` 15 路由与 `creation_runs/creation_submissions` 表**不建**（`PR13 docs/README.md:54-55`）；由 Canvas 2.0（写核/快照）+ Agent SDK 2.0（会话/审批/租约）+ `modules/critique`（评图）取代。原 decommission §9 的 `canvas/creationrun` 落点与“URL 不变”已被该裁决覆盖。
9. **失败/补偿边界**：只有“新版本才重算”“刷新撤销旧项而非改旧项”“批准撤销全部旧提交项”“TaskID 指针 + 单事务 = 一次且仅一次”“并发同 hash 重放不重复副作用”；`claim` 不检查旧租约是否过期，多实例下靠 DB CAS（`MutateCreationRun` 事务）而非互斥（❓ 是否允许未过期抢占，见 §8）。

### 4.3 workbench / task 的 `SubmitResolved` 反向提交链（旧环的主要载体；🛠️ 退役）

1. `POST /api/workbench/tasks` → `CreateWorkbenchTask`：非空 `ecommerceProjectId` 先 `RequireOwnedEcommerceProject`；`RequireTaskGenerationFeaturesRaw("canvas_"+kind)`；kind 仅 image/video；`ResolveWorkbenchTask` 解析工具/预设/参数/参考槽位（`application/workbench.go:14-48`）。
2. 构造 `GenerationRequest`：`workbenchPlatformRequest` 做参数白名单与模型二选一（逻辑模型或系统渠道），`Business={Application:"ecommerce", ProjectID:..., ObjectType:"workbench_"+kind, ObjectID:toolID}`；经 `PlatformTaskRequestRaw` 复用同一套 `GenerationRequest→TaskRequest` 映射；补 `metadata.workbench`/槽位、`RouteKind`；批次键：合法 batch → `Key="workbench:<batchID>:<index>"`，`Business.ProjectID=batch.ID`；否则有 `idempotencyKey` → `workbench:req:<key>`；否则 `auto:<id>`（`application/workbench.go:38-122`；`generation_runtime.go:125-140`）。
3. `SubmitResolved`：`adapterApplication`（额外允许 `"tasks"`）→ 空 key 生成一次性 `auto:` → 指纹（可选入参或 task 指纹）→ `ExistingSubmission` 查 CP 幂等 → `PrepareSubmission`（可走调用方私有 `Prepare` 钩子）→ `commitSubmission`（私有 `Commit` 钩子或 `CommitCreationPlatformTask`）→ 失败 `replayConcurrentWinner`（`application/generation_runtime_rules.go:65-130,240-248`）。
4. **反向环**：`task/application` 的 `Effects.SubmitResolved`（`task/application/core_contracts.go:94`）→ 组合根 `bootstrap/task_core.go:80-82` → `creationadapter.SubmitResolved` → CP `GenerationRuntime.SubmitResolved` → `TaskPorts.PrepareCreationTask/CommitCreationPlatformTask` → 再回 `taskapp.Runtime.PrepareTask/CommitTask`。`task` 的 `SubmitTask` 因此也经 CP 提交，CP 的幂等记录与 task 的幂等记录并存（`adapters/task_ports.go:83-110`）。
5. **失败/补偿**：并发同键回放赢家；异指纹 409；空 key 不可重放；但 Prepare 把 `Control` 放进 authority（`:55`）而 Commit 传 `SubmissionAuthority{}`（`:80`），控制绑定被静默丢弃，只能由 canvas 自行补；如果 task 与 CP 的指纹/键不一致，同一逻辑提交可能落成两个任务。
6. **🛠️ 去向**：workbench 走 `modules/workbench` 自己的 `workbench_submissions` + `task.SubmitForPrincipal`，彻底删 `ecommerce`、`WorkbenchPort`、`SubmitResolved`、`RequireOwnedEcommerceProject`（`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §2.2；`distilled/04` §三.1–.3）。

### 4.4 读面 / 事件 / 动作 / 重试上限（TSK-04/02 的来源）

1. **快照读取顺序**：`Task` → `RequireCaller` → `snapshot(user,taskID)`：先 `SubmissionForTask(user,taskID)`（不存在→`not_found`，不泄露存在性）→ **先 `Revision(taskID)` 再 `FactsForUser`**（状态只可能比 revision 新；反过来会旧状态配新 revision，让续读永久错过终态）→ 有 `BillingOrderID` 才读订单（订单缺失容忍）→ `SnapshotFor`（`service.go:53-93`）。
2. **事件**：解析 cursor（空→0；非整数/负数→`invalid_request`）；给了 `taskID` 按任务，否则必须能 `NormalizeApplication` 且带 `projectID`；`Limit<=0 || >200 → 200`；读水位；`after < prunedBefore`（含 `after=0`）或两读之间清理越过起始游标 → 返回空事件 + `NextCursor=current` + `ResyncRequired=true`；正常按 position 升序，逐行更新 `NextCursor`（`service.go:95-157`）。
3. **动作门禁**：`Cancel/Retry/RecoverMedia` → 读快照 → `Allows(action)`（规则见 §2 硬事实 8；`retry` 且 `pending_review` 特判 `billing_pending_review`）→ `TaskControl`（最终校验）→ 再读快照；**Retry/RecoverMedia 成功后才 Wake，Cancel 不 Wake**（`service.go:159-216`；`store/control.go:32-47`）。
4. **重试上限**：task 重试链经 `bootstrap/task_lifecycle.go:35-41` 回调 CP `ApplyRetryCap`；旧实现按 §2 硬事实 10 三处放行，只有超限才 `cost_limit_exceeded`。🛠️ 绿地 `task/retry` 从 `task_idempotency` 读 `max_charge_set/max_charge_microcredits` + 订单，缺失/无上限/无有效账单/已退款都拒绝（`PR13 docs/greenfield/04-slice2-w1bc-spec.md:101`）。
5. **失败/补偿**：动作门禁只是乐观检查（快照与执行间状态会变，task 做最终校验）；`refunded`+资源失败、`cancelled`+资源失败均无动作；`pending_review`/审核失败/供应商取消中不 retry；重试成功后显式唤醒 worker。旧 `Events` 事件流 + 7 天保留 + 水位/重同步在新仓没有对等落点（§8 ❓）。

## 5. 包与包之间的连接（Connections，供 02 连接图）

### 5.1 旧包出边（`creationplatform → ...`；数据为 import-edges 的 file 计数）

| 目标 | 业务依赖（不是“仅 import”） | 主要文件 |
|---|---|---|
| `task`（8）+ `task/application`（2） | `PrepareTask/CommitTask`、`TaskIntent/Admission/SubmissionAuthority`、`TaskForUser/TasksWithOptions`、`TaskType`↔`CapabilityFromTaskType`、配额校验、`UpstreamSubmitted/SanitizeUserVisibleError` | `adapters/task_ports.go`；`application/workbench_adapter.go`；`store/creation_store.go`；`store/facts.go`；`application/generation_*` |
| `workbench`（4） | `ResolveWorkbenchTask`、`PlatformParameters`、`ApplyMetadataAndSlots`、`ValidTaskBatch`、`WorkbenchTasks`、`TaskInput/TaskResolution` | `application/workbench*.go`；`generation_contract.go` |
| `logicalmodel`（3） | `UserAccess`/系统渠道与逻辑模型目录、`DecodeCatalogState/DecodeStateJSON`、`DecodeRoutedState/ChannelModelFromState`、价格签名 | `application/model_catalog.go`；`adapters/task_ports.go`；`application_contract.go` |
| `generation`（2）+ `imageop`（1） | 能力/规范参数名（`IsCapabilityOptionFor/CanonicalModelOptionName`）、能力 profile、文本参考上限、占位符解析、图片操作 | `application/generation_runtime_rules.go`；`application_projection.go`；`operation.go` |
| `provider`（1）+ `provider/text`（2） | 内容审核失败判定 `IsContentModerationFailure`、结果文本提取 `TaskResultText` | `store/facts.go` |
| `canvas`（1）+ `canvas/{capability,commands,contract,references}`（各 1） | 画布命令写核 `CommitDocumentInTx`、`BuiltinRegistry`、`EvidenceBinding`、`ValidateSyncedPayload/ValidateCanvasMediaAssets`、参考绑定回填、空画布字段版本 | `store/creation_store.go`；`application_legacy_3.go`；`application_projection.go`；`references.go` |
| `assets`（2） | `ResourceForUser`/`AssetsForUserIDs`、`DocumentReferences`、资源 Kind/尺寸解析 | `store/facts.go`；`application/result_metadata.go` |
| `identity`（2）+ `platform`（3） | 画布写 principal `TaskPrincipal`、运行时策略 `RuntimePolicy()`、功能位 `FeatureFrontendModels` | `store/creation_store.go`；`application_contract.go`；`application/model_catalog.go` |
| `model`（22）/`kernel`（13）/`repository`（5） | 行模型与 ID/错误/策略；仓储读模型与事务（`PlatformSubmission*`、`CreationRun*`、`TaskForUser`、`CreditAccount`、`PlatformBillingTotals`、`PlatformPriceSignature`） | 几乎全包 |
| `analytics`（1）/`tools/workflow`（1） | `NormalizeCapability`（第二份能力归一）、RunningHub/文本回放判定 | `application/model_catalog.go`；`application/application.go` |
| 自身（16：根 10 + application 6） | CP 根 ↔ application 的别名/接口回引；随整包拆除消失 | `application/contract_aliases.go`；各 `store` 适配 |

### 5.2 范围外入边（谁消费 CP；39 个 importer 文件）

- **HTTP 壳**：`handler/creation_platform.go`（10 条 `/platform/v1` 路由）、`handler/platform_ports.go`（`PlatformPorts.Creation cp.Platform`）、`cmd/server/creation_http.go`（CreationRun 11 方法转发）、`handler/creation.go`（15 条 `/api/creation-runs` 路由）、`handler/routes.go`/`response.go`、`apierr/project.go`（`cp.AsError`）、`service/aliases_creation_platform.go`、`service/aliases_types.go`（7 个 CreationRun 类型别名）→ 全部随壳删除。
- **canvas 家族（decommission 计 17 个消费文件；02 图 `canvas/agentadapter` 13 个 importer）**：`canvas/application/{document_raw,storyboard,storyboard_contract,storyboard_task,task_admission,task_submission}.go` 消费 `DomainObjectsRaw/DocumentRaw/AddedNodeRaw/ApplyStoryboardBindingMetadata`、`Admission/TaskRequest/PreparedTask`、`CreationConflict/CreationError/CreationQuoteFor/CreationHash`；`canvas/agentadapter/{mediaflow,runops}` 消费 `CreationConflict/CreationHash`、`DeriveOperation/ReferenceResource/ReferencesFromTaskInput`。这是**反向依赖**：canvas 规则寄生 CP，CP 又 import canvas 的 commands/capability/contract。
- **workbench**：`workbench/tasks.go:220-244` 用 `ReferenceGroupKey/TaskType/DeriveVideoOperation`；提交经 `handler/workbench_ports.go` → CP `CreateWorkbenchTask`。
- **drama**：`drama/platform_submission.go:10` 用 `BusinessRef`；`drama/platform_task_adapter.go:15,50` 用 `ResolvedSubmission` 并经 `SubmitResolved` 提交。
- **shortplay**：`shortplay/service_image.go:229` 用 `DeriveImageOperation`（该域整体退役，不迁）。
- **task**：`task/idempotency.go:28` 引 `cp.NewError/CodeInvalidRequest`；`task/application/core_contracts.go:94` 的 `SubmitResolved` 回调；`bootstrap/task_core.go:80-82`、`task_lifecycle.go:35-41` 把 CP 接回 task。
- **cmd/server**：`bootstrap/{creation_runtime,creation_store,task_core,task_creation,drama_runtime,host_0}.go` 等 8 个装配点，删壳后改窄注入到各域 `module`。

### 5.3 旧环（必须画进 02 的“拆除前”图）

1. **`task ↔ creationplatform`（2 环）**：`task/application` 定义 `SubmitResolved` 回调 → 组合根 → CP `SubmitResolved` → `adapters/task_ports.go` 调回 `taskapp.PrepareTask/CommitTask`；`task` 重试链又回调 CP `ApplyRetryCap`；`task/idempotency.go` 还用 CP 错误码（`task/application/core_contracts.go:94`；`bootstrap/task_core.go:80-82`；`bootstrap/task_lifecycle.go:35-41`；`task/idempotency.go:28`）。
2. **`workbench ↔ creationplatform`（2 环）**：CP `WorkbenchPort` 调 `workbench.ResolveWorkbenchTask`/`WorkbenchTasks`（`application/workbench_adapter.go:69-85`）；`workbench/tasks.go:220-244` 又调 CP 的 `ReferenceGroupKey/TaskType/DeriveVideoOperation`；workbench 的提交经 CP。
3. **`task → workbench → creationplatform → task`（三角环）**：`task/output.go`/`public_task.go` 读 workbench 类型（`02-domain-connection-map.md:36`）→ workbench 提交依赖 CP 操作/类型 → CP 的 Prepare/Commit 再回 task（`adapters/task_ports.go:59,80`）。
4. **`canvas ↔ creationplatform`（2 环）**：CP import `canvas/{commands,capability,contract,references}`（`store/creation_store.go`；`application_legacy_3.go`；`references.go`）；canvas 17 文件反向 import `cpapp`（§5.2）。

### 5.4 数据所有权与跨界载体

- `platform_submissions`（`user+application+key+objectID`、`fingerprint`、`max_charge`）——CP 的幂等/归属/上限账本，**旧 task 同一提交事务也写**（`task/application/storage_admission.go:109-120`）；`task_idempotency` 另存一份。**绿地唯一幂等账本 = `task_idempotency`**（`PR13 docs/greenfield/04-slice2-w1bc-spec.md:92`）。
- `creation_runs` / `creation_submissions`（status/state_json/revision/execution_epoch/owner/lease/approval_*/task_id 唯一等，`models_creation.go:6-42`）——CreationRun 专属，**不建**。
- `platform_task_events`（7d 事件 + position 水位，`repository/creation_platform_events.go`）——CP 事件流；绿地未定（§8）。
- 读：`tasks`、`billing_orders`、`credit_accounts`、`resources`、`assets`、`canvas_projects/documents`、`workbench_*` 均被 CP 的 `store` 直接跨域读；`BillingAggregate` 以 `platform_submissions JOIN tasks LEFT JOIN billing_orders` 汇总（`repository/creation_platform.go:46-74`）。
- 绿地 owner：`task` 拥有 tasks/control_bindings/idempotency/text_deltas/logs；`billing` 拥有 orders/wallet；`assets` 拥有 resources/assets；`canvas` 拥有画布文档/命令；`modules/workbench` 拥有 workbench_tools/presets/submissions；`modules/critique` 拥有评图报告。**不再有跨域“读全部表”的 CP store。**

## 6. 旧实现的架构病灶（反面教材，逐条有证据）

1. **双表双真相（幂等/授权上限）**：`PlatformSubmission`（user+application+key）与 `TaskIdempotency`（owner+consumer+target+key）同时存活，回放/冲突各认一张；`PlatformSubmission.Capability` 两条写路径口径不同（`platformSubmissionRecord` 用 `string(req.Capability)`，`ResolvedSubmissionRecord` 用 `CapabilityFromTaskType` 反推）；授权上限只存在旧表，重试链要反向依赖 CP 读它（`generation_runtime_rules.go:123-130,227-238`；`store/generation.go:28-34`；decommission §8.7）。**不改会怎样**：同一画布操作重建任务/漏写 control binding、重试失去上限（decommission §8.4/§8.6）。
2. **反向回调与环**：`task` 的 `SubmitResolved` 效果回调进 CP，CP 又回调 task `PrepareTask/CommitTask`；`ApplyRetryCap` 作为 task 重试链的 host 回调挂在 CP；`workbench/tasks.go` 与 `canvas` 反向依赖 CP（§5.3）。**不改会怎样**：删除壳必须先改 task/canvas/workbench 三侧，任何一侧改动都牵动其它域，最终长成 5,184 行的“什么都要知道一点”的包。
3. **`ApplyRetryCap` fail-open（计费漏洞）**：`ErrReferenceNotFound`/`!MaxChargeSet`/`order==nil` 三处 `return nil`（`application/generation_runtime.go:166-186`，legacy-main `internal/app/creation_platform_billing.go:190-200` 同语义）；等于“查不到授权上限就无上限重试”。**不改会怎样**：不该重试的任务继续消耗额度/配额；绿地 TSK-02 必须 fail-closed。
4. **控制绑定静默丢弃**：`PrepareCreationTask` 把 `CanvasControl(canvasID)` 放进 authority（`adapters/task_ports.go:55`），`CommitCreationPlatformTask` 却传 `taskapp.SubmissionAuthority{}`（`:80`）→ `TaskControlBinding` 不建，靠 canvas 在事务里自行补。**不改会怎样**：存在“能取消但列表查不到 / 列表能查但重试授权失败”的不一致；绿地任何提交入口（今天的 `SubmitForPrincipal`/提交调用方）都必须在构造期强制 `Control`（decommission §8.6 修项 1 的原则，不因 CreationRun 退役而失效）。
5. **授权顺序错误/无授权**：`Submit` 先 `ExistingSubmission`（幂等回放）再进入 Prepare/报价，不做 `TargetAuthorizer`；`BusinessRef` 自注释不是授权凭证（`gateway.go:21-52`；`contract.go:53`）。**不改会怎样**：未授权请求可先探测模型/价格（TSK-01 明确要求授权先于路由/报价）。
6. **域规则寄生 + 方向倒挂**：CP 拥有 canvas 的文档严格解/批准基线/整文档 diff/结果回写（`canvas_raw.go`、`canvas_diff.go`、`result_metadata.go`、`store/creation_store.go:219-295` 直接调 `canvas/commands` 并以 `program:bridge`/`ActorKindAgent` 写画布），而 canvas 又反向 import `cpapp`；CP 还拥有 workbench 的批次/参数/槽位/ecommerce 门槛（`application/workbench*.go`）。**不改会怎样**：删任意一侧都先要搬迁对方规则；Canvas 2.0 的字段级 LWW/三面同级与 CP 的整文档审批 diff 根本是两套写核。
7. **God object / 巨型端口 / 跨域 store**：`Application` 8 依赖（`application.go:24-33`）、`GenerationRuntime` 8 依赖（`generation_runtime.go:13-31`）；`RunTx` 17 方法 + `RunStore` 22 方法横跨会话/画布/任务/价格/资源/渠道/配额/提交（`application_contract.go:66-94`）；`store/creation_store.go` 一个文件跨 10+ 表、含另一套任务落库 `CommitCreationTask`（`:204-217`）。**不改会怎样**：无法按一域一表/窄端口拆分与独立测试。
8. **进程内状态与弱租约**：`sync.Locker` 串行化（多实例无效）；`claim` 只要 epoch 相等即可递增抢占，不检查旧租约是否过期；`time.Now()` 多次直取；`CreationRun` 45s 租约没有 HMAC/密文/RunGrant 级约束（`application.go:24-33`；`run_actions.go:38-47`；`application_legacy_1.go:95-100`）。**不改会怎样**：多实例下两个执行者同时生效；绿地由 DB CAS/Agent SDK `RunLease/RunGrant` 接管。
9. **三套错误词表与 HTTP 耦合**：gorm/仓储 → CPApp 哨兵 → kernel.AppError/CP Error（`store/errors.go:11-37`；`generation_errors.go:10-82`）；17 个 `ErrorCode` 带 HTTP status/reason；`internal` 默认可重试但 `facts.go` 强制 false（`errors.go:45-67`；`facts.go:188-205`）；控制面 4xx 一律压成 `action_not_allowed`（`store/control.go:32-45`）。**不改会怎样**：同一业务错误多层改名、重试语义自相矛盾；绿地只留各域 `Err*` + `errclass` + surface 一处映射。
10. **重复合同/魔法值/死代码**：`TaskRequest/Admission/PreparedTask` 与 `taskapp.TaskIntent/Admission/SubmissionAuthority` 字段级重复（`application_contract.go:14-52`）；`TaskType="canvas_"+capability` 在 CP 外又被 workbench 手写第三份（`workbench.go:13`；`workbench/tasks.go:236`）；能力归一 `analytics.NormalizeCapability` vs `generation.NormalizeCapability` 两份；`ecommerce/test/tasks` 三套 application 白名单漂移；`contract_aliases.go` 36 别名含可变 `var`；`ApplicationOptions.Worker` 从未使用；`validation_api.go` 5 个导出包装生产调用极少（`validation_api.go:8-63`）。**不改会怎样**：命名/白名单/校验口径继续漂移，删除壳后缺少唯一来源。
11. **旧仓做对了什么（必须保留）**：三轴投影与“未知→安全默认”（task unknown→running、billing unknown→pending_review 且 charged=nil）；动作门禁把“上游已提交/待核对/审核失败/已退款”这些线上打磨出的边界保住；参考“不信任 URL/data、按 owner+ready+kind 校验、越权不区分”；报价 `QuoteSpecFingerprint` 剔除幂等键/费用/业务/追踪 ID 的思路；`Fingerprint` 清 TraceID；1MB+密钥/签名链接扫描；`clientKey`/`ItemKey`/批次键幂等；同批同序回放/异内容冲突；`CreationRun` 执行“TaskID 指针+单事务+唯一索引”的恰好一次；“新版本撤销旧提交、旧报价不可变”的补偿语义。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE；**该包不建**）

**总原则**：新仓没有 `creationplatform` 目录、没有 `Platform`/`GenerationRuntime`/`CreationRun`、没有 `/platform/v1` 与 `/api/creation-runs`、没有新写入的 `platform_submissions`/`creation_runs`/`creation_submissions`、没有 `cloud_agent_holding`（`PR13 docs/README.md §三`）。`docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` 的 §1–§8 仍可作为 TSK/GEN 的来源；其 §9（`canvas/creationrun` + URL 不变）与“保留 CreationRun”的落点已由 greenfield 改判，**不得恢复**。

| 业务能力 | 旧载体（文件） | 绿地落点 | 保留 / 必须改变 |
|---|---|---|---|
| 唯一消费者提交 | `gateway.go`、`generation_runtime_rules.go`、`adapters/task_ports.go` | `capability/task/intake.SubmitForPrincipal`；幂等仅 `task_idempotency`；`taskadapters` 只留 `TargetAuthorizer/ResultSink` 适配 | ✅ 幂等回放/异指纹冲突/并发回补/空 key 一次性；🛠️ 先 `TargetAuthorizer` 再 Preflight；不写 `PlatformSubmission`；`Control` 必填 |
| 任务类型/幂等键 | `operation.go`、`generation_runtime.go:56-70` | `task.TypeForCapability`（唯一来源）；`TaskIntent.IdempotencyKey`；`task_idempotency` 合并原 `max_charge/application/business_ref` 字段 | ✅ `canvas_<capability>`；🛠️ 删 `CapabilityFromTaskType` 逆映射与三套指纹 |
| 快照/读面 | `facts.go`、`service.go`、`store/facts.go`、`store/platform_reads.go` | `capability/task/view.Snapshot` + `task/store`；余额/账单汇总归 `billing` 读面 | ✅ 三轴、`mediaDelivering`、`ActionsFor`、`charged` nil、错误脱敏、结果只透稳定资源事实；🛠️ 新仓当前 actions 偏薄/无订单报错问题见 §8 |
| 报价与费用上限 | `rules.go`、`gateway.go:54-72`、`generation_runtime_rules.go:155-198` | `capability/task.QuoteTask`（只报价不提交不冻结）+ `billing.Quoter` + `logicalmodel` 路由/价格档 | ✅ `WithinCostLimit` 含边界、`Estimated` 仅 token、报价不落库；❓ TTL/QuoteHash 统一口径；删 `ecommerce/test/tasks` application 白名单 |
| 重试上限 | `generation_runtime.go:166-186`、`store/generation.go` | `capability/task/retry.ApplyRetryCap`，读 `task_idempotency`+订单，**fail-closed** | ✅ “有上限且 `amount<=max` 才允许”；🛠️ 缺记录/无上限/无账单/已退款全部拒绝；错误语义待定（`ErrRetryCapUnavailable` vs `billing_pending_review`） |
| 参考/操作推导 | `operation.go`、`references.go` | `capability/generation/operation`（GEN-01：`DeriveVideoOperation(refs, allowed)`）+ `reference`（GEN-02/03：`ParseTaskReferences/NormalizeReferenceRole/ReferenceGroupKey`）；归属/就绪校验在 `task/intake`+`assets`，绑定回填归 `canvas` | ✅ 角色优先级、`mask` 单槽、`first-frame/first_frame` 归一、URL/data 剥离、越权统一 `reference_unavailable`；🛠️ 加 `allowed` 白名单；统一 NodeID/ResourceID 语义 |
| 能力匹配/冻结 | `task_intent_validation.go`、`generation_runtime_rules.go:13-63`、`application_projection.go:24-48` | `capability/generation/submission`：规格校验、2.5% 漂移容差、能力 profile/选项约束、冻结快照；`logicalmodel` 路由、`billing` 报价 | ✅ 参数严格白名单、text 默认流式/`maxTokens` 映射、文本参考 `MaxImages` 由 profile 决定、规格一致校验；🛠️ 未知模型/缺 profile → `ErrCapabilityUnsupported/Unavailable`（禁 fail-open） |
| 模型目录 | `model_catalog.go` | `capability/logicalmodel` 的前台 `/api/models` 只读目录 + `channeladmin.Directory` | ✅ 分组可见性/能力过滤/Available；🛠️ 删 CP `ModelCatalog*` 与第二份能力归一；❓ 功能位是否保留 |
| 工作台 | `application/workbench.go`、`workbench_adapter.go`、`workbench_api.go` | `modules/workbench/{catalog,batch,views,governance,store,surface/http}`；`workbench_submissions` 唯一 `(user_id,batch_id,batch_index)` + `request_hash`；提交走 `task.SubmitForPrincipal` | ✅ 批次规则、key `workbench:<batchID>:<index>`、同批同序回放/冲突、参数/槽位/模型二选一；🛠️ 删 `ecommerce`/`RequireOwnedEcommerceProject`/`WorkbenchPort`；非法批次改为拒绝（需确认，§8） |
| CreationRun 会话/审批 | `application.go`、`application_api.go`、`application_contract.go`、`application_legacy_1..4.go`、`run_actions.go`、`store/creation_store.go` | **不建**。会话/审批/断线恢复归 Agent SDK 2.0（`RunLease`/`RunGrant`/`ApprovalLedger`、按步预算预留）；AI 评图归 `modules/critique` | ✅ 作为回归点：epoch/revision CAS、精确重放、新版本撤销旧提交、45s 语义→RunLease、审批范围摘要；🛠️ 不建 `creation_runs`/`creation_submissions`，不建 `cloud_agent_holding` |
| 画布文档/写核 | `application_legacy_3.go`、`canvas_diff.go`、`canvas_raw.go`、`canvas_decode.go`、`validation_api.go`、`result_metadata.go`、`application_projection.go:12-22`、`store/creation_store.go:219-295` | Canvas 2.0：`Write.Apply`（`Command=op`，user/program/agent 三面同级）、字段级 LWW、结构/引用 CAS、`outputs` 指针 CAS、未授权/已删统一 404、节点声明表 | ✅ 严格 JSON（`UseNumber`/禁尾随/id 唯一）、节点默认值来自声明、`outputs` 只可溯源本人真实成功任务/资源；🛠️ 整文档批准 diff/手工编辑白名单/`ApprovedCanvasJSON` 基线/`sync.Locker` 全退役 |
| 结果回写/评图 | `application_legacy_4.go`、`result_metadata.go` | Canvas 2.0 `outputs` 指针；`modules/critique`（评图报告指纹与归属，任务/计价走 task+generation+billing 门面） | ✅ “写入的 task/resource/asset 必须 owner 正确、真实成功、结果含该资源、ready”；🛠️ 不再 `reflect.DeepEqual` 猜 JSON 形状 |
| 错误/事件 | `errors.go`、`generation_errors.go`、`service.go:95-157` | 各域 `api.Err*` + `surface/http` + `foundation/errclass`；事件流见 §8 ❓ | ✅ 错误类别/可重试语义；🛠️ 删 17 个 `Code*`；`internal` retryable 只能一处定义 |
| 别名/门面/装配 | `contract_aliases.go`、`bootstrap/creation_*`、`host_0` 相关、`service/aliases_*` | 删除；`assembly` 按用例窄注入（`api.Deps`，≤4 func），无 `Host`/全局注册表/后置注入；各域 `module.New` | 🛠️ G1 导出面、G2 跨域只 import 对方 `api`、G3 `api/deps.go`、G4 无全局可变态、G5 子包纪律 |

**不迁 / 直接删清单**：`contract.go`、`errors.go`、`ports.go`、`gateway.go`、`service.go`（作为 CP 壳）、`application/contract_aliases.go`、`application/validation_api.go`、`application/canvas_*`（校验逻辑归 canvas）、`application/run_actions.go`、`application/application*.go`（CreationRun 整体）、`adapters/task_ports.go`、`store/creation_store.go`、`store/control.go`、`store/errors.go`；以及全部 `/platform/v1` 与 `/api/creation-runs` 路由、web `sdk/creation-platform`、`service/aliases_*`、bootstrap 中 CP 的 23+8 个装配符号。**不迁 ecommerce/shortplay 的任何门槛或字段**；`shortplay` 的 `DeriveImageOperation` 调用随域消失（函数本身早已在 `generation`）；不迁 `/api/ai/custom`、`/api/ai/system`、编辑器 AI 助手（decommission §10）。

**建议实施顺序（切片）**：
1. `generation`：GEN-01/GEN-02/GEN-03 + 能力匹配/冻结 + 2.5% 容差 + fail-closed 测试（`generation` L1 §7）。
2. `task`：`TypeForCapability` 唯一来源；`task_idempotency` 吞并 `PlatformSubmission` 价值字段；`ApplyRetryCap` fail-closed；`task/retry` 从 `task_idempotency` 读上限。
3. `task`：`SubmitForPrincipal`（授权前置、单事务、Control 必填）+ `QuoteTask` + `Snapshot`；`taskadapters` 只留 `TargetAuthorizer/ResultSink`。
4. `modules/workbench`：`batch`/`catalog`/`views`/`store` 接 task；ecommerce 全清零。
5. `Canvas 2.0`（写核）与 Agent SDK 2.0（会话/审批）承接 CreationRun 语义；`modules/critique` 接 AI 评图；删除 15 条 `/api/creation-runs` 路由与 `cloud_agent_holding` 方案。
6. 删 CP 41 文件、`/platform/v1` 10 条路由、OpenAPI/route baseline、web `sdk/creation-platform`；跑 arch guard（无 `creationplatform` import）与 E2E。

**最小验收/测试点**：① `SubmitForPrincipal` 未授权时 Quoter/路由调用计数为 0；同键同内容只建一个任务、异指纹 `ErrFingerprintMismatch`；`Control` 空则构造失败；② `ApplyRetryCap` 无记录/无上限/无账单/已退款/超限均拒绝，`amount==max` 通过；③ 首尾帧（`first-frame`/`first_frame`）→ `image_to_video`，普通参考/视频→`reference_to_video`，allowed 不含→报错，缺 profile→fail-closed；④ 2.5% 边界内外各一例；⑤ 快照三轴/动作门禁/`pending_review`/`refunded` 规则；⑥ workbench 批次 8..64、1..20、同批同序回放、改内容冲突、零 `ecommerce` 字符串；⑦ `GET /api/platform/v1/*` 与 `/api/creation-runs*` 均 404；⑧ 无 `creationplatform` 包 import 的 arch 断言；⑨ 评图/结果写入只能溯源本人真实成功任务；⑩ `go test -race` 下两实例并发同键提交只落一任务。

## 8. 开放问题 / 冲突 / legacy-main 对照

**❓ 需主控确认（绿地未锁定或旧行为与新仓现状不一致）**：
1. **事件流没有落点**：旧 `Events`（`service.go:95-157`）带 `Revision`、7d 保留、`ResyncRequired`、`MaxEventPageLimit=200`；新仓 `task/api.TaskSnapshot` 无 revision、`view` 无 Events（见 [L1/task.md](./task.md)、[service.go.md](../L2/creationplatform/service.go.md)）。是并入 `task` 事件表/SSE 替代，还是随 `/platform/v1` 一并删除？7d 保留的清理任务也无主。
2. **报价 TTL 与 QuoteHash**：平台 10m vs CreationRun 5m（`rules.go:12`；`application_legacy_2.go:114`），两套哈希算法（`rules.go:53-57` vs `application_legacy_1.go:274-293`）。PR13 只说 `QuoteTask`（TSK-05）与画布故事板 `QuoteHash`，未定 TTL/哈希由谁承载；编码前必须二选一或由调用方传入。
3. **`BillingAggregate`/余额读面**：旧口径以 `platform_submissions` 为事实表 JOIN `tasks`/`billing_orders`（`repository/creation_platform.go:46-74`），该表不再写；等价汇总应改 `task_idempotency`+`tasks.application/business_ref` 还是删除读面？PR13 未指定账单汇总新落点。
4. **免费任务与快照**：旧允许无 `BillingOrder`（`order=nil` → `BillingFree`），新仓 `view` 当前要求有订单（`ErrBillingUnavailable`，见 [facts.go.md](../L2/creationplatform/facts.go.md) §2 ❓）；`AuthorizedMaxMicrocredits` 在无订单时是否保留也需确认。
5. **新仓 `actionsFor` 变薄**：旧规则含 `recover_media`、`UpstreamSubmitted` 才禁 cancel、`pending_review`/供应商取消中/审核失败禁 retry、`refunded`+资源失败无动作（`facts.go:144-166`）；新仓若缺这些是简化还是遗漏，必须补回或明确改判（不得静默丢）。
6. **输入安全校验的等价性**：`validateCreationJSON`（1MB+密钥/data:/签名 URL）、`creationSafeConfig` 16 键白名单、`task_intent_validation`（受管模型/单产物/禁 mask/参考图节点一致）在绿地 `canvas` 输入守卫 / `task/intake` / `generation/submission` 是否已有等价覆盖？若没有，删 CP 会把安全性质一起删掉。
7. **workbench 语义差**：旧非法 batch 静默回退到请求幂等/自动键（`application/workbench.go:39-45`），新仓 `batch.Validate` 直接拒；旧无 batch 无 key 每次新建，新仓 `workbench:auto:<hash>` 可去重；请求键旧 `workbench:req:<key>` vs 新 auto hash。这些是 PR13 未逐条点名的外部可见变化，需确认是否接受（`L1/workbench.md` §8 已列）。
8. **文本任务类型**：`validateCreationTaskShape` 允许 `req.Type=="text"`，但 `TaskType(CapabilityText)` 产出 `canvas_text`（`task_intent_validation.go:26-29`；`operation.go:9-16`）；绿地 `TypeForCapability` 必须只认一套映射，避免 `text`/`canvas_text` 漂移。
9. **重试上限错误语义**：decommission §8.6 建议 fail-closed 返回 `billing_pending_review` 语义；greenfield 04 §2.1 只要求“fail closed 返回错误”，新仓用 `ErrRetryCapUnavailable`/`ErrChargeLimitExceeded`。surface 的 reason/HTTP 需统一（不要恢复 CP `ErrorCode`）。
10. **`validateProposalResources` 只看 `op.Metadata["storageKey"]`**，不看 `op.Patch.metadata`（`run_actions.go:104-122`）；旧流程可能漏检经 `update_node` patch 传入的资源。CreationRun 虽退役，此点只作旧行为边界记录，**不得**据此认为“审批校验完备”。
11. **`PlatformSubmission` 存量**：decommission §5.1 说“不迁不删，保留审计”；greenfield TSK-02 要求“废除双表双真相/只认 `task_idempotency`”。新仓不应再写 `PlatformSubmission`；若迁移旧库，存量行只读归档、不参与回放（需迁移单确认）。
12. **`internal` 可重试矛盾**：`errors.go` 默认 `true`，`facts.go:199-203` 强制 `false`；绿地只保留一处语义（建议业务错误不可重试、基础设施错误可重试）。

**圣经 vs 旧 decommission 原稿的冲突（以 greenfield 为准）**：
- 原稿 §9：新建 `canvas/creationrun`、`/api/creation-runs` **只换归属不改 URL**、`store/creation_store.go` 迁 `repository/creationstore` → **已被 `PR13 docs/README.md:54-55` 改判**：新仓不建 `/api/creation-runs`、不建 `CreationRun`、不建 `creationrun` 子包，直接由 Canvas 2.0 + Agent SDK 2.0 + `modules/critique` 取代。原稿 §5 S7/S8 顺序中“保留 creation-runs、仅删 platform/v1”作废；两条 HTTP 面都不建。
- 原稿 §5.1/§7.5“报价语义随 S8 消失、仅故事板用 TSK-05” → greenfield 仍保留 `QuoteTask`（TSK-05），报价归 `billing.Quoter`；不要因为“对外路由删了”连带删除 `QuoteTask`。
- 原稿 §4“没有一组迁 billing / assets” → 不是冲突：CP 没有需搬家的新逻辑；greenfield 只是把消费点归位到 `billing.Quoter` / `assets.api`（`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1/§1.2/§2.1）。
- 原稿 §9.6 `canvas/creationrun` 的 Control 必填与守卫 → 随 CreationRun 退役**不适用**；但“Control 必须由构造期 fail-closed”作为原则仍适用任何新的提交入口（如 `SubmitForPrincipal` 的 control 绑定）。
- 原稿 §10.1 “ecommerce 退役→不扩多步工作流单”仍有效；`ecommerce`/`shortplay` 不建、`cloud_agent_holding` 弃用（`docs/README.md:54-56`）为最高口径。

**legacy-main 对照（`F:\bashart\legacy-main`，`legacy/main@e86c28e64`，比 pr10 早 909 提交）**：
- `legacy-main/backend/internal/creationplatform/` 只有 **4 个非测试文件**：`contract.go`(295)、`errors.go`(84)、`operation.go`(83)、`ports.go`(20)；**没有** `application/`、`store/`、`adapters/`，也没有 `GenerationRuntime`/`CreationRun` 包。不要把它当作“pr10 有而 legacy-main 缺”的缺口。
- 老主线把等价逻辑放在 `internal/app/creation*.go`：`creation_platform.go`（Platform 实现）、`creation_platform_adapter.go`（`submitResolved`/`adapterSubmissionRecord`）、`creation_platform_billing.go`、`creation_platform_events.go`、`creation_platform_snapshot.go`，以及 `internal/repository/creation_platform*.go`；CreationRun 在 `internal/app/creation.go`、`repository/creation.go`、`handler/creation.go`（`/api/creation-runs` 路由在 `handler/creation.go:73-87`）。**结构不同、语义同源**。
- 同样的 **fail-open** 存在于 legacy-main：`internal/app/creation_platform_billing.go:190-200` 的 `applyPlatformRetryCap`（`gorm.ErrRecordNotFound`/`!MaxChargeSet`/`order==nil` 都 `return nil`）；说明这是旧实现缺陷而非 pr10 独有，绿地改判必须同步覆盖。
- `/api/platform/v1` 在 legacy-main 同样存在（`handler/creation_platform.go`）；`/api/creation-runs` 也存在。因此“旧产品面有 CreationRun”不是 pr10 新增，但**新仓两条都不建**。
- 证据缺口：legacy-main 没有 pr10 的 `creationplatform/adapters/task_ports.go`，无法用它核对 `SubmitResolved` 环的旧形态；涉及 `SubmitResolved`/`ApplyRetryCap` 回调边时只引 pr10 坐标，不互证。
