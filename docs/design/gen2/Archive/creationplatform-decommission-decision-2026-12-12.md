# creationplatform 拆除裁决与能力包补口清单（2026-12-12）

> 性质：**裁决 + 施工单**。本轮只写本文件并给旧文件加 SUPERSEDED 标注，未改任何生产代码、未改 `architecture-current-state`、未跑测试。
> 基线：HEAD `8ca8970c1`，工作区约 142 项未提交改动；file:line 均按当前工作区，不复用 12-11 文档坐标。
> **取代**：`creationplatform-external-facade-decision-2026-12-12.md`（保留薄层方案，已作废）。
> 裁决（用户）：creationplatform 整体拆除，不做外部暴露；现有消费方直接消费 `task` / `generation` / `billing`。
> **2026-12-13 状态**：本文件**无待拍板项**。§7（消费清单/判定/处置/顺序/债务）、§8（TSK-01 = B 及改判说明）、§9（CreationRun 落点 = `canvas/creationrun`）均已裁决；§10 为"不投入清单"（已知不收敛 + 理由在案），§11 为文档一致性。

## 0. 结论先行

| # | 结论 | 等级 |
| --- | --- | --- |
| R1 | 41 个外部消费文件中，**A=12（29%）可直接改用现有门面，B=7（17%）需扩展能力包，C=16（39%）本质是业务域自己的规则，D=6（15%）随路由/装配删除消失**。拆除的难点不在"能力包缺得多"，而在"CP 里装的 39% 其实是画布/工作台/戏剧的规则"。 | 事实+推断 |
| R2 | 最大且唯一的**硬门禁缺口是提交端口**：`ControlService.Submit` 只写 task+binding+idempotency（`task/controlplane.go:116-173`），不做路由/计费/配额；`Runtime.PrepareTask/CommitTask` 做了这些但要求调用方自编事务、自建 `SubmissionAuthority.AfterTaskCreate`。两者之间缺一个可直接消费的提交门面。 | 事实 |
| R3 | CP 的 `TaskRequest`/`Admission`/`PreparedTask` 与 `taskapp.TaskIntent`/`Admission`/`SubmissionAuthority`（`task/application/request.go:14-85`）**字段级重复**，所以多数消费点改类型即可，不需要新设计。 | 事实 |
| R4 | `PlatformSubmission` 的 model 与写入**已经在 `internal/model` 与 task 提交事务内**（`task/application/storage_admission.go:109-120`），拆除**不需要迁移或删除该表与存量数据**，只需让 CP 的读面消失。 | 事实 |
| R5 | 能力包真正要补的只有 4 个 task 缺口 + 2 个 generation 缺口（另 3 个可延后）；其余"要补"的其实是 canvas/workbench 自己的规则回流。 | 推断（建议） |
| R6 | `indentity` 只有 `OwnerUser`（`identity/types.go:8-12`），拆除后**不要**引入 app/tenant owner，也不要为无外部暴露再造凭证体系。 | 事实 |
| R7 | 两个收口裁决：**TSK-01 = B**（新增 `Runtime.SubmitForPrincipal`，`ControlService` 只留读/取消/重试/claim/grant）；**CreationRun 落点 = 新建 `canvas/creationrun` 子包** + `store/creation_store.go` 迁 `repository/creationstore`，单向依赖靠守卫固化并与迁移同批上线（§8、§9）。 | 事实（已裁决） |
| R8 | **不投入**：ecommerce 全部旁路随 ecommerce 退役消失、不立项（连带 `task` 的"多步工作流单"失去唯一驱动方，当前不扩）；`/api/ai/custom`、`/api/ai/system`、编辑器 AI 助手属已知不收敛的中转/草稿面（§10）。 | 事实（已裁决） |

## 1. 全量消费方清单（生产代码，按包聚合到 file:line）

扫描口径：`backend/**/*.go`（排除 `_test.go`、`testdata`）+ `web/src/**`；符号为首个出现行。

### 1.1 canvas 根与 canvas/application

| 文件 | 符号（首次行） | 判定 |
| --- | --- | --- |
| `canvas/platform_submission.go` | `cp.BusinessRef@21` | C |
| `canvas/application/document_raw.go` | `cpapp.DomainObjectsRaw@14`, `cpapp.DocumentRaw@15`, `cpapp.AddedNodeRaw@16`, `cp.ApplyStoryboardBindingMetadata@31` | C |
| `canvas/application/storyboard_contract.go` | `cpapp.Admission@29` | A |
| `canvas/application/storyboard_task.go` | `cpapp.Admission@64`, `cpapp.CreationConflict@102` | A |
| `canvas/application/storyboard.go` | `cpapp.CreationQuote@52`, `cpapp.CreationConflict@94`, `cpapp.CreationError@101`, `cpapp.Admission@117`, `cpapp.CreationQuoteFor@179` | C + B(task 报价缺口 TSK-05) |
| `canvas/application/task_admission.go` | `cpapp.TaskRequest@23`, `cp.TaskType@46`, `cp.Capability@46` | A + B(TSK-03 类型命名) |
| `canvas/application/task_submission.go` | `cpapp.TaskRequest@23`, `cpapp.Admission@23`, `cpapp.PreparedTask@23` | A |

### 1.2 canvas/agentadapter（runops / mediaflow / canvasruntime）

| 文件 | 符号 | 判定 |
| --- | --- | --- |
| `mediaflow/approval_edit.go` | `cpapp.CreationConflict@23` | C |
| `mediaflow/media_approval_settings.go` | `cpapp.CreationConflict@63` | C |
| `mediaflow/media_document_admission.go` | `cpapp.CreationConflict@50` | C |
| `mediaflow/media_preparation.go` | `cpapp.CreationHash@331` | C |
| `mediaflow/media_reference_rules.go` | `cp.DeriveOperation@52`, `cp.Capability@52`, `cp.ReferencesFromTaskInput@52` | B(GEN-01/02) |
| `mediaflow/media_writeback.go` | `cpapp.CreationConflict@26` | C |
| `runops/approval_control.go` | `cpapp.CreationConflict@63` | C |
| `runops/approval_decision.go` | `cpapp.CreationConflict@38` | C |
| `runops/approval_op_decision.go` | `cpapp.CreationConflict@26` | C |
| `runops/director_prepare.go` | `cpapp.CreationHash@44` | C |
| `runops/storyboard_execution_host.go` | `cpapp.Admission@29` | A |
| `runops/video.go` | `cp.ReferenceResource@51`, `cp.DeriveOperation@61`, `cp.Capability@61` | B(GEN-01/02) |
| `canvasruntime/*` | 仅 `generation`（`video_model_capability.go`），**无 CP** | — |

### 1.3 其他后端消费方

| 文件 | 符号 | 判定 |
| --- | --- | --- |
| `task/canvasbinding/*` | **0 命中**（既不 import CP 也不 import generation） | — |
| `task/idempotency.go` | `cp.NewError@28`, `cp.CodeInvalidRequest@28` | A |
| `workbench/tasks.go` | `cp.ReferenceGroupKey@220`, `cp.TaskType@236`, `cp.Capability@236`, `cp.ReferenceResource@240`, `cp.DeriveVideoOperation@244` | B(TSK-03/GEN-01/GEN-03) |
| `shortplay/service_image.go` | `cp.DeriveImageOperation@229` | A |
| `drama/platform_submission.go` | `cp.BusinessRef@10` | C |
| `drama/platform_task_adapter.go` | `cpapp.ResolvedSubmission@15`, `cpapp.TaskRequest@50` | A |
| `ecommerceagent` / `ecommercecatalog` / `ecommerceknowledge` / `ecommerceworkspace` | **0 命中** | — |
| `handler/creation_platform.go` | `cp.Platform@17`, `GenerationRequest@29`, `NewError@31`, `CodeInvalidRequest@31`, `Capability@49`, `BusinessRef@91`, `EventQuery@109`, `Caller@134`, `TaskSnapshot@134`, `AsError@163` | D |
| `handler/platform_ports.go` | `cp.Platform@39` | D |
| `handler/creation.go` | 经 `service` 的 `CreationRequest`（`cmd/server/creation_http.go:33`），本身不 import CP | C |
| `handler/response.go` | `cp.AsError@45` | A |
| `handler/routes.go` | `cp.AsError@48` | A |
| `apierr/project.go` | `cp.AsError@86` | A |
| `service/aliases_creation_platform.go` | `cpapp.PlatformError@8` | D |
| `service/aliases_types.go` | `creationplatform.CreationCanvasOp@186`, `CreationDetail@187`, `CreationGuard@188`, `CreationQuote@189`, `CreationRequest@190`, `CreationRunOutput@191`, `CreationSubmissionOutput@192` | C |
| `cmd/server/bootstrap/creation_runtime.go` | 23 个装配符号（`cp.GenerationGateway@16` … `cpstore.NewResources@74`, `cp.EventRetention@90`） | D |
| `cmd/server/bootstrap/creation_store.go` | 8 个（`cp.Application@46` … `cp.ApplicationOptions@64`） | D |
| `cmd/server/bootstrap/drama_runtime.go` | `cp.GenerationRuntime@16` | A |
| `cmd/server/bootstrap/host_0.go` | `cpapp.Application@185`, `ModelCatalogPort@189`, `GenerationRuntime@244`, `cp.Platform@245` | D+A |
| `cmd/server/bootstrap/task_creation.go` | `creationadapter.TaskPorts@17`, `cpapp.TaskRequest@25`, `Admission@25`, `PreparedTask@25` | A |
| `cmd/server/bootstrap/task_core.go` | `creationadapter.SubmitResolved@85` | B(TSK-02) |
| `cmd/server/bootstrap/cloud_agent_run_control.go` | `cpapp.CreationConflict@32`, `CreationHash@68`, `cp.DeriveOperation@427`, `Capability@427`, `ReferencesFromTaskInput@427` | B + C |
| `cmd/server/bootstrap/cloud_agent_pi_model_step.go` | `cpapp.CreationConflict@470` | C |
| `cmd/server/bootstrap/step17_media_storyboard.go` | `cpapp.CreationConflict@59` | C |
| `repository/*` | **0 命中**（CP 的 `store/` 反向 import `repository`，不是被依赖） | — |

