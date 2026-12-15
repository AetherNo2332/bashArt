# L1 · workbench（绿地 `modules/workbench`）

> 映射：`backend/internal/workbench/**` → `modules/workbench`（首个垂直业务域，`modules/` 零豁免范本）｜旧源码：8 个非测试 `.go` / 1,627 行（非空行口径）｜基线：pr10@1b8377ae5｜圣经：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.2、`docs/distilled/04-drama-workbench-ark-retired.md` §一.2/§三.1、`docs/greenfield/05-gen2-impact-and-legacy-distillation.md`

## 0. 结论卡

- **它是什么**：工作台是“工具/提示词预设目录 + 用户提交工作台任务（生图/视频）+ 任务历史与项目视图投影 + 管理端治理”的垂直业务域。它通过 `task` 控制面提交任务、只展示 task 快照，自己不执行任务、不拥有任务状态/计费/授权内核。
- **它不是什么**：不是 `creationplatform` 的平台请求透传层，不是 `PlatformSubmission` 的所有者，不是价格计算器，不是资源/身份/审计/功能开关的实现方，也**没有 ecommerce 概念**。
- **最重要的业务不变量**：
  1. 批次：`batch.id` **8..64** 位 `[A-Za-z0-9_-]`、`1<=count<=20`、`0<=index<count`；批次**只用于分组展示，不参与调度/准入/计费**，每个槽位任务独立校验与扣费（`tasks.go:32-54`；`distilled/04` §一.2）。
  2. 幂等：同 `(user_id, batch_id, batch_index)` 且请求体相同 → **返回原任务**；改请求体 → **冲突**（旧实现经 creationplatform `PlatformSubmission`：key=`workbench:<batchID>:<index>` + fingerprint；绿地由 `workbench_submissions` 唯一约束 + `request_hash` 承接）。
  3. 目录输入契约 `InputContract`/`ReferenceSlot` 与任务准入共用：槽位 ≤20、每个 slot `maxCount 1..20`、`minCount 0..maxCount`、Required→min 1、mediaTypes ∈ {image,video,audio}、`MinTextReferences 0..20`（`catalog.go:88-126`）。
  4. 参考素材 ≤20；必须属于本用户、ready、kind 匹配；首帧/尾帧各最多 1 个且只能用于视频任务（`tasks.go:128-164,310-315`）。
  5. 模型必须来自系统目录：`model` 必填，且 `logicalModelId` 或 `channelId` 至少一个；禁止浏览器提交 `api_key/baseUrl/headers/url` 或 `userChannelId`（`tasks.go:119-124,317-352`）。
  6. 管理写：必须 admin；工具/预设版本递增、工具 kind 不可改、预设不可跨工具；资源必须当前管理员所有且 ready、kind 匹配；每次写审计。
- **最危险的旧病**：① ecommerce 硬编码遍布 `TaskInput.EcommerceProjectID`、`metadata.ecommerceProjectId`、`validCategoryID` 的 `"ecommerce"`、`seed/catalog.json` 数十条 `categoryId:"ecommerce"`，以及 creationplatform 的 `BusinessRef{Application:"ecommerce"}` / `RequireOwnedEcommerceProject`；② **旧 workbench 的唯一提交路径经 creationplatform `SubmitResolved` → `PlatformSubmission`**，不是直接 `task.SubmitForPrincipal`；③ `Service` 自持 `AdminGate`/`ResourceAccessIssuer`/`FeatureGate` 并直穿 `*repository.Repository`/`model.*`；④ `TaskType/Operation/ReferenceGroupKey` 依赖待拆除的 `creationplatform`；⑤ 配置解析/媒体签名部分吞错、审计在写后非原子；⑥ `project_views.go` 把项目/分镜/资产投影放进 workbench，归属混杂。
- **第一优先落地切片**：`modules/workbench` 的 `batch`（批次规则+幂等/冲突判定）+ `catalog`（工具/预设/输入契约）+ `store`（`workbench_tools/presets/submissions`，唯一约束）+ `governance`（仅消费 audit/assets/policysettings 端口）+ `module.go`（直接 `SubmitForPrincipal` 的 `api.Tasks` 端口）→ `surface/http`；**全仓零 `ecommerce`**。

## 1. 业务域与边界（Purpose & boundary）

为谁解决什么问题：终端用户在选择“工作台工具/预设/模型”后提交生图或视频任务，并回看自己的任务；管理员维护工具与提示词预设。工作台负责“选择与约束”（工具/预设/输入契约/参考槽位/参数/模型选择/批次语义/快照），生成、路由、计费、执行、资源与任务状态由其他能力拥有。

入口（旧实现）：

- HTTP 用户侧：`GET /api/workbench/tools?kind=`、`GET /api/workbench/tasks?kind=&activeOnly=&pageSize=`（默认 50）、`POST /api/workbench/tasks`（`handler/workbench.go:46-80`）。POST 先做 `"tasks:"+user.ID` 的 `TaskCreatePerMinute/min` 限流（`handler/workbench.go:24-27`）、请求体上限 **16MB**（`:28`）；body 无 `idempotencyKey` 时回退 `Idempotency-Key` 头（`:34-36`）。
- HTTP 管理侧：`/api/admin/workbench/tools` 的列表/创建/更新/发布/下线 + 预设的创建/更新/启停（`handler/workbench.go:82-208`；契约见 `handler/workbench_ports.go:9-27`）。
- 启动：`cmd/server/bootstrap/prepare.go:33` 调 `EnsureBuiltinCatalog()` 播种内置目录。
- 实际任务提交：`handler → WorkbenchPorts.Tasks`（`CreationGeneration`，`cmd/server/domain_routes.go:136-142`）→ `creationplatform/application.(*GenerationRuntime).CreateWorkbenchTask`（`creationplatform/application/workbench.go:14-48`）→ `workbench.ResolveTask`（`workbench_adapter.go:69-74`）→ `SubmitResolved`（`:46`）→ task/计费。

旧包内子域/文件分工（领域语言）：

| 文件 | 子域/职责 |
|---|---|
| `catalog.go` | 工具/预设的输入契约模型与规范化（`InputContract`/`ReferenceSlot`/`ResultExample`/分类白名单） |
| `catalog_views.go` | 目录读模型投影（ToolView/PresetView） |
| `service.go` | 目录服务：公开读/管理 CRUD/发布/资源校验/审计/媒体 URL/工具与预设规范化 |
| `tasks.go` | 任务请求解析与校验：工具/预设、模型、参数、参考、槽位、批次、快照、TaskType/Operation |
| `seed.go` | 内置工具/预设种子（embed JSON→确定性 ID→只插缺失） |
| `platform_request.go` | 旧 creationplatform 请求的参数别名/元数据/`ecommerceProjectId`/slotKey 注入 |
| `features.go` | 工作台自持功能开关门（公开目录读先过 gate） |
| `project_views.go` | 项目总览/分镜引用/资产 facet/按单元过滤任务的纯投影函数 |

