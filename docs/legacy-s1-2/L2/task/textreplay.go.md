# `textreplay.go`

> 域：task · 角色：文本持久化任务创建（前端自管，不进 worker） · 迁移判断：改判修订 · 代码量：约 74 行

## 1. 角色（承担什么）

旧“文本持久化任务”的创建路径：状态 `text_replay`，前端直连模型生成并上报增量，不走 worker 队列。由 `TextReplayHost` 效果驱动落库或准备期返回未落库任务。

## 2. 业务逻辑（可验证的事实）

- ✅ prompt 必填（空则从 input.prompt 取）；trim 后仍空→error（`textreplay.go:41-49`）；`ValidateType` 校验；type 一般 `canvas_text`（`:50-53`）。
- ✅ 字段：ID=host.NewTaskID，Status=`text_replay`，Stage=“文本持久化（前端自管）”，Progress=5（`:54-58`）。
- ✅ 准备期（`HasCreationPrepare`）：补 clientOperationID → marshal → 回填 → `CompleteCreationPrepare`（只把 preparation.Order 置 nil，不落库）；否则 ProtectSecrets → CreateWithinQuota → 日志（`:59-78`）。
- ✅ 不排 worker：`TaskStatusTextReplay` 不在 `contract.go` 状态枚举，执行端无 branch；由 `ReplayService` 完成/归并（`application/replay_service.go`）。
- 🛠️ PR13 decommission §10.5 明确 `text_replay` 持久化任务为“独立跟进，不属 CP 拆除范围”；绿地的 `capability/task` 目前只有 intake/execution/retry/store/view，本文件不应塞回核心 `SubmitForPrincipal` 主链。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation_preflight.go:157-163`（`createReplayTask`）；下游：`TextReplayHost`（ID/落库/保护/日志），以及 `application/replay_*` 的增量与清理。跨域边：task → provider/text replay 规则。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：文本回放是全仓最重的一对旧职责（创建在这里、增量/清理/缓存/统计在 application/replay_*、读在 provider/text），边界散、状态在任务枚举之外；`TaskStatusTextReplay` 让任务状态机出现“非执行态”。绿地应把它当独立子域（或先不落 Slice 2），不要混淆普通任务状态。

## 5. 绿地重写落点（What if rewriting）

Slice 2 不在 `capability/task` 实现 text replay；若后续要做，单立 `capability/textreplay`（或 task 的独立 `replay` 子包）拥有 `text_replay` 任务类型、增量表 `task_text_deltas`、保留期清理与 SSE 读面；它会复用 task 的归属读与 idempotency，但 `SubmitForPrincipal` 只接可执行任务。先登记为 ❓/后续。

## 6. 证据

`backend/internal/task/textreplay.go:37-79`；`application/replay_service.go:40-145`、`application/replay_contracts.go:11-16`；PR13 `creationplatform-decommission…:574-578`。