### 1.4 CP 自身子包（随拆除消失）

`creationplatform/application`（25 文件）、`store`（6 文件）、`adapters`（1 文件）共 41 文件 / 5184 行；`contract_aliases.go` 单文件 36 个根包别名，是别名放大源。

### 1.5 web

| 文件 | 符号 | 判定 |
| --- | --- | --- |
| `web/src/services/api/creation-runs.ts` | `creationRuns.create/list` 等 16 个方法（`creation-runs.ts:38-62`） | C（API 模块迁 canvas 命名空间，URL 不变） |
| `web/src/services/creative-agent-controller.ts` | `creationRuns, CreationGuard, CreationRun, CreationRunDetail, CreationStatus, CreationSubmission`（`:12`） | 消费方，随 C 迁移 |
| `web/src/services/approved-tool-execution.ts` | `creationRuns, CreationRun, CreationSubmission`（`:2`） | 同上 |
| `web/src/sdk/creation-platform/{index,client,transport}.ts` | 完整浏览器客户端，**web 内零生产导入**；仅 `sdk/agent/transport.ts:1` 复用其类型 | D（删除） |

### 1.6 统计

| 判定 | 条数 | 占比 | 含义 |
| --- | ---: | ---: | --- |
| A 直接换 task/generation 门面 | 12 | 29% | 改类型/改调用，零能力包改动 |
| B 需扩展能力包 | 7 | 17% | 见 §3 |
| C 业务域自留 | 16 | 39% | 回流 canvas / workbench / drama |
| D 随删除消失 | 6 | 15% | 路由、别名、装配 |

## 2. 逐消费点判定与替换符号

### 2.1 A 类（12 条，直接替换）

| 消费点 | 替换为 |
| --- | --- |
| `canvas/application/task_submission.go:23` | `taskapp.TaskIntent` + `taskapp.Admission` + `taskapp.SubmissionAuthority`，直接调 `Runtime.PrepareTask/CommitTask`（`task/application/creation.go:27`、`idempotency.go:50`） |
| `canvas/application/task_admission.go:23` | 同上；`cp.Capability` → `generation.NormalizeCapability`（`generation/capability_match.go:15-22`） |
| `canvas/application/storyboard_contract.go:29`、`storyboard_task.go:64`、`runops/storyboard_execution_host.go:29` | `taskapp.Admission` |
| `drama/platform_task_adapter.go:15,50` | `taskapp.ResolvedSubmission` + `taskapp.TaskIntent`（`task/application/request.go:80`） |
| `task/idempotency.go:28` | 删除 CP 错误码，改用 `fmt.Errorf("%w: …", Err…)` 或 `taskmod` 自有错误（同时清掉 O3 基线 `capability_dependency_baseline.json:202-203`） |
| `shortplay/service_image.go:229` | `generation.DeriveImageOperation`（`generation/operation.go:7`，同一 leaf `imageop/operation.go:9`） |
| `handler/response.go:45`、`routes.go:48`、`apierr/project.go:86` | 删除 `cp.AsError` 分支；任务/账务错误已由 `apierr.Project` 处理 |
| `bootstrap/drama_runtime.go:16` | `taskapp.Runtime` |
| `bootstrap/task_creation.go:17-25` | 删除 `creationadapter.TaskPorts`，改直连 `taskapp.Runtime` |

### 2.2 B 类（7 条，需扩展）— 详见 §3

`canvas/application/task_admission.go`（类型命名）、`storyboard.go`（报价）、`runops/video.go`、`mediaflow/media_reference_rules.go`、`workbench/tasks.go`、`bootstrap/task_core.go`（幂等范围）、`bootstrap/cloud_agent_run_control.go`（参考解析）。

### 2.3 C 类（16 条，回流业务域）

| 规则 | 落点 |
| --- | --- |
| `CreationConflict`/`CreationError` 哨兵与构造（12 处：mediaflow 4、runops 4、storyboard_task、3 处 bootstrap） | `canvas/application/errors.go`（新建）或 `canvas` 根既有错误文件 |
| `creationHash` 内容哈希（`application_legacy_1.go:80-84`；消费点 `media_preparation.go:331`、`director_prepare.go:44`、`cloud_agent_run_control.go:68`） | `canvas/application`（3 个消费方都在画布侧，不进能力包） |
| 画布文档/连线/新增节点校验（`DomainObjectsRaw/DocumentRaw/AddedNodeRaw`） | `canvas/application/document_raw.go` 本地实现 |
| 审批范围/结果回写/会话意图校验 | `canvas/application`（随 CreationRun） |
| `ApplyStoryboardBindingMetadata` | `canvas/application` |
| `BusinessRef`（`canvas/platform_submission.go:21`、`drama/platform_submission.go:10`） | 各自域内的字符串字段（Application/ProjectID），不需要共享类型 |
| CreationRun 全部（含 `service/aliases_types.go:186-192` 7 别名的转发对象） | `canvas`，见 §5 |
| workbench 平台请求适配（`workbench.go/adapter/api`） | `workbench` |

## 3. 能力包扩展清单（按包聚合 B 缺口）

### 3.1 task

| ID | 缺口 | 最小新增签名 | 等级 | 不扩展会怎样 |
| --- | --- | --- | --- | --- |
| **TSK-01** | **消费者提交门面**：`ControlService.Submit` 无路由/计费/配额（`controlplane.go:116-173` 只写 task+binding+idempotency）；`Runtime.PrepareTask/CommitTask` 有但要求调用方编排事务 | `func (r *Runtime) SubmitForPrincipal(ctx context.Context, p identity.Principal, target taskmod.TargetRef, consumer taskmod.ConsumerKind, intent TaskIntent, opts SubmitOptions) (taskmod.Handle, error)`，内部完成 authorize → prepare（路由+订单草稿+配额上限）→ 同事务 commit（预留+task+binding+record）→ Wake（裁决见 §8.5） | **必须扩展** | 每个业务域重复实现 CP 今天做的事（admission 元组、控制绑定、提交记录、密钥保护），等于把 CP 复制 3 份；踩 owner 归属/幂等/计费/数据完整性四项硬门禁 |
| **TSK-02** | **幂等范围归一**：CP 用 `PlatformSubmission(user,key)` 回放，task 用 `TaskIdempotency(owner,key,consumer,target)`；业务键规则（`SubmissionKey`）在 CP | 把业务键并入 `taskapp.TaskIntent.IdempotencyKey` + `SubmissionAuthority.Control`；`ResolvedSubmission` 保留但由 task 自持，不经 CP 适配器（`bootstrap/task_core.go:85`） | **必须扩展** | 同一画布操作重放生成两个任务；跨账号/跨重试无法去重 |
| **TSK-03** | **任务类型命名单一来源**：`TaskType="canvas_"+capability` 在 CP（`operation.go:10-17`），另有手写允许表（`task_intent_validation.go:26-29`） | `func taskmod.TypeForCapability(c generation.Capability) string`（或 `TaskTypeForNode`），CP 删除后由 task 与 canvas 共用 | **必须扩展**（虽可先由各域自持常量，但 drama/shortplay/workbench 已有手写表，拖延会产生第三份） | 三处手写前缀/类型表漂移 |
| **TSK-04** | **统一快照读面**：CP `SnapshotFor` 组合提交记录+任务事实+订单事实+资源+动作（`facts.go:115-186`） | `func (r *Runtime) Snapshot(principal identity.Principal, taskID string) (Snapshot, error)`，字段至少含 `Execution{Status,Stage}`、`Billing{Status,Amount,Charged,Refunded}`、`Resources[]`、`Actions[]` | **必须扩展** | canvas/taskcenter/drama 各自拼（`task/output.go:72-91` 与 CP 两套口径），读费不一致 |
| **TSK-05** | **只报价不提交**：CP `GenerationRuntime.QuoteFor`（`generation_runtime.go:142`）与 `CreationQuoteFor` 供画布故事板拆镜 | `func (r *Runtime) QuoteTask(intent TaskIntent) (Quote, error)`，`Quote{BillingMode, Quantity, AmountMicrocredits, Estimated}` | **必须扩展（随 S6）**——画布故事板有 `QuoteOnly`+`quoteHash` 校验（`canvas/application/storyboard.go:42-47,90-98`），报价是产品内在环节，不是仅对外 | 故事板拆镜的"先报价、确认后提交"无落点；只能临时用 `PrepareTask` 的订单草稿，产生"prepare 不提交却出草稿"的非常规用法 |

