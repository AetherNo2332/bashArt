# Model 信息在 LLM 消费面与服务端写入面的格式/字段统一性侦察报告

- 分支与工作区：`replay-4ai-base`（HEAD `69d2bfa61`），独立 worktree `F:/tmp/codeart-replay-b0`
- 问题定位基准：**replay-4ai-base 当前代码**；只读 git 历史用于归一化候选方案实证
- 主工作区 `F:/Trae projects/open-ai-canvas`（`shortplayv2`）全程未触碰；未修改任何业务代码，未提交、未 push

---

## 0. 裁决准绳的取证说明（先读，避免误判）

任务要求先读 worktree 根目录 `AGENTS.md` 的三段裁决。取证结果：

1. 当前 worktree 的 `AGENTS.md`（`F:/tmp/codeart-replay-b0/AGENTS.md:1-190`）**不含** §0「机制归代码、语义归 Agent」、不含「工具回执投影层」、不含「一个值真源、两套消费面」——它从 `## 1. 项目边界` 开始。
2. 这三段存在于**其它分支的历史**中，通过只读方式 `git show b299d3a4f:AGENTS.md` 取回（该提交不在当前 HEAD 祖先链上）：
   - `b299d3a4f:AGENTS.md:35`：「一个值真源，两套消费面」——`metadata.generationSpec` 是媒体节点生成参数唯一真源，前端扁平键（`model`/`size`/`vquality`/`seconds`/`count`）**只是读写镜像**；前端参数面板与 Agent 字段面是**刻意不同**的消费面，禁止为「统一」把前端面板改成由 `Field` 生成，也禁止把 `AddressName` 抹平回合同名；`watermark`/`quality` 不进 Agent 面。
   - `b299d3a4f:AGENTS.md:37-52`：「工具回执：Agent 视界的单一投影层」——凡写进 canonical tool message / CLI 的回执必须经 `cloudAgentReceiptForAgent` 投影，规则收在 `cloudAgentReceiptProjectors` 单一表；只投影不原地改；接入点只有 canonical tool message 写入与 CLI 终端两处。
   - `321de53c9:AGENTS.md:5-30`：§0 根本原则「机制归代码，语义归 Agent」+「Agent 暴露面：服务端内部字段不进视界」——判据是**消费方**，必须逐个核对真实读写方，不能凭字段名判死；只读不是留在暴露面的理由。
3. 因此本报告按上述裁决执行：**刻意的两套消费面不算 bug**；只把「模型读到/能写的信息与服务端接受的字段格式确实对不上」判为真问题；存疑标待定并给出判定依据。

---

## 1. 结论先行

- 负责人描述的旧 shortplay 形态「回执 `channelId`+二级语义名 `name`、后端 CRUD 吃 `channelName+modelKey`」在 **replay-4ai-base 当前代码里不成立**：Agent 回执面没有 `channelName`，后端节点 CRUD 吃的是 `channelId::modelKey` 字符串 / `channelId`+`modelKey` 对象，不是 `channelName`。该形态是 shortplay 分支历史，见 §4 的 git 实证。
- 但当前分支**仍有 3 个真问题**，集中在「`model_list` 回执给的标识」与「节点 model 字段写面接受的标识」不是同一种东西：
  1. `model_list` 一项同时回 `name` + `selection`（`channelId`/`channelModelKey` 对象）+ `selectionId`（服务端签发 token），而写面只接受平铺字段或 `channelId::modelKey` 字符串——回执里的 `selection` **对象整体**不是任何写面的合法入参。
  2. `canvas_apply_ops` 的 `patch.model` 只解析 `channelId::modelKey`；把 `model_list` 明确要求「原样复制」的 `selectionId` 写进去会被**静默丢弃**（`ModelSelection=nil`），schema 对该字段又无任何格式说明。
  3. `canvasShellModelFieldPath` 写死为 `metadata.generationSpec.modelSelection`，但真实 model 字段路径是 `metadata.model`、真实值是 `channelId::modelKey`——「从 selectionId 派生展示名」的投影永远不命中，注释与实现脱节。