## 2. 业务对象、术语与不变量（Domain model）

### 2.1 对象

| 对象 | 真实语义 | 证据 |
|---|---|---|
| `WorkbenchTool`（`ToolInput`/`ToolView`） | 目录工具：`kind`(image/video)、`categoryId`、名称/副标题/描述、图标/封面资源 ID、`sortOrder`、`capability` JSON（含 `inputContract/searchKeywords/surfaces/recommended/recommendationOrder/referenceKinds`）、`guide` JSON（`inputHint/resultExample`）、`enabled`、`version`、创建/更新人、时间 | `service.go:45-143`；`catalog.go:9-44` |
| `WorkbenchPreset`（`PresetInput`/`PresetView`） | 工具下的提示词预设：名称/摘要/`promptTemplate`/`defaultParameters` JSON/`sortOrder`/`enabled`/`version` | `service.go:61-74,132-143`；`catalog.go` 配套 |
| `InputContract` | 任务输入契约：`promptRequired`、`minTextReferences`（0..20）、`slots[]`；目录与任务准入共用 | `catalog.go:9-15` |
| `ReferenceSlot` | 输入槽位：`key/name/mediaTypes[]/resourceKind/maxCount(1..20)/required/minCount/coverResourceId/sampleResourceId` | `catalog.go:17-27` |
| `ResultExample` | 效果示例：title/description/imageResourceIds[]/videoResourceId | `catalog.go:29-34` |
| `TaskInput` | 提交输入：`kind/toolId/presetId/workbench{kind,toolId,presetId}/prompt/model/logicalModelId/channelId/modelChoice/parameters/references[]/batch{id,index,count}/idempotencyKey`；**旧还有 `ecommerceProjectId`** | `tasks.go:15-30,56-73` |
| `TaskBatch` | 批次分组 `{id,index,count}`；**仅展示分组**，不参与调度/准入/计费 | `tasks.go:32-38` |
| `TaskResolution` | 解析结果：`TaskType/Operation/Input/Parameters/Prompt/Model/LogicalModelID/ChannelID/Tool/Preset` | `tasks.go:75-86` |
| `TaskReference` | `{resourceId,kind,role?,slotKey?}`；role ∈ `""/"reference"/"first_frame"/"last_frame"` | `tasks.go:68-73,310-315` |
| `PageState`/`OverviewMetrics`/`ShotReference[T]` | 项目视图分页/指标/镜头引用投影 | `project_views.go:14-199` |
| `workbench_submissions`（绿地新增） | `(user_id,batch_id,batch_index)` 唯一、`task_id` 唯一、`request_hash`、`tool_id/preset_id/batch_count/created_at`；替代旧 `PlatformSubmission` 在本域的映射职责 | PR13 `greenfield/04` §2.2；`migrations/00010_workbench.sql` |

### 2.2 硬阈值（有数值的必须继承）

| 规则 | 数值/语义 | 证据 |
|---|---|---|
| 工具类型 | 仅 `image`/`video` | `catalog_views.go:17`；`service.go:16-19,491-493`；`tasks.go:94-96` |
| 工具分类白名单 | `recommended/people/ecommerce/product/drama-character/drama-scene/storyboard/short-video/scene/enhancement`（🛠️ `ecommerce` 删除） | `catalog.go:140-147` |
| 名称/文本长度 | 工具 Name ≤120 runes 且非空、CategoryID ≤64、Subtitle ≤240、Description ≤12000；Preset Name ≤120、Summary ≤500、PromptTemplate ≤12000 且非空 | `service.go:497-499,545-547` |
| 排序 | 工具/预设 `SortOrder` 0..1,000,000；`RecommendationOrder` 0..1,000,000 | `service.go:500-502,548-550`；`catalog.go:134-136` |
| 字符串列表 | SearchKeywords ≤20、Surfaces ≤8、ResultExample.ImageResourceIDs ≤8；trim/去重/丢空 | `catalog.go:127-132,148-160` |
| InputContract | `MinTextReferences 0..20`；Slots ≤20；slot Key/Name 非空且 Key 唯一；ResourceKind 空→`"asset"`；MediaTypes 非空且 ∈ image/video/audio；MaxCount 1..20；MinCount 0..MaxCount；Required→MinCount≥1 | `catalog.go:88-126` |
| 每工具预设数 | 原子保存时 ≤**50** 条 | `service.go:373-379` |
| 参考素材 | 每任务 ≤**20**；resource 必须本用户、ready、kind 匹配；first/last frame 各最多 1 且仅 video+image | `tasks.go:128-164,310-315` |
| 生成参数 | image: size/quality/imageResolution/count；video: seconds/ratio/resolution/generateAudio/watermark；字符串 ≤64 且不含 `://`/`data:`；`count 1..20`；`seconds 1..3600`；布尔仅 bool | `tasks.go:247-308` |
| 幂等键 | `idempotencyKey` ≤**160** 字符 | `tasks.go:125-127` |
| 批次 | `id` 8..64、字符 `[A-Za-z0-9_-]`；`count 1..20`；`0<=index<count`；`MaxTaskBatchCount=20` | `tasks.go:40-54` |
| 模型选择 | `model` 必填；`logicalModelId` 或 `channelId` 至少一个；`modelChoice.userChannelId` 非空即拒；冲突字段拒绝 | `tasks.go:317-352` |
| HTTP 提交 | 请求体 ≤16MB；`tasks:<userID>` 每 `TaskCreatePerMinute`/分钟；pageSize 默认 50（handler） | `handler/workbench.go:24-28,66` |
| 分页投影 | `page<1→1`；`pageSize<1→40`；`pageSize>maximum→maximum`；`HasMore=page*pageSize<total` | `project_views.go:21-39` |
| 种子 | 工具 sortOrder `1000+index*10`；`recommended = index<12 || key=="product-hero-motion"`；`recommendationOrder=index+1`；每工具 3 个预设；版本 1、enabled | `seed.go:78,121,151-174` |
| 视图 | 公开只读 enabled 工具+enabled 预设并签名 URL；管理读全部、不带 URL | `service.go:145-195,441-483` |

### 2.3 批次与幂等语义（核心不变量）