**不扩展清单（明确不该进 task）**：画布文档校验、审批范围、CreationRun 会话、结果回写、application 白名单/凭证、报价签名（`QuoteHash` 无外部入口后不再需要）。

### 3.2 generation

| ID | 缺口 | 最小新增签名 | 等级 | 不扩展会怎样 |
| --- | --- | --- | --- | --- |
| **GEN-01** | **参考角色感知的视频操作推导**：现 `SelectVideoOperation(operations, defaultOperation, images, videos, audios int)` 不接受角色（`media_operation.go:20-44`），与 CP `DeriveVideoOperation` 口径分叉（`operation.go:40-66`） | `type ReferenceInput struct{ Kind, Role, ID string }`；`func DeriveVideoOperation(refs []ReferenceInput, allowed []string) (string, error)`；`SelectVideoOperation` 保留为内部实现 | **必须扩展** | canvas `runops/video.go:44,61` 同文件两条分支继续分叉；workbench `tasks.go:244` 第三处；首帧/尾帧被判成 `reference_to_video` |
| **GEN-02** | **参考输入解析**：`ReferenceResource` + `ReferencesFromTaskInput`（`references.go:163-205`）被 canvas 与 workbench 共用 | `func ParseTaskReferences(input json.RawMessage) ([]ReferenceInput, error)` + `NormalizeReferenceRole(string) string` | **必须扩展** | canvas 与 workbench 各写一份 JSON→引用解析 |
| **GEN-03** | `ReferenceGroupKey`（`operation.go:19-30`）去重键 | `func ReferenceGroupKey(ReferenceInput) string` | **可延后** | workbench 暂自持 |

**不扩展清单**：能力枚举（`NormalizeCapability` 已存在，CP 的 `Capability.Valid` 删除即可）、报价、任务创建、幂等、记录、画布规则。

### 3.3 缺口暴露的硬门禁

| 硬门禁 | 现状缺口 |
| --- | --- |
| **提交端口** | `task` 有两条入口但都不完整：`ControlService.Submit` 无路由/计费/配额，`Runtime.PrepareTask/CommitTask` 有但要求调用方编排 → 无"可消费且门禁完整"的提交面（TSK-01） |
| **幂等范围** | 两套并存（`TaskIdempotency` vs `PlatformSubmission`），业务键规则在将被删除的包里（TSK-02） |
| **任务类型命名** | 命名规则与允许表都在 CP（TSK-03），删除即失去唯一来源 |
| **参考角色输入** | generation 的视频推导签名不接受角色，天然无法承接画布的首尾帧语义（GEN-01） |

## 4. CP 文件组处置表

| 组 | 文件 | 行数 | 处置 | 是否阻塞他人 |
| --- | --- | ---: | --- | --- |
| 合同根 | `contract.go`295, `errors.go`84, `rules.go`77, `ports.go`61, `gateway.go`96, `service.go`219, `facts.go`227 | 1059 | **删除**；`facts.go` 投影逻辑作为 TSK-04 实现参照 | 阻塞：`facts.go`→TSK-04，`contract.go` 错误码→apierr 映射需先脱钩 |
| 引用/操作 | `references.go`253, `operation.go`83 | 336 | 拆：约 130 行 → **generation**（GEN-02）；约 120 行 → **canvas**（故事板绑定）；`TaskType` → **task**（TSK-03）；`Derive*` → **generation**（GEN-01） | 阻塞：GEN-01/02、TSK-03 |
| store | `platform_reads.go`118, `facts.go`141, `errors.go`33, `control.go`37, `generation.go`26, `creation_store.go`262 | 617 | 前 5 个 **删除**（读面移植到 TSK-04）；`creation_store.go` → **canvas** | 阻塞：TSK-04 |
| adapters | `task_ports.go`121 | 121 | **删除**，被 TSK-01 取代 | 阻塞：TSK-01 |
| 生成合同应用层 | `generation_contract.go`51, `generation_errors.go`76, `generation_runtime.go`174, `generation_runtime_rules.go`233 | 534 | **删除**；报价/上限规则并入 TSK-01/TSK-05 与 billing | 阻塞：TSK-01/02/05 |
| 模型目录 | `model_catalog.go`89 | 89 | **删除**；目录投影并入 TSK-04 或由 canvas 直接读 logicalmodel | 不阻塞 |
| CreationRun | **9 文件**：`application.go`185, `application_api.go`127, `application_contract.go`102, `application_legacy_1..4`1037, `run_actions.go`133, `store/creation_store.go`262 | 1846 | 8 文件 1584 行 → **canvas**（落点见 §9）；`store/creation_store.go` 262 行 → **repository/creationstore**（与 `repository/taskstore` 同型，领域层只留 `RunTx` 端口） | **强阻塞**：web 两个生产消费方 |
| 画布文档 | `canvas_raw.go`52, `canvas_decode.go`44, `canvas_diff.go`165, `validation_api.go`60 | 321 | → **canvas** | 阻塞：`canvas/application/document_raw.go` 反向委托 |
| 审批/回写 | `submission_scope.go`73, `result_metadata.go`77, `task_intent_validation.go`70 | 220 | → **canvas** | 与 CreationRun 同批 |
| 工作台 | `workbench.go`117, `workbench_adapter.go`73, `workbench_api.go`18 | 208 | → **workbench** | 阻塞：`workbench/tasks.go` 的 B 类判定 |
| 别名 | `application/contract_aliases.go`38 | 38 | **删除**（随根包消失） | 不阻塞 |
| 合计 | 41 文件 | **5184** | — | — |

**没有一组迁 billing / assets**：报价事实已在 `billing`（`unified_quote.go`/`channel_quote.go`），素材归属已在 `assets`（`references.go` 只是编排调用）。CP 里没有需要搬到这两个包的新逻辑——这是拆除比预期简单的主要原因。

## 5. 顺序与不可逆点

| 步 | 动作 | 可逆性 | 依赖 |
| --- | --- | --- | --- |
| S1 | GEN-01/02 落地（generation 参考角色推导 + 解析） | 可逆 | 无 |
| S2 | TSK-03 类型命名 + TSK-02 幂等归一 | 可逆 | 无（可与 S1 并行） |
| S3 | TSK-01 消费者提交端口 | 可逆 | S2（幂等范围先定） |
| S4 | TSK-04 快照读面 | 可逆 | 无（可与 S3 并行） |
| S5 | C 类回流：画布文档校验 → 审批/回写 → workbench 适配 | 可逆 | S1（GEN-02 供参考解析） |
| S6 | canvas 提交链路切 TSK-01；drama/`task_creation`/`task_core` 切 task；`task/idempotency` O3 清除 | 可逆 | S3 |
| S7 | CreationRun 整体迁入新建 `canvas/creationrun`（8 文件/1584 行）+ `store/creation_store.go` 迁 `repository/creationstore` + `web/services/api/creation-runs.ts` 改命名空间（**URL 保持 `/api/creation-runs`**）；**同批加 `creationrunImportViolation` 守卫与 `TestCreationRunDependencyGuard` 负例**（§9.5，不得拆成后续 PR） | **半不可逆**：装配切换后回滚需同批回退 handler 装配与 `service` 别名；守卫一旦缺位就容易被反向依赖占住（§9.5） | S5 |
| S8 | 删除 `/api/platform/v1` 10 条路由 + OpenAPI `openapi.yaml:3693-3885` + `openapi-route-baseline.txt` 条目 + `web/src/sdk/creation-platform` | **不可逆（对外合同）** | 确认无仓外调用方 |
| S9 | 删除 CP 41 文件与 baseline 条目 | 可逆（git） | S1–S8 |

### 5.1 三个特别处置

1. **`PlatformSubmission` 表与存量数据**：**不迁、不删**。model 在 `internal/model`，写入在 task 提交事务内（`storage_admission.go:109-120`），存量行是审计证据。CP 的读面（`platform_reads.go`/`facts.go`）随 TSK-04 消失。
2. **`/api/creation-runs/*` 的 web 调用方**：`creative-agent-controller.ts:12`（→ `canvas-creative-interaction.tsx:12`）与 `approved-tool-execution.ts:2`（→ `art-critique-modal.tsx:29`）。迁移时**只换后端归属与前端的 API 模块名，不改 URL**，避免打断两个在用的产品面。
3. **报价语义消失后的替代**：外部"先报价再提交"随路由删除一并消失；前端节点预览一直在用 logicalmodel `/models/:id/quote`（`web/services/api/logical-models.ts:253-260`），不受影响；`MaxMicrocredits`→`ChargeLimitMicrocredits` 的单次上限与 `finance_billing.go:192-195` 的截断仍然生效，是提交侧唯一的价格保护。故事板拆单报价用 TSK-05（可延后，临时用 `PrepareTask` 的订单草稿）。

## 6. 债务重写

