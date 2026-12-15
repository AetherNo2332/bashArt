# `cancellation.go`

> 域：provider · 角色：取消对账动作映射（纯函数） · 迁移判断：收敛合并 · 代码量：约 27 行

## 1. 角色（承担什么）

把上游取消核对的三种结果（`generation.CancellationOutcome`）映射为唯一的计费动作 `CancellationAction`。属于“纯策略/翻译”层，不负责查询、不负责退款或结算本身，也不持有状态。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`CancellationAction` 三值：`CancellationWait`（0）、`CancellationRefund`、`CancellationSettle`（`cancellation.go:5-15`）。
- ✅ 沿用：`CancellationConfirmed`（上游已确认取消）与 `CancellationFailed`（上游已失败）→ `CancellationRefund`；`CancellationSucceeded`（取消前上游已完成）→ `CancellationSettle`；其余（含未知/空值）→ `CancellationWait`（`cancellation.go:18-26`）。未知状态**不得**误判为退款，保持等待。
- ✅ 沿用（测试断言）：`rules_test.go:41-56` 对全部枚举做了表驱动断言，默认分支落 `CancellationWait`。
- ❓ 待确认：函数签名的输入枚举定义在 `generation`，而本文件在 `provider` 根包；绿地里这个“上游取消结果 → 计费动作”的裁定应由 `generation` 的取消/轮询子包（或 `task` 的 `provider_cancellation` 用例）持有，不能留在传输/适配层。旧调用方是 `task/application/provider_cancellation.go:104`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task/application/provider_cancellation.go:104` 在后台取消核对循环里取回 `outcome` 后调用它，再据此走退款/结算/继续等待。
- 下游：只 import `yingce/backend/internal/generation` 取 `CancellationOutcome` 常量；无 IO、无表。
- 跨域边：`task → provider`（取消裁定）实际是 `task` 反向依赖 `provider` 的薄策略；绿地应改为 `task` 只依赖 `generation` 的计费裁定结果，不应再让 `provider` 持有计费语义。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：三值裁定矩阵本身是业务精度——“上游其实已完成”必须结算而不是退款，“未知”必须等待；这是不能丢的计费边界。
- 反例：`provider` 包为了一个 switch import 了 `generation`（`cancellation.go:3`），是典型依赖倒挂：更底层的适配域反向依赖上层领域模型，导致 `provider` 无法独立 build/测试，也让 `CancellationAction` 这种计费枚举寄生在协议适配包里。绿地下 `generation` 不能 import `provider`，`provider` 也不应知道 `CancellationOutcome`。
- 反例：`CancellationActionFor` 没有区分“上游返回了无法识别的枚举”与“空 outcome”；两者都落 Wait，语义上安全但缺少告警，可能让任务无限等待（调用方有 41 次上限，见 `task/application/provider_cancellation.go`），绿地建议保留 Wait 同时记录不可识别结果。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/polling/`（或 `generation` 的取消裁定纯函数）+ `capability/task` 的取消核对用例调用。**不落** `capability/provider/transport`（G5 禁计费语义）。
- 保留：三值矩阵、默认 Wait、失败/确认均退款。
- 改变：`CancellationOutcome` 与动作裁定放在 `generation/api` 或 `generation` 子包；`provider` 只回报协议级取消状态（`ParseCancel` 的原始结果），不参与计费决策。
- 最小测试点：枚举全覆盖表驱动（confirmed/failed→refund、succeeded→settle、unknown/空→wait）；`provider` 包对 `generation` 的 import 应为 0。

## 6. 证据

- `backend/internal/provider/cancellation.go:5-15` — 三值 `CancellationAction`。
- `backend/internal/provider/cancellation.go:18-26` — 映射与默认等待。
- `backend/internal/provider/rules_test.go:41-56` — 表驱动断言。
- `backend/internal/task/application/provider_cancellation.go:104` — 唯一调用点（后台取消对账）。
- `backend/internal/provider/cancellation.go:3` — 反向 import `generation` 的证据。
