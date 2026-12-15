# `runtime_billing_exports.go`

> 域：logicalmodel · 角色：账单/尝试/重试的 Raw JSON 对外门面 · 迁移判断：仅作反例 · 代码量：约 110 行

## 1. 角色（承担什么）
把内部运行时能力包装成给旧 Host/`task` 用的 raw JSON 导出：任务账单、新建账单（含价格档/指定时间）、代理预留、电商草稿、`BeginTaskRouteAttempt`、`MarkRouteAttemptDispatching`、`NextRouteAttemptAfterFailure`、`FinishTaskRouteAttempt`、`PrepareLogicalTaskRetryRaw`、`ApplyRoutedProviderSelectionRaw`。每个方法先 `Ready()` 再转发。是旧架构“能力包通过 Raw JSON 让宿主调用”的典型桥。

## 2. 业务逻辑（可验证的事实）
- ✅ 任务账单导出（`:10-65`）：`TaskBillingOrderRaw` 解码 input map → `taskBillingOrder`；`NewBillingOrder`；`NewBillingOrderWithPriceTierRaw`（用 `time.Now()`）；`NewBillingOrderWithPriceTierAtRaw`（空 raw 走无 intent 版本）；`ReserveProxyBilling` / `ReserveProxyBillingWithBody`；`NewEcommerceBillingDraft`（🛠️ 电商退役）。
- ✅ 尝试生命周期导出（`:67-109`）：`BeginTaskRouteAttempt`、`MarkRouteAttemptDispatching`、`NextRouteAttemptAfterFailure`、`FinishTaskRouteAttempt` 都先检查 `Ready()`（`FinishTaskRouteAttempt` 只判断 `s==nil`，**不检查依赖是否齐**）；`PrepareLogicalTaskRetryRaw` 解码 input → `prepareLogicalTaskRetry` → 重新编码（即使返回错误也可能给出已改成新路由的 JSON）。
- ✅ `ApplyRoutedProviderSelectionRaw`（`:111-125`）：解码 input 与 `RoutedModel` state → `applyRuntimeProviderSelection` → 返回新 JSON；供任务准入消费与重试同一投影。
- 这些方法全部是“协议/序列化适配”，自身不新增业务规则；业务在 `runtime_attempts.go` / `runtime_billing_orders.go` / `runtime_selection.go`。

## 3. 连接（谁用它 / 它用什么）
- 上游：旧 bootstrap/Host 装配与 `task/application` 的 ports（`BeginTaskRouteAttempt` 等经接口调用）；旧 HTTP 报价/账单路径。
- 下游：`Runtime` 的对应内部方法、`decodeRuntimeJSON`、`encodeRoutedState/decodeRoutedState`、`billing`、`model`。
- 跨域边：绿地由 `capability/logicalmodel/api` 的 typed 接口（如 `Attempts`/`Router`/`Directory`）替代；`task` 只经 `api` 调用；不需要任何 `...Raw` 出口。

## 4. 反思（旧实现的反面教材或可复用内核）
- 反面 1：**Raw JSON 出口 = 类型安全/契约可见性的反面**：参数是 `json.RawMessage`/`map[string]any`，错误只在运行时暴露；跨包调用无法从接口看出字段。绿地 G1/G2 要求 api 显式 typed，禁止这种桥。
- 反面 2：`FinishTaskRouteAttempt` 是 void 且跳过 `Ready()` 校验，失败无法返回给调用方；`PrepareLogicalTaskRetryRaw` 出错时仍返回可能已变更的 JSON，调用方需自行判断。语义不一致。
- 反面 3：与 `runtime_exports.go` / `runtime_read_exports.go` 三份导出文件重叠，职责按历史需要切碎，调用方不知道用哪个；绿地应合并为一组 typed api。
- 反面 4：`NewEcommerceBillingDraft` 仍在对外 → 退役项（PR13 distilled/04 §三.1）。
- 删除测试：删掉本文件，业务不丢（只是调用入口消失），说明它只是旧架构的桥壳；绿地从 api 接口直接调用即可。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。`capability/logicalmodel/api` 定义 typed 接口，例如 `Attempts{Start, Advance, Recover}`、`Router{Resolve, ResolvePinned}`、`Directory`；`billing` 相关全部移出到 `capability/billing/api`（Quoter/OrderManager）；`task` 通过 `api` 调用。
- 要保留的语义：尝试生命周期操作在 `attempts` 子包都先校验依赖就绪（Ready→构造期已保证，不留运行期半配置）；重试/切线选择投影只有一个 typed 方法。
- 必须改变的做法：删掉所有 `...Raw`；删掉电商/代理导出；`Finish` 返回 error 或由 store 保证；`PrepareRetry` 出错时不返回半成品。
- 最小测试点：api/contracttest 覆盖 typed 调用；`attempts` 各方法在未构造/依赖缺失时的行为；`PrepareRetry` 错误时调用方不拿到“半改”状态。

## 6. 证据
- `backend/internal/logicalmodel/runtime_billing_exports.go:10-65` — 账单/代理/电商 Raw 导出。
- `backend/internal/logicalmodel/runtime_billing_exports.go:67-109` — 尝试生命周期与重试 Raw 导出。
- `backend/internal/logicalmodel/runtime_billing_exports.go:111-125` — 选择投影 Raw 导出。
- `backend/internal/logicalmodel/runtime_billing_exports.go:88-93` — `FinishTaskRouteAttempt` 不校验 Ready。
- `backend/internal/logicalmodel/runtime_exports.go:37-87` — 重叠的解析 Raw 出口。