- **旧实现**：`ResolveTask` 只校验批次并把 `{id,index,count}` 放进 `metadata.workbench.batch`（`tasks.go:135-142,201-203`）。真正的幂等发生在 `creationplatform/application/workbench.go:38-46`：若 `batch` 合法，`operation = "<batchID>:<index>"`，`submission.Key = "workbench:<batchID>:<index>"`，`Business.ProjectID = batchID`，`Business.OperationID = operation`；否则若带 `idempotencyKey`，`Key="workbench:req:<key>"`、`OperationID=key`；调用 `SubmitResolved`（`:46`）。`SubmitResolved` 用 `submissionFingerprint(in)` 生成请求指纹，先按 `(user, application, key)` 查已有 `PlatformSubmission`：同指纹 → 回放原任务；异指纹 → 冲突（`generation_runtime_rules.go:84-109`；`creationplatform/rules.go:37-38`；HTTP 测试 `handler/task_idempotency_routes_test.go:117-199` 断言同键同体重投返回同 task ID、改 prompt 返回 409 `idempotency_conflict`）。无 batch 且无 key 时 key 为 `"auto:"+NewID()`，即每次新建。
- **绿地新口径**：`modules/workbench` 落 `workbench_submissions`（`migrations/00010`），部分唯一索引 `(user_id,batch_id,batch_index) WHERE batch_id<>''` 与 `task_id WHERE task_id<>''`；`request_hash` 由规范化后的请求（去掉 idempotencyKey/clientID/operationID）哈希。批次槽位先查已有 → `batch.Decide(existing.RequestHash, hash)`：相同→重放原 task，不同→`ErrBatchConflict`；任务提交仍用 `workbench:<batchID>:<index>` 作 task 幂等键，故“先提交 task 再写台账”的崩溃窗口可由重试收敛（`module.go:74-93,149-156,180-215`）。
- **行为差异待确认**：① 旧无 batch 无 key 每次新建；绿地无 batch 无 key 用 `workbench:auto:<hash>`（`module.go:154-156`），相同内容会被去重；② 旧 preset 的 `promptTemplate` 只写进快照，不参与实际 prompt（`tasks.go:228-235`）；绿地 `module.go:136-144` 会用 `{{prompt}}` 替换/补全 prompt。两者均为 PR13 未逐条点名的行为变化，见 §8。
- **批次边界**：前端逐槽串行提交、遇错即停、保留已成功槽位回执（`distilled/04` §一.2）；服务端每个任务独立校验/扣费，批次不是原子事务；batch 的 `count` 只作展示与合法性判断，不聚合计费（`tasks.go:32-38`）。

## 3. 文件地图（按角色聚类）

| 文件 | 角色 | 迁移判断 | L2 |
|---|---|---|---|
| `service.go` | 目录服务门面：公开/管理读、工具/预设 CRUD/发布、资源校验、审计、媒体签名、规范化与 DTO | 保留并重写 | [service.go.md](../L2/workbench/service.go.md) |
| `catalog.go` | 工具/预设输入契约模型、解析、规范化、分类白名单、资源引用收集（纯规则） | 保留并重写（🛠️ 去 ecommerce 分类） | [catalog.go.md](../L2/workbench/catalog.go.md) |
| `catalog_views.go` | 目录读模型投影（ToolView/PresetView/InputContractView/ResultExampleView） | 收敛合并 | [catalog_views.go.md](../L2/workbench/catalog_views.go.md) |
| `tasks.go` | 任务请求模型 + `ResolveTask`（工具/预设/模型/参数/参考/槽位/批次/快照/操作推导） | 保留并重写（去 ecommerce、去 creationplatform） | [tasks.go.md](../L2/workbench/tasks.go.md) |
| `seed.go` | 内置工具/预设种子（embed/确定性 ID/只插缺失/校验/模板） | 保留并重写（🛠️ 重定 seed 分类） | [seed.go.md](../L2/workbench/seed.go.md) |
| `platform_request.go` | 旧平台参数别名、metadata 合并、`ecommerceProjectId`、slotKey 回填 | 改判修订（去 ecommerce/platform；保留映射语义） | [platform_request.go.md](../L2/workbench/platform_request.go.md) |
| `features.go` | 自持 `FeatureGate`/`FeatureGateFunc`/`requireCatalogFeature` | 改判修订（迁 governance 端口） | [features.go.md](../L2/workbench/features.go.md) |
| `project_views.go` | 分页/总览指标/资产 facet/镜头引用/按单元过滤任务的纯投影 | 保留并重写（归属待定） | [project_views.go.md](../L2/workbench/project_views.go.md) |

## 4. 主要业务流程（编号步骤）

### 4.1 启动播种内置目录

1. `cmd/server/bootstrap/prepare.go:33` 调 `workbench.New(repo,nil,nil).EnsureBuiltinCatalog()`（空 admin/access/gate，仅 seed）。
2. `EnsureBuiltinCatalog` → `builtinCatalog()`：解析 embed 的 `seed/catalog.json`（非空、key 唯一、Focus/InputOne 非空）→ 每个 entry 生成工具（`sortOrder=1000+index*10`、version=1、enabled、capability/guide 固定生成）与 3 个预设（版本 1、enabled）。
3. 在 `repo.Transaction` 中逐个 `CreateWorkbenchToolIfMissing` / `CreateWorkbenchPresetIfMissing`；**只补缺失，不改已有**（管理员编辑/版本/启用态保留）。失败整事务回滚（`seed.go:34-52,54-101`）。
4. 确定性 ID：`uuid.NewSHA1(NameSpaceURL,"yingce/workbench/"+key)`；工具 key=`tool/<key>`、预设 key=`preset/<key>/<variant>`（`:83,91-93,99-101`）。
5. 重复启动幂等（测试 `seed_test.go:TestEnsureBuiltinCatalogIsRepeatableAndPreservesAdminState`）；首次启动后公开目录 image/video 均有工具且每工具 3 个 enabled 预设（`seed_test.go:9-40`）。

### 4.2 目录管理写与公开读（含失败）

