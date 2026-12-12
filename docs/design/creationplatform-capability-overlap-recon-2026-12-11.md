# creationplatform 与 generation / task / canvas 能力重合专项探查（2026-12-11）

> 性质：只读探查报告。除本报告外未修改任何文件；未 `git add` 工作区其他 session 的改动。
> 裁决依据：当前代码、架构守卫 baseline；外部产品/历史文档不作裁决依据。
> 标注约定：**【代码事实】** 可由 `file:line` 直接复核；**【推断】** 为基于事实的判断，需负责人裁定。

## 0. 结论先行

| # | 结论 | 等级 | 建议落点 |
| --- | --- | --- | --- |
| C1 | **不存在第二套生成执行引擎或第二套协议直连**。creationplatform 只做合同适配、准入/报价/幂等与读模型；任务准备、提交与执行分别委托 `task/application` 与 `generation.Engine.Execute`。 | 事实 | 保持现状 |
| C2 | **视频操作推导存在两份真相且口径已分叉**：`creationplatform.DeriveVideoOperation` 与 `generation.SelectVideoOperation`，同一文件 `runops/video.go` 两条分支分别调用。 | P0 真重合 | 收进 `generation`（扩展 `SelectVideoOperation` 接受参考角色），creationplatform 改薄门面或删除 |
| C3 | **提交幂等/回放存在第二套实现**：creationplatform 用 `PlatformSubmission` + `IdempotencyReplay`，CP 提交路径绕过 `task.ControlService.Submit`；task 控制面另有 owner/consumer/target 作用域的幂等。两者作用域不同但"同键异内容冲突、同键同内容回放"不变量各写一份。 | P1 真重合 | 幂等策略收进 `task`，CP 保留业务键命名空间与提交记录作为门面/归属数据 |
| C4 | **参数字段白名单有第三份手写表**：legacy `creationSafeConfig` 与 `task_intent_validation.go` / `submission_scope.go` 的规格键列表，与 `generation.CapabilityOptions()`（canvas 合同已由测试双向锁定）不一致且缺项。 | P2 局部重合 | 改为从 generation 目录派生，禁止手写第二张表 |
| C5 | **状态机/租约/路由/计费触发没有第二套实现**。CP 的 `ExecutionState`/`ActionsFor` 是只读投影，最终动作仍委托 task；`run_actions.go` 的 45s lease 属于 CreationRun 会话，不是任务 worker lease。 | 事实/看起来重合但语义不同 | 保持现状，补文档标注 advisory 语义 |
| C6 | **依赖方向存在结构性倒挂**：capability 包 `task` import business_domain 包 `creationplatform`，已在 `capability_dependency_baseline.json` 登记为 O3 债务。它不是"规则重复"，但会持续把根包合同拖进能力层。 | P1 架构债 | 迁移 `task/idempotency.go` 的错误码引用到 neutral 错误类型后删 baseline 条目 |

## 1. Q1：creationplatform 自己拥有哪些生成规则

### 1.1 合同层（根包 `creationplatform/`）

