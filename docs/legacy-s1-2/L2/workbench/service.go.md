# `service.go`

> 域：workbench · 角色：工作台目录服务（工具/预设的公开读、管理写、发布、资源校验）与服务 DTO/门面 · 迁移判断：保留并重写 · 代码量：约 537 行

## 1. 角色（承担什么）

`Service` 是旧 workbench 的目录侧门面：公开工具/预设读（带功能开关与媒体 URL 签名）、管理端 CRUD/启停/审计、工具与预设的规范化与资源归属校验；同时定义 `ToolInput/PresetInput/ToolView/...` 全部 DTO。它直接持有 `*repository.Repository`、`AdminGate`、`ResourceAccessIssuer`、`FeatureGate`（`backend/internal/workbench/service.go:21-43`）。任务提交/解析在 `tasks.go`。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造 `New(repo, admin, access, features ...FeatureGate)`：repo 可为 nil（测试只测开关时），gate 为可选变参；无 nil 校验（`:37-43`）。
- ✅ 公开读 `PublicTools(kind)`：先 `validKind`（仅 image/video）→ `requireCatalogFeature(kind)`（缺 gate 503；开关拒绝即返回）→ `repo.WorkbenchTools(kind, true)`（仅 enabled）→ `repo.WorkbenchEnabledPresetsForTools(toolIDs)` → 每个工具 `toolView`；若 `access!=nil` 则 `attachToolMedia`，**图标/封面签名失败整个读失败**（`:145-171`）。
- ✅ 管理读 `AdminTools(actor, kind)`：`requireAdmin`；`kind` 可空或合法；取全部（含 disabled）工具；每个工具取全部预设（含 disabled）；视图清空 `IconURL/CoverURL`（不走资源签名）（`:173-195`）。
- ✅ `CreateTool`：`requireAdmin`→`normalizeTool`→`validateToolResources(actor.ID, icon, cover, capability, guide)`→设 `ID=NewID, CreatedBy/UpdatedBy=actor, Version=1, CreatedAt/UpdatedAt=now`→`normalizeToolPresets`→`SaveWorkbenchToolWithPresets(item,presets,true)`（原子保存工具+预设）→审计 `workbench_tool.create`→返回管理视图（`:197-221`）。
- ✅ `UpdateTool`：`requireAdmin`→取 before→`normalizeTool`→**Kind 不可修改**（`"工具类型创建后不可更改"`）→资源校验→保留 ID/CreatedBy/CreatedAt，`UpdatedBy=actor, UpdatedAt=now, Version=before.Version+1`→保存工具+预设（`false`）→审计 `workbench_tool.update`（含 beforeVersion/version/enabled）→返回（`:223-254`）。
- ✅ `SetToolEnabled`：`requireAdmin`→取 item→仅在**启用**时校验 name 非空/kind 合法 + 资源归属（下线不校验）；记录 before→改 Enabled/UpdatedBy/UpdatedAt/Version+1→保存→审计 `workbench_tool.publish`（文案 发布/下线）（`:256-278`）。
- ✅ `CreatePreset`/`UpdatePreset`/`SetPresetEnabled`：均 `requireAdmin`；Create 要求所属工具存在，`ToolID` 不可空；Update 要求 `ToolID` 不可改、版本 +1；SetEnabled 要求所属工具存在；分别审计 `workbench_preset.create/update/publish`；返回 `presetView`（`:280-348`）。
- ✅ 管理权限/审计：`requireAdmin` 在 `s==nil || s.admin==nil` 时返回 `errors.New("工作台管理权限未配置")`，否则 `admin.RequireAdmin(actor)`；`audit` 缺 admin 返回 `"工作台审计未配置"`，否则 `AppendAudit(actor, action, "workbench", id, summary, data)`（`:360-371`）。**审计失败会让已成功的创建/更新调用返回错误**（写已经发生，非原子；`:217-219,250-252`）。
- ✅ `normalizeToolPresets(actorID, toolID, inputs)`：`nil`→ nil（不管理预设）；最多 `50` 条否则 `"每个工具最多配置 50 条预设"`；每条强制 `ToolID=toolID`；`normalizePreset`；ID 为空→新 ID；ID 非空必须已存在且 `before.ToolID==toolID`，否则 `"预设不属于当前工具"`；保留已存在预设的 CreatedBy/CreatedAt/Version；同批 ID 重复→`"预设重复"`；新预设 CreatedBy=actor/CreatedAt=now；每条 `UpdatedBy=actor, UpdatedAt=now, Version=version+1`（新预设 0→1）；返回指针切片（`:373-409`）。
- ✅ `validateToolResources(adminID, iconID, coverID, capabilityJSON, guideJSON)`：icon/cover 去重后必须 `ResourceForUser(adminID,id)` 存在、`Status==ready`、`Kind=="image"`，否则 `"工具图标和封面必须引用当前管理员已就绪的图片资源"`；`parseCatalogConfig` 失败→`"工具输入配置无效"`；`catalogResourceIDs` 对应的每个资源（槽位封面/示例→image；结果示例→image/video）必须管理员所有、ready、kind 匹配，否则 `"工具输入槽位和效果示例必须引用当前管理员已就绪的对应媒体"`（`:411-439`）。
- ✅ `attachToolMedia`：`access==nil` 直接返回 nil；icon/cover 签名失败→返回错误中断公开读；slot cover/sample、结果示例图片/视频签名失败**忽略**（只追加成功的 URL）；`PublicTools` 每次读都重新签名（`:441-483`）。
- ✅ `normalizeTool`：Kind 必须 image/video；CategoryID 必须 `validCategoryID`（含 ecommerce 🛠️）；`Name` 非空、`Name/CategoryID/Subtitle/Description` 的 rune 上限分别 `120/64/240/12000`；`SortOrder 0..1_000_000`；`Capability/Guide` 必须是 JSON 对象（空/null→`"{}"`，否则 `"字段必须是 JSON 对象"`）；`parseCatalogConfig` 错误→`BadAuthRequest("工具预设结构无效")`；`normalizeCatalogConfig` 错误→`BadAuthRequest(err.Error())`；把规范化后的 inputContract/searchKeywords/surfaces/recommended/recommendationOrder 写回 capability，把 inputHint/resultExample 写回 guide，重新 marshal 为字符串（保留 map 中其它键；数字经 float64 往返）（`:485-538`）。
- ✅ `normalizePreset`：`ToolID/Name/PromptTemplate` 去空格后必须非空；Name ≤120、Summary ≤500、PromptTemplate ≤12000 runes；SortOrder `0..1_000_000`；`DefaultParameters` 必须对象，空/null→`"{}"`（`:540-557`）。
- ✅ `optionalJSONObject`：空或 `null`→`"{}"`；否则 unmarshal 为 `map[string]any`，失败或 nil→`"字段必须是 JSON 对象"`（`:559-568`）。
- 测试：`service_test.go` 7 个（管理 CRUD+审计+公开 URL、非管理员/外来资源/错父、任务快照与归属、未知参数、无工具任务、无预设、系统渠道）；`features_test.go` 2 个。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/workbench.go` 的 `WorkbenchPorts.Catalog`（`handler/workbench_ports.go:9-27`）；`cmd/server/domain_routes.go:136-142` 构造 `workbench.New(repo, admin, svc, FeatureGateFunc)`（`admin`=管理员门 + 审计，`svc` 作 ResourceAccessIssuer）；`bootstrap/prepare.go:33` 空依赖调 `EnsureBuiltinCatalog`。
- 下游：`repository.Repository`（`WorkbenchTools/WorkbenchEnabledPresetsForTools/WorkbenchPresets/WorkbenchTool/ResourceForUser/SaveWorkbenchToolWithPresets/...`）、`model.*`、`kernel.NewID/BadAuthRequest`、`catalog.go` 纯规则、`features.go`。
- 跨域边：`workbench 管理端/公开目录 → assets(资源归属/签名) + audit + policysettings(feature) + store`；这些在绿地全部改为 `api/deps` 端口（`governance` 只消费 audit/assets/policysettings）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：公开读先开关后目录；工具类型创建后不可改；工具/预设版本号递增；预设必须属于当前工具；资源必须管理员所有且 ready、kind 匹配；预设随工具原子保存；公开视图带资源签名、管理视图不带 URL；审计动作命名与 before/after 字段。
- 病灶：① **自持 gate**：`Service` 持有 `AdminGate`、`ResourceAccessIssuer`、`FeatureGate`，PR13 §三.4 明确 workbench 不得自持这些实现；② **直接 repository/model**：所有读写穿透 GORM repo，无 store 端口；③ **部分失败/吞错不一致**：icon/cover 签名失败中断公开读，而 slot/example 签名失败静默忽略；审计在数据写入之后，审计失败留下“已写但报错”；④ **ecommerce 残留**：`validCategoryID` 含 `ecommerce`；⑤ DTO 与业务全塞在一个 537 行文件里（`ToolView` 等 300 行类型区），按“文件长度”而非职责切分；⑥ `New` 变参可选 gate 使缺 gate 成为运行期 503；⑦ 资源校验只对 `adminID` 自己 `ResourceForUser`，管理员无法引用公共/他人资源（可能是有意，但限制需确认 ❓）；⑧ `normalizeTool` 重 marshal capability 可能丢失数字精度/未知顺序，且把“工具预设结构无效”与输入配置错误混为一谈。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench` 的 `catalog`（工具/预设 CRUD 用例 + 规范化纯函数 + 视图）、`governance`（Admin/Audit/Asset/Feature 端口消费）、`store`（SQL）、`surface/http`（路由/DTO）；DTO 归 `api`。目录用例接收 `api.Principal` 等本域类型，不自持 gate 接口实现。
- 保留：全部长度/排序/数量阈值；kind 不可变；版本+1；预设归属与 50 条上限；资源必须 ready/kind 匹配；公开只读 enabled、管理读全部；公开签名、管理不签名；审计 action/summary 字段语义；ecommerce 分类删除。
- 必须改变：gate 经 `governance` 端口（assembly 用 identity/assets/policysettings 实现）；`store` 用 SQL 端口，不直接 repo；审计失败策略明确（建议：写操作与审计同一事务，或审计失败明确记录不回滚——需决策 ❓）；规范化的错误处理统一（非法配置一律拒写）；大文件按 catalog/governance/store 拆；不把 `IconURL` 混进管理 DTO。
- 最小测试：非管理员/非 ready/外来资源/错 kind 拒绝；图标/封面/槽位/示例资源各一例；创建→发布→公开可见→下线不可见；版本递增与 kind 不可变；预设 50 条上限与错父拒绝；公开 URL 签名、管理无 URL；审计恰好一次（写成功）；无 gate/开关拒绝时末读目录；分类白名单不含 ecommerce。

## 6. 证据

- `backend/internal/workbench/service.go:21-43` — 依赖与构造。
- `backend/internal/workbench/service.go:145-195` — PublicTools/AdminTools。
- `backend/internal/workbench/service.go:197-348` — 工具/预设管理写。
- `backend/internal/workbench/service.go:360-439` — 审计、预设规范化、资源校验。
- `backend/internal/workbench/service.go:441-568` — 媒体附件与 normalize。
- `backend/cmd/server/domain_routes.go:136-142`、`backend/internal/handler/workbench.go:82-208` — 装配与路由。