| 原 ID | 新定性 | 归属 |
| --- | --- | --- |
| CPDT-01 视频操作双真相 | **转为能力包缺口 GEN-01**（仍需立项） | generation |
| CPDT-02 幂等第二套 | **随拆除消失**（CP 侧幂等删除）+ **转为 TSK-02** | task |
| CPDT-03 legacy 键表漂移 | **随拆除消失**（`application_legacy_1.go:227` 随文件删除） | — |
| CPDT-04 能力集合第二份 | **随拆除消失**（`Capability.Valid` 删除，generation 成唯一来源） | — |
| CPF-01 授权上限双存储 | **转为能力包缺口**（单点存于 task 提交记录；重试读不到须 fail closed） | task + billing |
| CPF-02 画布文档寄存 CP | **转为业务域规则** | canvas |
| CPF-03 CreationRun 混居 | **转为业务域规则** | canvas（新建 `canvas/creationrun`，§9） |
| CPF-04 无凭证/白名单硬编码 | **随拆除消失**（不做外部暴露） | — |
| CPF-05 workbench O3 reason 失真 | **转为 TSK-03 + GEN-01/GEN-03**，baseline `:258-259` 同批删除 | workbench → task/generation |
| CPF-06 薄层棘轮 | **随拆除消失**（包不存在）；如担心 canvas 膨胀，另立 canvas 棘轮 | — |
| CPF-07 CP→canvas 兄弟域 import | **随拆除消失** | — |
| CPF-08 apierr→CP 未登记 | **随拆除消失**（分支删除） | apierr |
| CPF-09 `/api/tasks/:id` 缺 charged/refunded | **转为 TSK-04 的一部分** | task |
| — | **新增 TSK-01 提交端口**（硬·安全/归属/幂等） | task |
| — | **新增 TSK-03 类型命名** | task |
| — | **新增 TSK-04 快照读面** | task |
| — | **新增 GEN-02 参考输入解析**（软，重复实现） | generation |
| — | 新增 WEB-01 `/api/creation-runs` 前端模块迁移 | web |
| — | **新增 CRE-01 `canvas/creationrun` 单向依赖守卫**（G1 禁 `canvas/application`→`creationrun`、G2 禁 `creationrun`→`agentadapter`；白名单 `commands`/`contract`/`references`/`task/application`；与 S7 同批上线，负例 `TestCreationRunDependencyGuard`） | canvas + architecture |

## 7. 已定（冻结，不再讨论）

以下各项已由本文 §0–§6 取证并确认，作为施工基准；§8（TSK-01 = B）与 §9（CreationRun 落点 = `canvas/creationrun`）已于 2026-12-13 裁决，**本文件已无待拍板项**。

### 7.1 消费方全量清单（41 个外部文件）

见 §1.1–§1.5 的逐文件 file:line 表。要点复述：

- canvas 家族 17 个文件（`canvas/platform_submission.go:21`；`canvas/application` 6 个；`agentadapter` 10 个）。
- capability 侧 3 个：`task/idempotency.go:28`、`workbench/tasks.go:220-244`、`shortplay/service_image.go:229`。
- business_domain 兄弟域 2 个：`drama/platform_submission.go:10`、`drama/platform_task_adapter.go:15,50`。
- handler/service/apierr 7 个；`cmd/server` 8 个；CP 自身 11 个（随包消失）。
- **零命中**（已扫描确认）：`task/canvasbinding/*`、`ecommerceagent|catalog|knowledge|workspace`、`internal/repository/*`、`canvas/agentadapter/canvasruntime/*`（只用 generation）。

### 7.2 A/B/C/D 四类判定与占比

| 判定 | 条数 | 占比 | 处置 |
| --- | ---: | ---: | --- |
| A 直接换 task/generation 门面 | 12 | 29% | 改类型/改调用，零能力包改动（§2.1） |
| B 需扩展能力包 | 7 | 17% | 落 TSK-01/02/03/04/05 + GEN-01/02（§3） |
| C 业务域自留 | 16 | 39% | 回流 canvas 13、workbench 2、drama 1（§2.3） |
| D 随删除消失 | 6 | 15% | 路由、别名、装配（§1.3） |

### 7.3 CP 文件组处置表

见 §4（12 组、41 文件、5184 行）。已定结论：

- 删除：合同根 1059、store 读面 355、adapters 121、生成合同应用层 534、模型目录 89、别名 38。
- 迁 canvas：CreationRun 8 文件 1584（**落点已定：新建 `canvas/creationrun` 子包**，不并入 `canvas/application`，见 §9.2）、画布文档 321、审批/回写 220、引用/操作中的故事板部分约 120。
- 迁 workbench：208。
- 迁 task：`TaskType`/`ReferenceGroupKey`（`operation.go` 内）；`store/creation_store.go` → **`repository/creationstore`**（`repository` 实现领域端口、`canvas/creationrun` 只留 `RunTx`，见 §9.2）。
- 迁 generation：`Derive*` + 参考解析约 130 + 83。
- **没有一组迁 billing / assets**：报价事实与素材归属已在两个包内，CP 只是编排。

### 7.4 S1–S9 顺序与可逆性

见 §5。可逆性标注已定：S1–S6 可逆；**S7 半不可逆**（装配切换需同批回退 handler 装配与 `service` 别名，且必须与单向依赖守卫同批上线，见 §9.5）；**S8 不可逆**（对外合同：`/api/platform/v1` 10 条路由 + OpenAPI `openapi.yaml:3693-3885` + `openapi-route-baseline.txt` + `web/src/sdk/creation-platform`）；S9 代码删除可逆（git）。

### 7.5 三个特别处置（已定）

1. **`PlatformSubmission` 不迁不删**：model 在 `internal/model`，写入在 task 提交事务内（`task/application/storage_admission.go:109-120`），存量行保留为审计证据；只让 CP 读面消失。
2. **`/api/creation-runs/*` 只换归属不改 URL**：调用方 `creative-agent-controller.ts:12`（→ `canvas-creative-interaction.tsx:12`）、`approved-tool-execution.ts:2`（→ `art-critique-modal.tsx:29`）。
3. **报价语义**：对外"先报价再提交"随 S8 消失；前端预览继续走 logicalmodel `/models/:id/quote`（`web/services/api/logical-models.ts:253-260`）；提交侧只剩 `ChargeLimitMicrocredits` 与 `finance_billing.go:192-195` 的实扣截断。**补充已定事实**：产品内"先报价再提交"并未消失——画布故事板拆镜有 `QuoteOnly` + `quoteHash` 校验（`canvas/application/storyboard.go:42-47,90-98`），因此 TSK-05 从"可延后"上调为"随 S6 一起做"，否则故事板拆镜的报价环节无落点。

### 7.6 债务重定性

见 §6。已定分类：

- **随拆除消失**：CPDT-02（CP 侧）、CPDT-03、CPDT-04、CPF-04、CPF-06、CPF-07、CPF-08。
- **转能力包缺口**：CPDT-01→GEN-01、CPF-01→task（上限单点，重试读不到须 fail closed）、CPF-05→TSK-03+GEN-01、CPF-09→TSK-04、CPDT-02→TSK-02。
- **转业务域规则**：CPF-02、CPF-03→canvas。
- **新增**：TSK-01（**已定 B**：`Runtime.SubmitForPrincipal`；含同批修项"creationrun Control 必填"与"重试上限 fail closed"，见 §8.5–§8.6）、TSK-03（类型命名）、TSK-04（快照读面）、GEN-02（参考输入解析）、WEB-01（`/api/creation-runs` 前端模块迁移）、**CRE-01（`canvas/creationrun` 单向依赖守卫，S7 同批上线）**。
- **不投入（不进债务表，理由见 §10）**：ecommerce `/agent/generate` 与 `/agent/analyze` 组随 ecommerce 退役消失；`/api/ai/custom`、`/api/ai/system`、编辑器 AI 助手不收敛；`task` 的"多步工作流单"当前不扩（唯一驱动方随 ecommerce 消失）。
- **既有债务改判**：`CANVAS-SUBMIT-01`（`docs/design/task-control-plane-construction.md:774` 定义为"canvas 提交适配器未走控制面"）**由"所有消费者走 `ControlService.Submit`"改写为"所有消费者走 `task/application.Runtime` 提交面"**，随 S6 关闭；改判理由、被放弃目标与两套键空间划界见 §8.7。

## 8. 已定（2026-12-13 裁决）：TSK-01 采用 B —— 新增 `Runtime.SubmitForPrincipal`

> 裁决：**B**。`ControlService` 只保留读/取消/重试/claim/grant；`Submit` 删除或显式标注"未接线"。
> §8.1–§8.4 保留 A/B 的取证与比较作为决策记录；§8.5 起为裁决内容、同批修项与改判说明。

### 8.1 现状（代码事实）

**`task.ControlService.Submit` 的确切边界**（`task/controlplane.go:116-173`）：

