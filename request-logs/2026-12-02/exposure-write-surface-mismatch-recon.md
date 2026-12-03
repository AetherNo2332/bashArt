# 读/写面格式不统一侦察（非 model 域）

> 作业面：隔离 worktree `F:/tmp/codeart-replay-b0`，分支 `replay-4ai-base`。
> 纪律：未触碰主工作区 `F:/Trae projects/open-ai-canvas`，未修改任何业务代码，未 commit、未 push。
> 日期：2026-12-02。所有路径均为 worktree 绝对路径。

---

## 0. 结论先行

| 项 | 结论 |
| --- | --- |
| 候选总数 | **8** |
| 真问题 | **1**（capability 真源缺 `aspectRatio` / `params` 字段，导致读投影/参数清单可见但命令面不可寻址） |
| 待定 | **3**（harness 描述口径漂移；工具描述双真源；`canvas_search_nodes`“新快照”文案） |
| 刻意设计 / 已裁决 | **4**（快照令牌清洗、generationSpec 双消费面、CLI 与 tool message 同源、语义短名翻译） |
| 最关键 3 例 | ① `aspectRatio` / `params` 字段文件不可寻址（真问题）；② harness `TOOL_DESCRIPTIONS.md` 仍写 `revision` 而实际下发写“当前画布状态”（待定，且需修正 CI 口径）；③ 工具描述存在硬编码短描述与内嵌长描述两套真源（待定） |
| 关于裁决来源 | 任务点名的根目录 `AGENTS.md` §0 / “工具回执投影层” / “一个值真源、两套消费面”三段在**本 worktree 的 AGENTS.md 中不存在**（全文 190 行，仅 §1–§9，见 `F:/tmp/codeart-replay-b0/AGENTS.md:1-190`）。本报告以 worktree 内 replay 13/17/18/23/24/25 号文档与代码中的裁决注释为等价裁决依据，并在 §4 中逐条标注。 |

---

## 1. 候选清单表格