| 规则 | 证据 | 性质 |
| --- | --- | --- |
| 能力枚举 `text/image/video/audio` + `Valid()` | `backend/internal/creationplatform/contract.go:19-35` | 合同类型；与 `generation.NormalizeCapability` 集合重复 |
| `GenerationRequest` 字段与结构校验：合同版本、模型二选一、提示词非空、幂等键 1-160、application 必填、费用上限非负、参考素材 kind | `contract.go:69-83`、`contract.go:87-128` | 平台入口校验，非模型能力校验 |
| `Fingerprint()`：去掉 TraceID/幂等键后对整包稳定 JSON 取 SHA256 | `contract.go:130-140` | 业务提交指纹 |
| `TaskType(capability) = "canvas_" + capability`、`ReferenceGroupKey` | `operation.go:9-30` | 任务类型命名约定 |
| 图片操作推导 `DeriveImageOperation` → `generation/imageop.DeriveImageOperation` | `operation.go:32-35` | **薄封装，合理** |
| 视频操作推导 `DeriveVideoOperation`：按参考种类/角色返回 `reference_to_video`/`image_to_video`/`audio_to_video`/`text_to_video` | `operation.go:37-64` | **自持规则，见 C2** |
| `DeriveOperation`：显式操作优先，否则按能力分派（text / image / video / audio） | `operation.go:66-90` | 模式分派入口 |
| 报价：`QuoteTTL=10m`、`registeredApplications`、`RequireCaller`、`NormalizeApplication`、`IdempotencyReplay`、`QuoteSpecFingerprint`、`QuoteHash`、`BuildQuote`、`WithinCostLimit` | `rules.go:10-88` | 业务合同级报价/幂等规则 |
| 执行/资源/费用三态、Action 枚举、`TaskSnapshot.Allows`、事件与读模型类型 | `contract.go:150-333` | 对外读模型，不是执行状态机 |
| 状态投影：`TaskState`/`BillingOrderState` → `ExecutionFor`/`ResourcesFor`/`BillingSummaryFor`/`ActionsFor`/`SnapshotFor`/`taskError`/`TaskEventFor` | `facts.go:5-244` | 只读投影；依赖适配层已脱敏/已判定的事实 |
| `Platform`、`SubmissionStore`、`TaskStore`、`EventStore`、`TaskControl`、`AccountStore` 端口 | `ports.go:11-71` | 组合根注入，根包无 repository/protocol import |
| 参考素材归属/就绪/类型校验与物化，首尾帧元数据落点 | `references.go:20-97`；已有任务输入的水合/脱敏 `references.go:99-148` | 资源准入规则，消费 `assets`/`canvas/contract` |
| `Service.Submit/Quote/Models`、`ExistingSubmission`、`Events` 游标/水位、`Cancel/Retry/RecoverMedia` 动作门禁 | `gateway.go:12-102`、`service.go:17-145`、`service.go:159-216` | 合同编排与读面 |

### 1.2 应用层（`creationplatform/application/`）

| 规则 | 证据 | 性质 |
| --- | --- | --- |
| 平台请求 → 任务输入适配：能力参数白名单经 `generation.IsCapabilityOptionFor` + `CanonicalModelOptionName` 判定；text 默认 `stream:true`；`maxTokens→maxOutputTokens`、`systemPrompt`；metadata `source=creation_platform`；视频写 `videoEditOperation` | `generation_runtime_rules.go:13-63` | **对 generation 目录的薄封装**，默认流式是请求偏好，非最终能力判定 |
| 指纹 `submissionFingerprint` → `task.NormalizeInput` + `task.Fingerprint` | `generation_runtime.go:56-70` | **薄封装，合理** |
| 准备/提交/秘密保护/幂等回放与并发赢家回放 | `generation_runtime.go:72-116`、`generation_runtime_rules.go:76-121`、`generation_runtime_rules.go:240-248` | CP 自有提交编排 |
| 报价授权：`MaxMicrocredits` 上限、quoteHash 校验、同口径 `quoteFor` | `generation_runtime_rules.go:132-198` | 业务费用授权，非计费状态迁移 |
| 重试费用上限沿用提交时授权 | `generation_runtime.go:166-186` | 业务侧约束，task 侧另有退款核对 |
| 合同意图校验：仅受管模型、拒绝 workflow/replay、safe config 白名单、类型-模式-提示词一致、单产物、拒 mask | `task_intent_validation.go:8-43` | **legacy 创作会话路径**（`application_legacy_1.go:235-273` 生产在跑） |
| 规格一致：model 解析前后 `size/videoSeconds/vquality/quality/count` 比对 | `task_intent_validation.go:65-71` | 手写规格键表，见 C4 |
| 获批方案绑定：提示词/模型/规格/参考素材逐项比对 | `submission_scope.go:5-75` | 业务审批语义，task/canvas 无对应规则 |
| 创建会话权限域：`CreationRun` 状态白名单、revision CAS、45s lease + epoch claim、提案版本/hash | `run_actions.go:13-47`、`run_actions.go:66-103` | 会话级编排，**不是 task worker lease** |
| 错误码收敛：`kernel.ModelError/AppError` → 稳定合同码 | `generation_errors.go:10-81` | 门面映射，无第二套错误真相 |

## 2. Q2：逐项对照 `backend/internal/generation`

