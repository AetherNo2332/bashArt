# `shortplay/sink.go`

> 域：taskadapters · 角色：shortplay ResultSink（历史） · 迁移判断：明确退役 · 代码量：约 153 行

## 1. 角色（承担什么）

`ConsumerShortplay="shortplay"` 的 `ResultSink`：复验 lease/envelope/binding/Grant 有效期/resolution 版本/作品归属与用户 active 后，委托 `Materializer.MaterializeLeased`（`backend/internal/taskadapters/shortplay/sink.go:73-159`）。已随 shortplay 域退役。

## 2. 业务逻辑（可验证的事实——不迁入）

- 构造依赖 `Repository` 与 `Materializer` 非空；`Now` 缺省 `time.Now`（`:56-68`）。
- `Deliver` 顺序与 drama/canvas 相同：ctx→`lease.Validate(now)`→owner=user、target kind=`shortplay` 非空→envelope TaskID/Consumer/Target→`TaskControlBindingForTask` 存在→七项绑定相等→`now.Before(GrantExpiresAt)`→`envelope.ResolutionVersion==binding.ResolutionVersion`→`ShortplayByID(target.ID)` 存在且 `row.ID==target.ID`、`row.UserID==Owner.ID`、`User` active→委托（`:73-110,119-159`）。
- 错误：`ErrLeaseInvalid/ErrLeaseMismatch/ErrEnvelopeMismatch/ErrResolutionMismatch/ErrMaterializerMissing`；`Register` 空 router→`ErrSinkRouterUnavailable`（`:17-23,163-168`）。
- 测试 `sink_test.go` 15 个，含替换作品/停用账户/缺绑定/错目标/过期绑定/过期租约。
- 🛠️ 退役：PR13 `distilled/04` §三.2。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`cmd/server/bootstrap/task_consumers.go:10`、`repository/taskstore/runtime.go:18`；`support_runtime.go:21`。
- 历史下游：`model.TaskControlBinding/Shortplay/User`、`task.ExecutionLease/ResultEnvelope/SinkRouter`、shortplay app materializer。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：完整 fail-closed 校验序列与 resolution 版本约束。
- 病灶：四个域 4 份复制；shortplay 的绑定/结果闭包仍无法阻止提交绕过控制面（`SHORTPLAY-ADAPTER-02`）；退役后 sink、materializer、authorizer 全部成了幽灵代码。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁；在绿地 `eval`/grep 门禁中禁止 `shortplay` 标识。
- 通用结果写回按 W1 仅注册 workbench（或 task 的通用 consumer callback），不再逐域复制。

## 6. 证据

- `backend/internal/taskadapters/shortplay/sink.go:73-110` — Deliver。
- `backend/internal/taskadapters/shortplay/sink.go:119-159` — 校验与注册。
- `backend/internal/taskadapters/shortplay/sink_test.go` — 15 个测试（历史）。
