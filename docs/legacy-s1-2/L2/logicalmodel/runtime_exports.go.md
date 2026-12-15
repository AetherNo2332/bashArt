# `runtime_exports.go`

> 域：logicalmodel · 角色：旧 Host 的万能 Raw JSON 出口（解析/报价/管理/选择） · 迁移判断：仅作反例 · 代码量：约 233 行

## 1. 角色（承担什么）
旧 `Runtime` 对宿主暴露的“门户”文件：约 15 个 `...Raw` 方法覆盖用户解析（只回渠道模型 / 完整路由选择）、能力归一、任务能力校验、用户/系统逻辑模型目录、渠道/逻辑模型报价、管理员 CRUD/仿真、电商探测、pinned 构造、`PrepareChannelModelQuote`。所有方法先 `Ready()`，入参/出参多为 `json.RawMessage`。它是旧架构“一个 Runtime + Raw JSON”接口哲学的集中体现。

## 2. 业务逻辑（可验证的事实）
- ✅ 解析类：`ResolveLogicalModelRaw`（`:37-56`）返回选中的渠道模型 state（旧 Agent 合同只回渠道模型）；`ResolveTaskLogicalModelRaw`（`:60-87`）支持 pinned（`pinned.LogicalModelID==logicalID` 时 `resolvePinnedLogicalModel`，否则普通解析）并返回完整 `RoutedModel` state；`NormalizedChannelModelCapabilityRaw`（`:89-99`）从 state 还原渠道模型再归一；`ValidateTaskCapabilityRaw`（`:101-106`）转发 `taskValidator`。
- ✅ 目录/报价类：`ModelCatalogForUserRaw`（`:108-129`）、`PublicLogicalModelsForUserRaw`（`:131-152`）、`PublicSystemLogicalModelsRaw`（`:154-160`）、`QuoteChannelModelRaw`（`:162-172`）、`QuoteLogicalModelRaw`（`:174-184`）；空 raw 表示无 intent。
- ✅ 管理类：`AdminLogicalModelsRaw`、`SaveAdminLogicalModelRaw`、`DeleteAdminLogicalModel`、`SimulateLogicalModelRouteRaw`、`SaveAdminLogicalModelStateRaw`（带 `sourceID` 覆盖 `SourceChannelModelID`）；都需 `*model.User` 并依赖 `RequireAdmin`。
- ✅ 其他：`EcommerceChannelModelMatchesIntent`（`:225-230`，🛠️ 电商退役）；`PinnedRouteFromPreparedTask`（`:232-234`）；`PrepareChannelModelQuote`（`:255-264`）返回 typed `PreparedChannelModelQuote{Intent, Quote}`（少数非 Raw）。
- 所有新规则都在被转发的方法里；本文件只做解码/分发/编码。它相当于旧 API 面，导致 `logicalmodel` 的实际对外契约无法从接口稳定描述。

## 3. 连接（谁用它 / 它用什么）
- 上游：旧 Host/`service` 的端口（bootstrap 把 `*Runtime` 注入 handler、task application、drama、agent 等）；`runtime_state_wire.go` 中同类 State 版出口。
- 下游：`runtime_router.go`、`runtime_quote.go`、`runtime_catalog.go`、`runtime_management.go`、`runtime_logical_catalog.go`、`runtime_selection.go`、`runtime_pinned.go`、`runtime_bridge.go`（能力/任务校验）。
- 跨域边：绿地把这些能力拆成 `logicalmodel/api` 的 `Directory`/`Router`/`Admin`/`Groups`/`Attempts` 等 typed 接口（见绿地下游 `capability/logicalmodel/api/contract.go`）；报价归 billing；任务能力校验归 generation/task。

## 4. 反思（旧实现的反面教材或可复用内核）
- 反面 1：**Raw JSON 是主要跨包契约**：无法编译期约束字段、类型、空值；`runtime_read_exports.go`、`runtime_billing_exports.go`、`runtime_state_wire.go` 又各补一部分，调用方必须知道“该调哪个 Raw”。绿地 G1/G2/G3 明确禁止这种桥，改 typed `api`。
- 反面 2：一个文件混合了用户读、管理员写、报价、选路、能力校验、电商探测，职责无边界；`Runtime` 成为 god object 的公开面。
- 反面 3：State 版（`runtime_state_wire.go`）与 Raw 版重复同一操作（如 `ResolveTaskLogicalModelRaw` vs `ResolveTaskLogicalModelStateRaw`），一处改漏就会出现隐藏字段丢失（旧 `model_access.go` 的补丁即由此而来）。
- 反面 4：`EcommerceChannelModelMatchesIntent` 属已退役域（PR13 distilled/04 §三.1），不得迁。
- 可复用内核：用例清单本身是有价值的：目录读、解析、报价、管理 CRUD/仿真、能力校验、任务重试/切线、pinned 复核。绿地按用例逐一设计 typed api + contracttest。

## 5. 绿地重写落点（What if rewriting）
- 落点：不迁移本文件。对应的绿地 api 面（以 PR13 §1.2 与现有 `api/contract.go` 为准）：
  - `Directory`（模型/revision/线路/SKU 读）、`Admin`（模型/归档/revision/线路/价格 SKU）、`Router`（Candidates/Select/Resolve/ResolvePinned）、`Groups`、`Attempts`、`Audit`；
  - 报价：`billing.Quoter`（`api`），`logicalmodel` 只提供路由价格事实；
  - 能力校验：`generation` 的规格校验 + `logicalmodel/routing` 的 Match；
  - 用例编排在 `module.go`，HTTP 在 `surface/http`，跨域在 `assembly` 注入。
- 要保留的语义：每个用例都必须先校验依赖/权限；pinned 语义；管理写后失效；空 intent 的目录查询。
- 必须改变的做法：全部 typed；不导出 Raw/state；一个操作只保留一个入口；删电商；`Ready()` 改为构造期 Deps 校验（module.New 失败）。
- 最小测试点：`api/contracttest.Run` 覆盖 Directory/Router/Admin/Group/Attempts；`surface/http` 表驱动测目录/报价/管理/仿真；错误为 typed 哨兵。

## 6. 证据
- `backend/internal/logicalmodel/runtime_exports.go:37-106` — 解析/能力/校验 Raw 出口。
- `backend/internal/logicalmodel/runtime_exports.go:108-184` — 目录与报价 Raw 出口。
- `backend/internal/logicalmodel/runtime_exports.go:186-264` — 管理、电商、pinned、PrepareQuote 出口。
- `backend/internal/logicalmodel/runtime_read_exports.go:11-124` — 重叠的 State/Raw 读出口。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.2 — 绿地子包与 api 方向。
