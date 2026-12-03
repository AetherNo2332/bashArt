# 画布 Agent 模型查询与选择合同重设计开发计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. 用户指定交给 DSH；由 DSH 主会话实施，不默认启动子代理，不调用 Astra。

**Goal:** 让 Agent 按用户意图查询真实可用且可计费的模型，只回传唯一选择句柄；渠道编号、模型键、供应商键和展示名各自承担明确职责。

**Architecture:** 保持单个只读 `model_list`，在后端统一解析真实画布引用、归一规格、匹配价格档、核价及投影紧凑结果。Agent 表面收敛为 `selectionId`，后端按渠道模型记录身份解析到现有生成链路。提交时重新执行权限、规格、价格、预算及资源校验。

**Tech Stack:** Go 1.25 / GORM；Node 22 / TypeScript Pi Worker；后端工具 Schema 导出到 `agent/harness`。

**Spec:** 本文件“目标合同”为本次实施规格。调查依据为：

- [全部画布工具与 1030 迁移调查](../../../.local/cache/investigations/2026-12-01-agent-tools-1030-audit/REPORT.md)
- [反重力建议的源码复核与修正](../../../.local/cache/investigations/2026-12-01-agent-tools-1030-audit/REVIEW-RECONCILIATION.md)

## 全局约束

- 调查基线：`upstream4ai/main@fd5ed04cce20b5ff2ac9e6defb4a78832426739d`，2026-12-01 再次用 `git ls-remote` 核实。实施前重新核对远端；有新增提交时先检查相关源码漂移。
- 目标远端为 `https://github.com/AetherNo2332/open-ai-canvas4AI`。本机 `origin` 不是本任务目标，不能直接按默认 origin 推送。
- 当前 `D:\open-ai-canvas` 的 HEAD 为 `6b3f45872`，有额外本地提交和无关未跟踪文件。基于最新 `upstream4ai/main` 建立 `codex/agent-model-query-contract` 独立分支与工作区，保留原目录所有修改。
- 现阶段授权为本地实施、验证及汇报；不部署、不 SSH、不修改生产数据，不自动推送或合并。
- Agent 工具不得承载第二套模型路由、能力匹配或积分计算真相；前端不增加业务逻辑。
- 不扩大普通用户可见渠道范围；不泄漏渠道内部名称、供应商键、上游 URL、Header、密钥、底价或未授权模型。
- 不为新合同保留永久旧字段兼容层；内部领域类型、项目默认模型和已有任务数据不因此删除。
- 后端遵守单文件 <=600 行、函数 <=120 行、圈复杂度 <=20、导出 Agent API 不暴露非类型化 map。不得新增或扩大架构基线。
- 不做无意义哈希，不用假默认值掩盖能力未知、报价失败或资源错误。
- 本计划是待实施任务；调查只完成静态核对，没有产品修改及运行验证。

## 目标合同

### 1. 身份和名称

| 层次 | 当前事实 | 本次约束 |
| --- | --- | --- |
| 渠道记录 | `CHANNEL_000001` 一类编号 | 后端确定渠道，不作为 Agent 选模入参 |
| 渠道模型记录 | `MODEL_000001` 一类编号 | 选择句柄绑定该记录身份，防止旧键删除重建后误选 |
| `modelKey` | 渠道内的选择键，当前工具称 `channelModelKey` | 仅后端归一和路由使用 |
| `providerModelKey` | 实际供应商键，价格档可以覆盖 | 仅后端执行；不用于公开线路名称兜底 |
| `displayName` | 可以重复或为“未分类” | 只展示；不参与选择、回退或分组 |
| `routeLabel` | 新的 Agent 展示投影 | 优先管理员明确填写的 `ChannelLabel`；否则规范 `CHANNEL_数字` 显示为“线路 数字”，其他历史 ID 显示“未命名线路” |
| `selectionId` | 当前签用户和渠道键的句柄 | 新版签用户、合同版本和渠道模型记录 ID；只表示选择，不表示锁价、审批或一次性授权 |