| 规则 | creationplatform | generation | 判定 |
| --- | --- | --- | --- |
| 能力集合 | `Capability.Valid()` `contract.go:29-35` | `NormalizeCapability` `generation/capability_match.go:14-22`；目录 `capability_catalog.go:70-90` | **重复定义集合**，低风险但应单向派生（P2） |
| 参数名规范化/适用性 | `generation_runtime_rules.go:30-33` 调 `IsCapabilityOptionFor`/`CanonicalModelOptionName` | `capability_rules.go:294-313`，目录派生 `capability_catalog.go:70-90` | **薄封装，合理**；无第二份字段表 |
| legacy config 白名单 | `application_legacy_1.go:225-233` 手写 16 键 | `CapabilityOptions()` `capability_catalog.go:70-90,94` | **真重合且已漂移**：legacy 表缺 `imageResolution/imageParameters/audio*`，多 `videoArkPrivateAssetUpload/count` 等非能力键（P2） |
| 默认值 | text `stream:true` `generation_runtime_rules.go:20-27` | 文本能力默认 `streaming=true` `capability_defaults.go:156-159`；最终 `Requested×Supported` 决策 `text_streaming.go:12-20` | **职责不同**：CP 是请求偏好，generation 是能力声明+最终判定；非重复 |
| 模式分派 | `DeriveOperation` `operation.go:66-90` | `Engine.RunMode` 按 mode/协议/Host `engine.go:112-134` | **职责不同**：前者是请求操作名，后者是执行器选择 |
| 图片操作名 | `operation.go:32-35` 委托 | `imageop/operation.go:9` | **薄封装，合理** |
| 视频操作名 | `operation.go:40-64`，无模型能力输入，首尾帧 → `image_to_video` | `media_operation.go:20-44`，按 `operations/defaultOperation` 与参考数量选；普通图片优先 `reference_to_video` | **真重合且口径分叉**（C2/P0）。生产两侧并用：`runops/video.go:24-29` 与 `runops/video.go:50-64`；另有 `workbench/tasks.go:244`、`shortplay/service_image.go:229,256` 用 CP 版 |
| 任务输入规范/指纹 | `generation_runtime.go:64-69` 调 `task.NormalizeInput`/`task.Fingerprint` | generation 不持有任务指纹 | **薄封装，合理** |
| 参考素材水合 | `references.go:30-148` 校验归属/就绪，写 `referenceImages/Videos/Audios` 与帧元数据 | `engine.go:98-108,221-230` 执行期经 Host 水合、`generation/task_capability.go:344-402` 校验模型引用上限 | **分层不同**：CP 校验资源身份/归属，generation 校验模型能力上限；不重合 |
| 错误映射 | `generation_errors.go:17-24` | `generation/errors.go`、`kernel.ModelError` | 门面映射，非第二规则 |

## 3. Q3：逐项对照 `backend/internal/task`

| 控制面职责 | task 权威实现 | creationplatform 是否有第二套 | 判定 |
| --- | --- | --- | --- |
| 状态机/终态 | `task/creation.go:72-97`、`task/lifecycle_rules.go:23-39`、`task/runtime/billing.go:99-145` | 只有读投影 `facts.go:74-112,144-186`，`TaskFacts` 直接复用 `task.UpstreamSubmitted` 等判定（`store/facts.go:32-41`） | **不重合**；CP 的 `ActionsFor` 是给 SDK 的 advisory，最终仍走控制面（`service.go:174-195`、`ports.go:58-65`） |
| 租约 | `task/controlplane.go:283-353`（worker grant + epoch + lease fence） | `run_actions.go:38-47` 的 45s lease/epoch 属 CreationRun 会话 | **看起来重合但语义不同**；实体不同，保留 |
| 幂等/回放 | `task/controlplane.go:116-173,418-486`（owner+consumer+target hash、指纹、并发赢家）与 `task/application/idempotency.go:23-45` | `contract.go:130-140`、`rules.go:36-42`、`service.go:33-51`、`generation_runtime_rules.go:76-110,240-248` 另做 PlatformSubmission 幂等 | **同一不变量的第二来源**（C3）。CP 提交路径 `generation_runtime_rules.go:98-100` 直接 prepare+commit，绕过 `ControlService.Submit`，两条回放逻辑都在线 |
| 路由 | `task/application/creation_route.go:15-42`、`creation_route_rules.go`（逻辑模型/系统渠道/工作流） | `generation_runtime_rules.go:13-62` 只生成 `mode/config/metadata`；`workbench.go:78-82` 写 RouteKind | **不重合**，CP 不解析渠道/协议 |
| 计费触发 | `task/runtime/billing.go:37-145`（running/settle/refund/review）；重试释放由 `task/lifecycle_rules.go:41-67` 裁定 | CP 只做报价/上限（`rules.go:69-83`、`generation_runtime_rules.go:155-183`、`generation_runtime.go:166-186`） | **不重合**；CP 不写计费状态 |
| 动作执行 | `task/controlplane.go:223-269` + `task/application/idempotency.go:50-73` | `service.go:197-216` → `platformControl` → `Host.CancelTask/RetryTask/RecoverTaskMedia`（`step15_creation_reads.go:98-119`） | **薄委托，合理**；CP 先按 advisory gate 拒绝，控制面仍做最终校验 |
| 事件游标 | `task` 控制面 `Subscribe` 未实现（`controlplane.go:271-281`） | CP 自建 PlatformTaskEvent 读面（`service.go:95-145`、`facts.go:220-244`） | **职责不同**：业务读模型/清理水位，不是任务事件总线 |