- 共甄别出 **8 项不统一候选：真问题 3、刻意设计 3、待定 2**。
- 归一化方向：复用 shortplay 已验证过的思路——**服务端单一门面 + Agent 面只回一个「可原样写回」的标识**；当前分支最省改法的落点是让 `selectionId` 成为 node model 字段读写同源标识，而不是另造第三套。

---

## 2. 四个面的当前形态对照表

| 面 | 模型标识的实际形态（原文） | 关键落点（文件:行号） |
| --- | --- | --- |
| ① 工具回执面（LLM 读） | 逻辑模型项：`"name": m.Name`、`"selection": {"logicalModelId": m.ID}`；渠道模型项：`"name": m.DisplayName`、`"selection": {"channelId": channel.ID, "channelModelKey": m.ModelKey}`；每项再补 `"selectionId": token` | `backend/internal/app/cloud_agent_media_catalog.go:21-26`、`:38-42`；`backend/internal/app/cloud_agent_media.go:832-843`（`item["selectionId"] = token`） |
| ① 工具回执面（凭证编码） | `cloudAgentSelection{LogicalModelID json:"l", ChannelID json:"c", ChannelModelKey json:"k"}`；token = `base64(claims).base64(hmac)` | `backend/internal/app/cloud_agent_model_selection_token.go:11-27`、`:36-51`、`:83-91` |
| ① 工具回执面（给模型的指令） | model_list 描述：「复制 selectionId 字符串，不传 selection 对象或混用选择字段」 | `agent/harness/TOOL_SCHEMA.json:1602-1603`；`backend/internal/app/agent-tool-descriptions.md:49-51` |
| ① 管理端 API（**非** LLM 面） | `adminChannelModelListResponse.ChannelName string json:"channelName"`，来自 `/admin/channel-models` | `backend/internal/handler/admin_channel_model_response.go:24-28`；`backend/internal/handler/finance_model_read_routes.go:29-45` |
| ② 前端展示/选择面 | picker 值是**单个字符串** `channelId::modelKey`（`CHANNEL_MODEL_SEPARATOR = "::"`，`encodeChannelModel` / `decodeChannelModel`）；展示 `displayName（channel.name）`；`onChange(model: string)` | `web/src/stores/config-model-options.ts:5`、`:24-36`、`:55-63`；`web/src/components/model-picker.tsx:24`、`:75`、`:80-87` |
| ② 前端写 node | 合同字段是对象 `{kind:"channel", channelId, modelKey}` / `{kind:"logical", logicalModelId}`；扁平镜像 `result.model = channelId::modelKey`；写回时 `next.modelSelection = {kind:"channel", channelId, modelKey}` | `web/src/lib/canvas/generation-contract.ts:44-55`、`:183`、`:204`；后端同形 `backend/internal/canvas/contract/generation.go:25-30`、`:79-92`、`:281-287` |
| ② 前端测试 | 只钉样式与菜单行为，**不钉任何 model 字段格式** | `web/test/model-picker-style-source.test.ts:1-96` |
| ③ Agent CRUD 写面：generate_media | 接受 `selectionId` / `logicalModelId` / `channelId`+`channelModelKey` 三选一互斥；`selectionId` 解开后归一化回三字段 | `backend/internal/app/cloud_agent_model_selection.go:160-177`、`:211-226`；`backend/internal/app/cloud_agent_media_catalog.go:66-69`；`agent/harness/TOOL_SCHEMA.json:4269-4337`（`:4334-4336` selectionId 描述）；`backend/internal/app/agent-tool-descriptions.md:334-337` |
| ③ Agent CRUD 写面：node `patch.model` | `model, _ := value.(string)`；只在含 `::` 时解析为 `{Kind:"channel", ChannelID, ModelKey}`，**否则 `spec.ModelSelection = nil`** | `backend/internal/canvas/capability/generation_sync.go:54-60`；schema 仅声明 `"model": {"type":["null","string"]}`，无格式描述 `agent/harness/TOOL_SCHEMA.json:3705-3710` |
| ③ 节点能力读面 | 真实字段声明 `add("model", "metadata."+key, ...)` → `metadata.model`，Kind=string；契约规范字段在 `metadata.generationSpec.modelSelection`（对象） | `backend/internal/canvas/capability/editable.go:198-199`；`web/test/fixtures/canvas-editor-capabilities.json:89-91`；`backend/internal/app/cloud_agent_node_field_capability.go:92-102` |
| ③ 读投影的「模型展示名」 | 常量 `canvasShellModelFieldPath = "metadata.generationSpec.modelSelection"`；`ModelDisplayName(selectionID)` 走 token 解析 + 公共目录反查；仅在 `file.Field.Path == 该常量` 时调用 | `backend/internal/app/cloud_agent_canvas_field_index.go:18-20`、`:315-322`、`:353-371`；`backend/internal/app/cloud_agent_node_field_projection.go:15-16`、`:51-95` |
| ③ 持久化/目录主键 | 渠道模型按 `channel_id + model_key` 唯一索引与查询；逻辑模型按 ID | `backend/internal/model/models_channel.go:42-47`；`backend/internal/repository/finance_channel_models.go:96-112`；`backend/internal/repository/logical_models.go:23-33` |
| ③ 上游目录 | `Model{ChannelLabel, Tags, ModelKey, ProviderModelKey}`；`normalizeModel` 去 `models/` 前缀、补 ProviderModelKey | `backend/internal/providercatalog/catalog.go:82-86`、`:233-247` |
| ④ 服务端注入上下文 | system prompt/builtin 技能：「原样复制返回的 `selectionId` 字符串到生成参数，不传 `selection` 对象，不混用其他模型选择字段」；storyboard split/resplit 亦三选一互斥 | `backend/builtin/canvas-tools-guide/references/generation.md:16-17`；`backend/builtin/canvas-tools-guide/SKILL.md:20`；`backend/internal/agentprofiles/fragments/canvas-media.md:3` |
| ④ profile 字段声明 | `modelRequirements`（text/toolCalling/vision/...）与 `panelCapabilities.controls.model: true` —— 这是**聊天面板 LLM 选择器**，不是画布节点 model 字段（勿误判） | `backend/internal/agentprofiles/profiles/canvas.default.yaml:101-115` |