`routeLabel` 不要求唯一，不提供另一套可回传编号。即使展示字段全部相同，不同记录仍有不同 `selectionId`。不改变后台管理接口中的既有字段命名，不全仓库重命名 `modelName`。

### 2. 单工具查询入参

- `mode` 必填，保留当前运行时支持的生成模式集合。
- 同生成入口的规格：`size`、`quality`、`imageResolution`、`imageParameters`、`durationSeconds`、`videoGenerateAudio`。字段类型、枚举和序列化口径复用实际生成入口，不能另外发明 `4k` 与 `1080p` 的映射。
- 引用沿用 `referenceNodeIds`、`storyboardNodeId`、`storyboardRowId` / `storyboardRowIds` 的互斥约束；从真实节点获取数量、媒体类型和可用时长。起止帧等影响 operation 的输入也应复用现有生成参数与解析，不能只传裸数量代替真实绑定。
- `view`：`candidates`（默认）、`excluded`、`details`。`details` 通过 `detailSelectionIds` 展开，最多 10 项；不新增工具。
- `offset` 默认 0；`limit` 默认 20、范围 1–50。候选或淘汰项按稳定记录 ID 排序后分页；不得静默截断。详情模式禁止分页参数，候选/淘汰模式禁止详情句柄参数。
- 不新增自然语言搜索、推荐排名或自动降规格；这不是本次目标。
- 普通调用与分镜多行调用使用同一意图类型；多行继续按实际输入及规格分组，每组有完整分页信息，不丢行或吞掉行级问题。
- 用户显式时长与分镜行时长冲突时返回字段错误，不能覆盖分镜行或静默改时长。

### 3. 返回结构

单意图成功主体固定为：

```json
{
  "status": "ok",
  "resolvedIntent": {
    "mode": "video",
    "requestedSpecs": {
      "size": "9:16",
      "quality": "1080p",
      "durationSeconds": 5
    }
  },
  "models": [
    {
      "selectionId": "<服务端签发的字符串>",
      "displayName": "<公开展示名>",
      "routeLabel": "线路 000001",
      "capability": "video",
      "tags": [],
      "description": "<已有公开描述>",
      "effectiveSpecs": {
        "size": "9:16",
        "quality": "1080p",
        "durationSeconds": 5
      },
      "defaultedFields": [],
      "quote": {
        "status": "available",
        "basis": "explicit_intent",
        "estimated": false,
        "billingMode": "per_second",
        "quantity": 5,
        "amountMicrocredits": 150000
      }
    }
  ],
  "page": { "offset": 0, "limit": 20, "total": 1, "hasMore": false },
  "excludedSummary": []
}
```

示例金额和名称是合同演示，不是线上价格或测试结果。`page.hasMore=true` 时必须返回 `nextOffset`；末页省略它。列表中不返回 `selection`、`name`、`modelName`、`channelId`、`modelKey`、`channelModelKey`、`providerModelKey`。