**依赖方向观察**：`task/idempotency.go:9` import `creationplatform`，基线 `backend/internal/architecture/capability_dependency_baseline.json:202-204` 将其登记为 O3 债务；而 `creationplatform/application/generation_contract.go:6`、`generation_runtime.go:10` import task 属 business_domain→capability 正常方向。两个根包之间无环（CP 根包不 import task），但债务方向与"一条规则一个来源"目标相反。

## 3.1 关于 `task_intent_validation.go` / `submission_scope.go`

- `task_intent_validation.go` 校验"这个 CP 智能创作请求能否变成 task"：受管模型限制、拒绝 workflow/文本回放、模式/类型一致、拒 mask（`task_intent_validation.go:8-43`）。task 侧 `task.ValidateType` 是更宽的任务类型边界（`task/input.go:29-43`），`task.Creator.Preflight` 是通用能力/路由/额度准入（`task/creation.go:72-174`）。两者**层级不同**，CP 校验通过后才进入 task.Preflight；不属于"同一规则两份"。
- `submission_scope.go` 校验"任务是否仍在已批准画布方案内"（`submission_scope.go:5-75`、`application_legacy_2.go:11-44`）。task/canvas 没有等价规则，属**创作域专属不变式**，保持现状。
- 但二者共用的规格键清单手写重复（见 C4），应改为从目录派生。

## 4. Q4：与 canvas 能力合同是否各持一份字段声明

| 项 | canvas 合同 | creationplatform | 判定 |
| --- | --- | --- | --- |
| 生成选项字段集 | `canvas/contract/generation.go:43-57` 的 `Options` 明确"恰好等于 `generation.CapabilityOptions()` 中 `ContractField:true`"；`catalog_test.go:20-55` 双向锁定 | 主路径不声明字段，调 `generation.IsCapabilityOptionFor`/`CanonicalModelOptionName`（`generation_runtime_rules.go:30-33`） | **不是两份声明**；CP 主路径消费同一目录 |
| 模型选择二选一 | `ModelSelection.Validate` `canvas/contract/generation.go:109-123` | `GenerationRequest.Validate` `contract.go:96-103` | **同形不同合同**：一个管画布节点持久化合同，一个管平台提交合同；判定不同（canvas 有 `kind` 判别，CP 靠字段组合）。保留但需知道两者并存 |
| 选项编辑键 | `canvas/capability/generation_sync.go:88-99,107-131` 从 `contract.Options` 反射派生 | `application_legacy_1.go:225-233`、`task_intent_validation.go:65-71`、`submission_scope.go:25-41` 手写键表 | **局部第二真相**（C4）；legacy 表多 `count`（画布拆单数，目录明确 `ContractField:false`，`capability_catalog.go:78`），语义故意不同但缺 `imageResolution/imageParameters/audio*` |
| 能力注册/画布校验 | `capabilityregistry.BuiltinRegistry().Resolve` `application_legacy_3.go:46,287`；`canvas.ValidateSyncedPayload` `application_legacy_3.go:187`；`references.Version` `application_projection.go:13` | 直接复用 canvas 能力包 | **合理复用**，未见第二套能力清单 |
| 参考角色投影 | `canvas/contract.ReferenceBinding` `generation.go:83-92` | `references.go:150-250` 做 role 归一与帧元数据 | CP 消费 canvas 合同类型，属适配；保持 |

## 5. Q5：真实调用链（代码事实）

**主链（平台合同提交）**：

