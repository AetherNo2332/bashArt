# `tasks.go`

> 域：workbench · 角色：工作台任务请求模型与解析校验（工具/预设/参考/批次/模型/参数→任务输入快照） · 迁移判断：保留并重写 · 代码量：约 425 行

## 1. 角色（承担什么）

定义 `TaskInput/TaskBatch/TaskReference/TaskResolution` 等请求模型，并实现 `Service.ResolveTask(userID, req)`：校验范围字段、工具/预设、提示词、模型选择、参数白名单、参考素材归属/角色/槽位、批次规则，产出带 `TaskType/Operation` 与完整快照 metadata 的 `TaskResolution`。**不创建任务、不写库**（创建在旧 `creationplatform/application/workbench.go`；本文件 `TaskBatch` 注释明确批次“不参与调度、准入和计费；每个任务仍各自校验与扣费”，`:32-38`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 请求模型（`:15-73`）：`TaskInput{EcommerceProjectID(🛠️退役), Kind, ToolID, PresetID, Workbench, Prompt, Model, LogicalModelID, ChannelID, ModelChoice, Parameters, References, Batch, IdempotencyKey}`；`TaskWorkbench{Kind,ToolID,PresetID}`；`ModelChoice{LogicalModelID,UserChannelID,ModelName}`；`TaskReference{ResourceID,Kind,Role,SlotKey}`；`TaskResolution{TaskType,Operation,Input,Parameters,Prompt,Model,LogicalModelID,ChannelID,Tool,Preset}`（`:56-86`）。
- ✅ **批次规则** `MaxTaskBatchCount=20`；`ValidTaskBatch(id,index,count)`：`len(id)` `8..64`；`count` `1..20`；`index` `0..count-1`；id 每个 rune 只能是 `[A-Za-z0-9_-]`（`:40-54`）。测试/调用点：`ResolveTask` 校验失败→`"批量生成分组字段无效"`（`:136-142`）。批次仅作为 `metadata.workbench.batch = {id,index,count}` 快照，不参与准入/计费。
- ✅ 范围一致性：若带 `req.Workbench`，其 `Kind==req.Kind`、`ToolID==trim(req.ToolID)`、`PresetID` 为空或等于 `trim(req.PresetID)`，否则 `"工作台任务范围字段不一致"`（`:88-93`）。
- ✅ 工具/预设：`validKind` 仅 image/video；`toolID` 为空但 `presetID` 非空→`"使用提示词预设前必须选择创作工具"`；有 `toolID` 时 `WorkbenchToolAndPreset(toolID, presetID, true)` 只查启用项，失败→`"工具或预设未开放"`；`tool.Kind != req.Kind`→`"所选工具与工作台类型不匹配"`；提示词 trim 后为空且（无工具或 `toolRequiresPrompt(tool)`）→`"当前工具需要填写提示词"`（`:94-114`）。**无工具也可提交**（测试 `TestWorkbenchTaskCanBeCreatedWithoutTool`）。
- ✅ 模型选择 `resolveModelInput`：`ModelChoice.UserChannelID` 非空→`"工作台暂不接受浏览器自定义渠道选择"`；`ModelChoice.LogicalModelID`/`ModelName` 与顶层同名字段冲突→拒绝；`Model` 去空格后必须非空（否则 `"必须选择一个模型"`）；`LogicalModelID` 与 `ChannelID` 都空→`"工作台任务必须选择系统模型目录中的模型"`；config=`{mode:kind, model:modelName[, channelId]}`（`:317-352`）。系统渠道模型可以只有 `channelId+model`（`:342-345`）。
- ✅ 安全：任一 `providerConfig` 递归 map 的键（小写）为 `api_key/apikey/authorization/headers/baseurl/base_url/url` → `"浏览器不能直接提交模型配置、URL 或凭据"`（`:119-124,358-378`）；只检查键、不检查字符串值内容。
- ✅ `idempotencyKey` trim 后长度 `>160`→`"幂等键不能超过 160 个字符"`（`:125-127`）。
- ✅ 参考素材：数量 `>20`→`"参考素材数量超出限制"`；每条 `ResourceID` 去空格非空且 `Kind ∈ {image,video,audio}`，否则 `"参考素材无效"`；`Role` 去空格后校验（`validReferenceRole`）：空或 `"reference"` 允许（kind=video 或 referenceKind=image）；`first_frame`/`last_frame` 只允许 kind=video 且 referenceKind=image；首帧、尾帧各最多 1 条；资源必须 `ResourceForUser(userID,id)` 存在、ready、kind 匹配，否则 `"参考素材不存在、未就绪或类型不匹配"`；输出保留资源规范 ID/kind/role/slotKey（`:128-164,310-315`）。
- ✅ 工具能力校验 `validateTaskCapabilities(tool.Kind, capability, refs)`：`referenceKinds` 非空时只允许列表内 kind（`"当前工具不支持该类型参考素材"`）；image 任务只允许 image 参考（`"生图任务只允许使用图片参考素材"`）；video 任务 image/video/audio；若 `inputContract.slots` 非空：每条 ref 必须有 `slotKey` 且在 slots 中（`"参考素材未指定有效的输入槽位"`），slot 的 `mediaTypes` 必须包含 ref.Kind（`"参考素材类型与输入槽位不匹配"`），同 slot 计数 `>MaxCount`→`"输入槽位的参考素材数量超出上限"`；全部 ref 后逐 slot 检查 `counts<MinCount || (Required && counts==0)`→`"请补齐必需的输入素材："+slot.Name`（`:380-437`）。`slots` 为空时跳过槽位校验（legacy 兼容，测试 `TestValidateTaskCapabilitiesLegacyWithoutSlots`）。
- ✅ 参数白名单 `normalizeTaskParameters`：image 允许 `size,quality,imageResolution,count`；video 允许 `seconds,ratio,resolution,generateAudio,watermark`；未知 key→`"生成参数包含不支持字段: "+key`；字符串参数必须 string、trim 后 `len<=64`、不含 `"://"`、不以 `data:` 开头，空串丢弃；整数 `count` `1..20`、`seconds` `1..3600`，接受 int/int64/有限整值 float64/json.Number，拒绝 NaN/Inf/小数/越界；`generateAudio/watermark` 必须 bool（`:247-308`）。
- ✅ 操作推导：image→`operation="image"`；video→`videoOperation(refs)`（转 `cp.ReferenceResource` 调 `creationplatform.DeriveVideoOperation`）。规则（`creationplatform/operation.go:40-64`，测试 `tasks_test.go:9-64` 11 例）：任一 video 参考→`reference_to_video`；任一 image 且 role 非 first/last→`reference_to_video`；仅 first/last frame→`image_to_video`（顺序无关、含 frame+audio 仍 image_to_video）；仅 audio→`audio_to_video`；无参考→`text_to_video`。metadata 写 `videoEditOperation`，first_frame→`videoStartFrameNodeId`，last_frame→`videoEndFrameNodeId`（用 resourceID）（`:174-187,239-245`）。
- ✅ 快照 `metadata`：`source="workbench"`、`workbenchKind`；`workbench={kind,parameters,references[{resourceId,kind,role?,slotKey?}],batch?,toolId?,toolName?,toolVersion?,presetId?,presetName?,presetVersion?,presetPrompt?}`；有工具时 `workbenchToolId/Name/Version`；有预设时 `workbenchPresetId/Version/Name/Prompt` 与 workbench 内 preset 字段（`:174-235`）。预设的 prompt 仅作为快照记录，**不替换 req.Prompt**。
- ✅ `input`：`{mode:kind, prompt:trim, config:providerConfig, metadata}`；有参考时按 `cp.ReferenceGroupKey` 分到 `referenceImages/referenceVideos/referenceAudios`，值 `{id,resourceId,storageKey:"resource:"+resourceID,role?,slotKey?}`（`:209-227`；`ReferenceGroupKey` 见 `creationplatform/operation.go:19-30`）。
- ✅ 返回 `TaskType=cp.TaskType(cp.Capability(req.Kind))` = `"canvas_image"`/`"canvas_video"`（`creationplatform/operation.go:10-16`；测试 `resolved.TaskType=="canvas_video"/"canvas_image"`）；`Operation`、`Parameters`、`Prompt`、`Model`、`LogicalModelID`、`ChannelID`、`Tool`、`Preset`（`:236`）。
- ✅ `toolRequiresPrompt`：tool nil→true；config 解析失败或 `PromptRequired` 或 `MinTextReferences>0`→true；否则 false（`:439-445`；测试默认硬性、可显式关闭）。注意 `MinTextReferences` 只影响是否要求提示词，**不做文本参考计数**（❓语义待确认）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`creationplatform/application/workbench_adapter.go:69-74` 创建空依赖 `workbench.New(repo,nil,nil).ResolveTask`；`creationplatform/application/workbench.go:30` 调它后走 `workbenchTaskRequest`→`ApplyMetadataAndSlots`→`SubmitResolved`；`service_test.go`/`tasks_test.go`。
- 下游：`repository.WorkbenchToolAndPreset/ResourceForUser/WorkbenchTool/Presets`（`Service.repo`）、`model.WorkbenchTool/WorkbenchPreset/Resource`、`kernel.BadAuthRequest`、`creationplatform`（`cp.TaskType/Capability/ReferenceGroupKey/DeriveVideoOperation/ReferenceResource`）。
- 跨域边：`workbench 提交解析 → workbench_tools/presets/resources（读）`；`workbench → creationplatform` 是**必须删除**的退役耦合（TaskType/Operation 应调 `task.TypeForCapability`、`generation` 的 GEN-01 参考角色推导；参考分组键属 task/generation 输入契约）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（最核心的业务精度）：批次 `8..64/[A-Za-z0-9_-]/1..20/0<=index<count`；`Batch` 仅分组不调度不扣费；工具/预设启用与类型匹配；`preset` 无工具拒绝；参考素材 ≤20、归属/ready/kind 校验；首尾帧唯一且仅 image+video；槽位必填/最小/最大/类型；参数白名单 + 数值/字符串/布尔边界；敏感键拒绝；模型必须选 logicalModelId 或 channelId，禁浏览器自定义渠道；工具版本/预设 prompt 快照；`TaskType/Operation` 角色感知。
- 病灶：① `TaskInput.EcommerceProjectID` + ecommerce `BusinessRef`（创建链路）必须清除；② `TaskType/Operation/ReferenceGroupKey` 依赖将被拆除的 `creationplatform`（`tasks.go:10,220,236,244`），绿地改调 `task.TypeForCapability` 与 `generation` GEN-01/02；③ `Workbench` 与顶层 `Kind/ToolID/PresetID` 重复表达范围，虽有校验但契约冗余；④ `TaskResolution` 把快照/派生混合在解析结果里，真正快照在 `metadata.workbench`，两者易漂移；⑤ `containsSensitiveURL` 只按 key 名判定，键名变体/嵌套字符串 URL 可能漏（如 `endpoint`、值含 `https://`），安全边界偏窄（❓）；⑥ 文本参考 `minTextReferences` 只用于 prompt 必需，不计数，语义不完整（❓）；⑦ 校验错误多为 `BadAuthRequest` 字符串，无法机器区分冲突/缺资源；⑧ 依赖具体 tool JSON 无 schema 版本；⑨ 快照中 `parameters` 是同一 map 引用（`workbenchSnapshot["parameters"]=parameters`），后续修改可互相影响（`:188`），绿地应深拷贝/不可变。
- 绿地明确改法：`EcommerceProjectID` 删除；`TaskType` 用 `task.TypeForCapability(kind)`（TSK-03）；video operation 用 `generation` 的 `DeriveVideoOperation`（GEN-01，参考角色感知）；reference 分组键由 `generation.ParseTaskReferences`/冻结快照统一；`cancel`/retry 不在此。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench/batch`（`ValidTaskBatch` 纯函数 + `Decide(requestHash,hash)` 幂等/冲突判定）、`modules/workbench/catalog`（工具/预设/槽位解析）、`modules/workbench/views`（任务列表快照投影）、`modules/workbench` 的 `Submit` 用例（模型/参数/参考校验、`api.TaskSubmission` 构造）；任务类型/操作/参考解析调 `capability/task/api` 与 `capability/generation/api`。
- 保留：上列所有数值/枚举/顺序/归属/槽位/快照规则；无工具可提交；system channel 无 logicalModelId；batch 仅分组语义。
- 必须改变：去 ecommerce 字段；去 creationplatform 依赖；`TaskResolution` 拆成“校验后的提交命令 + 冻结快照”两个类型；敏感 URL 检查同时校验字符串值中的 scheme/凭据；`minTextReferences` 明确是否计数（❓；如保留需按 text 参考数校验）；错误分类进 `api/errors`（`ErrBatchConflict`/`ErrInvalid` 等）；参数快照不可变。
- 最小测试（表驱动）：batch 上下界与字符集（7/8/64/65 位、count 0/1/20/21、index -1/0/count-1/count）；工具/预设禁用、类型不匹配、preset 无工具；提示词必填与 `PromptRequired=false`；参考 20/21、归属、ready、kind、首尾帧各 2 条、槽位必填/max/min/mediaType；参数白名单/64 长度/`://`/`data:`/count 1..20/seconds 1..3600/小数/NaN；模型缺省/冲突/自定义渠道/敏感键；视频操作 11 例；metadata 快照含 tool/preset 版本与 batch；ecommerce 字段不存在。

## 6. 证据

- `backend/internal/workbench/tasks.go:15-86` — 请求模型、Batch 规则与 Resolution。
- `backend/internal/workbench/tasks.go:88-237` — ResolveTask 主流程与快照。
- `backend/internal/workbench/tasks.go:247-378` — 参数、角色、模型选择、敏感键。
- `backend/internal/workbench/tasks.go:380-445` — 能力/槽位校验与 prompt 判定。
- `backend/internal/workbench/tasks_test.go:9-122`、`service_test.go:105-215` — 操作/槽位/快照/归属/模型测试。
- `backend/internal/creationplatform/operation.go:10-64` — TaskType/ReferenceGroupKey/DeriveVideoOperation 实际规则。
- PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.1 TSK-03 / §1.4 GEN-01..03；`docs/distilled/04` §二.2。
