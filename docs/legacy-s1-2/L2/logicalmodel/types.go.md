# `types.go`

> 域：logicalmodel · 角色：DTO / 目录类型与路由仿真 · 迁移判断：保留并重写 · 代码量：约 240 行

## 1. 角色（承担什么）
旧包的共享类型层 + 一小段纯业务：逻辑模型请求/公开视图/管理视图、`CatalogModel/Graph/Bundle`、`RoutedModel` 相关骨架、`RouteSimulationCandidate/Result`、`Intent`/`CapabilityMatch`、`SimulationOptions`，以及 `SimulateRoute`、`routeDiagnostics`、`SupportsLogicalModelTokenBilling`、`graphChannelIDs`。它同时是外部 JSON 合同与内部编排中间的混合类型文件。

## 2. 业务逻辑（可验证的事实）
- ✅ 意图 `Intent{Capability, Operation, Inputs map[string]int, Options map[string]any, ReferenceVideoDurationsMs []int64}`（`types.go:19-25`）；`Inputs` 只记参考素材数量，`Options` 是模型参数。
- ✅ `SimulateRoute` 先 `MergeIntentDefaults(intent.Options, catalog.Defaults)`，再对产品能力做 `MatchCapability`，并对每条线路生成诊断（`types.go:183-193`）：
  - 线路入池条件：`Route.Enabled && Route.Weight > 0 && match.Matched && !blocked`（`types.go:214-216`）；池优先级取入池线路中最高的 `Priority`，只有 `Priority == poolPriority` 的候选 `InPool=true`（`types.go:227-229`）；
  - 诊断列表按 `Priority` 降序稳定排序；不执行加权抽取（仿真只展示池）；不校验渠道价格档（与真实路由 `eligibleLogicalRoutes` 不同）。
- ✅ `SupportsLogicalModelTokenBilling(capability, protocols)`：`text` 恒真；`video` 要求 `len(protocols) > 0` 且所有协议都满足 `SupportsTokenBilling`（旧实现该函数对 video 实际也返回 true，故 video 需要至少一条已启用线路）；其他能力 false（`types.go:248-261`）。
- ✅ `graphChannelIDs` 从多张模型图去重收集频道 ID，供管理端一次加载系统渠道（`types.go:231-246`）。
- 类型边界：`PublicLogicalModel` 公开字段含 `PricingMode/DisplayPrice/PriceLabel/PriceTiers/CapabilityProfiles/DefaultOptions/Available`，不含 enabled/revision；`AdminLogicalModel` 内嵌公开视图并追加 `Enabled/ActiveRevisionID/RevisionVersion/ConfigurationError/AvailabilityError/Routes`；`AdminLogicalRoute` 带未导出的 `structurallyAvailable`（`types.go:68-128`）。
- 🛠️ 类型重复：`types.go:11-17` 把 `generation` 的 `CapabilitySpec` 等直接类型别名进 `logicalmodel`，同时又有 `CatalogModel` 等自有结构；运行时还要在 `runtime_logical_catalog.go` 做双向转换，说明能力合同存在两个“同物异名”表示。

## 3. 连接（谁用它 / 它用什么）
- 上游：`service.go`（bundle/管理视图）、`catalog.go`、`runtime_router.go`、`runtime_management.go`、`runtime_quote.go`、`runtime_logical_catalog.go`，以及 `drama`（直接用 `logicalmodel.Intent`、`PublicLogicalModel`、`MatchCapability`）。
- 下游：`internal/generation`（能力规格类型）、`internal/model`（持久化模型）、`sort`。
- 跨域边：`Intent`/`PublicLogicalModel`/`CapabilityMatch` 是目录与路由的对外读契约，`task`、`generation`、`drama` 通过它们调用报价与选路；绿地应把这些收拢进 `capability/logicalmodel/api/contract.go`，并只导出 `api`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：`Intent` 的“能力+操作+参考素材数量+参数”抽象，以及 `Priority` 入池/同池可视化语义，是管理员解释路由的所需信息。
- 反面 1：DTO、内部图结构、业务函数 `SimulateRoute` 同文件；公开 JSON 字段与持久化字段（`json:"-"`）混用，引出后面的 `runtime_state_wire.go` 补丁。
- 反面 2：`CapabilitySpec` 用 alias 从 `generation` 借来，`logicalmodel` 再包一层转换；这使“能力合同归谁”模糊，违反"一个合同唯一源"。
- 反面 3：公开视图 `Available` 与 `PublicChannelModel.Available` 含义不同（前者=覆盖度+健康线路，后者=有效价格档数>0，`runtime_catalog.go:152`），同名不同义易误用。

## 5. 绿地重写落点（What if rewriting）
- 落点：对外类型放 `capability/logicalmodel/api/contract.go`；`SimulateRoute` 与入池判定移入 `routing/internal`（纯函数，无 `net/http` 依赖）；`types.go` 中 `Bundle/Graph/CatalogModel` 等内部聚合不再出现在 api。
- 要保留的语义：Intent 形状、`Priority` 最高池、`Weight>0`、仿真不改变真实选择；`SupportsLogicalModelTokenBilling` 的 text/video 规则。
- 必须改变的做法：不 alias 其他域类型；公开 DTO 与内部聚合分离；不把 JSON 隐藏字段当成“状态合同”。
- 最小测试点：仿真候选排序/InPool（高优先级池内多条）；`text`/`video` token 支持表驱动；`PublicLogicalModel` 序列化不含 enabled/revision 等管理字段。

## 6. 证据
- `backend/internal/logicalmodel/types.go:19-25,39-66,68-128` — Intent、请求、公开/管理视图。
- `backend/internal/logicalmodel/types.go:183-229` — `SimulateRoute` 与入池规则。
- `backend/internal/logicalmodel/types.go:248-261` — token 计费能力判定。
- `backend/internal/logicalmodel/runtime_logical_catalog.go:112-167` — 与 `generation` 类型的双向转换。
- `backend/internal/logicalmodel/runtime_catalog.go:132-154` — 渠道模型 `Available` 语义。