---

## 3. 不统一点清单

### 3.1 真问题（3 项）

**真问题 1：`model_list` 回执同时给了三套模型标识，其中 `selection` 对象不是任何写面的合法入参**

- 证据：`cloud_agent_media_catalog.go:21-26`、`:38-42` 一项里同时有 `name`、`selection`（对象）、再由 `cloud_agent_media.go:842` 补 `selectionId`。
- 写面事实：`generate_media` 只认平铺的 `selectionId` / `logicalModelId` / `channelId`+`channelModelKey`（`cloud_agent_model_selection.go:160-177`、`:211-226`），没有任何工具接受 `selection` 对象；schema 描述还明确「不传 selection 对象」（`TOOL_SCHEMA.json:1602-1603`）。
- 判定：模型从回执里**读到**一个名为 `selection` 的结构化对象，但服务端**不接受**把它作为整体写回；这是「读到的信息格式 ≠ 服务端接受的格式」。即便文案要求别用它，字段本身构成诱导写错的面。
- 归属：回执投影层缺一个「只出一个可写标识」的收敛（可参照 `cloudAgentReceiptForAgent` 的单一投影思路，当前 `cloudAgentReceiptProjectors` 只有 `projectCanvasNewReceipt` 一条，`cloud_agent_tool_receipt.go:269-272`）。

**真问题 2：`patch.model` 只吃 `channelId::modelKey`，把 `selectionId` 写进去会被静默丢弃**

- 证据：回执与 prompt 都要求「原样复制 `selectionId`」（`TOOL_SCHEMA.json:4334-4336`、`generation.md:17`）；但节点 patch 写面 `generation_sync.go:54-60` 只按 `::` 拆分，无 `::` 就 `spec.ModelSelection = nil`，随后 `spec.Validate()` 通过（modelSelection 是 optional，`contract/generation.go:105-109`）——**没有任何报错**。
- 而 `selectionId` 的编码是 `base64url(base64url).base64url`，不含 `::`（`cloud_agent_model_selection_token.go:45-50`），必然命中丢弃分支。
- schema 对 `patch.model` 只有 `{"type":["null","string"]}`（`TOOL_SCHEMA.json:3705-3710`），模型拿不到「应写 `channelId::modelKey`」的提示。
- 判定：这是最关键的跨面断裂——**同一份 `model_list` 回执，在 generate_media 写面可用，在 node CRUD 写面不可用且无诊断**。

