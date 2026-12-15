# `terminal_error.go`

> 域：generation · 角色：协议已确认的失败/取消终态错误 · 迁移判断：保留并重写 · 代码量：约 21 行（非空）

## 1. 角色（承担什么）

`TerminalError{TaskID, Status, Message}` 表示“协议适配器已从上游响应解析出明确失败/取消终态”；与超时/断线不同，调用日志与账单按失败收尾，不进入待核对。`TerminalStatus()` 让 task/runtime 通过窄接口识别终态而不反向依赖 generation（`:1-26`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 有 TaskID 时 `Error()` = `声明式协议任务失败（任务 X）：message`；无则 message（`terminal_error.go:12-26`）。
- ✅ 携带 `protocol.Status`（failed/cancelled）；`TerminalStatus() protocol.Status` 暴露给 task/runtime。
- ✅ 使用点：`protocol_runtime.go:519-529` 当 create/poll 明确 failed/cancelled 时构造并 `RecordTerminalFailure`；`taskadapters/terminal` 识别。
- ❓ 仍依赖 `protocol.Status` 类型（generation → protocol），task 通过 generation 的终端错误识别；绿地可由 `provider` 产出终态观测、由 task 记录，`TerminalError` 可归 `capability/provider` 或 `generation/polling` 的事件类型。

## 3. 连接（谁用它 / 它用什么）

- 上游：`protocol_runtime.go:519-529`、`protocol_result.go:152-154`。
- 下游：`protocol.Status`；`taskadapters/terminal/terminal.go`（识别终态）、`task/application` 执行适配器。
- 跨域边：**provider 协议终态 → generation TerminalError → task 终态落库/计费**；绿地作为 `PollObservation.Done + Status` 即可，无需跨包错误类型。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：区分“上游明确终态失败（可判定失败、不待核对）”与“超时/断线（uncertain）”，这是计费终态裁定矩阵的关键输入。
- 反例：用 error 接口 + 类型断言传递终态；绿地用显式 observation/事件，不把业务状态编码在 error 类型里。`TerminalStatus()` 注释自述是为避免 task 反向依赖 generation——恰好说明旧包边界是倒置的（task 需要识别 generation 类型）。
- 反例：错误里同时有 TaskID 与 Message，便于文案但耦合展示层。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api`（`PollObservation{Status, Done, Message}` 或 `Terminal`）或 `capability/provider` 的结果类型；task 消费并在 `tasks` 上落终态。
- 保留：终态 vs uncertain 的区分；`TerminalStatus` 语义（状态值）。
- 改变：不用 error 承载成功/失败状态；不引 `protocol.Status` 到 generation 核心（由 task/provider 映射）；错误文案在 surface/适配层。
- 最小测试：failed/cancelled 观测→终态记录；超时/断线→不确定；未知状态→错误（不当作失败）。

## 6. 证据

- `backend/internal/generation/terminal_error.go:12-26` — 类型与接口。
- 产生点：`backend/internal/generation/protocol_runtime.go:519-529`。
- 消费：`backend/internal/taskadapters/terminal/terminal.go`。