| # | 内容域 | 注入或回执面形态 | 写入接受面形态 | 是否对不上 | 判定 | 证据文件:行号 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 节点 fieldFiles / capability 声明 | `params.schema.json` 作为只读派生文件出现在节点目录；`model_list` 暴露 `values.params` / `values.aspectRatio`；读投影代码含 `aspectRatio.txt` / `params.json` 渲染分支 | `capability/builtin.go` 的 `generatedMediaDescriptor` 未声明这两个字段 → `canvasShellFieldIndex` 不生成可写/可读字段文件；`director` schema 却接受 `aspectRatio` / `params` | **对不上** | **真问题** | `backend/internal/canvas/capability/builtin.go:145-156`；`backend/internal/app/cloud_agent_canvas_field_index.go:91-127,129-152,335-352`；`agent/harness/TOOL_SCHEMA.json:430,661`；`request-logs/2026-12-01/engine-replay/18-u5-shell-parity.md:62` |
| 2 | system prompt / 工具描述制品 | `agent/harness/TOOL_DESCRIPTIONS.md` 写“revision”“服务端读账本”“快照” | 实际下发的 schema 描述写“当前画布状态”；后端内嵌源也是“当前画布状态”；schema 全无 `revision` 字段 | **对不上（制品层）** | **待定** | `agent/harness/TOOL_DESCRIPTIONS.md:27,31,35,55,67,214,226,234,258,262`；`backend/internal/app/agent-tool-descriptions.md:27,31,35,55,67,214,226,234,258,262`；`agent/harness/TOOL_SCHEMA.json:1223,1243,2954,3256`；`agent/src/system-prompt.ts:18-21` |
| 3 | 工具描述真源 | 部分工具 schema 使用硬编码短描述（`storyboard`、`canvas_list_node_types`、`canvas_read_content`、`canvas_search_nodes` 等） | `agent-tool-descriptions.md` 中为同一工具维护了更长、含字段语义的说明（如 `newRows.durationSeconds`、`ask_user` 确认步骤），但未被 schema 引用 | **对不上（文档层）** | **待定** | `backend/internal/app/cloud_agent_tool_compile.go:163,166,170,223`；`backend/internal/app/agent-tool-descriptions.md:17-19,33-35,358-360,366-368` |
| 4 | 回执快照令牌 | 内部 read 结果含 `snapshotHash`；`new_version_required` 错误示例仍写 `"snapshotHash": "<canvas_get_state.snapshotHash>"` | 统一出口 `cloudAgentReceiptForAgent` / `cloudAgentScrubModelToolResult` 剥离全部 `snapshot*` 键；新鲜度改服务端读账本 | 对不上但**被有意收口** | **刻意设计 / 已裁决** | `backend/internal/app/cloud_agent_canvas_read.go:58-62`；`backend/internal/app/cloud_agent_tool_result.go:146`；`backend/internal/app/cloud_agent_tool_receipt.go:123-129,157-189,463-537`；`request-logs/2026-12-01/engine-replay/13-agent-snapshot-surface-retirement.md:25-37` |
| 5 | generationSpec 双消费面 + 参数白名单 | `canvas_apply_ops.patch` 同时宣告 `generationSpec` 与扁平键 `size` / `quality` / `vquality` / `transparentBackground` | `capability/descriptor.go` 做镜像一致性校验；`canvasImageParameterExposure` 只放行 `transparentBackground` | 形式上是两套键，但**刻意设计** | **刻意设计 / 已裁决** | `agent/harness/TOOL_SCHEMA.json`（`canvas_apply_ops.patch.properties`）；`backend/internal/canvas/capability/descriptor.go:157-171`；`backend/internal/canvas/capability/editable.go:219`；`backend/internal/app/cloud_agent_node_field_image.go:26-30` |
| 6 | CLI 终端回执 vs tool message | CLI 终端打印 `canvasCLICanonicalToolContent` 原文 | tool message 由 `cloudAgentToolResult` 经同一 `cloudAgentReceiptForAgentWithState` 投影后写入 | 完全一致 | **刻意设计 / 已裁决** | `backend/internal/app/cloud_agent_canvas_cli.go:141-155,176-185`；`backend/internal/app/cloud_agent_tool_result.go:36-40`；`backend/internal/app/cloud_agent_tool_receipt.go:463-488`；`request-logs/2026-12-01/engine-replay/24-a9-canvas-cli-replant.md:15,36` |
| 7 | 读回执文案 | `canvas_search_nodes` schema 描述写“返回基础索引和新快照” | 回执中的 `snapshotHash` 被 scrubber 剥离，模型看不到该字段 | 文案与回执对不上（轻微） | **待定** | `backend/internal/app/cloud_agent_tool_compile.go:170`；`backend/internal/app/cloud_agent_content.go:83`；`backend/internal/app/cloud_agent_tool_receipt.go:160-189` |
| 8 | Agent 语义短名（aspectRatio/gencount/vquality） | 本分支 `gencount` 未出现；`aspectRatio` 仅在 `director.operations`，`vquality` 仅在 `canvas_apply_ops.patch` | 作为受限语义短名由投影翻译，与合同键分工明确 | — | **刻意设计 / 交叉引用 model 专项** | `agent/harness/TOOL_SCHEMA.json:430,3944`；`backend/internal/app/cloud_agent_node_field_projection.go:97-166` |

---

## 2. 逐条详述

### 2.1 真问题 ①：capability 真源缺 `aspectRatio` / `params`，读面可见、写面不可寻址

**注入/回执面形态**

- `backend/internal/app/cloud_agent_canvas_field_index.go:129-152`：`canvasShellSyntheticFieldFiles` 为**图片节点**合成只读文件 `params.schema.json`，label 为“图片参数 schema”，描述为“只读：当前模型声明且允许 Agent 使用的图片参数 schema”。
- `backend/internal/app/cloud_agent_canvas_field_index.go:60-62` 明确把带 `Schema` 标记的文件定义为“不是 capability.Field、与 result.* 同属只读投影，内容由节点字段投影生成”。
- `backend/internal/app/cloud_agent_node_field_image.go:26-30`：中央暴露白名单 `canvasImageParameterExposure` 只放行 `transparentBackground`；注释写明“不在这里就一律不出现在 params.schema.json 与 params.json 投影中”——说明**设计上预期存在可读的 `params.json` 投影**。
- `backend/internal/app/cloud_agent_node_field_projection.go:97-166` 提供 `AspectRatioRead` / `AspectRatioWrite` / `ParamRead` / `ParamWrite` 四个投影方法；`cloud_agent_canvas_field_index.go:335-352` 中 `canvasShellFieldFileText` 对 `metadata.generationSpec.options.ratio` 与 `...imageParameters` 两个 Path 有专门渲染分支。
- `backend/internal/app/cloud_agent_canvas_read.go:221-229` 的虚拟 `README.md` 告诉模型：“字段可写性以 capability 声明为真源：标记「可写」的字段文件可用 edit 或 cat > heredoc 写”。