**真问题 3：model 字段文件的路径常量与真实字段声明错位，展示名派生投影永不命中**

- 证据：`cloud_agent_canvas_field_index.go:20` 定义 `canvasShellModelFieldPath = "metadata.generationSpec.modelSelection"`；`:363` 仅当 `file.Field.Path == 该常量` 时调用 `ModelDisplayName`。
- 但 `file.Field` 直接来自 capability descriptor（`canvasShellFieldIndex` 在 `cloud_agent_canvas_field_index.go:91-127` 不改写 Path），而 model 字段声明是 `add("model", "metadata."+key, ...)` → `metadata.model`（`capability/editable.go:198-199`；前端能力夹具 `web/test/fixtures/canvas-editor-capabilities.json:89-91` 同为 `metadata.model`）。
- 落库值是 `channelId::modelKey`（`contract/generation.go:286`），不是 `selectionId`；而注释声称「值即 selectionId」（`cloud_agent_canvas_field_index.go:319-322`）。
- 判定：条件恒假 → `ModelDisplayName`（`cloud_agent_node_field_projection.go:51-95`）唯一调用点不可达 → 模型 `cat model.txt` 拿到的是原始 `channelId::modelKey`，不是展示名，也不是 `selectionId`。读面与声明意图不符。

### 3.2 刻意设计（3 项，不算 bug）

**刻意 1：`selectionId` 与旧三字段并存 + 互斥校验**
- `cloud_agent_model_selection_token.go:11-20` 明示「旧的三字段契约保留兼容期（同时提供两种时按冲突拒绝）」，把「模型逐字抄三个字段」的复制粘贴契约收敛为一个服务端签发凭证；`cloud_agent_model_selection.go:166-175`、`:211-226` 落实互斥与拒绝。
- 判据：这是明确的迁移收敛，不是字段漂移；且当前分支处于未上线/fresh cutover 语境（历史 AGENTS.md §1），并存期有明确动机。

**刻意 2：`generationSpec` 单一真源 + 前端扁平键镜像**
- `web/src/lib/canvas/generation-contract.ts:44-55`、`:183`、`:204` 与 `backend/internal/canvas/contract/generation.go:281-287` 成对：对象字段是合同，扁平 `model = channelId::modelKey` 是读写镜像。
- 判据：历史裁决 `b299d3a4f:AGENTS.md:35`「一个值真源，两套消费面」明确要求保留两套命名/过滤规则，禁止为「统一」抹平。**不算不统一点**。

**刻意 3：回执单一投影出口与 model_list 不投影**
- `cloud_agent_tool_receipt.go:265-281` 的 `cloudAgentReceiptProjectors` 只有 `projectCanvasNewReceipt` 一条；model_list 原样过 canonical 出口（经 `cloudAgentReceiptForAgent`，`cloud_agent_tool_result.go:36-37`）。
- 判据：历史裁决要求「新增/调整精简只改 projector 表」，model_list 未被精简是表内容现状；回执里出现 `name`/`selection` 是源数据形状，不是第二套投影门面。**不算 bug**，但真问题 1 的修复应落在这张表或源头，而不是新增出口。

### 3.3 待定（2 项）

**待定 1：「后端 CRUD 接受 `channelName + modelKey`」在当前分支不成立**
- 取证：全仓 `channelName` 的 JSON 字段只出现在 admin 响应（`admin_channel_model_response.go:26`、`admin_channel_model_health.go:52`）；Agent CRUD 写面无任何 `channelName` 入参（`cloud_agent_model_selection.go:139,195` 的字段清单为 `selectionId`/`logicalModelId`/`channelId`/`channelModelKey`）。
- 判定：负责人描述的形态属于 shortplay 历史（见 §4 提交 `ce3de5cf8` 之前的语义名形态），**不是 replay-4ai-base 现状**。若后续要在 4AI 上做归一化，不应把 `channelName` 当目标标识。

