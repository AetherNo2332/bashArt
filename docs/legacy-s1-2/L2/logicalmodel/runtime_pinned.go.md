# `runtime_pinned.go`

> 域：logicalmodel · 角色：已批准报价的 PinnedRoute 快照与一致性复核 · 迁移判断：保留并重写 · 代码量：约 92 行

## 1. 角色（承担什么）
把“已批准的任务/订单”固化成 `PinnedRoute`（逻辑模型、revision、线路、渠道模型、价格档），在创建/重提时要求实际选路与批准时完全一致；任何变化（revision 更新、线路不可用、价格档变化）都返回 409“刷新报价并重新批准；未提交任务”。防止授权后价格/版本漂移。

## 2. 业务逻辑（可验证的事实）
- ✅ `pinnedRouteFromPreparedTask(task, order)`（`runtime_pinned.go:10-55`）：任务无 `LogicalModelID` → nil；`PriceTierID` 优先取订单，其次从 `task.InputJSON.config.priceTierId` 取；返回五项快照（均去空白）。这是审批时价格档的权威来源。
- ✅ `resolvePinnedLogicalModel(access, logicalModelID, intent, pinned)`（`:57-152`）：
  1. 从路由目录快照取模型；不存在 → “所选模型不可用”；
  2. `pinned.LogicalModelRevisionID` 必须非空且等于当前 revision，否则 409“模型版本已更新，请刷新报价并重新批准；未提交任务”；
  3. 合并默认值/图片尺寸归一、图片参数必填校验、`MatchCapability(ProductSpec, intent)` 失败 → `CapabilityMismatchError`；
  4. `eligibleLogicalRoutes`（分组可见/能力/价格/健康/最高 priority 池）后按 `pinned.RouteID` 与 `pinned.ChannelModelID` 精确查找；找不到 → 409“已批准的模型供应线路已变化或暂不可用…”；
  5. channel 策略：`PriceTierForIntent` 必须有档；若 pinned 带 `PriceTierID` 且不相等 → 409“模型价格档已变化…”；
  6. unified 策略却带 `PriceTierID` → 同样 409（统一价不应有档）；
  7. 成功返回带已固定 revision/route/channel/priceTier/intent/defaults 的 `RoutedModel`。
- ✅ 注意：pinned 模式**不重新加权抽取**，而是在当前 eligible（仍要求最高 priority 池）中指定查找；如果批准后出现更高 priority 的新线路，原 pinned 线路会不在 eligible 池里 → 409。这保证“批准的就是执行的”，但管理员新增更高优线路会使在途审批失效。
- ✅ 价格档一致性只比较 `PriceTierID`，不直接比较价格数值；若价格值在同 ID 下被改（旧价格档是否可变），需存储侧保证档位价格版本不可变/不可改价。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go:60-87`（`ResolveTaskLogicalModelRaw` 带 pinned）、`runtime_state_wire.go:161-179`（state 版）；调用方是任务创建预检（`task` 的 `Preflight`/批准流程）。
- 下游：`routeCatalogSnapshot`、`eligibleLogicalRoutes`、`PriceTierForIntent`、`ResolveIntent`、`MatchCapability`、`CapabilityMismatchError`、`creationConflict`（409）。
- 跨域边：PinnedRoute 是 `task` 的“授权上限/报价快照”与 `logicalmodel` 选路之间的校验合同；绿地应由 `logicalmodel/api` 的 `Resolve(modelID, intent, pin)` 接受 `RevisionID/RouteID/ChannelModelID/PriceTierID`，不匹配返回 typed `ErrPinMismatch` 交 `task`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：**审批后不允许漂移**（revision/route/channel model/price tier 全绑定）；错误明确告知“刷新报价并重新批准，未提交任务”；unified 不携带价格档；pinned 不重新随机。
- 反面 1：依赖当前 `eligibleLogicalRoutes` 的最高 priority 池来查 pinned：新增强更高优线路会让旧批准失效。这是产品可接受还是过严，应 ❓ 明确；若应“已批准线路即使降级也继续用”，需要单独规则（旧代码没有）。
- 反面 2：只比 `PriceTierID` 不校验档位价格/版本，依赖价格档不可变；绿地应让价格档带 `version` 并在 pinned 中同时记录（旧 `PinnedRoute` 无版本字段）。
- 反面 3：与 `resolveLogicalModel` 共享大段逻辑复制（重复实现两次，易漂移）；绿地应抽一个 `resolve(pin *Pin)` 函数。
- 反面 4：返回 `creationConflict(409)` 的 `kernel.AppError` 在领域层构造 HTTP 状态，绿地应由 `api/errors` 分类、surface 映射。
- 删除测试：删掉 pin 校验，会出现“审批 100 积分、实际按新 revision/线路 200 积分执行”的资损风险；必须保留。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/routing/internal/pin.go`（纯校验：revision/route/channel model/price tier 与候选集）与 `routing/routing.go` 的 `ResolvePinned`；`api.ResolvedRoute` 带 revision/route/channelModel/priceTier + price version；`task` 在 `Preflight` 生成 `Pin`，提交前复核。
- 要保留的语义：五项绑定、缺任一/失配全部拒绝、unified 不允许 tier、pinned 不重新加权、错误语义“未提交任务”。
- 必须改变的做法：不复制普通 resolve；不构造 `kernel.AppError`；价格档带版本并在 pin 中校验（升级建议，需与价格档 owner 对齐，❓）。
- 最小测试点：revision 变 → 拒；route 被禁/权重 0/健康阻断 → 拒；channel model 变 → 拒；channel 价格档变 → 拒；更高 priority 新线路出现 → 旧 pin 行为按确认后的口径断言；unified 带 tier → 拒；正常 pin → 与原报价一致。

## 6. 证据
- `backend/internal/logicalmodel/runtime_pinned.go:10-55` — `PinnedRoute` 构造与 price tier 来源。
- `backend/internal/logicalmodel/runtime_pinned.go:57-131` — 全部一致性校验与 409 文案。
- `backend/internal/logicalmodel/runtime_pinned.go:154-176` — 按 routeID+channelModelID 精确查找。
- `backend/internal/logicalmodel/runtime_exports.go:60-87` — 带 pin 的解析入口。
- `backend/internal/logicalmodel/runtime_router.go:387-437` — pinned 所依赖的 eligible 池规则。