**写入接受面形态**

- `backend/internal/canvas/capability/builtin.go:145-156`：`generatedMediaDescriptor` 的 `SummaryFields` / `DetailFields` 只有 `prompt`、`composerContent`、`assetTags`、`referenceNodeIds`；`PatchFields` 只有 `metadata.composerContent`；**没有 `aspectRatio`、`params`、`imageParameters`**。
- `backend/internal/canvas/capability/editable.go:198,219`：可重置短名清单与 `generationSpec` 声明中同样没有 `aspectRatio` / `params`。
- `backend/internal/app/cloud_agent_canvas_field_index.go:86-127`：`canvasShellFieldIndex` 的第一段只遍历 `capability.Fields.Ordered()`，**没有任何声明的键不生成文件**；第二段只追加 `params.schema.json` 与 `result.*`。
- 因此 `resolveFieldFile`（`cloud_agent_canvas_field_index.go:203-246`）对 `./<node>/aspectRatio.txt`、`./<node>/params.json` 一律返回 `unknown_field`；`canvasShellFieldFileText:335-352` 的专门分支在当前声明下**不可达**。

**具体字段对比**

| 面 | 键/文件 | 形态 |
| --- | --- | --- |
| 读/注入 | `params.schema.json` | 存在、只读、内容为白名单参数 schema |
| 读/注入 | `values.params`（`model_list`）、`values.aspectRatio` | 作为可用创作值暴露 |
| 写/命令面 | `./<node>/params.json` | `unknown_field`，无文件 |
| 写/命令面 | `./<node>/aspectRatio.txt` | `unknown_field`，无文件 |
| 写/工具面 | `director.operations[].aspectRatio` / `.params` | **接受**（`agent/harness/TOOL_SCHEMA.json:430,661`） |

**影响**：模型按 `params.schema.json` 看到“透明背景”等参数、按 `model_list` 看到可用画幅值，但在 `canvas` 命令面找不到可写的 `params.json` / `aspectRatio.txt`；若照 README 的“以 capability 声明为真源”推断，则根本不会尝试这两个字段。要写入只能改走 `director` 或 `canvas_apply_ops.patch.generationSpec`，这是一次跨工具的猜测与迁移。该缺口已在 `request-logs/2026-12-01/engine-replay/18-u5-shell-parity.md:62` 被明确记为“真源缺字段，不是投影层问题，本轮按要求未改 `capability/builtin.go`”，属**已知但未修**的真问题。

> 旁证：`backend/internal/app/cloud_agent_canvas_new_receipt_test.go:112,124-127` 用 `aspectRatio.txt=` 造 `defaultFields` 夹具；但生产路径 `canvasNewFieldReport`（`cloud_agent_canvas_new_receipt.go:45-72`）同样遍历 `canvasShellFieldIndex`，当前声明下不会产生该字段。夹具与生产路径的这一差异也说明“读投影支持”与“声明真源”确有裂缝。

---

### 2.2 待定 ②：harness 描述制品与后端源/schema 的口径漂移

**具体字段对比**

| 位置 | 对“新鲜度状态”的措辞 |
| --- | --- |
| `agent/harness/TOOL_DESCRIPTIONS.md:27`（`canvas`） | “写入的**新鲜度由服务端读账本判定**” |
| `agent/harness/TOOL_DESCRIPTIONS.md:67`（`canvas_apply_ops`） | “按服务端读账本原子编辑” |
| `agent/harness/TOOL_DESCRIPTIONS.md:214,226,234,258,262`（`parameter_046/049/052/062/063`） | “最近一次画布读取返回的 **revision**”“返回的 **revision**” |
| `backend/internal/app/agent-tool-descriptions.md:27,67,214,226,234,258,262` | “写入按读取到的**当前画布状态**校验”“基于读取到的**当前画布状态**原子编辑”“最近一次画布读取返回的**当前画布状态**” |
| `agent/harness/TOOL_SCHEMA.json:1223,1243,2954,3256` | 与后端源一致：“当前画布状态”“当前行状态” |
| `agent/harness/TOOL_SCHEMA.json` 全文 | **无 `revision` 参数**（grep 无命中） |