1. 管理员：`CreateTool/UpdateTool/SetToolEnabled`、`CreatePreset/UpdatePreset/SetPresetEnabled` → `requireAdmin(actor)`（缺 `admin` 或门拒绝→错误/403）（`service.go:173-365`）。
2. 规范化：`normalizeTool`（kind/分类白名单/长度/排序/JSON 对象/InputContract 规范化/写回 capability·guide）；`normalizePreset`（必填/长度/排序/JSON 对象）（`:485-557`）。
3. 资源校验：图标/封面必须是当前管理员 ready 的 image；slot 封面/示例按期望 kind；否则 400（`:411-439`）。
4. 预设：`normalizeToolPresets` 上限 50、强制归属当前工具、已有 ID 必须属于该工具、保留 CreatedBy/CreatedAt/Version、Version+1（`:373-409`）；工具与预设用 `SaveWorkbenchToolWithPresets(item,presets,true)` 原子保存（`:214-216`）。
5. 审计：`AppendAudit(actor, action, "workbench", id, summary, data)`；动作 `workbench_tool.create/update/publish`、`workbench_preset.create/update/publish`（`:217-218,250-252,277,297,324,347`）。**审计失败会返回错误但写已发生**（无补偿，见 §6）。
6. 公开读：`PublicTools(kind)` → `validKind` → `requireCatalogFeature(kind)`（缺 gate 503）→ `repo.WorkbenchTools(kind,true)` → `WorkbenchEnabledPresetsForTools` → `toolView` → `attachToolMedia`（icon/cover 签名失败整读失败；slot/example 签名失败忽略）；返回 `{"tools":[...]}`（`:145-171,441-483`；`handler/workbench.go:47-59`）。
7. 管理读：`AdminTools(actor,kind?)` → admin → 全部工具（enabled/disabled）→ 每个工具全部预设 → 视图清空 IconURL/CoverURL（`:173-195`）。
8. 失败路径：非管理员/外来资源/错 kind/缺工具/预设不属于当前工具/冲突 → 4xx（`service.go`、`service_test.go`）；`UpdateTool` kind 变更→400 `"工具类型创建后不可更改"`；`UpdatePreset` 改 ToolID→400 `"预设所属工具不可更改"`。

### 4.3 用户提交工作台任务（旧真实链路，含平台透传与 ecommerce）

1. `POST /api/workbench/tasks`：`currentUser` → 读 runtime policy 并做 `"tasks:"+user.ID` 限流（`TaskCreatePerMinute`/min）→ 16MB 限制 → 解码 `TaskInput` → `idempotencyKey` 为空则取 `Idempotency-Key` 头 → `ports.Tasks.CreateWorkbenchTask(user.ID, req, traceID, requestID)`（`handler/workbench.go:17-44`）。
2. `CreateWorkbenchTask`（`creationplatform/application/workbench.go:14-48`）：
   - `projectID = trim(req.EcommerceProjectID)`；非空则 `RequireOwnedEcommerceProject(userID, projectID)`（`:18-23`）——🛠️ 退役。
   - `RequireTaskGenerationFeaturesRaw(userID, projectID, "canvas_"+kind, "", kind, nil)`：功能开关/任务特性准入（`:24-26`）。
   - `kind` 必须 image/video；否则 400（`:27-29`）。
   - `ResolveWorkbenchTask` → `workbench.New(repo,nil,nil).ResolveTask(userID, req)`（`workbench_adapter.go:69-74`）。
   - `workbenchTaskRequest`：`workbenchPlatformRequest`→`PlatformParameters` + refs + `cp.ModelSelection` + `cp.BusinessRef{Application:"ecommerce", ProjectID, ObjectType:"workbench_"+kind, ObjectID:toolID}` → `PlatformTaskRequestRaw` 生成 `TaskRequest` → `ApplyMetadataAndSlots(input, projectID, req, resolved)` 合并 metadata、写 `ecommerceProjectId`、回填 `slotKey` → 设 `ProjectID/RequestID/WorkbenchKind`、`RouteKind`（有 logicalModelId→`logical_model`，否则 `system_channel`）、补 `Model`（`:60-121`）。
   - 组装 `ResolvedSubmission`（Business 仍是 ecommerce；`:38`）；batch 合法→key `workbench:<batchID>:<index>`、Business.ProjectID=batchID、OperationID=`<batchID>:<index>`；否则显式 key→`workbench:req:<key>`、OperationID=key（`:40-45`）。
   - `SubmitResolved(submission)`（`:46`）→ 指纹/幂等查重/准备（解析模型/路由/配额/计费预留）/提交（写 task + PlatformSubmission + 账单）/回放；同 key 同指纹返回原 task，异指纹冲突；返回 task。
3. `ResolveTask` 内校验顺序（`tasks.go:88-237`）：`workbench` 范围一致 → `validKind` → 工具/预设（仅 enabled，kind 匹配）→ 提示词必填（无工具或工具要求）→ 模型选择/敏感键 → idempotency 长度 → refs ≤20 → 参数白名单 → batch 规则 → 逐 ref 归属/ready/kind/role/首尾帧唯一 → 工具能力参考类型/槽位校验 → 操作推导（image `"image"`；video 角色感知；`TaskType="canvas_"+kind`）→ metadata/workbench 快照 → input + reference 分组。
4. 失败：Resolve 校验失败→400（BadAuthRequest）；feature/存储/配额/权限失败→对应 4xx/5xx（由 platform 映射）；同幂等键异指纹→409 `idempotency_conflict`（`handler/task_idempotency_routes_test.go:196-199`）；批次槽位失败→前端 `break` 保留已成功回执。
5. **平台透传核对**：`workbench` 包内**没有** `PlatformSubmission`/`SubmitResolved` 符号；`platform_request.go` 只被 `creationplatform/application/workbench.go` 调用（`:74,93`）。即“旧的平台请求/PlatformSubmission 透传”确实存在，但发生在 creationplatform 应用层；workbench 只是把数据整理给它，并带上 ecommerce `BusinessRef`/`ecommerceProjectId`。绿地必须整条删除并用 `task.SubmitForPrincipal` 取代。

### 4.4 批次提交与重放（旧 vs 新）

1. 前端对一次批量生成（最多 20 个槽位）逐槽串行提交；每个请求带相同 `batch.id`、各自 `index` 与相同 `count`（`distilled/04` §一.2）。
2. 服务端每槽：`ResolveTask` 校验 batch 合法；`metadata.workbench.batch` 记快照；随后以槽位 key `workbench:<batchID>:<index>` 提交。
3. 重放：同 key + 同指纹 → `SubmitResolved` 回放已存在 task（不重复建任务/不重复冻费，`generation_runtime_rules.go:84-109`）；同 key + 异指纹 → 冲突 409（`handler/task_idempotency_routes_test.go:117-199` 以非 batch 的显式 key 覆盖同一语义）。
4. 普通（非 batch）显式 `idempotencyKey` → `workbench:req:<key>`；无 key → 旧 `auto:<newID>`（不幂等）；绿地改为 `workbench:auto:<hash>`（内容去重，见 §2.3/§8）。
5. 绿地：`workbench_submissions` 记录每槽 `(user,batchID,index,taskID,tool,preset,request_hash,batch_count,created_at)`；先查台账决定重放/冲突，再提交 task，再 `SaveSubmission`（`SaveSubmission` 返回 `(saved, created)`，并发时按同 task 判重放、异 task 判冲突）；并发/崩溃由 task 幂等键与唯一约束收敛（`module.go:74-93,149-215`；`migrations/00010_workbench.sql`）。