| 做 | 不做 |
| --- | --- |
| `validatePrincipal`，并要求 `principal.Owner.Kind == OwnerUser`（`:120-128`） | 不解析逻辑模型/路由（无 `logicalmodel` 调用） |
| `submission.Validate()`（`:123`） | 不生成账单草稿、不查配额、不查存储上限 |
| 计算 `fingerprint` + `idempotencyHash`（`:130-134`） | 不冻结积分、不写 `BillingOrder` |
| 构造 `model.Task{Status: Queued}`（`:136-144`） | 不做密钥脱敏（`ProtectTaskSecretsRaw`） |
| 构造 `TaskControlBinding` + `TaskIdempotency`（`:145-155`） | 不写 `PlatformSubmission` |
| 单事务 `repo.SubmitTaskControlPlane(...)`（`:159`，含 target 授权回调） | 不 `Wake` dispatcher |
| 幂等重放与竞态回放（`:161-172`） | 不建 canvas binding、不跑 `AfterTaskCreate` 效果 |

**生产调用方**：`Submit` 在生产**无调用方**——只有测试桩（`taskadapters/taskcenter/adapter_test.go:25`、`task/contract_test.go:252`）。`ControlService` 的生产用途全是其他动词：`Get/List/Cancel/Retry`（`controlplane.go:177,192,224,243`）、`ClaimNext/TaskForExecution`（`:287,331`）、`GrantForTarget`（`task/control_binding.go:85`），消费方为 `taskcenter/service.go:41,50`、`repository/taskstore/runtime.go:28,94,114`，以及 drama/shortplay/ecommerce 的 grant 铸造（`taskadapters/{drama,shortplay}/*`、`ecommerceagent/application/contracts.go:73`）。

**`Runtime.PrepareTask` / `CommitTask` 的确切职责**：

- `PrepareTask(userID, intent, authority)`（`task/application/creation.go:27`）：`Preflight`（模型/渠道/插件解析）→ `TaskBillingOrderRaw` 出订单草稿 → `applyAdmissionCeiling` 写上限；**全程不落库**，返回 `PreparedTask{Task, Preparation{Order, Routed, PinnedRoute, Channel...}}`。
- `CommitTask(t, order, record, authority)`（`task/application/idempotency.go:50-73`）：`resolvedEffect`（合并 `AfterTaskCreate` + 由 `authority.Control` 铸 `TaskControlBinding`，`:74-112`）→ 写 `t.BillingOrderID` → `createWithinQuota`（配额校验 + 预留积分 + 插任务 + 插 `PlatformSubmission` + `Wake`，`storage_admission.go:109-120`）。
- **调用方必须自备**：一个已开启的事务（`StoreTxPort`）、`SubmissionAuthority`（Admission 元组 / Control / WorkbenchKind / CallerHoldsStorageMu）、以及 `CommitTask` 需要的 `*model.PlatformSubmission`。

**谁在串这两步**：`Runtime.SubmitTask`（`idempotency.go:13-22`）→ `submitResolved`（`:23-46`）→ `effects.SubmitResolved`（`core_contracts.go:94`）→ `bootstrap/task_core.go:84-86` → `creationadapter.SubmitResolved`（`creationplatform/adapters/task_ports.go:86-110`）→ `cpapp.GenerationRuntime.SubmitResolved`。CP 的 `TaskPorts.PrepareCreationTask`（`:50-64`）与 `CommitCreationPlatformTask`（`:68-81`）是另一条并行串联。

**缺的那一段**：只有**幂等拥有者**——按 `PlatformSubmission(user, key, objectId)` 查回放、比对指纹、决定"回放/冲突/继续"的那段（约 40 行，住在 `cpapp.GenerationRuntime.SubmitResolved`）。路由、订单草稿、配额、预留、提交记录、Wake **已经全在 task**。

**两处现状缺陷（选型时必须一并修）**：

1. `PrepareCreationTask` 把 `Control: taskapp.CanvasControl(canvasID)` 放进 authority（`task_ports.go:55`），但 `CommitCreationPlatformTask` 提交时传的是空 `taskapp.SubmissionAuthority{}`（`:80`）→ **控制绑定被静默丢弃**；canvas 靠自己在事务里补（`canvas/application/task_submission.go:173-198`）。
2. `ApplyRetryCap` 读不到提交记录时直接放行（`generation_runtime.go:170-173` 的 `ErrReferenceNotFound` 分支 `return nil`），不是 fail closed。

**既有裁决**：`CANVAS-SUBMIT-01` 的目标就是"所有消费者提交走控制面"（`docs/design/task-control-plane-construction.md:774`；`R6d-3 submit_cutover` 在 `task-control-plane-handoff-2026-12-06.md:105`）。所以 A/B 不是白纸选型，而是"兑现既有裁决"还是"改写裁决"。

**结构约束（决定性）**：`task` 根包**不能** import `task/application`——后者已 import `taskmod "yingce/backend/internal/task"`（`task/application/request.go:10`），反向即循环。因此"扩 `ControlService.Submit`"必须通过**根包定义端口、应用层实现**的形式，不能直接调 `Runtime`。

### 8.2 选项 A：扩 `ControlService.Submit` 承接 prepare/commit

目标签名（根包，保持现状签名不变，改内部）：

```go
// internal/task（根）
type Submitter interface {
    SubmitIntent(ctx context.Context, p identity.Principal, sub Submission, idem IdempotencyKey) (Handle, error)
}
func (s *ControlService) Submit(ctx context.Context, p identity.Principal, sub Submission) (Handle, error)
```

bootstrap 用 `taskadapters/submission`（新，取代 `creationplatform/adapters`）实现 `Submitter`：`Submission → taskapp.TaskIntent`、`Submission.Target → TaskTargetRef`、`IdempotencyKey → taskapp 幂等键`，内部调 `Runtime.SubmitTask`。

内部序列：`validatePrincipal`（`:120-128` 原样）→ `submission.Validate` → `s.submitter.SubmitIntent` → [authorize target（`authorizeTarget`，`:365`）→ `PrepareTask`（路由+订单草稿+上限）→ `ProtectTaskSecretsRaw` → 单事务 `CommitTask`（配额+预留+任务+binding+`PlatformSubmission`+Wake）→ 幂等行写入] → `Handle{TaskID, Queued}`。

- **动到的硬门禁代码**：`controlplane.go:116-173` 主体、`repository/repository_task_controlplane.go:78`（`SubmitTaskControlPlane` 的 idempotency 分支要么停用要么改成"幂等由 Submitter 负责，本事务只插 binding"）、`task/application/core_contracts.go:94`（`SubmitResolved` 效果迁出 CP）。
- **对既有调用方影响**：零——`Submit` 目前无生产调用方；`Get/List/Cancel/Retry/ClaimNext/GrantForTarget` 不动。
- **守卫/baseline**：`capability_dependency_baseline.json:202-203`（task→CP）随 S6 删除；`task` 根仍不 import `task/application`（端口在根、实现在 adapters），不产生新的 dependency 违规；`cmd_composition_ratchet.json` 需计入新 adapters 目录（bootstrap 只做装配，行数可控）。
- **回滚**：`Submitter` 未注入时 `Submit` 返回 `ErrControlUnavailable`，consumer 暂时回落到 `Runtime.SubmitTask`，feature 级回滚不改数据。

### 8.3 选项 B：新增 `Runtime.SubmitForPrincipal`，`ControlService` 只留读/取消/重试

```go
// internal/task/application
func (r *Runtime) SubmitForPrincipal(ctx context.Context, p identity.Principal, target taskmod.TargetRef,
    consumer taskmod.ConsumerKind, intent TaskIntent, opts SubmitOptions) (taskmod.Handle, error)
```

内部：`r.grants.GrantForTarget` → `Control{Target, Consumer}` → `SubmitTask(p.Owner.ID, intent, SubmissionAuthority{Control: ctl, Admission: …})`；`ControlService` 保留 `Get/List/Cancel/Retry/ClaimNext/TaskForExecution/GrantForTarget`，`Submit` 要么删除（零调用）要么保留但显式标注"未接线"。（最终签名与序列见 §8.5。）

- **两条入口的真实代价**：`TaskIdempotency`（控制面表：owner/consumer/target/actor/clientID/operationID）与 `PlatformSubmission`（业务表：application/businessRef/objectID/maxCharge）**同时存活**，且两者键空间不同（前者 owner+consumer+target+key，后者 user+application+key+objectID）。读侧（`taskcenter`）走 `TaskControlBinding`，提交侧写 `PlatformSubmission`——一旦某条路径漏写 binding，就会出现"能取消但列表查不到""列表能查但重试授权失败"。
- **副作用**：`CANVAS-SUBMIT-01` 不会关闭，只是从"canvas → CP → task"变成"canvas → task/application"，既有裁决被改写，需要在债务表里明确改判并写理由。

### 8.4 四项硬门禁差异

| 硬门禁 | 选项 A | 选项 B |
| --- | --- | --- |
| **owner 归属** | principal 单向推导，owner 只来自 `Principal.Owner`，提交体无 owner 字段（`controlplane.go:6-13` 的设计约束） | `userID string` + `ControlGrantor.TaskPrincipal` 二次推导，principal 是回读出来的 |
| **幂等** | 收敛到 `TaskIdempotency`（已有 actor/clientID/operationID），一张表一套键 | 两表并存，键空间不同 |
| **计费/退款** | 无差异（都在 `CommitTask` 事务内预留，结算在 `TerminalCoordinator`） | 无差异 |
| **数据完整性** | task+binding+idempotency 同事务（`SubmitTaskControlPlane` 单事务） | binding 由 `AfterTaskCreate` 在 `createWithinQuota` 事务内写，**漏传 Control 就静默无 binding**（`task_ports.go:80` 的现状即此） |