**为什么判“待定”而不是真问题**：`agent/src/system-prompt.ts:18-21` 明确写道，harness 目录的 `TOOL_DESCRIPTIONS.md` **不在 Node 侧装配**，“工具说明随每次请求的 tool schema 下发”；模型实际读到的是 `TOOL_SCHEMA.json` 中由后端内嵌源生成的描述，措辞正确。`agent/scripts/sync-harness.mjs:22-24` 也说明该文件只是后端源的复制品，应随之同步。因此这是一份**滞后的离线制品**，不直接造成模型写错。

**但保留“待定”的理由**：`backend/internal/app/cloud_agent_reference_contract_test.go:326` 的失败文案是“`agent/harness/TOOL_DESCRIPTIONS.md` 仍指导模型调用 %s，请重新同步 harness”，把该文件视为“指导模型”；`backend/internal/app/cloud_agent_feature_guard_test.go:220` 又把它纳入扫描清单。即仓库内部对“该文件是否模型可见”存在口径矛盾。若未来把该文件重新纳入注入，漂移会立刻变成真问题。**建议**：重新跑 `agent/scripts/sync-harness.mjs --tool-descriptions-only` 或统一 CI 口径，不应让两份描述长期并存。

---

### 2.3 待定 ③：工具描述双真源（硬编码短描述 vs 内嵌长描述）

**具体字段对比**

| 工具 | schema 实际描述（模型可见） | `agent-tool-descriptions.md` 中的长描述（未被引用） |
| --- | --- | --- |
| `storyboard` | `backend/internal/app/cloud_agent_tool_compile.go:223`：`read 读取原表及当前状态。先用 ask_user 确认拆镜方案，再用 write_rows 批量写回原表，保留锁定行及产物。split/resplit 供明确要求的旧流程。` | `agent-tool-descriptions.md:33-35`：额外说明 `newRows` 提供 `durationSeconds`、`updates:[{rowId,patch}]`、`lock/unlock`、回执为 `submitted/taskId` 等 |
| `canvas_list_node_types` | `:163`：`查询可创建节点和可编辑字段。传 nodeType 返回该类型的完整字段 schema；编辑复杂内容前先查字段合同。` | `:17-19`：`nodeType 为空返回摘要，传具体类型返回完整字段 schema`（“空值→摘要”语义在 schema 描述中丢失） |
| `canvas_read_content` | `:166`：`分页读取节点正文或分镜行文本……返回内容可用于精确编辑。` | `:358-360`：`返回续读位置与当前内容`（`nextRead` 信息丢失） |
| `canvas_search_nodes` | `:170`：`按标题和正文搜索当前画布节点；返回基础索引和新快照。` | `:366-368`：无“新快照”措辞 |

**影响**：模型只看到短描述。对 `storyboard.write_rows` 的 `newRows.durationSeconds` 等字段语义、`canvas_list_node_types` 的空值摘要行为、`canvas_read_content` 的续读位置，模型需要靠试错或额外工具调用补齐。由于 schema 的 `properties` 本身仍完整（字段结构没有缺失），这属于**信息密度不足**而非严格“读到的字段写不进去”，故判待定。

---

### 2.4 刻意设计 / 已裁决 ④：快照令牌回执清洗 + 服务端静默注入

- `backend/internal/app/cloud_agent_canvas_read.go:58-62` 的读回执内部字段包含 `"snapshotHash": cloudAgentCanvasHash(doc)`。
- `backend/internal/app/cloud_agent_tool_result.go:146` 在 `new_version_required` 的 `exampleArguments` 中仍写 `"snapshotHash": "<canvas_get_state.snapshotHash>"`。
- 但 `backend/internal/app/cloud_agent_tool_receipt.go:160-189` 定义 `cloudAgentModelTokenKeys` 与正则 `cloudAgentTokenInText`，`:491-537` 的 `cloudAgentScrubModelToolResult` 递归剥离这些键与字符串；`:123-129` 的 `cloudAgentModelHiddenFields` 另隐藏 `canvasId` / `operationId` 等内部字段；`:223-243` 在剥离前静默记账到 `ServerSnapshotHashes` 供执行 clone 注入。
- 结论：内部保留令牌、模型面零令牌是 replay 13 号文档（`F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/13-agent-snapshot-surface-retirement.md:25-37`）裁决的**统一出口设计**，不算问题。与 model 专项重叠，仅交叉引用。

---

### 2.5 刻意设计 / 已裁决 ⑤：generationSpec 唯一真源 + 扁平键镜像 + 参数白名单