- `models` 只放满足全部硬约束、命中启用价格档且可生成报价的候选；能力枚举满足但缺价格档的模型进入淘汰集合。
- `effectiveSpecs` 可按同名参数提交。所有采用默认值的字段列入 `defaultedFields`；存在默认值时 `quote.basis="model_defaults"`，否则为 `explicit_intent`。未知用量另由 `estimated` 表达。
- `quote` 复用已有报价信息，保留参考视频计费构成；确定规格报价比较同版本任务创建预留金额，token 或未知参考时长不得承诺最终实扣。
- 不返回原始 `CapabilityConfig`、UI 控件元数据、全价格档、零值计价列或全量笛卡尔积矩阵。
- `details` 返回同一候选卡及紧凑的可计费组合约束；自定义图像参数只展开 Agent 可提交的合同。任意组合仍须经过统一准入及价格档验证。
- 音频明确标注 `parameterContract="not_structured"`，解释当前 Agent 可提交字段；不能把未建模说成没有供应商约束，不输出 `options:null`。
- `excludedSummary` 按 `input`、`option`、`pricing_tier` 及具体字段汇总数量。`view="excluded"` 返回分页 `excludedModels`，每项仅展示名、公开线路及结构化 `reasons[{kind,field,message}]`。
- 无匹配返回 `status="no_match"`、`models:[]`、相同意图和完整性字段及淘汰摘要；引导如实说明，由用户决定是否改规格或素材。
- 目录/数据库/计价异常必须返回真实工具错误，不能伪装成 `no_match`。详情查询跨用户、无权限或失效句柄也返回明确错误。
- 分镜多行外层保留 `groups` / `rows` / `totalRows` / `snapshotHash`；每组 `catalog` 使用上述同一合同。组内报价为单行金额，明确 `rowCount`；只有所有行都成功核价才给组总预估，保留 estimated 语义。

### 4. 缓存与权限

本期将 `model_list` 移出跨调用结果缓存，每次重新读取当前授权目录和报价；仍计入只读调用预算。这样同轮改价、停用、权限调整可生效，也不再产生“缓存命中但没有 models”的异形回执。不新增目录指纹或版本表；其它画布读取缓存保持原行为。

`read_only` 开放查询，但继续校验用户、项目、素材归属和访问权限。查询不写库、不创建任务、不预留积分、不占生成并发槽。24h 成功率不纳入本期合同，避免引入统计刷新和缓存耦合。

### 5. 生成衔接和旧 Run

`generate_media`、`generate_media_batch`、`canvas_preflight` 和 `storyboard` 的显式模型选择统一为 `selectionId`。名字、裸编号、旧三字段不是备选选择方式。需要显式选择的调用缺句柄时要求重新查询。

项目配置的默认模型、`storyboard.split` 省略选择时使用本轮文本模型等已有合法默认语义保留；必须先核对调用方，不把“无显式选择”统一改成随机猜测。

新版句柄按记录 ID 查当前记录，再读取当前所属渠道和模型键；删除重建、停用、权限收回都不能被旧句柄绕过。旧句柄/旧工具选择参数的未执行调用返回可识别的 `model_query_required`，指导重新 `model_list`。不能重写历史工具消息、重放已经完成的生成或重新扣费。已持久化的任务和批次归一输入继续使用现有恢复路径。

实施时查明工具 Schema 在 Run、续跑和 Worker 恢复时的冻结边界；恢复后必须能拿到新合同并重新查询。若无法安全刷新，提交具体阻塞证据和最小切换方案，不留下无限期旧入参兼容。

## 文件职责

| 文件（仓库相对路径） | 职责 |
| --- | --- |
| `backend/internal/app/cloud_agent_model_selection_token.go`、`cloud_agent_model_selection.go` | 句柄版本、用户绑定、记录身份、解析及错误 |
| `backend/internal/app/cloud_agent_model_intent.go`、`cloud_agent_storyboard_models.go` | 类型化查询参数、真实引用、规格和分镜分组 |
| `backend/internal/app/logical_model_quote.go`、`task_creation.go` | 复用现有无副作用准入、规格归一及报价 |
| 新增 `backend/internal/app/cloud_agent_model_catalog_view.go` | 私有类型化响应、公开标签、能力摘要和分页投影 |
| `backend/internal/app/cloud_agent_media_catalog.go` | 目录编排；删除空逻辑目录投影，不删除内部逻辑模型能力 |
| `backend/internal/app/cloud_agent_read_cache.go` | model_list 绕过结果缓存，保留预算 |
| `backend/internal/app/cloud_agent_tool_compile.go`、`cloud_agent_batch_tool_compile.go` | 工具输入合同、只读注册及生成入口选择参数 |
| `backend/internal/app/cloud_agent_media*.go`、`cloud_agent_preflight.go`、`cloud_agent_storyboard*.go` | 仅修改选择解析的实际调用点，保留写路径校验 |
| `backend/internal/app/agent-tool-descriptions.md`、`backend/internal/prompts/agent-system-policy.md`、`backend/builtin/canvas-tools-guide/SKILL.md` | 同步模型可见说明，删除一次性/旧字段手抄指引 |
| `agent/harness/` | 由工具导出命令生成，禁止只手工改制品 |
| `docs/content/docs/backend/code-map.mdx`、`docs/content/docs/overview/features.mdx`、`docs/content/docs/progress/pending-test.mdx` | 合同、职责及待用户确认的真实状态 |