**待定 2：前端 `channelId::modelKey` 与 Agent `selectionId` 是否属于「刻意两套消费面」**
- 支持「刻意」：前端 picker 是用户 UI（`model-picker.tsx:24`），Agent 工具是模型视界（`TOOL_SCHEMA.json:4334`），历史上确实裁决过前端参数面板与 Agent 字段面刻意不同（不过那条讲的是 `size`/`vquality` 等参数字段，不是模型身份）。
- 支持「真问题」：两者指向**同一个值**（节点 model 选择），却用两种互不能写回的标识；`selectionId` 绑定签发用户（`cloud_agent_model_selection_token.go:18,74-76`），前端无法生成，Agent 写入 node 又会被丢弃（真问题 2）。
- 判定依据不足：当前 worktree `AGENTS.md` 没有针对「模型身份」的明文裁决，历史裁决只覆盖参数字段。**标待定**，建议由负责人确认是否把模型身份也纳入「一个值真源、两套消费面」的刻意例外；在确认前，按真问题 2 处理。

---

## 4. 归一化候选方案（实证来自 git 历史，非当前分支现状）

### 4.1 历史实证（只读 `git -C F:/tmp/codeart-replay-b0 log/show`）

以下提交**均不是当前 HEAD 的祖先**（`git merge-base --is-ancestor` 均返回 NOT ancestor），只存在于 `shortplay` / `shortplayv2` 分支，作为候选方案的可行性与踩坑实证：

| 提交 | 语义 | 对本次归一化的启示 |
| --- | --- | --- |
| `0b1bb3995 feat(backend+web): 模型引用语义面 - 引入 channel reference 单一真相源` | 新增 `internal/channelmodels` 纯函数包；`model.txt` 从裸 selection 升级为 channel 语义 reference；`model_list` 同回 reference 与 selection，**读写只用 reference**，selection 仅内部执行 | 门面归属示例：纯函数包 + app 只做仓储，前后端共用同一份目录 |
| `47c1ab3bd fix(cloud-agent): model语义名契约对齐真实数据 - 左右翻转...` | 读面写成 `channelLabel · displayName` 与真实数据反向，Agent「读写打转」；翻转为 `displayName · channelLabel`，单段按模型键/displayName/channelLabel 唯一命中；去机制暴露（Agent 面只说照抄 reference/cat 值） | **反面教材**：语义名左右次序/口径与真实数据不一致会让模型原地打转；不要把 channelId/modelKey 机制暴露给 Agent |
| `8fbf49330 fix(backend): 逻辑模型 model 字段读写同型` | 逻辑模型 cat 出 `logical:<id>` 而 model_list 给 `m.Name`，照抄写回失败；补 ID↔展示名双向归一，精确优先 | 逻辑模型不能漏，必须与渠道模型走同一门面 |
| `ce3de5cf8 fix(canvas): model_list 与节点读写面统一为「展示名 · 模型键」` | `channelmodels.SemanticKey = 一级展示名 · 模型键`（如 `GPT Image · gpt-image-2`）；`DescribeKey` 与 `model_list.reference` 统一走它；错误提示/候选示例同步；「值可原样写回」 | **最终统一标识**：Agent 面唯一可回写身份 = `展示名 · 模型键`；模型键是身份，展示名是可读前缀 |

`ce3de5cf8` 的核心新增（`git show ce3de5cf8 -- backend/internal/channelmodels/reference.go`）：
```go
// SemanticKey 是 Agent 面的统一语义形态：「一级展示名 · 模型键」。
// model_list、节点字段读面（cat / ls -l / 回执）与节点写面都用这一形态，
// 模型键是唯一身份，Agent 看到的每个值都能原样写回同一模型。
func SemanticKey(channelName, modelKey, displayName string) string {
    return Semantic(channelName, "", modelKey, displayName)
}
```
注意：该包在当前 worktree **不存在**（`backend/internal/channelmodels` 无此目录），不能直接搬文件，须按本分支 4AI 结构重新落地。

### 4.2 推荐方案：服务端门面 + 单一可回写标识

**统一到哪套标识**：建议二选一，且必须四面对齐；按当前分支改动量推荐 (A)。