- `canvas_apply_ops.patch` 同时暴露 `generationSpec` 与扁平键 `size` / `quality` / `vquality` / `transparentBackground`（`agent/harness/TOOL_SCHEMA.json` 的 `canvas_apply_ops` 定义）；`backend/internal/canvas/capability/editable.go:219` 把 `generationSpec` 作为唯一合同字段，`backend/internal/canvas/capability/descriptor.go:157-171` 对镜像键做一致性校验（不一致即拒绝）。
- `backend/internal/app/cloud_agent_node_field_image.go:26-30` 的 `canvasImageParameterExposure` 仅放行 `transparentBackground`，是任务点名的“顶层参数白名单（当前只有 transparentBackground）”。
- 这正属于任务规定的“刻意设计的两套消费面 / 语义短名翻译”，**不算问题**。

---

### 2.6 刻意设计 / 已裁决 ⑥：CLI 与 tool message 同源

- `backend/internal/app/cloud_agent_tool_result.go:36-40`：canonical tool message 经 `cloudAgentReceiptForAgentWithState` 投影后写入。
- `backend/internal/app/cloud_agent_canvas_cli.go:141-155,176-185`：CLI 从 canonical transcript 取同一条 tool message 正文作为终端回执；`canvasCLIReceipt` 只是同一投影出口的薄封装。
- replay 24 号文档（`F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/24-a9-canvas-cli-replant.md:15,36`）明确裁决“终端所见即工具消息所发”。不算问题。

---

### 2.7 待定 ④（低优先级）：`canvas_search_nodes` 描述“新快照”但回执无该字段

- `backend/internal/app/cloud_agent_tool_compile.go:170` 的硬编码描述写“返回基础索引和**新快照**”。
- `backend/internal/app/cloud_agent_content.go:83` 的返回确实带 `"snapshotHash": cloudAgentCanvasHash(doc)`，但 `cloudAgentScrubModelToolResult` 会剥离它。
- 中文“快照”不被英文正则 `cloudAgentTokenInText`（`cloud_agent_tool_receipt.go:182`）清理，模型会读到“返回……新快照”却看不到任何快照字段，可能去找一个不存在的键。
- 影响轻微（不会导致写错，只会导致一次无效查找），判待定；修法是把该硬编码描述改为“基础索引与引用可用性”。

---

### 2.8 刻意设计 / 交叉引用 ⑧：语义短名

本分支未发现 `gencount`；`aspectRatio` 仅出现在 `director.operations`（`agent/harness/TOOL_SCHEMA.json:430`），`vquality` 出现在 `canvas_apply_ops.patch`（`:3944`）。`backend/internal/app/cloud_agent_node_field_projection.go:97-166` 的读写投影成对实现比例与参数归一，属任务规定的“语义短名对合同键的翻译”。model 域的同名问题由另一路 agent 专项侦察，此处不重复。

---

## 3. 归一化候选方向

| 优先级 | 收口对象 | 门面应处层 | 具体动作建议 |
| --- | --- | --- | --- |
| P0 | `aspectRatio` / `params` 字段声明与字段文件 | `backend/internal/canvas/capability`（唯一真源） | 在 `generatedMediaDescriptor` / `editable.go` 补声明，使 `canvasShellFieldIndex` 生成可写 `aspectRatio.txt` / `params.json`；或在 `canvasShellSyntheticFieldFiles` 显式声明 `params.json` 为可写投影。禁止在 app 投影层另造第二张字段表（`cloud_agent_node_field_projection.go:168-176` 已明确此纪律）。 |
| P1 | 工具描述真源 | `backend/internal/app/agent-tool-descriptions.md` + `agent/scripts/sync-harness.mjs` | 把 `cloud_agent_tool_compile.go:163,166,170,223` 的硬编码短描述改为 `cloudAgentToolText(...)`；重跑 sync-harness 消除 `TOOL_DESCRIPTIONS.md` 漂移；同步修正 `cloud_agent_reference_contract_test.go:326` 的“指导模型”口径。 |
| P1 | 回执/注入统一门面 | 现有 `cloudAgentReceiptForAgent` / `cloudAgentScrubModelToolResult`（`cloud_agent_tool_receipt.go`） | 保持单一 projector 表（`cloudAgentReceiptProjectors`，`:269-282`）；新增工具回执精简规则只加表，不加第二套出口。把 `canvas_search_nodes` 等描述中已退役的“快照”字样一并收口。 |
| P2 | 读投影与写合同的字段一致性 | `capability.Descriptor` + `canvasShellFieldIndex` | 建立“凡读投影提供渲染分支的字段，必须在 capability 有声明或显式 Synthetic 标记”的静态守卫，避免再次出现 `canvasShellFieldFileText:335-352` 这种不可达分支。 |