**各自最容易出错的一处**：A——把 target 授权放到 `PrepareTask` 之后（授权前就已解析模型/价格，越权可探测价格）；B——漏传 `Control`/`Admission`，控制绑定或 agent 准入静默缺失，且只能靠事后 `taskcenter` 列表发现。

### 8.5 裁决内容（B）

```go
// internal/task/application
func (r *Runtime) SubmitForPrincipal(
    ctx context.Context,
    p identity.Principal,
    target taskmod.TargetRef,
    consumer taskmod.ConsumerKind,
    intent TaskIntent,
    opts SubmitOptions, // Admission / WorkbenchKind / CallerHoldsStorageMu / AfterTaskCreate
) (taskmod.Handle, error)
```

内部序列（顺序不可调换）：

1. `validatePrincipal` 等价校验：owner/actor 非空，`Owner.Kind == identity.OwnerUser`（沿用 `task/controlplane.go:120-128` 的判据）。
2. `r.grants.GrantForTarget(ctx, p, target)` 铸 grant —— **授权必须先于路由解析**（防止未授权请求探测模型与价格）。
3. 组 `SubmissionAuthority{Control: &Control{Target: target, Consumer: consumer}, Admission: opts.Admission, ...}`。
4. `SubmitTask(p.Owner.ID, intent, authority)` —— 复用既有 `PrepareTask` + `CommitTask`（`idempotency.go:13-22,50-73`）。
5. 返回 `taskmod.Handle{TaskID, StatusQueued}`；`Wake` 已由 `createWithinQuota` 内部完成（`storage_admission.go:120`）。

**`ControlService` 处置**：`Submit` 与 `Submission`/`TaskIdempotency` 的提交分支一并移除或标注"未接线（预留）"；`Get/List/Cancel/Retry/ClaimNext/TaskForExecution/GrantForTarget` 原样保留（生产在用，见 §8.1）。

**对既有调用方影响**：零（`Submit` 生产零调用）。**守卫影响**：`capability_dependency_baseline.json:202-203` 随 S6 删除；`task` 根不 import `task/application`，`SubmitForPrincipal` 位于 application 一侧，无新依赖违规。**回滚**：`SubmitForPrincipal` 是新增方法，回滚只需 consumer 切回 `Runtime.SubmitTask`，无数据迁移。

### 8.6 同批修项（不得拆分到后续 PR）

**修项 1：`creationrun` 的 Control 必填，构造期 fail closed。**

- 背景缺陷：`TaskPorts.PrepareCreationTask` 设置了 `Control: taskapp.CanvasControl(canvasID)`（`creationplatform/adapters/task_ports.go:55`），但 `CommitCreationPlatformTask` 提交时传空 `taskapp.SubmissionAuthority{}`（`:80`）→ 控制绑定静默丢失，全靠 `canvas/application/task_submission.go:173-198` 自己补。
- B 的落法：`creationrun` 的服务构造器校验"提交参数里 `Control` 非空 + `Target.Kind=="canvas"` + `Consumer=="canvas"`"，任一不满足即构造失败（fail closed），不允许在运行时补默认值。
- 守卫：`creationrun` 包内禁止出现直接调用 `Task/application.Runtime.SubmitTask(`（只允许 `SubmitForPrincipal`），用 AST 守卫按包路径 + 调用名匹配，参照 `architecture/check.go:165-173` 的 `taskModuleImportViolation` 写法。
- 不修的后果：B 的"两条入口"代价具体化为"控制绑定可缺"，读侧 `taskcenter` 列表与写侧提交不一致。

**修项 2：重试上限 fail-open 改为 fail closed。**

- 背景缺陷：`creationplatform/application/generation_runtime.go:170-173`，`ApplyRetryCap` 读到 `ErrReferenceNotFound`（提交记录不存在）或 `MaxChargeSet == false` 时直接 `return nil` —— 等于"查不到授权上限就按无上限重试"。
- B 的落法：该方法随 TSK-02 迁入 task（重试上限属 task 的计费边界，与 `TerminalCoordinator` 同侧）。规则改为：记录缺失、`MaxChargeSet == false`、或 `order == nil` 三者任一成立即拒绝重试，返回可识别错误（建议 `billing_pending_review` 语义），不得静默放行。
- 不修的后果：CP 拆除后重试路径失去唯一的提交时上限约束，只剩 `ChargeLimitMicrocredits` 截断（`repository/finance_billing.go:192-195`）兜底 —— 即"不会多扣钱，但会允许本不该重试的任务继续消耗额度与配额"。

### 8.7 改判说明：`CANVAS-SUBMIT-01`

**改判内容**：原裁决「所有消费者经 `task.ControlService.Submit` 提交」（`docs/design/task-control-plane-handoff-2026-12-06.md:105` 的 `R6d-3`；`docs/design/task-control-plane-construction.md:774` 的判据）**改写为**「所有消费者经 `task/application.Runtime` 的提交面（`SubmitForPrincipal`）提交；`task.ControlService` 是读 / 授权 / 领取面」。这是对纲领表述的一次显式修订，必须同步到 `architecture-current-state` 与 AGENTS §10 的措辞，否则后来者会以为代码仍在违反既有裁决。

**改判理由**：

1. `ControlService.Submit` 的既有职责边界（只写 task+binding+idempotency，见 §8.1）与"提交"这个动作的真实内容（路由 + 订单草稿 + 配额 + 预留 + 记录 + Wake）不匹配；让它承接必须"根包定端口 + bootstrap 适配"，等于把 controlplane 主体重写成 application 的薄壳，换来的只是入口名字统一。
2. A 的两项实质收益在 B 下同样可得：owner 单向推导由 `SubmitForPrincipal` 先校验 principal 再 `GrantForTarget` 获得；幂等收敛靠 §8.7 的键划界获得。
3. `Submit` 生产零调用，A 需要重写的主体现在无人使用，重写属"改动最大、收益最小"的一段。

**被放弃的收敛目标**（写清楚，避免被当成遗漏）：

- 放弃「提交入口只有 `task.ControlService` 一个类型」；保留「提交动作只有一份实现」（`SubmitTask`）。
- 放弃「读写同 facade」的一致性叙事；读侧 `ControlService` 与写侧 `Runtime` 分属两个类型，靠 `TaskControlBinding`（写在提交事务内）保持数据一致。

**遗留的两套键空间如何划界**：

| 表 | 语义 | 唯一写入方 | 键的组成 |
| --- | --- | --- | --- |
| `model.TaskIdempotency` | 控制面幂等：谁在哪个目标上重复提交 | 提交事务内（`SubmitForPrincipal` → `SubmitTaskControlPlane` 或等价路径） | `owner_kind/owner_id + consumer + target_kind/target_id + key_hash`，指纹 `fingerprint` |
| `model.PlatformSubmission` | 业务归属 + 授权上限：application/businessRef/objectID/MaxCharge | 同一提交事务（`storage_admission.go:109-120`） | `user + application + key + objectID` |

硬约束（三条，写进守卫或评审清单）：

1. **同一个 `key`**：两表必须由 `Runtime.SubmissionKey(intent)`（`idempotency.go:17`）派生，禁止第二套算法。
2. **同一事务**：两表与任务行、订单预留必须同事务写入；任何路径只写其中一张即视为数据完整性缺陷。
3. **查回放只认一张**：回放判定以 `TaskIdempotency` 为准；`PlatformSubmission` 只回答"这条任务属于哪个业务对象、提交时授权了多少上限"，不负责回放。这条直接消除今天"CP 用自己的记录做回放、task 用自己的表做幂等"的双真相。

**回到 A 的条件**（任一成立即应重新评估）：

1. B 实装后发现 `SubmitForPrincipal` 需要重复实现 target 授权 / 幂等 / 预留三件事（说明分层错位，应上移到控制面）。
2. 出现"提交与读侧必须同事务可见"的硬需求（例如 `taskcenter` 列表要在提交返回前就包含该任务）。
3. 合规或外部审计要求所有写入口只暴露一个 facade 类型。

## 9. 已定（2026-12-13 裁决）：CreationRun 落点 = 新建 `canvas/creationrun`

> 本节原为"唯一剩余待拍板项"，现已裁决。落点 1 的取舍证据保留在 §9.3，供后来者核对；不要再提"并入 `canvas/application`"。

### 9.1 现状

**构成（9 文件 / 1846 行，上一轮"7 文件"为笔误）**：

| 文件 | 行 | 职责 |
| --- | ---: | --- |
| `application.go` | 185 | `Application` 门面、`CreationRequest/CanvasOp`、错误归一 |
| `application_api.go` | 127 | 11 个会话动作入口（create/change/prepare/refresh/approve/execute/canvas/commit/get/list/snapshot） |
| `application_contract.go` | 102 | `RunStore`/`RunTx`/`CanvasAccess`/`ApplicationOptions` 端口 |
| `application_legacy_1..4` | 1037 | 会话主体：报价、审批、提交、画布创建/提交、legacy 键表 |
| `run_actions.go` | 133 | 45s 会话级 lease + epoch claim + revision CAS |
| `store/creation_store.go` | 262 | `RunTx` 实现，直接 import `repository` |