不强行拆出新顶层域包，不改数据库。新增私有响应类型命名为 `cloudAgentModelQueryResult`、`cloudAgentModelCandidate`、`cloudAgentModelQuoteView`、`cloudAgentModelPage`、`cloudAgentModelExclusion`；JSON 字段以上述合同为准。

## 重点审查的五类边界

1. 同名跨渠道、线路标签相同、重命名以及删除后复用旧模型键：始终按记录身份选择（任务 1）。
2. 规范化后才暴露的规格联动、价格档缺失、默认字段和未知用量：查询与提交不能得出不同规则（任务 2）。
3. 未授权或未就绪引用、多分镜混合有效/无效行、行时长冲突：错误明确且不偷偷改输入（任务 3）。
4. 同轮改价、停用、权限收回、缓存反复命中和读取预算耗尽：不使用旧结果绕过限制（任务 4）。
5. 旧 Run 的工具 Schema、压缩后重查、批次恢复和文本默认模型：能恢复且不重复生成扣费（任务 5）。

## 任务 1：以渠道模型记录身份签发和解析选择句柄

**文件：** 上表选择文件；扩展 `cloud_agent_model_selection_token_test.go`、`cloud_agent_model_selection_test.go`。

**接口：** 保留 `issueCloudAgentSelectionID(userID string, selection cloudAgentSelection) (string, error)` / `resolveCloudAgentSelectionID(userID, token string) (cloudAgentSelection, error)` 的服务边界；私有 selection 增加记录身份，新签名内容只含版本、用户与记录 ID。领域解析后再填现有渠道/模型键，不要求调用方猜名。

- [ ] 添加失败测试 `TestCloudAgentSelectionRecordIdentity`：同展示名两条记录句柄不同，互不串选；改展示名不改身份；删记录后用相同渠道键重建，旧句柄不能选择新记录。
- [ ] 添加 `TestCloudAgentSelectionRejectsInvalidAndLegacy`：签名篡改、跨用户、混合旧参数、旧版句柄得到字段错误和重新查询原因；已有内部默认模型路径仍有效。
- [ ] 运行 `go test ./internal/app -run 'TestCloudAgentSelection(RecordIdentity|RejectsInvalidAndLegacy)$' -count=1`，确认先失败，再实现上述身份解析和错误。
- [ ] 重跑专项及既有选择测试；检查签名明文中不含供应商键/渠道名，文案不称加密、一次性或锁价。
- [ ] 聚焦提交，格式遵循 `refactor(agent): 画布选模 - 绑定模型记录身份`；不推送。

## 任务 2：共享规格归一与无副作用报价

**文件：** `logical_model_quote.go`、`task_creation.go`；新增 `cloud_agent_model_quote_test.go`。

**接口：** 从现有 `QuoteChannelModel(userID string, req ChannelModelQuoteRequest) (*LogicalModelQuote, error)` 提取 `prepareChannelModelQuote(userID string, req ChannelModelQuoteRequest) (*preparedChannelModelQuote, error)` 服务方法。私有结果 `preparedChannelModelQuote` 包含 `intent ModelRequestIntent` 和 `quote *LogicalModelQuote`，分别为归一后的有效意图及既有报价。公开报价和 Agent 候选共同调用，不复制计价公式。

