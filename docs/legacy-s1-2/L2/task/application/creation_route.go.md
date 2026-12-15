# `application/creation_route.go`

> 域：task · 角色：任务路由准备（逻辑模型 / 系统渠道 / 自定义 / 工作流分派） · 迁移判断：收敛合并 · 代码量：约 179 行

## 1. 角色（承担什么）

`prepareRoute` 的路由分派与两种实现：逻辑模型（前台模型）路由与系统渠道路由；另含 `PrepareModelRoute`/`SystemChannelSelectionRaw` 对外包装、`SystemSelection.channelModel/normalizedCapability` 与 `recordPreparedSystemChannel`。

## 2. 业务逻辑（可验证的事实）

- ✅ `prepareRoute`：`resolveExplicitTaskRouteKind`→若 workflow 直接 `RequireWorkflow`（不路由）；`frontendModels` 开关开且非系统/自定义→`prepareLogicalRoute`；否则若 `LogicalModelID` 非空报“模型目录已更新”；custom→返回 nil；否则 `ModelAccess(user)` + `resolveSystemChannelModelSelection`（`creation_route.go:15-42`）。
- ✅ `prepareLogicalRoute`：必须 `LogicalModelID`；`logicalmodel.IntentFromTaskInput(input,kind,operation)`；优先用 `Preparation.PinnedRoute`；`ResolveTaskLogicalModelRaw` → `DecodeRoutedState`；图片 capability 时 `capabilityOptions`=intent.Options；若 `Preparation != nil` 记录 Routed/ChannelID/ChannelModelID/ChannelModel（`StateRoutedWire.Channel`）到 Preparation；返回 `Routing{LogicalModelID,RevisionID,RouteID,ChannelModelID,Code,Provider:"managed",Run:1}` + `applyRoutedProviderSelection`（`:72-112`）。
- ✅ `SystemSelection.channelModel` 读 `ChannelModelState`→`StateChannelWire`→`ChannelModelFromState`；`normalizedCapability` 把 ChannelModel+RuntimeState 包 envelope 交 normalize 回调得到 `ModelCapabilityConfig`（`:113-144`）。
- ✅ `recordPreparedSystemChannel` 只写 `Preparation` 快照字段（含 UpdatedAt）（`:145-155`）；`optionString` fmt.Sprint；`capabilityOptionsFromConfig` 对 image 用 `imageParameters`，否则按 canonical 名过滤声明过的 option（`:156-182`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation_preflight.go:78-80` → `prepareRoute`；`application/system_selection.go` 的 `ResolveRaw`/`resolveSystemChannelModelSelection`；下游：`logicalmodel`（IntentFromTaskInput/ResolveTaskLogicalModelRaw/DecodeRoutedState/…）、`generation`、`kernel`。跨域边：task → logicalmodel 大范围 API。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：路由逻辑深度依赖 logicalmodel/generation 内部（RoutedState/Channel wire/能力规格），属于“task 包内战了模型域”的跨域编排，导致 task 不能独立于 logicalmodel 演进/编译；`PrepareModelRoute` 与 `PrepareModelRoute` 顶层（`task/creation.go`）同名两套。做得好：`PinnedRoute` 固定路由（报价与提交一致）、服务端路由回写、系统渠道受 access 分组限制。

## 5. 绿地重写落点（What if rewriting）

归 `capability/logicalmodel`（路由解析）+ `capability/generation`（能力规格/参数）在 `Preparer` 内完成；`api.Preparer.Prepare` 返回冻结的 `Prepared`（task_type/capability/operation/logical_model/revision/channel/price/plan/charge）；task 只存路由结果列，不解析逻辑模型状态。报价与提交共用同一 Prepared（QuoteTask 同源）。

## 6. 证据

`backend/internal/task/application/creation_route.go:15-58,62-112,113-182`；下游契约 `logicalmodel`/`generation`（相邻域）。
