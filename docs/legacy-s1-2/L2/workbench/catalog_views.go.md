# `catalog_views.go`

> 域：workbench · 角色：目录读模型投影（ToolView/PresetView/InputContractView/ResultExampleView） · 迁移判断：收敛合并 · 代码量：约 42 行

## 1. 角色（承担什么）

把持久化行 `model.WorkbenchTool/Preset` 转成对外展示视图：组装 tool 的字段、解析 capability/guide 里的展示配置（InputHint/SearchKeywords/Surfaces/Recommended/InputContract/ResultExample）、拼 presets；另提供 `toolIDs` 与 `validKind`。不做持久化与权限（`backend/internal/workbench/catalog_views.go:9-50`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `validKind` 仅允许 `image`/`video`（`KindImage/KindVideo` 来自 `model.WorkbenchKind*`，`:17`；`service.go:16-19`）。
- ✅ `toolIDs` 保序提取工具 ID 列表（`:9-15`）。
- ✅ `toolView(item, presets)`：复制全部展示字段；`Capability`/`Guide` 原样转为 `json.RawMessage`；`InputHint/SearchKeywords/Surfaces/Recommended/RecommendationOrder` 与 `InputContract/ResultExample` 来自 `parseCatalogConfig`，**解析错误被忽略**（`config, _ :=`，`:20`）；`Presets` 初始化为非 nil 空切片再逐个 `presetView`（`:19-33`）。`IconURL/CoverURL/CoverURL/SampleURL` 由 service 的 `attachToolMedia` 另行填充。
- ✅ `inputContractView`：复制 `PromptRequired/MinTextReferences` 与每个 slot 的 9 个字段；`Slots` 初始为非 nil 空切片（`:35-41`）。
- ✅ `resultExampleView`：复制 title/description/imageIDs/videoID（`:43-45`）。
- ✅ `presetView`：复制 ID/ToolID/Name/Summary/PromptTemplate/`DefaultParamsJSON`→`DefaultParameters` 原始 JSON/SortOrder/Enabled/Version/UpdatedAt（`:47-50`）。
- ⚠️ `toolView` 若 `CapabilityJSON` 损坏（真实 DB 里的旧数据/非规范写入）会静默返回默认 `InputContract{PromptRequired:true,Slots:[]}`，与 `tasks.go` 的 `toolRequiresPrompt` 处理保持一致但掩盖坏数据。

## 3. 连接（谁用它 / 它用什么）

- 上游：`workbench/service.go` 的 `PublicTools`/`AdminTools`/`adminToolView` 调 `toolView`/`presetView`；`CreatePreset`/`UpdatePreset` 返回 `presetView`。
- 下游：`model.WorkbenchTool/WorkbenchPreset`、`catalog.go` 的 `parseCatalogConfig`/`InputContract`/`ResultExample`、`service.go` 的视图类型。
- 跨域边：`workbench catalog 读面 → HTTP GET /api/workbench/tools（及 admin）`；不在本文件跨其他域。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：视图与持久化行分离、空切片非 nil（JSON 稳定为 `[]`）、原始 JSON 透传保留扩展字段、解析失败不 panic。
- 病灶：① `parseCatalogConfig` 的错误被 `_` 忽略，展示层与写入层对同一坏配置处理不同；② `ToolView` 把 `Capability/Guide` 原文与派生展示字段（InputHint 等）混在同一 DTO，客户端难以区分“源配置”与“投影”；③ 视图类型定义在 `service.go`（`ToolView` 等 300+ 行类型区），本文件只做映射，文件边界按“代码长度”而非职责切分。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench/catalog` 的视图投影（纯函数）或 `views` 子包的目录读模型；项目/任务列表视图走 `views`。DTO 归 `modules/workbench/api`。
- 保留：字段语义、原始 JSON 透传、空 presets/slots 为非 nil、`validKind` 两值、保序。
- 改变：解析错误在写时已阻止（不落坏 JSON），读时若遇到坏数据应显式报错或降级为明确错误标记；`ToolView` 拆清“源配置”与“派生提示”；直接使用 `api.Tool` 类型避免 `model.*` 泄漏。
- 最小测试：无 preset 时返回 `[]` 而非 nil；capability 损坏时行为显式；`toolIDs`/preset 映射保序；对全部字段做 round-trip 断言。

## 6. 证据

- `backend/internal/workbench/catalog_views.go:9-50` — 全文。
- `backend/internal/workbench/service.go:145-195` — 调用方（PublicTools/AdminTools）。
- `backend/internal/workbench/catalog.go:46-86` — 被忽略错误的解析来源。