- [ ] 添加 `TestCloudAgentModelQuoteUsesBillableSpecs`：能力声明 `720p/1080p × 5s/10s`，只启用 `720p+5s`，请求 1080p 不得成为候选；分辨率和画幅联动冲突不能被默认值消掉。
- [ ] 添加 `TestCloudAgentModelQuoteMatchesReservation`：同价格版本、分组倍率、5s 输出与4s参考视频，比较查询金额和任务创建预留金额，覆盖参考视频计费开/关。
- [ ] 添加 `TestCloudAgentModelQuoteEstimatesAndDefaults`：缺省字段来源明确；token/未知时长 estimated=true；显式非法规格报错。
- [ ] 添加 `TestCloudAgentModelQuoteHasNoTaskSideEffects`：活跃任务满仍能查询，任务数/账单数/积分余额/预留均不变，无供应商请求。
- [ ] 运行 `go test ./internal/app -run '^TestCloudAgentModelQuote' -count=1`，确认测试先失败，再提炼现有准备流程并使其通过；既有创作端报价回归不得改变金额语义。
- [ ] 聚焦提交；不把“预留金额一致”写成“最终实扣始终一致”。

## 任务 3：新查询合同与紧凑投影

**文件：** 意图、目录和分镜分组文件；新增 `cloud_agent_model_catalog_view.go`、`cloud_agent_model_query_contract_test.go`。

**接口：** 内部查询仍由 `cloudAgentQueryModels(userID, canvasID, arguments string)` 编排；返回 `cloudAgentModelQueryResult` 或现有分镜分组容器内的同类型 catalog，参数和 JSON 遵守“目标合同”。

- [ ] 添加 `TestCloudAgentModelQueryContract`：断言 displayName/routeLabel/selectionId/effectiveSpecs/quote；禁止 name、selection、旧选择字段及原始能力树。显式 ChannelLabel 优先，空标签只走规定的中性回退。
- [ ] 添加 `TestCloudAgentModelQueryPagingAndDetails`：21 条同名记录按稳定 ID 分成20+1，total/hasMore/nextOffset准确；详情按句柄获取，非法 view/参数组合拒绝；淘汰项分页不含未授权记录。
- [ ] 添加 `TestCloudAgentModelQueryNoMatchAndFailures`：具体输入/规格/价格档原因可查；数据库/计价故障不冒充空目录；音频未建模状态明确。
- [ ] 添加 `TestCloudAgentModelQueryRealReferences`：跨用户/未就绪/重复引用拒绝；实际参考视频时长参与报价；起止帧 operation 与生成一致。
- [ ] 添加 `TestCloudAgentModelQueryStoryboardSpecs`：多行转交完整规格，相同意图合并；无效行单独报告，时长冲突报错，逐行金额与汇总语义明确。
- [ ] 运行 `go test ./internal/app -run '^TestCloudAgentModelQuery' -count=1` 观察失败，再实现；不以字符串拼接/手工枚举代替任务 2 的归一和报价。
- [ ] 用确定性20模型 fixture记录旧/新返回 JSON 字节数及字段差异，仅作为合同体积证据，不宣称实际 LLM token、延迟或成功率提升；提交。

## 任务 4：只读可发现与实时重查

**文件：** 工具注册、读取缓存及对应测试。

**接口：** `model_list` 从写工具注册闸门中移出；`cloudAgentReadToolCacheable("model_list")` 返回 false，真实查询仍走现有预算和错误处理。