**web 两个活面**：`canvas-creative-interaction.tsx:12`（创意交互）、`art-critique-modal.tsx:29`（AI 艺术点评），经 `creative-agent-controller.ts:12`、`approved-tool-execution.ts:2`。

**URL 与装配**：`/api/creation-runs` + 15 条子路由（`handler/creation.go:74-87`），全部 `currentUser` 会话鉴权；装配入口 `RegisterCreationRoutes(svc CreationHTTPPort)`，`CreationRequest` 由 `cmd/server/creation_http.go:33` 提供，7 个类型经 `service/aliases_types.go:186-192` 透传。会话内画布写入走 `createRunCanvas/commitCreationCanvas`（`application_legacy_3.go:141-235`）。

### 9.2 裁决内容

- **新建 `backend/internal/canvas/creationrun`**，迁入 8 个文件 / 1584 行：`application.go` 185、`application_api.go` 127、`application_contract.go` 102、`application_legacy_1..4` 1037、`run_actions.go` 133。
- **`store/creation_store.go`（262 行）迁 `backend/internal/repository/creationstore`**，与 `repository/taskstore` 同型：`repository` 实现领域端口，领域侧只留 `RunTx`（`application_contract.go:102`）。迁移后 `canvas/creationrun` 不 import `repository`（`business_domain → repository` 虽被 `layerViolation` 放行，但不该用掉这个口子）。
- 合计 **9 文件 / 1846 行**；`canvas/application` 保持 14 文件 / 1318 行不变。
- **角色**：`package_roles.go` 按顶层登记、子包继承（AGENTS §3），`canvas/creationrun` 自动是 `business_domain`，不改角色表、不加 baseline 条目。
- **HTTP 归属**：`/api/creation-runs` 与 15 条子路由**只换归属、不改 URL**（`handler/creation.go:74-87`）；`RegisterCreationRoutes(svc CreationHTTPPort)` 的端口由新包提供，`cmd/server/creation_http.go:33` 的 `CreationRequest` 改指新包，`service/aliases_types.go:186-192` 的 7 个类型别名同批改源。web 侧零改动。
- **同批**：CP `application` 的测试随包迁移（S7），断言里的包路径同批改写；不新建测试框架、不新增守卫配置项。

### 9.3 落点 1（已否决）：`canvas/application`

- **现状规模**：14 文件 / 1318 行，最大 `storyboard.go` 304、`task_submission.go` 244。
- **迁移后**：22 文件 / 2902 行（+8 文件 / +1584 行，不含 store）。
- **守卫影响**：无 per-package 行数棘轮（棘轮只锁 `cmd/server/bootstrap`、`handler/service`、capability dependency），不会因行数触发；但函数 ≤120 行、圈复杂度 ≤20 的 AST 守卫会卡住 `application_legacy_2.go`(375) 里的长函数，必须同批拆分。
- **职责冲突**：`canvas/application` 现在是"画布故事板/媒体提交"的编排层（`storyboard.go`、`task_submission.go`、`agent_model_limits.go`）；CreationRun 是"创作会话 + 审批 + 画布快照"。两者混住会让这个包变成第二个 legacy 容器——CP 的 5184 行正是这么长成的。

### 9.4 子包形态（裁决依据）

- **角色继承**：`package_roles.go` 按顶层登记，子包继承（AGENTS §3），因此 `canvas/creationrun` 自动是 `business_domain`，无需改角色表。
- **依赖方向**：`layerViolation` 只看顶层（`architecture/check.go:539-551`、`:143-159`），`canvas/creationrun` ↔ `canvas/application` 互引**不违规**；`business_domain → repository` 不违规（只有 handler/model 被限制）。唯一需要人为约束的是**单向**：`creationrun` 可 import `canvas/application`（画布文档编排/提交）与白名单包（`commands`/`contract`/`references`/`task/application`），反向禁止；`agentadapter` 双向都不允许（§9.5 G2）。
- **循环依赖风险**：低但真实——若 `canvas/application` 的故事板提交将来要挂会话语义，就会反向 import `creationrun`。约束写进守卫（同 `taskModuleImportViolation` 的做法，`check.go:165-173`）即可防住。
- **测试与守卫成本**：CP 的 `application` 测试文件随包迁移（属 S7 同批）；不需要新 baseline 条目（子包继承角色），但**需要新增一条单向依赖守卫与一个负例测试**（§9.5），这是本落点唯一的额外工程。
- **store 的归宿**：`store/creation_store.go` 直接 import `repository`，建议迁 `repository/creationstore`（与 `repository/taskstore` 同型：`repository` 实现领域端口，领域只留 `RunTx`）。这条对两个落点都成立。
- **未来外露成本**：若将来还需要对外面，独立子包可直接暴露端口；从 `canvas/application` 里再切出来要多一次反向整理。

### 9.5 单向依赖守卫（必须与迁移同批上线）

**落点**：`backend/internal/architecture/check.go` 新增 `creationrunImportViolation(from, sourceDir, imported string) bool`，写法照抄 `taskModuleImportViolation`（`:162-173`），在 `dependencyFindings`（`check.go:539-551`，调用点 `:552`）注册。

**禁止（2 条）**：

| # | 禁止 | 理由 |
| --- | --- | --- |
| G1 | `canvas/application`（含子包）→ `canvas/creationrun` | 防环。`creationrun` 必然 import `canvas/application`（画布文档编排/提交、快照），反向一条 import 就是 Go import cycle，编译期直接失败；实践中的"绕法"只有抽端口或复制逻辑，两者都会把会话状态机漏回 `canvas/application`——CP 正是这样长到 5184 行 |
| G2 | `canvas/creationrun` → `canvas/agentadapter`（`runops`/`mediaflow`/`canvasruntime`） | 防把 Agent 适配层拖进业务域会话状态机。`agentadapter` 是 agent 运行时（`internal/agent`）对画布域的窄端口，其唯一消费者是 Pi 链路；`creationrun` 一旦 import 它，"会话+审批"就开始持有 Agent 适配语义，破坏 AGENTS §3「agent 不得 import business_domain」的对称约束（那侧本来就靠单向守卫维持，反向漏一处即失效） |

**允许（4 条白名单，逐条给理由；白名单之外一律按禁止处理）**：

| # | 允许 | 理由 |
| --- | --- | --- |
| A1 | `creationrun` → `canvas/commands` | 提交动作复用画布命令面；`canvas/commands` 已被 `taskModuleImportViolation` 约束不得反向依赖 `task`（`backend_scope_test.go:69,79`），不会把环带进来 |
| A2 | `creationrun` → `canvas/contract` | 画布文档/节点契约与校验，纯类型 |
| A3 | `creationrun` → `canvas/references` | 参考资源归一与角色解析，提案与画布绑定要用，纯规则 |
| A4 | `creationrun` → `task/application` | `SubmitForPrincipal` 的落点（§8.5）。`business_domain → capability` 允许；`task/application` 不 import 任何 business_domain（守卫已固化），不产生环 |

注意：`canvas/storyboard`、`canvas/document`、`canvas/relation` 等**未列入白名单**。若迁移中发现确实需要，必须先证明"只取纯类型/纯规则"再单独加白（一次一条，写明理由），不允许整包放开。

**负例测试落点**：`backend/internal/architecture/backend_scope_test.go` 新增 `TestCreationRunDependencyGuard`，机制照抄 `TestTaskModuleDependencyGuard`（`:67-97`）：`testBackend(t, map[string]string{...})` 写内存夹具 → `Check(root, Baseline{Version: 1})` → 断言 `"<path>:import:<importPath>"` 出现在 `Rule == "dependency"` 的 findings 里。

| 夹具 | 期望 |
| --- | --- |
| `internal/canvas/application/storyboard.go` import `yingce/backend/internal/canvas/creationrun` | 必须报（G1） |
| `internal/canvas/creationrun/application.go` import `yingce/backend/internal/canvas/agentadapter/runops` | 必须报（G2） |
| `internal/canvas/creationrun/application.go` 分别 import `canvas/commands`、`canvas/contract`、`canvas/references`、`task/application` | 必须**不报**（A1–A4） |

外加一个真仓库回归：对真实 `backend/` 树跑 `Check`，断言无 `canvas/creationrun` 相关 finding——防"夹具绿、实仓红"。并沿用 `TestDependencyFindingsCannotBeBaselined`（`:99-112`）已确立的性质：dependency 类 finding **不能用 baseline 豁免**，所以这条守卫不会像行数棘轮那样被"加一条 baseline"绕开。

**为什么必须与迁移同批上线**：迁移当天，`CreationRun` 的调用方只有 `canvas/application` 与 `handler`，此刻加 G1 需要改 0 处。若先合迁移、后合守卫，中间窗口里任何人给故事板提交加"会话语义"（例如提交后回会话状态机取快照）都会自然地 `import creationrun`——这是最省事的写法，评审也难以否决。等反向依赖成形，就要么改 `storyboard.go` 的 `QuoteOnly`/`quoteHash` 提交路径，要么给 `canvas/application` 开端口兜圈子；半年后即成为"两个包互相知道对方内部"的既成事实，拆不动。把迁移与守卫分开合，等于把一次零成本约束换成一次重构。