1. HTTP → `creationplatform.Service.Submit` `gateway.go:22-52`：校验 caller/`GenerationRequest.Validate`/application，查 `ExistingSubmission` 幂等回放。
2. `GenerationGateway.PrepareSubmission` 由 `step15GenerationSlot` 注入（`step15_creation_runtime.go:25,37-44`）→ `GenerationRuntime.PrepareSubmission` `generation_runtime_rules.go:132-144`。
3. `platformTaskRequest` `generation_runtime_rules.go:13-63` 把 CP 请求翻成 `TaskRequest` + `input{mode,prompt,config,metadata,textOptions,capabilityOptions}`，参数合法性问 generation 目录。
4. `preparePlatformTask`/`prepareResolvedTask` `generation_runtime_rules.go:200-225` → `TaskPreparer.PrepareCreationTask`，组合根实现 `step16_task_host_creation.go:29-43` → `taskapp.Runtime.PrepareTask` `task/application/creation.go:27-38` → `task.Creator.Preflight` `task/creation.go:72-97`；提交走 `GenerationRuntime.SubmitResolved` `generation_runtime_rules.go:76-110` → `CommitCreationPlatformTask` `step16_task_host_creation.go:64-77` → `taskapp.Runtime.CommitTask` `task/application/idempotency.go:50-73`（prepare 模式不落库，commit 才 `createWithinQuota`）。
5. worker 执行：`ExecutionEffects.ProcessGeneration` → **`generation.Engine.Execute`**（`step16_task_worker.go:83-94`）；引擎按 `RunMode` 选声明式协议适配器或 Host legacy 协议（`engine.go:112-134`），`ValidatePreFlight` 校验凭证/协议/引用传输（`engine.go:136-158`）。
6. 读面：CP 经 `platformTasks`/`platformEventStore`/`platformAccounts` 读 repository 投影（`step15_creation_reads.go:41-148`），不经 protocol。

**旁路**：legacy 创作会话 `Application.prepareCreationTask` `application_legacy_1.go:235-273` 与工作台 `workbench.go:14-48` 都汇入同一 `TaskPreparer`/`CommitCreationPlatformTask`，最终同样进 worker。

**结论**：CP **没有**直连协议；生成请求最终经过 `generation.Engine.Execute()`。任务提交准备/落库经过 `task/application`，但 CP 自己的业务提交幂等没有走 `task.ControlService.Submit`，动作才经 `TaskControl` 端口委托（`service.go:197-216`、`step15_creation_reads.go:98-119`）。

## 6. 结论与建议（按优先级）

| 优先级 | 事项 | 建议落点 | 类型 |
| --- | --- | --- | --- |
| P0 | 统一视频操作推导：把参考角色/首尾帧信息作为输入扩进 `generation.SelectVideoOperation`（`generation/media_operation.go:20-44`），删除 `creationplatform.DeriveVideoOperation`/`DeriveOperation` 的规则主体；`workbench/tasks.go:244`、`shortplay/service_image.go:229,256`、`canvas/agentadapter/runops/video.go:50-62` 同步改调 generation 门面 | `backend/internal/generation` | 真重合收敛 |
| P1 | 幂等回放策略收敛：CP 保留 `PlatformSubmission`（业务归属/费用上限）与业务键命名空间，但"同键同指纹回放、异指纹冲突、并发赢家"判定委托 `task` 的统一实现；`task/idempotency.go:9` 的错误码依赖改中性类型后清 baseline | `backend/internal/task`（策略）+ `creationplatform`（业务数据/门面） | 真重合收敛 + 依赖倒挂 |
| P2 | 删除手写参数键表：`creationSafeConfig`、`validateResolvedCreationSpec`、`validateApprovedCreationSpec` 的键列表改为由 `generation.CapabilityOptions()`（`capability_catalog.go:70-90,94`）派生；`count` 显式标为域字段，不混进模型能力 | `backend/internal/generation` 提供派生谓词，`creationplatform` 调用 | 局部重合收敛 |
| P2 | CP `Capability.Valid()`（`contract.go:29-35`）改为委托 `generation.NormalizeCapability`（`capability_match.go:15-22`），消除能力集合第三份 | `generation` 为源 | 小收敛 |
| 保持 | CP 请求适配、报价/费用授权、状态读投影、参考资源归属、审批范围校验、CreationRun 会话 lease | 现包 | 域层编排 / 语义不同 |
| 保持 | `DeriveImageOperation`、`submissionFingerprint`、动作端口委派、模型目录投影（`step16_creation_catalog.go:18-77`） | 现包 | 合理薄封装 |

**【推断】** 上述 P0/P1 若不做，后续任何"加一种参考角色或新幂等作用域"的改动都需要同时改 CP 与 generation/task 两侧，且现有测试只锁住 canvas↔generation 的字段镜像（`catalog_test.go:20-55`），不会发现 CP 侧漂移。建议收敛时同步补"CP 参数键 ⊆ generation 目录"与"视频操作推导唯一来源"的专项负例。