- [ ] 添加 `TestCloudAgentModelQueryReadOnly`：只读规划可见 model_list，不能借此注册任何生成/写工具；拒绝跨用户与无权限查询。
- [ ] 添加 `TestCloudAgentModelQueryAlwaysFresh`：同 Run 同参数查后改价/停用/改变分组访问，再查读取新状态；不返回 cacheReplay 轻回执。
- [ ] 添加 `TestCloudAgentModelQueryReadBudget`：反复重查仍受预算限制；不改变 canvas/storyboard 的既有缓存回放。
- [ ] 运行 `go test ./internal/app -run '^TestCloudAgentModelQuery(ReadOnly|AlwaysFresh|ReadBudget)$' -count=1`，先失败再实现，重跑相关既有缓存和权限测试；提交。

## 任务 5：同步全部生成入口、工具说明和 Run 恢复

**文件：** 工具编译、媒体/批次/分镜/preflight 的实际选择调用点、提示词和技能说明、`agent/harness/`、相关文档；扩展现有 Schema 与恢复测试。

**接口：** Agent 显式选择仅 `selectionId`；默认模型是内部独立策略；既有任务归一输入不重写。复用任务 1 的可识别重查错误。

- [ ] 首先查清本轮 Schema 下发、续跑/恢复和持久工具参数路径，列出实际调用点；补 `TestCloudAgentModelSelectionResumeContract` 固定旧 Run 切换行为。不能仅从最新静态 Schema 推断旧 Run 已更新。
- [ ] 添加 `TestCloudAgentModelSelectionAllEntryPoints`：单次生成、批次、preflight、storyboard 显式选择均接受句柄，旧裸字段拒绝；同名模型不会串线；项目默认和 split 文本默认仍有效。
- [ ] 补恢复断言：旧句柄返回 model_query_required 后能拿到新 Schema 并重查；已提交任务和批次恢复不重复创建、不重复预留积分。压缩后重查返回完整候选。
- [ ] 用同一私有解析入口收敛新合同；不删仍被内部调用的逻辑模型功能，不修改 UI 展示接口。
- [ ] 同步中文工具文案、系统提示词、内置技能及专题文档；`pending-test.mdx` 如实列出真实模型/用户未验收项。
- [ ] 在 backend 执行 `go run ./cmd/export-agent-tool-schema`，同步生成制品；若 Schema 使用版本号，按现有版本策略同步。
- [ ] 运行 `go test ./internal/app -run 'TestCloudAgentModelSelection(AllEntryPoints|ResumeContract)|TestAgentToolSchemaArtifactMatchesRuntime' -count=1`，及受影响既有媒体、分镜、批次恢复专项；提交。

## 任务 6：整体审查与交付

- [ ] 对目标分支 diff 审查权限、报价、公开信息及全部调用方；检查新文件/函数上限和架构基线只能下调；不顺手扩展为全后端重构。
- [ ] 运行 `go test -count=1 ./internal/architecture`、工具 Schema 合同与预算专项；根据实际 diff 选择 Worker 测试。检查命令的测试名实际存在，不能把“没有匹配测试”当通过。
- [ ] 运行真实后端专项集成链路：model_list → selectionId → generate_media → 任务创建预留，使用项目确定性供应商 fixture，覆盖 image/video/audio 及分镜。真实付费供应商生成不是默认授权的验收步骤。
- [ ] 若修改 Run/Worker 恢复交互，补对应真实跨进程确定性 Agent smoke；未运行的浏览器、SSE和真实模型验证单列，不以静态合同测试代替。
- [ ] 如准备 dev PR，按仓库规则通过 changelog 脚本更新 VERSION/CHANGELOG，包含用户可见影响及旧选择需重查说明。
- [ ] 汇报实际基线、分支/工作区、提交、改动文件、测试命令及结果、未覆盖项和剩余风险；附新返回示例，禁止使用真实密钥或供应商敏感信息。
- [ ] 若后续获准推送：fetch/rebase 到正确目标远端最新 main，工作区干净后先运行 `bun scripts/verify-before-push.mjs --base upstream4ai/main --mode affected --plan-only` 审查计划，再运行同参数去掉 `--plan-only` 的统一验证。选中项失败/缺失/skip 不得推送；推送后跟进实际 CI。

