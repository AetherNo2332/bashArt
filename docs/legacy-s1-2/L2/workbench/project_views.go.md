# `project_views.go`

> 域：workbench · 角色：项目/分镜/资产的读模型投影与分页、按单元过滤任务 · 迁移判断：保留并重写 · 代码量：约 204 行

## 1. 角色（承担什么）

一组纯投影/过滤函数，供工作台项目视图/分镜视图使用：分页规范化、总览指标映射、资产 facet 计数、镜头引用的“当前资产 + 引用版本 + 表示”组装、按章节/镜头过滤任务。不含 IO 与权限（`backend/internal/workbench/project_views.go:9-225`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `NormalizePage(page,pageSize,maximum)`：`page<1→1`；`pageSize<1→40`；`pageSize>maximum→maximum`；否则原值（`:21-32`；测试默认 40/上限裁剪）。
- ✅ `NewPageState`：`HasMore = int64(page*pageSize) < total`（精确等于 total 时 false，`:34-39`）。
- ✅ `BuildOverviewMetrics`：`TimelineRenderSucceededCount` 映射为 `RenderSucceededCount`，其余字段同名拷贝（`:58-83`；测试 `TestBuildOverviewMetricsMapsTimelineRenderCount`）。
- ✅ `BuildOverviewUnits`：按输入行顺序转换；nil 输入返回**非 nil 空切片**（`:99-105`）。
- ✅ `BuildAssetFacetCounts`：把 category/folder 的 `(Key,Count)` 行转为两个 map；nil 输入返回非 nil 空 map；无排序/保留重复键（后者覆盖）（`:112-122`）。
- ✅ `AssembleShotReferences[T]`：以 `AssetVersionID` 建索引；按 reference 输入顺序：版本不存在→`ErrShotAssetVersionUnavailable`；`version.AssetID` 在 assets map 不存在→`ErrShotProjectAssetUnavailable`；representations 按版本聚合（保持原顺序），无则非 nil 空切片；返回 `ShotReference{Reference, Asset, ReferencedVersion{ID,AssetID,Version,Representations}}`；nil refs→非 nil 空切片；出错返回 nil（`:152-191`；测试保序、空表示、缺版本/缺资产）。
- ✅ `ShotReferenceVersionIDs`/`ShotIDs`：保序提取，nil→非 nil 空切片（`:144-150,193-199`）。
- ✅ `FilterTasksByUnit(tasks, unitID, shotIDs, contextOf)`：对每个 task 取 context（`ok=false` 跳过）；`context.ChapterID==unitID` 收录；否则 `context.ShotID ∈ shotIDs` 收录；保持输入顺序；nil→非 nil 空切片（`:201-225`；测试含 no-context/empty-context 排除）。
- 这些函数本身正确，但数据模型（`ProjectUnit`、`Shot`、`ShotAssetReference`、`AssetVersion`、`AssetRepresentation`）来自项目/分镜/资产域，**不是**工具目录；放在 `workbench` 包意味着 workbench 直接依赖项目域模型（`:4,85-142,193`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧工作台/项目读侧 handler/service 调用（旧 app/handler 不在本域范围；本文件被 `project_views_test.go` 直接覆盖）；`cmd/server` 装配的 workbench/项目视图端口。
- 下游：`model.ProjectUnit/ShotAssetReference/AssetVersion/AssetRepresentation/Shot`；`AssetVersion` 的 `AssetID→assets map[string]T` 由调用方提供；无 repository/HTTP。
- 跨域边：`workbench 项目视图 → project/storyboard/asset 读模型`（若迁移到 `views` 子包，需经 `api` 或由 assembly 注入读模型）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：所有纯函数对保序、非 nil 空切片、缺版本/缺资产的明确错误、nil 安全；`HasMore` 用乘法而非除法避免边角。
- 病灶：① **归属混杂**——项目/分镜/资产投影放 workbench 包，PR13 `greenfield/04` §2.2 把 `views/` 定为“画廊列表/项目视图投影”，但 `ProjectUnit/Shot` 是 drama/project 资产域对象，长期应由项目/资产域提供视图或独立 read model；② 204 行纯函数中没有一个与工具/预设/批次直接相关，却在 workbench 域 L2 计数，属于“域包膨胀”；③ 投影靠调用方提供 `assets map[string]T` 与 `contextOf` 闭包，装配逻辑散落；④ `AssembleShotReferences` 的错误是两个未分类 sentinel，上层难以稳定映射 HTTP 状态。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench/views`（画廊列表 + 项目视图投影，按 PR13 §2.2）**或**项目/资产域自己的读模型（若 `ProjectUnit/Shot` 归其所有）；最终归属需主控裁决（❓见 L1 §8）。
- 保留：分页默认 40 与上限裁剪、`HasMore` 公式、指标映射、保序、非 nil 空切片、引用版本/资产缺失的两种错误、按章/镜过滤逻辑。
- 改变：用 `views` 自己定义的 DTO / `api` 类型取代 `model.*` 直引；分页上限由调用方显式传入（避免不同 endpoint 各写 100）；错误分类进 `api/errors`；若留在 workbench，只能消费项目/资产 `api` 或 assembly 注入的读端口，不能直接 import 其实现/store。
- 最小测试：分页边界（0/-1/超上限/精确最后一页）、指标映射、facet 空 map、引用保序与空表示、缺版本/缺资产、任务按章/镜过滤与 nil 空切片。

## 6. 证据

- `backend/internal/workbench/project_views.go:21-122` — 分页/指标/facet。
- `backend/internal/workbench/project_views.go:144-199` — 镜头引用与 ID 提取。
- `backend/internal/workbench/project_views.go:201-225` — `FilterTasksByUnit`。
- `backend/internal/workbench/project_views_test.go` — 8 个测试。
