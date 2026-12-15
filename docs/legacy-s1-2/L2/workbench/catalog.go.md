# `catalog.go`

> 域：workbench · 角色：工具/预设目录配置的解析、规范化与资源引用收集 · 迁移判断：保留并重写 · 代码量：约 173 行

## 1. 角色（承担什么）

定义目录侧的纯数据模型（`InputContract`、`ReferenceSlot`、`ResultExample`、`catalogConfig`）与校验：从 `capability_json` + `guide_json` 解析配置、规范化边界、返回工具引用的资源 ID 与媒体类型。工具/预设的 CRUD 与持久化在 `service.go`；本文件只做纯规则（`backend/internal/workbench/catalog.go:9-86,88-138`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `InputContract{PromptRequired, MinTextReferences, Slots}` 存于 capability JSON，目录与任务准入共用同一契约（`:9-15`）。
- ✅ `ReferenceSlot` 字段：`Key/Name/MediaTypes/ResourceKind/MaxCount/Required/MinCount/CoverResourceID/SampleResourceID`（`:17-27`）；`ResultExample`：标题/描述/图片资源 ID 列表/视频资源 ID（`:29-34`）；`catalogConfig` 另含 `SearchKeywords`、`Surfaces`、`Recommended`、`RecommendationOrder`、`InputHint`（`:36-44`）。
- ✅ `parseCatalogConfig`：空或 `"{}"` 的 capability/guide 视为无配置；`capability` 非对象 JSON 报 `capability:`错误；`inputContract`、`resultExample` 解析失败报错；但 `searchKeywords/surfaces/recommended/recommendationOrder` 与 `guide.inputHint` 的解析错误被 `_ =` 忽略（`:46-86`）。默认 `InputContract{PromptRequired:true, Slots:[]}`。
- ✅ `normalizeCatalogConfig`：`MinTextReferences` 必须在 `0..20`；`Slots` 最多 `20` 个；每个 slot `Key/Name` 去空格非空且 `Key` 不重复；`ResourceKind` 空→`"asset"`；`MediaTypes` 非空且每项只能是 `image|video|audio`；`MaxCount` `1..20`；`MinCount` `0..MaxCount`；`Required && MinCount<1` → 自动 `MinCount=1`； `CoverResourceID/SampleResourceID` 去空格（`:88-126`）。
- ✅ 字符串清理：`SearchKeywords` 去空/去重/上限 `20`；`Surfaces` 同上限 `8`；`InputHint` trim；`ResultExample.Title/Description` trim；`ImageResourceIDs` 清理上限 `8`；`VideoResourceID` trim（`:127-133,148-160`）。
- ✅ `RecommendationOrder` 范围 `0..1_000_000`（`:134-136`）。
- ✅ 工具分类白名单（`:140-147`）：`recommended / people / ecommerce / product / drama-character / drama-scene / storyboard / short-video / scene / enhancement`。🛠️ `ecommerce` 必须从白名单移除（PR13 `distilled/04` §三.1：workbench 清除一切 ecommerce 字段/门面；`greenfield/04` §2.2 “严禁出现 ecommerce…等任何电商字段”）。
- ✅ `catalogResourceIDs`：按顺序去重收集 slot 的 `CoverResourceID/SampleResourceID`（kind=image）、`ResultExample.ImageResourceIDs`（image）、`ResultExample.VideoResourceID`（video）；空 ID 忽略（`:162-182`）。供 `service.validateToolResources` 校验资源归属与类型。

## 3. 连接（谁用它 / 它用什么）

- 上游：`workbench/service.go`（`normalizeTool`/`validateToolResources`）、`workbench/catalog_views.go`（`toolView`）、`workbench/seed.go`（`builtinToolConfig` 构造配置）、`workbench/tasks.go`（`validateTaskCapabilities` 读取 `inputContract`、`toolRequiresPrompt`）。
- 下游：仅标准库 `encoding/json`、`fmt`、`strings`；无 IO。资源校验在 service 层用 `repository.ResourceForUser`。
- 跨域边：`workbench catalog 配置 ← 管理端 tools API`；`workbench → assets` 的资源归属校验由 service 调用（不在本文件）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把所有硬阈值集中成纯函数，目录写入与任务准入共用同一份 `InputContract` 定义（避免两处解析漂移）；`Required` 自动补 `MinCount=1`；资源引用列表去重且带期望媒体类型。
- 病灶：① 同一 JSON 文档里两类字段错误处理不一致——`inputContract/resultExample` 严格报错，`searchKeywords/surfaces/recommended/recommendationOrder` 静默忽略非法值（`:59-70,77-79`），管理端写坏配置可能“保存成功但丢字段”；② `ecommerce` 分类 + seed 大量使用该分类，是退役域残留；③ `validCategoryID` 把展示分类硬编码成 Go 枚举，未与前端/种子资产共享 schema。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench/catalog`（纯规范化/校验放 `catalog/internal`）；`catalog` 只依赖标准库与基础类型，不读 DB；资源归属由 `governance`/`assets` 端口校验。
- 保留：`PromptRequired` 默认 true、`MinTextReferences 0..20`、`Slots<=20`、`MaxCount 1..20`、`MinCount<=MaxCount`、`Required→Min 1`、mediaTypes 三值白名单、SearchKeywords 20 / Surfaces 8 / example images 8、RecommendationOrder 0..1,000,000、去重保序。
- 必须改变：删除 `ecommerce` 分类并定好替代分类（❓见 L1 §8）；所有字段非法值一律显式报错，不静默忽略；分类清单与 seed 用同一份 schema/资产漂移校验；`ResourceKind` 默认值需确认（asset vs 其他）。
- 最小测试：上限/下限边界各一；重复 key 拒绝；非法 mediaType 拒绝；`Required` 自动补 MinCount；非法 `searchKeywords`（如非数组）明确报错；`ecommerce` 分类拒绝；资源引用去重与类型映射（图片/视频）。

## 6. 证据

- `backend/internal/workbench/catalog.go:9-34` — 目录类型。
- `backend/internal/workbench/catalog.go:46-86` — 解析。
- `backend/internal/workbench/catalog.go:88-147` — 规范化与分类白名单。
- `backend/internal/workbench/catalog.go:162-182` — 资源引用收集。