### 4.5 读路径：任务历史与项目视图

1. `GET /api/workbench/tasks`：`currentUser` → `parsePositiveQueryInt(pageSize, 50)`（非正/非法→400）→ `WorkbenchTasks(user.ID, kind, activeOnly, limit)`（`handler/workbench.go:60-77`）。
2. `WorkbenchTasks` 经 `Workbench` 适配器 → `TasksWithOptions(userID, TaskListOptions{Limit, ActiveOnly, WorkbenchKind})`（`creationplatform/application/workbench_adapter.go:76-85`）；不直接读 task 表、不回写。
3. 项目视图（`project_views.go`）是纯投影：分页、总览指标、资产 facet、镜头引用组装（缺版本/缺资产两种错误）、按章/镜过滤任务。它们由项目/分镜/资产读侧调用，不涉及 workbench 工具/预设/批次。
4. 绿地：`modules/workbench/views.List(ctx, principal, limit, offset)` 通过 `api.Store.ListSubmissions` + `api.Tasks.Snapshot` 组装 `TaskItem{Submission, Task}`；`store` 拥有台账，`task` 拥有快照（`greenfield` `views/` 契约：不反向拉写核）。

## 5. 包与包之间的连接（Connections）

**入边（谁用 workbench）**
- `internal/handler/workbench.go:12,17-80,82-208`（路由/管理路由/DTO 解码/限流/16MB）；`internal/handler/workbench_ports.go:9-27`（`WorkbenchCatalogPort`/`WorkbenchTaskPort`/`WorkbenchPorts`）；`internal/handler/domain_ports.go:79`。
- `cmd/server/domain_routes.go:136-142`：`workbench.New(repo, admin, svc, FeatureGateFunc(...))` 作 Catalog，`svc.CreationGeneration` 作 Tasks。
- `cmd/server/bootstrap/prepare.go:33`：启动 seed。
- `internal/creationplatform/application/workbench.go:11,14-121`：调 `workbench.TaskInput/TaskResolution/ValidTaskBatch/KindImage/KindVideo/PlatformParameters/ApplyMetadataAndSlots`；`workbench_adapter.go:69-74` 调 `workbench.New(...).ResolveTask`。
- `internal/creationplatform/application/workbench_adapter.go:13-16,47-66`：`RequireOwnedEcommerceProject`/`RequireTaskGenerationFeaturesRaw` 的 ecommerce gate 端口。
- 测试：`handler/task_idempotency_routes_test.go:117-199`、`handler/ecommerce_feature_routes_test.go`、`service_test.go`、`tasks_test.go`、`seed_test.go`、`project_views_test.go`、`features_test.go`、`platform_request_test.go`。

**出边（workbench 依赖谁）**
- `repository.Repository` + `model.*`（workbench_tools/presets/resources/project_units/shots/assets/tasks…）——直连，旧病灶。
- `creationplatform`：`cp.ReferenceGroupKey`、`cp.ReferenceResource`、`cp.DeriveVideoOperation`、`cp.TaskType`、`cp.Capability`（`tasks.go:10,220,236,244`）；`cp.GenerationRequest/ModelSelection/BusinessRef/ContractVersion`（经 application 层）。
- `kernel`（`NewID`/`BadAuthRequest`/`NewAppError`/`StringValue`）、`logicalmodel.DecodeStateJSON`（经创建链）。
- `uuid.NewSHA1`（seed）；`generation`/`provider` 不直接在 workbench 包内。
- 管理治理相关：`AdminGate`/`ResourceAccessIssuer`/`FeatureGate` 旧接口由 cmd 注入（`domain_routes.go:136-142`）；绿地为 `audit/api`、`assets/api`、`policysettings/api` 端口。
- 任务提交：旧 `creationplatform → task/billing`；绿地 `workbench api.Tasks` → `assembly` 适配 `capability/task/api.SubmitForPrincipal`（consumer `workbench`，target `workbench:{userID}`）。

**数据所有权与跨界载体**
- 旧 `.go` 只见 `model.WorkbenchTool/WorkbenchPreset/Resource/Task/...`；绿地 workbench 拥有 `workbench_tools`、`workbench_presets`、`workbench_submissions`；`tasks/task_control_bindings/task_idempotency` 归 `task`；`billing_orders` 归 `billing`；资源/文件归 `assets`；审计归 `audit`；功能开关归 `policysettings`。
- 跨界载体：旧 `TaskInput/TaskResolution/TaskRequest/PlatformSubmission/BusinessRef`；绿地 `api.TaskSubmission/TaskHandle/TaskView/TaskItem` 与 `workbench_submissions`（只存 opaque task_id、不存 task 状态）。

**给 02 连接图的边**
1. `handler → workbench（目录读/管理写/任务解析）`。
2. `workbench → assets（资源归属/签名） + audit（审计） + policysettings（功能开关）`（绿地为 governance 端口）。
3. `workbench → task（SubmitForPrincipal / Snapshot，经 assembly 的 api.Tasks 端口）`；`workbench → billing` 不直连（由 task 事务内预留/结算）。
4. `workbench → workbench store（workbench_tools/presets/submissions）`。
5. `creationplatform/application → workbench.ResolveTask`（旧，必须删除的边）。
6. `workbench → ecommerce gate`（旧，必须删除）。

**时序**：seed 在启动、服务开始前；提交时解析→开关/资源校验→task 提交（计费预留/路由）→台账写入；批次槽位逐个独立提交（非原子）；读视图 after task snapshot。

## 6. 旧实现的架构病灶（反思：反面教材，逐条有证据）