## 1030 迁移调查的独立后续项

这部分单独登记，不并入本次模型查询重构：

- 旧在途媒体版本任务到新绑定的迁移缺口：已发现静态路径，未完成运行复现。后续先构造升级前在途任务 fixture，验证 v80/v81 后的绑定和写回，再制定独立修复及历史数据处置方案。
- 版本历史保留30条、生成参数缩减、读取字段瘦身等属于可追溯设计变化；不能未经产品决策恢复全部旧输出。
- 完整工具差异以 REPORT.md 为证据，不把“用户要求所有画布工具都查区别”误写成“全部工具都要在本次重做”。

## 接收与执行说明

本计划交给 DSH 主会话。先读取计划与两份调查材料，在隔离分支完成实施和最小充分验证；自行解决局部实现选择。发现会改变上述用户可见合同、权限边界或导致生产/数据风险的阻塞时，带具体证据回报。不得先推送后补验证，不得把未实施计划记为完成。

## 核心内部入口修复交接

在 DSH 暂停编辑后，以其 `67457b7f9` 为起点完成集中修复。本节只记录已核验的核心修复，不把原计划其余未完成项改为完成。

- 外部单次生成继续严格解析公开选择；内部批次准备、审批编辑、预检与提交改用 `prepareCloudAgentInternalMedia`，再汇入共享准备流程，不重新把内部选择包装成模型参数，也不恢复任何 JSON 信任标记。
- 渠道模型内部选择携带记录 ID，并在恢复/提交时现查当前记录与授权；单条审批单独持久化逻辑模型 ID 或渠道模型记录 ID，按调用与审批 hash 匹配后恢复。项目默认在审批后变更不会覆盖原批准选择。
- 单条与批次的公开调用投影移除内部逻辑/渠道/记录字段，仅显式 `selectionId` 留在公开调用；审批读取接口改用公开 Prepared 投影，内部选择、解析输入、资源签名与固定路线不再经该接口返回。
- 为公开投影实际包含的自定义图片参数、视频开关与首尾帧字段补齐相应生成 Schema，并重新导出 `agent/harness/TOOL_SCHEMA.json`。服务端业务字段、项目默认和分镜文本默认不作为模型的新选择方式。
- 将受影响的媒体、分镜、续跑等测试夹具迁到真实公开句柄，保留内部逻辑路线的权重、固定路线、停用及价档漂移断言。原两项批次失败已通过；没有改为跳过或放宽原业务断言。

实际验证：

```powershell
go test -C backend ./internal/app -run '^(TestCloudAgent(InternalSelection|MultiRoute|PinnedRoute|BatchPinnedRoute|Media|AutoMedia|Storyboard|Selection|ModelSelection|ModelQuery|Permission|Admission|Preflight|Generation|FinishRun|NewMediaVersion|Character|ImageCreatesReferencedNode)|TestGenerationContinuation|TestAgentMedia|TestAgentToolSchema)' -count=1 -timeout 180s
go test -C backend ./internal/app -run '^TestCloudAgentInternalSelection' -count=1 -timeout 90s
go test -C backend ./internal/app -run '^(TestCloudAgentInternalSelection|TestCloudAgentEachToolSchemaStaysWithinBudget|TestAgentToolSchemaArtifactMatchesRuntime)$' -count=1 -timeout 90s
go build -C backend ./...
go test -C backend ./internal/architecture -count=1
git diff --check
```

上述命令实际通过。第三条正则中的 `TestCloudAgentInternalSelection` 带结尾锚，不匹配后缀测试；内部选择用例由第二条及扩大专项实际覆盖，不能重复计数。新增视频链路使用真实画布引用查询，序列化 `effectiveSpecs` 后原样填入生成，经持久化审批恢复创建任务，断言报价等于账单预留。新增批次恢复断言同键重建记录不能替代原记录；新增预检断言公开句柄可核价且不新增任务或订单。