- (A) **沿用现有 `selectionId` 作为 Agent 面唯一标识**（改动最小）：
  - 保留 `model_list` 的 `selectionId` 为 Agent 唯一可复制标识；`selection` 对象与裸 `name` 从**回执面**移除（或移入 `cloudAgentReceiptProjectors` 的 model_list projector，与真问题 1 一起收口）。
  - 让 node 写面接受 `selectionId`：`generation_sync.go:54-60` 增加 token 解析分支（复用 `resolveCloudAgentSelectionID` → 得到 `{channelId, modelKey}`）；`selectionId` 与 `channelId::modelKey` 同时存在时按冲突拒绝。
  - 修 `canvasShellModelFieldPath`：改为 `metadata.model`，并让 `ModelDisplayName` 接 `channelId::modelKey` 或 `selectionId` 两种形态（门面统一解析），使 `cat` 出展示名、`edit` 写回同一值。
  - 同步 `TOOL_SCHEMA.json:3705-3710` 的 `patch.model` 描述、builtin `canvas-tools-guide` 文案。
- (B) **移植 shortplay 的 `SemanticKey`（展示名 · 模型键）**：
  - 新建纯函数门面包（如 `backend/internal/modelreference`），提供 `SemanticKey` / `Parse` / `DescribeKey`，渠道模型与逻辑模型都覆盖（含 `8fbf49330` 的双向映射教训）；
  - `model_list` 只回 `reference`；node 读面/回执/写面统一用 `reference`；selectionId 退为内部执行凭证，不进 Agent 面（对齐 `0b1bb3995`）。
  - 代价大，但彻底消除「回执给 token、写面吃字符串」的二元结构。

**门面归属与由谁承担**：
- 归属：**服务端**。模型只负责「原样复制一个不透明/语义字符串」，不做格式猜测（机制归代码、语义归 Agent：格式转换是系统不变量，不下放给模型）。
- 承担者：一个纯函数门面包（解析/格式化/歧义报错）+ app 层一个 projector（回执投影）；前端经 API 取同一份目录数据，不再各自拼 `::` 字符串。
- 不新增第二套投影出口：所有回执精简仍走 `cloudAgentReceiptProjectors`（`cloud_agent_tool_receipt.go:269-272`）。

**落点文件（按推荐 A 的最小改动）**：
| 文件 | 改动 |
| --- | --- |
| `backend/internal/app/cloud_agent_media_catalog.go:21-46` | 回执项只保留一个可写标识（selectionId），`selection`/`name` 收敛或下沉 |
| `backend/internal/app/cloud_agent_tool_receipt.go:269-272` | 如采用回执投影，新增 model_list projector（单一表） |
| `backend/internal/canvas/capability/generation_sync.go:54-60` | `patch.model` 接受 selectionId 并按门面解析为 ModelSelection |
| `backend/internal/app/cloud_agent_canvas_field_index.go:18-20,353-371` | 修 `canvasShellModelFieldPath` 与展示名派生命中条件 |
| `backend/internal/app/cloud_agent_node_field_projection.go:51-95` | `ModelDisplayName` 接统一门面（含 `channelId::modelKey` 与 selectionId 两态） |
| `backend/internal/app/cloud_agent_model_selection_token.go:53-81` | 门面复用 `resolveCloudAgentSelectionID`（校验用户绑定与签名） |
| `agent/harness/TOOL_SCHEMA.json:1602-1603,3705-3710,4334-4336` | 描述统一为「只复制一个标识」；`patch.model` 补格式说明 |
| `backend/internal/app/agent-tool-descriptions.md:49-51,178-186,334-337` | 同步描述文案 |
| `backend/builtin/canvas-tools-guide/references/generation.md:16-17`、`SKILL.md:20` | system prompt 面同步 |
| `web/src/stores/config-model-options.ts:5,24-36`、`web/test/model-picker-style-source.test.ts` | 前端若共用门面则改编码来源；测试补「读写同型」断言（现只测样式） |
| `backend/internal/app/cloud_agent_model_selection_token_test.go:10-124`、`cloud_agent_model_selection_test.go:154` | 补 node 写面接受统一标识的用例 |

---

## 5. 证据索引