1. **ecommerce 硬编码（必须清零）**：`TaskInput.EcommerceProjectID`（`tasks.go:16`）；`platform_request.go:50-52` 写 `metadata["ecommerceProjectId"]`；`catalog.go:142` 分类白名单含 `"ecommerce"`；`seed/catalog.json:3-93` 等数十条 `categoryId:"ecommerce"`；`creationplatform/application/workbench.go:38,117-120` 构造 `BusinessRef{Application:"ecommerce"}`；`workbench.go:18-23` + `workbench_adapter.go:47-56` 的 `RequireOwnedEcommerceProject`。危险：违反 PR13 `distilled/04` §三.1 与 `greenfield/04` §2.2 硬门禁（零 ecommerce 字段/门面）；即便删了字段，seed/分类里仍会复活“电商”语义。
2. **旧 workbench 的唯一提交路径是 creationplatform 的平台请求/PlatformSubmission，而非直接 task 控制面**：`workbench.go:38-46` 构造 `ResolvedSubmission`+ecommerce BusinessRef 后 `SubmitResolved`；`SubmitResolved` 落 `PlatformSubmission`（`generation_runtime_rules.go:76-130`）；`workbench` 包内无 `SubmitForPrincipal`、无直接 task 写面。危险：`PlatformSubmission` 双表双真相与 ecommerce `BusinessRef` 都会被绿地删除（TSK-02、`distilled/04` §三.3）；workbench 必须重建为直接 `task.SubmitForPrincipal`。
3. **自持 gate + 直穿 repository**：`Service` 字段 `repo *repository.Repository`、`admin AdminGate`、`access ResourceAccessIssuer`、`features FeatureGate`（`service.go:21-43`）；`features.go:5-18` 自定 `FeatureGate`；`domain_routes.go:136-142` 注入 `FeatureGateFunc`（映射到 `platform.FeatureImageWorkbench/VideoWorkbench`）与 `admin`、`svc` 资源签名；`seed.go:39` 直接 `repo.Transaction`；`tasks.go:104,159` 直接 `repo.WorkbenchToolAndPreset/ResourceForUser`。危险：PR13 §三.4 明确 `governance/` 只允许消费 audit/assets/policysettings 端口、**禁止自持** `AdminGate`/`ResourceAccessIssuer`/`FeatureGate`；旧结构无法独立测试、无法多实例、权限边界散落。
4. **TaskType/Operation/ReferenceGroupKey 依赖待拆除的 creationplatform**：`tasks.go:236` `cp.TaskType(cp.Capability(req.Kind))`、`:244` `cp.DeriveVideoOperation`、`:220` `cp.ReferenceGroupKey`。危险：`creationplatform` 退役（`distilled/04` §三.3）后这些调用无处可去；绿地必须调 `task.TypeForCapability`（TSK-03）与 `generation` 的 GEN-01/02 参考角色/解析/去重键（`greenfield/04` §1.4），不能再造第二份。
5. **解析/签名/审计的失败语义不一致**：`parseCatalogConfig` 对 `inputContract/resultExample` 报错却静默忽略 `searchKeywords/surfaces/recommended/recommendationOrder/inputHint` 的非法值（`catalog.go:59-70,77-79`）；`toolView` 忽略解析错误（`catalog_views.go:20`）；`attachToolMedia` 对 icon/cover 失败中断，对 slot/example 失败静默忽略（`service.go:445-481`）；审计在写成功后执行，失败返回错误但不回滚（`service.go:214-219,247-252`）。危险：坏配置可入库并在读时静默降级；同一批量请求部分签名失败时客户端看到不一致结果；审计缺账/脏数据。绿地应写入时严格拒坏配置、读写一致，并明确审计失败策略（同事务或明确不回滚）。
6. **`ResolveTask` 把“校验 + 快照 + 派生”混在返回结构**：`TaskResolution` 携带 `TaskType/Operation/Input/Parameters/...`（`tasks.go:75-86,236`），`metadata.workbench` 又存一份快照（`:174-235`），`parameters` map 被两个地方共享引用（`:188`）；预设 prompt 只记快照、不进实际 prompt（`:228-235`）。危险：快照不可变性与“实际提交内容”可能漂移；绿地应把“提交命令 + 冻结快照”分离，参数深拷贝，prompt 模板语义显式决定（❓）。
7. **批次幂等寄生在 creationplatform 的 `PlatformSubmission`**：本应属于 workbench 的 `(user,batch,index)` 台账在旧 workbench 里**没有表**；靠 application 层改 `Submission.Key` 与 `Business.ProjectID/OperationID`（`workbench.go:40-45`）+ `PlatformSubmission` 的唯一键（`(user_id, application, idempotency_key)`）+ fingerprint 实现。危险：拆 creationplatform 时该语义会丢失；绿地在 workbench 自持 `workbench_submissions`（PR13 §2.2 已定），并让 `task` 的幂等键 `workbench:<batchID>:<index>` 协同。
8. **`project_views.go` 项目/分镜/资产投影塞进 workbench**：依赖 `model.ProjectUnit/ShotAssetReference/AssetVersion/AssetRepresentation`（`:4,85-199`），7 个测试都是纯函数；与工具/预设/提交无直接关系。危险：workbench 成为“项目域读模型”的宿主，域包膨胀、依赖项目域实现；PR13 §2.2 虽把“项目视图投影”列入 `views/`，但对象归属应经 `api` 或归项目/资产域（❓裁决）。
9. **模型选择/参数校验与 provider 契约耦合松散、安全边界偏窄**：`containsSensitiveURL` 只按键名（`api_key/apikey/authorization/headers/baseurl/base_url/url`）判断（`tasks.go:358-378`），不检查字符串值；model config 只保留 `mode/model/channelId`（`:347-351`），模型可用性/渠道归属依赖后续 admission；`minTextReferences` 只用于 prompt 必填（`:439-445`），不计数文本参考。危险：键名变体可能漏；文本参考约束名不副实。绿地应输入 schema 化并补值级校验/明确语义。
10. **`Service` 的构造与职责过宽**：`New(repo, admin, access, features ...FeatureGate)` 可变参数可选 gate、repo 可为 nil（`service.go:37-43`）；537 行里同时是 DTO 仓库、目录用例、资源校验、媒体签名、规范化、审计门面；`EnsureBuiltinCatalog` 靠 `New(repo,nil,nil)` 空依赖调用（`prepare.go:33`）。危险：边界/生命周期不清，单测靠 constructor 允许 nil 绕过；绿地拆 `module.go` + `catalog/governance/store/views/batch` 子包，依赖必填、构造期失败。

**旧仓里做对了什么（必须继承）**
- 批次规则与“仅分组、不参与调度/准入/计费”的定性（`tasks.go:32-54`）；幂等冲突语义“同槽同请求回原任务、改请求体冲突”（`handler/task_idempotency_routes_test.go:117-199` 覆盖同键同体/异体）。
- 工具/预设目录的硬边界：kind/分类/长度/排序/槽位/参考类型/数量/必填（§2.2）；资源必须管理员所有且 ready、kind 匹配（`service.go:411-439`）。
- 快照：解析时记录 tool id/name/version、preset id/name/version/prompt、batch、references（`tasks.go:188-235`）——历史任务可追溯当时工具/提示词版本。新建照搬，但需不可变拷贝。
- 无工具也可提交、系统渠道可只有 channelId+model（`service_test.go:163-215`）；`preset` 无工具拒绝；工具启用/下线与预设启用/下线分离。
- seed 幂等且不覆盖管理员编辑；确定性 ID；只插缺失（`seed.go:34-52`；`seed_test.go:42-100`）。
- 公开只读 enabled、管理读全量、公开签名/管理不签名（`service.go:145-195`）。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 目标形态（PR13 §2.2 锁定）

