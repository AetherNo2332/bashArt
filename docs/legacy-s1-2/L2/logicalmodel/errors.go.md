# `errors.go`

> 域：logicalmodel · 角色：域错误哨兵 · 迁移判断：保留并重写 · 代码量：约 14 行

## 1. 角色（承担什么）
定义旧 `logicalmodel` 的包级错误哨兵，供 Store 实现与调用方区分“事实不存在 / 报价输入无效 / 模型不存在 / 无可用线路 / bundle 数据无效”。属于纯类型/契约文件，不含逻辑。

## 2. 业务逻辑（可验证的事实）
- 五个哨兵（`errors.go:5-18`）：
  - `ErrNotFound` — Store 查不到模型事实；`ErrModelNotFound` — 逻辑模型不存在；`ErrNoAvailableRoute` — 没有可用线路；`ErrInvalidQuoteInput` — 报价事实不可定价；`ErrInvalidBundleData` — 逻辑模型 bundle 无效。
- 实际使用面很窄：`ErrNotFound` 被 Store 适配与运行时转换使用；`ErrModelNotFound` 只在 `AdminModel` 空结果时返回（`service.go:441`）；`ErrNoAvailableRoute`、`ErrInvalidQuoteInput`、`ErrInvalidBundleData` 在生产代码中无引用（只有声明）。
- 主要失败语义并不走这些哨兵：参数/能力/价格错误统一走 `kernel.BadAuthRequest` / `kernel.NewModelError` / `kernel.ModelCatalogMismatch`（见 `runtime_router.go:337`、`capability_argument.go:20`、`runtime_ports.go:108`），路由不确定走包内私有 `routeDispatchUncertainError`（`runtime.go:174-178`）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`service.go` 使用 `ErrModelNotFound`；`runtime_billing_orders.go`、`runtime_bridge.go`、`runtime_management.go` 用 `ErrNotFound`；Store 实现（repository）返回同名错误供转换。
- 下游：仅标准库 `errors`。
- 跨域边：错误语义应进入绿地 `logicalmodel/api/errors.go`，供 `task`、`generation` 等按 `errors.Is` 判定；无需独立跨域连接。

## 4. 反思（旧实现的反面教材或可复用内核）
- 正面：为“模型不存在 / 无法覆盖 / 无路由”准备了域错误，方向正确。
- 反面：一半哨兵是死声明，真实失败却依赖 `kernel` 的 HTTP 风格错误，调用方无法只靠 `errors.Is` 稳定分类；错误文案（中文）与业务判断耦合在同一个包。
- 绿地不能照抄“声明一堆哨兵但不用”的做法：只导出被契约实际使用的错误；`RouteDispatchUncertain` 必须是可 `errors.Is/As` 判定的显式语义（旧包只有 `IsRouteDispatchUncertain` 辅助函数 + 私有类型，`runtime.go:178`）。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/api/errors.go`（跨域可见哨兵）+ 各子包 `ports.go` 内只导出 `Err*` 常量（G1 允许非 `<sub>.go` 只导出 const/Err*）。
- 要保留的语义：模型不存在、无可用线路、能力不支持、报价不可定价、**派发不确定**都要有稳定分类；后者用 `ErrRouteDispatchUncertain` 哨兵或可 `errors.As` 的类型。
- 必须改变的做法：不依赖 `kernel`/HTTP 错误构造器；不导出未使用的哨兵；错误细节（字段、issue）放 typed error 结构，文案由 surface 投影。
- 最小测试点：表驱动断言各失败分支 `errors.Is(err, api.ErrX)` 为真；`Attempts>1 && ProviderRequestID==""` 路径返回可判定的不确定错误。

## 6. 证据
- `backend/internal/logicalmodel/errors.go:5-18` — 五个哨兵定义。
- `backend/internal/logicalmodel/service.go:439-443` — 唯一使用 `ErrModelNotFound` 的位置。
- `backend/internal/logicalmodel/capability_argument.go:5-21` — 能力失败走 `kernel.NewModelError`。
- `backend/internal/logicalmodel/runtime.go:174-178` — 私有不确定错误类型与 `IsRouteDispatchUncertain`。
- `backend/internal/task/application/provider_submission.go:28-29` — 真正的 `Attempts > 1 && ProviderRequestID == ""` 判定与错误构造。