**门面落点结论**：不新增第二套门面。读/注入侧统一由 `capability.Descriptor` 派生字段与文件；回执侧统一由 `cloudAgentReceiptForAgent` 投影；CLI 复用 canonical tool message。三者各自已有单一出口，缺的是 capability 真源补全与描述制品同步。

---

## 4. 证据索引

### 4.1 裁决依据
- `F:/tmp/codeart-replay-b0/AGENTS.md:1-190`（全文，确认无 §0 与三段裁决）
- `F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/13-agent-snapshot-surface-retirement.md:25-37`（令牌清洗裁决）
- `F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/17-u3-node-shape-retirement.md:19-38`（语义级退役，不物理删声明）
- `F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/18-u5-shell-parity.md:41-62,108-113`（字段投影接线与 `aspectRatio`/`params` 真源缺口）
- `F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/23-a7-new-receipt-replant.md:16-27`（回执 projector 单一真相源）
- `F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/24-a9-canvas-cli-replant.md:6-16,32-37`（CLI 回执同源）
- `F:/tmp/codeart-replay-b0/request-logs/2026-12-01/engine-replay/25-u9-readonly-simplification.md:75-82`（两层只读语义保留）

### 4.2 capability / 字段文件
- `F:/tmp/codeart-replay-b0/backend/internal/canvas/capability/builtin.go:145-156`
- `F:/tmp/codeart-replay-b0/backend/internal/canvas/capability/editable.go:166,198,219`
- `F:/tmp/codeart-replay-b0/backend/internal/canvas/capability/descriptor.go:157-171`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_canvas_field_index.go:50-63,76-127,129-152,203-246,315-352`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_canvas_read.go:165-229`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_node_field_projection.go:1-13,97-176`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_node_field_image.go:26-30,125-151,268-341`

### 4.3 描述 / schema 制品
- `F:/tmp/codeart-replay-b0/backend/internal/app/agent-tool-descriptions.md:17-19,25-35,61-67,214-262`
- `F:/tmp/codeart-replay-b0/agent/harness/TOOL_DESCRIPTIONS.md:17-35,55-67,194-262`
- `F:/tmp/codeart-replay-b0/agent/harness/TOOL_SCHEMA.json:430,661,1223,1243,2954,3256,3892,3944`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_tool_compile.go:32-49,86-119,163-190,223,259,311,331-337`
- `F:/tmp/codeart-replay-b0/backend/cmd/export-agent-tool-schema/main.go:12-31`（只导出 schema，不导出描述）
- `F:/tmp/codeart-replay-b0/agent/scripts/sync-harness.mjs:18-36`（描述文件复制链）
- `F:/tmp/codeart-replay-b0/agent/src/system-prompt.ts:18-21,89-115`（harness 描述不注入模型）
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_reference_contract_test.go:326`

### 4.4 回执投影
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_tool_receipt.go:120-129,157-189,265-326,454-537`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_tool_result.go:36-40,49-80,123-155`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_canvas_cli.go:141-155,176-212`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_canvas_new_receipt.go:42-72`
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_projection_test.go:61-115,234-256,575-604`

### 4.5 CRUD 入参
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_read_tool.go:104-170`（`canvas_get_state` 入参解析）
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_read_cache.go:43-63`（缓存键归一化：`offset`/`connectionOffset`/`storyboardOffset` 补 0）
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_canvas_cli_tool.go:90-105,107-139,168-196`（CLI 工具名归一化与 schema 复用）
- `F:/tmp/codeart-replay-b0/backend/internal/app/agent_tool_catalog.go:59-73,85-131`（工具目录与 Policy 落点；`:121` 注明本分支无 `internal/agent/tool/policy.go`）
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_tool_schema.go:167-197`（schema 驱动的参数校验）
- `F:/tmp/codeart-replay-b0/backend/internal/app/cloud_agent_content.go:54-83`

> 备注：任务起点中列出的 `cloud_agent_receipt_projection.go`、`cloud_agent_projection.go`、`cloud_agent_tool_catalog.go`、`cloud_agent_tool_bindings.go`、`backend/internal/agent/tool/policy.go`、`docs/design/canvas-field-contract.md` 在 `replay-4ai-base` 工作树中不存在，本报告已按职能映射到上文实际文件（见 `agent_tool_catalog.go:121` 与 `cloud_agent_tool_receipt.go` 的注释）。