后续仍交由 DSH 按任务 1–6 补齐：

1. 全量审查新合同与内部默认/审批编辑语义，补旧 Run 冻结 Schema、压缩/恢复、动态价格与权限、读预算等原计划用例；现有服务内恢复测试不等于 Worker 跨进程验证。
2. 详情价档深度断言、分镜多行组总价、图片/音频/分镜查询到预留、参考视频和用户组计费、并发已满的纯查询验收仍未完成。
3. 当前工作区 `agent/node_modules` 缺失，未运行 Worker 构建/测试或跨进程 smoke。已读到 `agent/test/tool-contracts.test.ts` 仍把 storyboard 旧渠道字段示例期望为 true，应迁到新合同并实际验证，不能仅生成 JSON 后宣称 Worker 合同通过。
4. 完善专题文档与 pending-test；如准备 dev PR，再按仓库规则更新 VERSION/CHANGELOG 并执行推送门禁。此阶段未推送、合并、部署或进行真实付费生成。

## 恢复验收接手记录

以 `d7cffc7d4` 为起点完成 A/B/C 恢复合同实施，保留此前已通过的图片、音频、分镜、撤销、计费和审批编辑证据，不将本节视为全部原始复选框的机械完成声明。

- A：从原基线 `fd5ed04cce20b5ff2ac9e6defb4a78832426739d` 提取真实旧 `model_list` / `generate_media` Schema；完整封存后，旧活动和待审批目录在新 Service 恢复时先实测失败（错误地继续），再将五个不兼容选模工具执行器升级到 2，使现有目录校验明确拒绝。旧终态历史仍可被新轮继承，父状态保持不变；新轮拒绝裸字段，可查询新句柄并提交。
- B：通过真实 Pi 压缩 begin/query/commit 与持久分支恢复后，经工具 dispatch 重查完整候选，改价反映新金额、停用反映 no_match，查询不创建媒体任务/订单；随后按公开规格与句柄创建，预留等于新报价。读预算通过真实 RuntimePolicy 设置验证，不靠改运行态伪造。
- C：Service 重建覆盖单条/批次 × 渠道/逻辑选择 × 有效/停用八格；校验持久模型/固定线路、价档归属、任务与订单数、可用/预留变化，重复推进不重复预留。隔离 Compose smoke 增加持久审批后重建 Worker 的有效/停用两场景，再重建一次核对无重复任务/订单；不是生产部署。
- 目录预算：扩大回归发现重复工具描述导致超过 64,000 字节，删除查询帮助方法中的重复附加段并精简权威文案，同步 Schema/harness；未提高上限或扩 baseline。
- 独立审查补修：实际注册表仍将 `model_list` 设为 writeOnly，旧的只读测试仅走直接 Schema 编译；补真实只读 Run 冻结目录与 dispatch 红态后修注册。活动批次 `/advance` 和后端 runner 绕过快照版本检查的两条路径也先复现再补新提交前校验，保留已提交项结算及终态清理。测试为 `TestCloudAgentModelSelectionReadOnlyFrozenDispatch` 与 `TestCloudAgentModelSelectionLegacyActiveBatch`。

恢复合同测试：`TestCloudAgentModelSelectionLegacyFrozenExecution`、`LegacyHistoryContinues`、`CompactionRequery`、`QueryDispatchBudget`、`ServiceRestart`（均带 `TestCloudAgentModelSelection` 前缀）。命令与最终结果由本阶段提交说明和本地 ledger 记录。

剩余交付阶段：全量 app、统一 verify-before-push 与必要依赖集成；准备 dev PR 时才更新 VERSION/CHANGELOG。真实供应商、正式页面和多实例权限传播仍待获准环境复验，不以本阶段确定性测试冒充。