### 5.1 当前分支代码（问题定位基准）
- `backend/internal/app/cloud_agent_media_catalog.go:6-47` — model_list 目录投影，两种 selection 形态
- `backend/internal/app/cloud_agent_media.go:832-844` — selectionId 签发入口
- `backend/internal/app/cloud_agent_model_selection.go:134-226` — 字段清单、互斥、归一化
- `backend/internal/app/cloud_agent_model_selection_token.go:11-27,36-91` — token 动机与编解码
- `agent/harness/TOOL_SCHEMA.json:1602-1603,3705-3710,4269-4337` — 工具 schema
- `backend/internal/app/agent-tool-descriptions.md:49-51,178-186,334-337` — 工具描述
- `backend/internal/handler/admin_channel_model_response.go:11-28` + `finance_model_read_routes.go:10-45` — admin 面 `channelName`（非 LLM 面）
- `web/src/stores/config-model-options.ts:5,24-36,55-63,96-108` — 前端 `::` 编码与展示
- `web/src/components/model-picker.tsx:24,75,80-87` — picker 值为字符串
- `web/src/lib/canvas/generation-contract.ts:44-55,183,204` — 合同对象 + 扁平镜像
- `web/test/model-picker-style-source.test.ts:1-96` — 仅样式测试
- `backend/internal/canvas/capability/generation_sync.go:54-60,95-112` — node patch.model 解析、镜像写回
- `backend/internal/canvas/contract/generation.go:25-30,79-92,281-287` — 规范 ModelSelection 与 mirror
- `backend/internal/canvas/capability/editable.go:198-199` — model 字段 Path=`metadata.model`
- `web/test/fixtures/canvas-editor-capabilities.json:89-91` — 能力夹具佐证
- `backend/internal/app/cloud_agent_node_field_capability.go:92-102` — 对象形态读取
- `backend/internal/app/cloud_agent_canvas_field_index.go:18-20,91-127,315-322,353-371` — 路径常量与失效投影
- `backend/internal/app/cloud_agent_node_field_projection.go:15-16,51-95` — ModelDisplayName
- `backend/internal/app/cloud_agent_canvas_projected_write.go:19-67` — apply_ops 写后语义校验
- `backend/internal/app/cloud_agent_node_field_write.go:33-115` — 写投影归一口径
- `backend/internal/model/models_channel.go:9-35,42-47` — 渠道/模型持久化主键
- `backend/internal/repository/finance_channel_models.go:96-112` — `ChannelModelByKey(channelID, modelKey)`
- `backend/internal/repository/logical_models.go:23-33,120-197` — 逻辑模型按 ID
- `backend/internal/providercatalog/catalog.go:82-86,207-247` — 目录模型键归一
- `backend/builtin/canvas-tools-guide/references/generation.md:16-17`、`SKILL.md:20` — 注入上下文里的模型标识指令
- `backend/internal/agentprofiles/fragments/canvas-media.md:3`、`profiles/canvas.default.yaml:101-115` — profile 面
- `backend/internal/app/cloud_agent_tool_receipt.go:265-281`、`cloud_agent_tool_result.go:36-37` — 单一投影出口现状

### 5.2 裁决准绳（历史只读）
- `git show b299d3a4f:AGENTS.md:35` — 一个值真源、两套消费面
- `git show b299d3a4f:AGENTS.md:37-52` — 工具回执单一投影层
- `git show 321de53c9:AGENTS.md:5-30` — §0 机制归代码、语义归 Agent；Agent 暴露面三问

### 5.3 归一化实证（历史只读，非当前分支现状）
- `git log --oneline --all --grep=model` 命中 `0b1bb3995`、`47c1ab3bd`、`8fbf49330`、`ce3de5cf8`
- `git show ce3de5cf8 -- backend/internal/channelmodels/reference.go` — `SemanticKey` 定义与四处替换
- `git log -1 --format=%B 47c1ab3bd` — 「Agent 读写 model 时打转」与翻转教训
- `git log -1 --format=%B 8fbf49330` — 逻辑模型双向归一教训
- `git merge-base --is-ancestor <sha> HEAD` — 上述提交均非当前 HEAD 祖先；`git branch -a --contains ce3de5cf8` → `shortplay`, `shortplayv2`