### 9.6 与 TSK-01 的绑定

**与 TSK-01 的绑定（两项裁决互为前提）**：`creationrun` 是 `SubmitForPrincipal` 的第一个调用方，必须显式构造 `Control{Target:{Kind:"canvas",ID:canvasID}, Consumer:"canvas"}`，并接受 §8.6 修项 1 的构造期 fail-closed 校验。**两个决定因此绑定**：落点 2 的边界清晰，正是为了让"Control 必填"这条约束有唯一的校验位置（`creationrun` 的构造器），而不是散落在 `canvas/application` 的各个提交点。反向也成立——如果当初并入 `canvas/application`，`Control` 必填就只能散落在 `storyboard.go`/`task_submission.go` 等多个提交点上，fail-closed 无处可放。

## 10. 不投入清单（已知不收敛，理由在案）

本清单的作用是**阻止下一轮重新提出**。每条都写清"不做什么 + 为什么 + 若真要做的触发条件"。与本方案要做的 TSK-01..04、GEN-01/02 无关，后者仍按 §3/§8 执行。

§10.1–§10.4 是**已裁决的不投入**；§10.5 为独立跟进项；§10.6 是**评估记录（倾向否决，尚未裁决）**，不得当作裁决引用。

### 10.1 ecommerce 全部旁路：随 ecommerce 退役消失，不立项、不买技术债

2026-12-13 全项目 LLM 任务旁路普查中的两条（原清单 #8、#9，本文件 §1.3 不列，因为 ecommerce 不消费 CP）：**`POST /ecommerce/agent/generate`（含 `/generate/stream`）** 与 **`/agent/analyze`、`/agent/recommend`、`/agent/help-write`、`/ecommerce/creative-directions`**，上一轮判定为"缺陷旁路，应收敛到 task"；**现改为：随 ecommerce 退役消失，不做任何收敛投入**。

理由：ecommerce 已确定直接退役，为其补 task 收敛（多步任务、租约、审批、恢复、owner 复核）是纯粹的沉没成本，且会在退役时连带删除。

**推论（必须一并记住）**：**`task` 的"多步工作流单"能力因此失去唯一驱动方。** 全项目普查中，只有 ecommerce `generate` 呈现"一次 HTTP 请求内多步模型调用 + 自有 `BillingOrder` + 无 `model.Task`/租约/审批"的形态；Pi cloud agent 与 creationrun 都是"一轮一任务"（Pi 的每个模型步各落一条 `canvas_text` 任务，creationrun 的每个提案各落一条 `canvas_text` 任务）。因此：

- **当前不为"多步工作流单"扩 task**（不要新增 `WorkflowTask` 之类的聚合任务类型）；
- 若将来 Pi 或 creationrun 真的需要"一次提交、多步计费"，**届时单独立项**，并按 §3.3 的硬门禁标准做（提交端口、幂等范围、租约口径、退款边界缺一不可）；
- 不为 ecommerce 补 owner/审批/租约；退役前若出现越权投诉，按安全事件单独处置，不进本方案。

### 10.2 `/api/ai/custom` 自定义渠道中继：不收敛

**不做**：不把它改造成 task 提交。

理由：不落 task、不计费是设计意图——它服务浏览器侧小调用（`plugin-host`、prompt-optimizer、编辑器助手、模型探针，`handler/custom_proxy.go:25-134`）。收敛会强制每次调用先建单、先配额、先幂等键，破坏插件零配置链路并抬高流式首字节时延。已知代价：用量不可审计、不参与配额。**该代价已被接受**。

### 10.3 `/api/ai/system/:channelId/*` 系统渠道代理：不收敛

**不做**：不把"任意 path 透传"改造成任务类型枚举。

理由：它是密钥托管与 SSRF 边界的实现（上游 key 不进浏览器 URL，见 AGENTS §4），属协议中转而非任务编排；改成 task 会削掉兼容第三方协议形状的灵活性。

**独立跟进（不属 CP 拆除范围，未取证）**：该路径会产生 `BillingOrder` 但**无 `model.Task`、无租约**，"有单无任务"是否可绕过配额/并发槽，需要单独取证后才能定性。

### 10.4 编辑器 AI 助手（浏览器侧文本对话）：不收敛

**不做**：不把它迁到 task。

理由：历史只留客户端、无任务无订单，属"草稿辅助"而非可计费产出；收敛需要在编辑器侧引入任务中心、额度提示与失败恢复 UI，改造面大于收益。

### 10.5 `text_replay` 回放持久化任务：独立跟进（不属 CP 拆除范围）

现状：input `replay=true`、状态 `text_replay`，不建订单、不入队、后端不调模型，正文由前端回写（`task/textreplay.go:54-58`、`task/application/creation.go:58-60`）。判定：**不是 LLM 任务入口**。

**未取证项**：web 侧 `appendTaskTextDelta`/`completeTextReplayTask` 已导出但**未见生产调用方**（`task-center.ts:397-406`），是否已死代码待确认。这是独立跟进项，**不属于 CP 拆除范围**——该能力本来就在 task 侧，CP 拆除不需要动它。

### 10.6 评估记录（倾向否决，尚未裁决）：CreationRun 是否抽成 `internal/` 顶层基础能力包

> 这是**评估记录，不是裁决**。本轮结论仍以 §9 为准（`canvas/creationrun` 挂在 canvas 下）；本节只回答"将来有人提出抽顶包时该拿什么依据挡回去"，以及真要抽时切在哪。

**倾向：否决。** 依据三条：

1. **它是"一个消费者"的会话聚合，不满足 capability 定义。** 真实消费方只有画布创意交互（`creative-agent-controller` → `canvas-creative-interaction.tsx`）与 AI 艺术点评（→ `art-critique-modal.tsx`），两者都是画布面，第二个业务域没有同类需求。capability 的准入定义是"一条规则、一个来源、多消费方"（`AGENTS.md` §3、`backend/internal/architecture/package_roles.go`），单消费方的会话聚合不成立。
2. **核心载荷是画布语义，抽顶包只能靠端口倒灌。** 提案 ops 是画布操作；审批基线是画布文档快照（`run_actions.go:66-103` 按 canvas 基线冻结）；提交要写画布命令与回执。而 capability / 顶包不得 import business_domain（`AGENTS.md` §3、`package_roles.go`），抽成顶包后这些能力只能反向以端口注入——粗估需要 `DocumentValidator` / `Snapshotter` / `OpApplier` / `CommandExecutor` / `QuotePort` / `TaskSubmitter` / `RunStore` 六到七个端口，包本身只剩状态机骨架，语义全在调用方。
3. **泛化的验收标准是删除量（`AGENTS.md` §11.5）。** 抽包不删除任何既有实现，只新增端口与一层间接，净增代码；按该标准应直接拒绝。

**复评触发条件（任一成立再重新评估，不要凭"看起来更通用"重启）**：

- 第二个业务域（drama / shortplay / project）需要同一套"提案 → 审批 → 执行"生命周期，且能把 ops 抽象成它自己的词汇（而不是复用画布 op 结构）；
- 需要把"会话 + 审批"作为对外合同（外部调用方需要 human-in-the-loop 审批面）——此时是产品需求驱动，不是架构洁癖驱动。

**若将来真抽，切分点固定**：

- 通用部分（进 `internal/`）：会话状态机、`ExecutionEpoch` + 45s lease、revision CAS、提案版本/hash、提交回链；
- 领域部分（留在 canvas，经端口注入）：ops 词汇、文档校验、审批基线快照。

**不挂到 `task` 下的理由**：`task` 是任务控制面（身份、状态机、租约、幂等、计费），会话/审批是**另一条生命周期**（人会中断、会改提案、会拒绝），两者通过 `Task.CreationSubmissionID` 回链（`model/models_task.go:23`）已经足够；把会话塞进 task 会让控制面被迫理解画布 ops 与审批基线。



- `creationplatform-external-facade-decision-2026-12-12.md` 头部已加 **SUPERSEDED**：被否方案为"保留对外薄层"（用户裁决：不对外暴露、整体拆除），并指回本文件。
- 本文件为现行方案，**§1–§9 全部为已定，无待拍板项**；§10 为不投入清单（ecommerce / `/api/ai/custom` / `/api/ai/system` / 编辑器助手已明确"不收敛 + 理由"，`text_replay` 与"有单无任务"为独立跟进；§10.6 是"CreationRun 是否抽 `internal/` 顶包"的评估记录，**倾向否决、尚未裁决**，不得当裁决引用）。
- `architecture-current-state-2026-12-11.md` 未改动；建议 S9 完成后一次性更新：包表删除 `creationplatform`、新增 `canvas/creationrun` 与 `repository/creationstore`、§4/§5 包表补记 CP 的 `adapters` 子包与文件数更正、§9 废弃叙述补记"保留薄层方案已作废"与"CANVAS-SUBMIT-01 改判"，避免"文档说删了、代码还在"的窗口期。
- `docs/design/task-control-plane-construction.md:774` 与 `task-control-plane-handoff-2026-12-06.md:105`（`R6d-3`）的表述需按 §8.7 改判同步，否则后来者会以为代码在违反既有裁决。

