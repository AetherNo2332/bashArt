# `application/application_projection.go`

> 域：creationplatform · 角色：空画布模板 / 批准基线取数 / 文本参考能力校验 / 报价包装 / 安全配置导出 · 迁移判断：明确退役 · 代码量：约 63 行

## 1. 角色（承担什么）

CreationRun 的“投影/杂项”文件：生成空画布文档（`emptyCreationCanvas`）、从画布文档计算批准基线（`creationApprovalBaselineForCanvas`）、校验文本模型的图片参考上限并解析占位符（`validateCreationTextReferences`）、导出 `CreationQuoteFor`、`SafeConfigRaw`。

## 2. 业务逻辑（可验证的事实）

- ✅ `emptyCreationCanvas(id, now)`（`:12-14`）：默认文档 `{id, referenceFieldsVersion: references.Version, title:"智能创作", createdAt/updatedAt: RFC3339Nano, nodes:[], connections:[], chatSessions:[], activeChatId:null, backgroundMode:"dots", showImageInfo:true, viewport:{x:0,y:0,k:1}, previsScenes:[]}`。→ 新建 CreationRun 画布的模板；绿地 Canvas 2.0 建画布有自己的默认（`canvas2/08` 设定字段/默认值）。
- ✅ `creationApprovalBaselineForCanvas(store, userID, canvasID, ops)`（`:16-22`）：读 `CanvasDocument(user,canvasID)` → `creationApprovalBaseline(raw, ops)`（`application_legacy_3.go:90-129`：对每个 `update_node` 记录被改字段的旧值，形成 `{nodes:[baseline...]}`，用于后续手工编辑检测）。**批准基线只在 `update_node` 上有内容**，`add_node`/`connect_nodes` 不进基线（新节点/新连线由批准 ops 本身约束）。
- ✅ `validateCreationTextReferences(channelID, resolved, task, prepared)`（`:24-48`）：
  - 解析 `task.InputJSON` 的 `referenceImages` 与 `agentRequests`；
  - 若有图片参考：取 `prepared.ChannelModel`（无则 `store.ChannelModelByKey(channelID, resolved["model"])`）→ `generation.DecodeModelCapabilityConfig(cm.CapabilityConfigJSON)`；要求 `profile != nil && profile.Text != nil && profile.Text.References.MaxImages >= len(images)`，否则 400 “当前文本模型未配置足够的图片理解能力”（`:41-44`）；
  - 最后 `generation.ResolveResourcePlaceholders(agentRequests, referenceImages, false)`（解析文本 agent 请求里的资源占位符，`false` 表示不忽略错误）。
  - → 文本模型的图片参考支持由 capability profile 的 `Text.References.MaxImages` 决定，不是固定上限；能力缺失 fail-closed（400）。
- ✅ `CreationQuoteFor(task, order, signature, expires)`（`:50-53`）→ `creationQuoteFor`（`application_legacy_1.go:274-293`）：用任务/order/price signature 生成 **CreationRun 版** `CreationQuote`（与 `/platform/v1` 的 `Quote` 不同算法/字段）。
- ✅ `SafeConfigRaw(raw)`（`:55-63`）：把 JSON 解成 map，再 `creationSafeConfig` 只保留白名单 key 并回 marshal；空 raw 也能处理（`len(raw)>0` 才解）。`creationSafeConfig` 的白名单见 `application_legacy_1.go:225-233`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_legacy_3.go:141-236`（`createRunCanvas` 用 `emptyCreationCanvas`；`proposal-approve` 用 `creationApprovalBaselineForCanvas`）；`application_legacy_1.go:267`（`validateCreationTextReferences`）；`canvas/application/storyboard.go:179,282`（`cpapp.CreationQuoteFor`）；`application_legacy_1.go`/`legacy_2.go` 里 `SafeConfigRaw` 的调用方（组合根/画布适配器，见 decommission §1.3/§1.4）。
- 下游：`canvas/references`（`references.Version`）、`generation`（`DecodeModelCapabilityConfig`、`ResolveResourcePlaceholders`、`ResourcePlaceholderReference`）、`model`、`kernel`、`store` 的 `RunTx`。
- 跨域边：`creationplatform/application → canvas/references`、`→ generation`（能力配置/占位符）、`→ model`；`canvas → cpapp.CreationQuoteFor`。绿地：空画布默认/批准基线属 canvas；文本参考 MaxImages/占位符解析属 `generation`；报价属 `billing`/`task`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：文本参考的“上限来自模型 capability profile，未配置就拒绝”是 fail-closed 的好例（对应 GEN/能力匹配）；`ResolveResourcePlaceholders` 说明 agentRequests 里可带资源占位符，文本参考需要解析绑定。
- 问题：把画布模板/基线（canvas 域）与文本参考能力（generation 域）与报价（billing/task）混在 CP 的 application，正是 decommission 所说“CP 里 39% 其实是业务域自己的规则”。拆后各回各家。
- 问题：`CreationQuoteFor` 是另一个报价入口（与 `BuildQuote` 并存），并且被 canvas 故事板直接调用 → 报价两套算法、TTL 不同（10m vs 5m），需统一。
- ❓ `emptyCreationCanvas` 的字段（`backgroundMode/showImageInfo/previsScenes/chatSessions` 等）是否已进入 Canvas 2.0 的默认設定（`canvas2/08`）？绿地建画布默认应由 canvas 自己声明，若缺字段会出现前后端默认不一致；确认。

## 5. 绿地重写落点（What if rewriting）

- 落点：`emptyCreationCanvas` 字段模板 → `canvas`（Canvas 2.0 默认）；`creationApprovalBaselineForCanvas` → **退役**（CreationRun 审批链退役；若 Agent 审批需要基线，由 Agent SDK 侧冻结）；`validateCreationTextReferences` → `generation/submission` 的能力匹配（`Text.References.MaxImages`，fail-closed）或 `task/intake` 预检；`CreationQuoteFor` → `task.QuoteTask` + `billing.Quoter`；`SafeConfigRaw` → `task` 输入净化或退役（新 `Intent.Options` 由工具/预检声明）。
- 保留：文本参考上限由 profile 决定、未配置即拒；`safeConfig` 白名单剔除前端凭据字段（交 task/canvas 输入守卫复核）。
- 最小测试：`MaxImages=0` 且带 1 张图 → 拒；`MaxImages=2` 带 2 张 → 通过；占位符无法解析 → 拒；空画布默认字段完整；基线只记 `update_node` 的旧值。

## 6. 证据

- `backend/internal/creationplatform/application/application_projection.go:12-22` — 空画布与基线取数。
- `backend/internal/creationplatform/application/application_projection.go:24-48` — 文本参考能力校验与占位符。
- `backend/internal/creationplatform/application/application_projection.go:50-63` — 报价与安全配置导出。
- `backend/internal/creationplatform/application/application_legacy_1.go:225-233,274-293` — `creationSafeConfig` 白名单与报价构造。
- `backend/internal/canvas/application/storyboard.go:179,282` — canvas 侧消费 `CreationQuoteFor`。