```text
modules/workbench/
├── api/                 # Service/Principal/TaskRequest/Batch/Reference/Tool/Preset/Submission/TaskItem/TaskSubmission/TaskHandle/TaskView + Deps 端口（Store/Tasks/Access/Resources/Features/Audit）
├── module.go            # 唯一 New(api.Deps)；Submit/ListTools/ListPresets/Save*/Delete*/ListTasks 用例
├── facade.go            # 仅别名+常量
├── batch/               # Validate(Batch) 与 Decide(existingHash, hash)（幂等/冲突纯逻辑）
├── catalog/             # 工具/预设目录 CRUD、推荐序、InputContract/ReferenceSlot 校验、Resolve（纯逻辑+store 端口）
├── views/               # 画廊列表/项目视图投影，不反向拉写核
├── governance/          # 仅消费 audit/assets/policysettings 端口：RequireAdmin/CheckReference/Feature/Record；不自持 gate
├── store/               # SQL：workbench_tools/workbench_presets/workbench_submissions（部分唯一索引）
└── surface/http/        # /api/workbench/* 与管理端路由（薄投影；不写业务规则）
```

`api.Deps` 端口（`api/deps.go`）：`Store`（List/Save/Delete Tool、Preset、`SubmissionByBatch`/`SaveSubmission`/`ListSubmissions`）、`Tasks`（`Submit(ctx, principal, TaskSubmission) (TaskHandle,error)`、`Snapshot(...)`）、`AccessGate`、`ResourceGate`、`FeatureGate`、`AuditSink`、`Now`、`NewID`；`assembly` 分别用 identity/assets/policysettings/audit/task 实现（现有绿地 `backend/modules/workbench/api/deps.go`、`module.go` 已按此落地）。

### 7.2 表与所有权（`migrations/00010_workbench.sql`）

- `workbench_tools(id, kind, category_id, name, subtitle, description, icon_resource_id, cover_resource_id, sort_order, capability_json, guide_json, enabled, version, created_by, updated_by, created_at, updated_at)`；索引 `(kind, sort_order, created_at)`。
- `workbench_presets(id, tool_id, name, summary, prompt_template, default_params_json, sort_order, enabled, version, created_by, updated_by, created_at, updated_at)`；索引 `(tool_id, sort_order, created_at)`。
- `workbench_submissions(id, user_id, batch_id, batch_index, batch_count, task_id, tool_id, preset_id, request_hash, created_at)`；**部分唯一索引** `(user_id,batch_id,batch_index) WHERE batch_id<>''`（批次槽位幂等）与 `task_id WHERE task_id<>''`（一个任务只属一条台账）；索引 `(user_id, created_at DESC)`。无跨域 FK（G6）；task/billing/assets/audit 各自拥有其表，workbench 只存 opaque `task_id`/`resource_id`。

### 7.3 必须保留 / 必须重写 / 必须丢弃

- **保留（业务内核）**：§2.2 全部阈值；批次规则与“仅分组”；同槽同请求重放回原任务、异请求体冲突；参考 ≤20/归属/ready/kind/首尾帧唯一；槽位 required/min/max/mediaType；参数白名单与数值/字符串/布尔边界；模型必须系统目录且禁浏览器凭据；工具/预设版本与快照；kind 不可改、预设不跨工具；资源管理员所有/ready/kind；seed 只插缺失+确定性 ID；公开/管理读差异；无工具可提交、系统渠道可选。
- **必须重写**：提交改 `task.SubmitForPrincipal`（`api.Tasks` 端口由 `assembly` 适配）；`TaskType` 用 `task.TypeForCapability`、参考/操作推导用 `generation` GEN-01..03；幂等/冲突落 `workbench_submissions` + `batch.Decide`；治理经 `governance` 端口；`store` SQL 端口；`governance` 不持 gate；DTO 用 `api` 类型；时钟/ID 注入；审计与写操作的原子性策略明确；错误分类进 `api/errors`（`ErrBatchConflict`/`ErrInvalid`/`ErrNotFound`…）。
- **必须丢弃**：`EcommerceProjectID`、`metadata.ecommerceProjectId`、ecommerce `BusinessRef`、`RequireOwnedEcommerceProject`、分类 `"ecommerce"` 与其 seed 数据、`PlatformParameters/ApplyMetadataAndSlots/platform_request` 旧平台桥、`creationplatform` 的 `TaskType/DeriveVideoOperation/ReferenceGroupKey` 调用、自持 `FeatureGate/AdminGate/ResourceAccessIssuer`、`project_views.go` 中直引 `model.*` 的跨域投影（移入 `views` 且经 `api` 或归项目/资产域）。

### 7.4 装配与验收

- `assembly/workbench.go`（PR13 §2.3）用用例私有 deps 装配 identity/assets/billing/audit/policysettings/channeladmin/logicalmodel/protocol/provider/generation/task/workbench，不建 `Host`/全局 container。workbench 的 `api.Tasks` 适配器调用 `task.SubmitForPrincipal`（consumer `workbench`、target `workbench:{userID}`；授权经 `taskadapters.TargetAuthorizer`）；工作台不直接调用 billing。
- `api/contracttest.Run` 覆盖 `api.Service`；`store` 用真实 SQLite 跑 `migrations.Apply` 验部分唯一索引并发/重放；`batch`/`catalog`/`views` 纯逻辑单测；`surface/http` 验 4xx/冲突码与 DTO。
- 必须回归的用例：① batch 边界表（id 7/8/64/65、非法字符、count 0/1/20/21、index -1/0/count-1/count）；② 同批同序同请求重投→同 task ID/replayed；改 prompt/tool/preset/parameters/references→冲突且不留第二条台账；并发两请求只成功一条；③ 无 batch 的幂等键重放/冲突（及是否保留无 key 去重，待定 ❓）；④ 参考/槽位/参数/模型/首尾帧负例；⑤ 管理权限/外来资源/非 ready/错 kind/kind 不可改/预设错父/50 条上限；⑥ 公开读 gate 拒绝、enabled/disabled 差异；⑦ seed 幂等、管理员编辑保留；⑧ seed/分类 schema 无 `ecommerce`；⑨ GET tasks 只返回自己的台账 + task 快照；⑩ 全仓 grep `ecommerce`/`ecommerceProjectId`/`RequireOwnedEcommerceProject` 在 workbench/assembly 为 0（`greenfield/04` 验收硬门禁）。
- 推荐顺序：a) 先 `batch`+`store`（00010 唯一索引）+`workbench_submissions` 幂等/冲突；b) `catalog`（模型/校验/CRUD/seed 重定分类）+ `governance` 端口；c) `module.Submit` 接 `api.Tasks`（task 提交 + 台账）；d) `views.List` + `surface/http`；e) `assembly/workbench.go` + E2E（提交生图/异步视频→worker→轮询→结算→Snapshot）；f) 清理 ecommerce 与旧平台残留（旧仓只读，文档/守卫层面登记）。

## 8. 开放问题 / 冲突 / legacy-main 对照

- **legacy-main 对照**：`legacy-main/backend/internal/workbench` 只有 5 个非测试 `.go`：`catalog.go`、`project_views.go`、`seed.go`、`service.go`、`tasks.go`（无 `catalog_views.go`、`features.go`、`platform_request.go`；已核实无 `taskadapters`）。`tasks.go` 的 `ValidTaskBatch`/`MaxTaskBatchCount`/`EcommerceProjectID` 与 `catalog.go:142` 的 ecommerce 分类与 pr10 相同 → 批次/分类/ecommerce 语义是两条线共有，不是 pr10 独有；`workbench_submissions` 新表与 `taskadapters` 则只在 pr10/绿地设计中出现。
- ❓ **分类 `ecommerce` 的替代 taxonomy**：删除 `"ecommerce"` 后，原 `product-*`、`fashion-*`、`beauty-*` 等大量工具（`seed/catalog.json`）要映射到哪个分类（`product`？`short-video`？`scene`？）？`seed.go:121` 的 `key=="product-hero-motion"` 推荐例外与 `index<12` 排序是否调整？需要产品/主控给出映射表；否则 seed 会全被新白名单拒绝或大批工具丢失分类。
- ❓ **旧无 batch 无 key 的提交语义 vs 绿地内容哈希去重**：旧 `creationplatform` 无 key→`auto:<newID>`（每次新建，`generation_runtime_rules.go:84-87`）；绿地 `module.go:154-156` 用 `workbench:auto:<hash>`（相同内容去重）。这是行为变化，PR13 §2.2 未点名；需确认是否有意。
- ❓ **预设 prompt 模板语义**：旧 `tasks.go:228-235` 只把 `preset.PromptTemplate` 记进 metadata/快照，实际 `prompt` 仍是用户输入；绿地 `module.go:136-144` 会 `{{prompt}}` 替换或在 prompt 为空时套模板。需确认是否作为新规则（若沿用旧语义则需改回并保留快照）；同时确认 `workbenchPresetPrompt` 以何种字段进入新快照（旧字段名 `workbenchPresetPrompt`/`workbenchPresetVersion` 是否要兼容）。
- ❓ **`workbench_submissions` 是新表**：旧 workbench 无此表，批次幂等寄生 `PlatformSubmission`；绿地新表 `(user_id,batch_id,batch_index)` 唯一（`batch_id<>''` 部分索引）与 `task_id` 唯一。需确认非 batch 的显式幂等键是否也写台账（当前 `module.go` 仅在 batch 分支查台账，非 batch 依赖 task 幂等）；以及历史批次数据是否需要迁移（否则旧批次重投会新建任务）。
- ❓ **`minTextReferences` 语义**：旧只校验 0..20 并用于“有文本参考→要求 prompt”（`toolRequiresPrompt`），准入时不统计文本参考数量（`tasks.go:380-445`）；绿地 `catalog`/`module` 是否补上按文本参考计数校验？若不补，应把字段语义写清为“提示词必填的替代条件”。
- ❓ **`referenceKinds` 与 `inputContract.slots` 的关系**：旧允许 `slots` 为空时跳过槽位校验（legacy 无槽位工具仍可提交任意 kind 参考，`tasks.go:408-415`；测试 `TestValidateTaskCapabilitiesLegacyWithoutSlots`）；绿地是否要求所有工具都有 slots，或继续兼容无槽位？这决定旧 seed/工具能否继续提交。
- ❓ **`project_views.go` 的归属**：`ProjectUnit/ShotAssetReference/AssetVersion/AssetRepresentation` 是项目/分镜/资产域对象，PR13 只把“项目视图投影”放进 `views/`。是由 `modules/workbench/views` 经 `api` 消费项目/资产读端口，还是应归 `modules/project`/`assets`？需主控裁决；本套按“保留并重写，归属待定”记录。
- ❓ **管理资源必须“管理员自己所有”**：`ResourceForUser(adminID, id)` 要求资源属于当前管理员（`service.go:411-439`）；如果管理员 A 建的工具要由管理员 B 编辑/启用，资源校验会失败。绿地是否改为“管理员可引用公共/任意 ready 资源”或保持 owner 限制？需确认。
- ❓ **审计与写操作的事务关系**：旧写成功后审计，审计失败→接口报错但不回滚（`service.go:214-219,250-252`）；绿地是让两者同事务（审计失败回滚业务写）还是接受最终一致？需定；`api.Deps` 现有 `AuditSink` 单独端口，倾向后置但应明确失败策略。
- ❓ **seed 的 `recommended` 规则与稳定 ID**：`builtinCatalogID` 基于 `yingce/workbench/tool/<key>`；若去 ecommerce 时改 key，已有 DB 中管理员编辑过的记录会以新 ID 重复插入（`CreateIfMissing` 只按 ID 判缺）；需要 key 保持或迁移方案。
- **与圣经的冲突/已裁决**：旧 `BusinessRef{Application:"ecommerce"}`/`ecommerceProjectId`/`RequireOwnedEcommerceProject` 与 `ecommerce` 分类/seed 一律 🛠️ 按 `distilled/04` §三.1、`greenfield/04` §2.2 清零，不得以“旧代码/旧 seed 如此”为由保留；旧平台透传（`PlatformSubmission`/`SubmitResolved`）随 `creationplatform` 一并退役（`distilled/04` §三.3）。旧 `workbench` 的 `TaskType="canvas_image"` 是旧命名，绿地须以 `task.TypeForCapability` 为准（TSK-03），不可自行拼。
- **范围/证据缺口**：`seed/catalog.json` 是 `.go` 之外的 embed 资产，不在 42 文件 L2 范围但直接影响 `seed.go` 与分类白名单；本套只在 L1/L2 提及，未逐条拆 JSON。旧表 DDL 不在本域 `.go` 内（由 `model`/迁移脚本定义），本套依据模型字段名与绿地 00010 给出映射，未核旧迁移的索引。旧 `Workbench` 的 ecommerce 准入/权限细节在 `creationplatform` 与 bootstrap（超出本域 L2），本套只引用调用点。
