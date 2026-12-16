# S4 · T16–T21 Worker runner 契约与入口调用图（骨架，未启生产领取）

日期：2026-12-17 · 执行：lead（dsh）· 基线 `feat/s4-agent`。
约束：A（Task 租约/计费）未满足，T16–T18/T20 只落独立契约与测试骨架；T21 只准备入口调用图与测试装配，**不写生产 `server.ts` 领取链路**，不以 fake 完成 T21。

## 1. T21 计划入口调用图（现状 → 目标；未落的生产函数标 NOT YET）

```
agent/src/server.ts main()                              [NOT YET — T21]
  -> readWorkerConfig(process.env)                      [已实现 worker/config.ts]
       (无配置 => 不领取并退出；配置不完整 => 显式报错、不泄漏 token)
  -> new AgentBridge({baseUrl, token, workerId}) × N     [已实现 bridge.ts]
  -> runLeaseSessions({concurrency, maxSessions, ...})  [已实现 worker/session.ts]
       -> bridge.claim(slotsFree, signal)                [agentprotocol claim.request]
       -> on claim: runLease(bridge, claim, signal)      [NOT YET — T21 串接]
             -> const lease = {run_id, lease_id, fence}
             -> keeper = new LeaseKeeper({bridge, lease, ttlMs})  [已实现 worker/lease.ts]
             -> keeper.start()  // renew 循环；cancel_requested/lost => keeper.signal abort
             -> snapshot = await bridge.snapshot(lease, keeper.signal)   [snapshot.result]
             -> runner.execute(snapshot, keeper.signal)                [T16/T17, NOT YET]
                  -> assertFrozenVersion(snapshot.definition...)        [已实现 helper]
                  -> activeBranch(...) 重建有效分支                     [已实现 helper；真实 Pi entries 待 T16]
                  -> createAgentSession({modelRuntime, sessionManager, ...})  [Pi SDK，T17]
                  -> session.subscribe(事件 -> 处理)                    [T17/T20]
                  -> session.prompt(text, {expandPromptTemplates:false}) [Pi SDK loop]
                       -> stream fn -> worker/model.ts -> bridge.modelStep(step_id, step_index, request)
                            step_id = stepIdFor(runId, stepIndex)       [已实现 helper]
                            text deltas -> bridge.events(events)        [events.request]
                       -> tool call -> worker/tools.ts -> bridge.toolBatch
                            -> pending_approval 时停步；批准后 toolAdvance(after_index)
                            [T19；依赖 T11 ApprovalLedger/ReceiptJournal，A 阻塞]
                       -> context 压力 -> worker/compaction.ts -> bridge.compaction
             -> on success: bridge.terminal({status:"succeeded", final_text, usage})
             -> on failure: bridge.terminal({status:"failed", error:{code,message}})
             -> keeper.stop() // finally；清 timer + 中止 signal
       -> active drains: session.ts 已实现；不领取新 lease
```

测试装配（计划，不启用生产 server）：

- 单测用 `RunnerBridge`/`PiSessionExecutor` 接口（`agent/src/worker/runner-contract.ts`）注入**测试替身**，只证明纯规则/调用顺序；**不**将其称为 T21/T30/T35 验收。
- T21 的真实入口要等 T15 真租约（Task `RenewClaimed`）和 T19（审批/回执，T11）都可用；到那时才写 `server.ts` 的 `main()` 并接 `runLease`。
- 现有 `runLeaseSessions`/`LeaseKeeper`/`AgentBridge` 的 VM3 单测是 B2 证据，不重跑。

## 2. T16–T18/T20 冻结的独立契约（本批落盘）

`agent/src/worker/runner-contract.ts`（类型，不产生运行时实现）：

- `RunnerBridge`：runner 需要的窄桥面（renew/snapshot/modelStep/toolBatch/toolAdvance/compaction/events/terminal）。`AgentBridge` 结构性满足它（`runner-contracts.test.ts` 有类型断言）。
- `RecoveryInput`：snapshot + 会话创建时冻结的 definition id/version（恢复不得静默换版本）。
- `PiSessionExecutor` / `RunOutcome`：T17 执行入口契约（一 lease 一循环）。
- `ModelStepGate`：T18 一步一 `step_id`。
- `CheckpointCandidate`：T20 检查点候选，待服务端确认后才用。

`agent/src/worker/history.ts`（T16 纯 helper + 测试骨架）：

- `activeBranch(entries, leafId?)`：按持久 leaf 的 parent 链取有效分支；`null` 才是空分支；缺失/未知 leaf 回退到最后一条 entry；环路停止。
- `assertFrozenVersion(actual, expected)`：definition id/version 任一不匹配 → `FrozenVersionMismatchError{code:"definition_mismatch"}`，停止恢复。
- 真实 Pi 会话 entry 类型不在本骨架引入（不 import Pi SDK 类型），port 时再映射。

`agent/src/worker/model-stream.ts`（T18 纯 helper + 测试骨架）：

- `stepIdFor(runId, stepIndex)`：`sha256(runId + "\0" + index)` → `ms_<32hex>`，稳定、符合协议 id、不同 index 不同。断流重试必须复用同一 `step_id`。
- `TextDeltaAccumulator`：按序累加增量；`complete(finalText)` 若 final 以已流前缀开头只回剩余 tail，否则以 final 为准且不重发旧前缀；`reset` 清空。

## 3. 已识别契约缺口（需在 T16/T17 真正落 Pi 前解决）

| 编号 | 缺口 | 证据 | 归属/下一步 |
| --- | --- | --- | --- |
| T16-G1 | 线上 `snapshot.history` 只有 `{role, content}`，无 `tool_call_id` / tool name / tool_calls，无法无损还原 Pi 工具调用与结果配对 | `contracts/agentprotocol/agentprotocol.schema.json` snapshot.history；`agent/src/frames.ts` | 方案 A：协议向后兼容新增 `history[].tool_calls[]/tool_call_id/name`（纯新增不 bump，但 Go 严格解码与 TS 校验要同步改、examples 增补）；方案 B：Go snapshot 只给文本压缩历史，工具配对从服务端事件/检查点读。由 Go `capability/agent/run` 契约 owner（本任务后续）裁定 |
| T16-G2 | 线上 `snapshot` 无既有 Pi session entries / leafId / 已注入消息标记 | 同上 | 需要 T05/T09 的 run/session 快照模型与恢复协议；当前仅冻结 `RecoveryInput`，不假定字段 |
| T17-G1 | Pi `createAgentSession` 的 `cwd/agentDir` 与 `DefaultResourceLoader` 需要 Go 端无 Hook 的本地 scratch；worker 只能读快照 | 旧 `runner.ts:640-760` | 正式 port 时用临时目录清理（不依赖旧 repo），产物不入快照 |
| T18-G1 | builder 需要把 Pi canonical messages 映射到新 `model-step.request{system,messages,tools}`；新协议 messages 仅 role/content(+tool_call_id/name) 文本，无图片/多模态 | `frames.ts` `ModelRequest` | 多模态 v1 不支持则明确拒绝/降级文本，由 Go 契约 owner 确认再扩 schema |
| T20-G1 | 检查点只提交 `summary` 文本；无 Pi entry 级 checkpoint，重启后工具调用/结果配对依赖 T16-G1 | `compaction.request` schema | 与 T16-G1 一同裁定 |

## 4. 本批验证计划（VM3，仅受影响用例）

- 仅新增文件：`runner-contract.ts`、`history.ts`、`model-stream.ts`、`test/runner-contracts.test.ts`，以及 package.json 的 `test:runner-contracts` 脚本。
- VM3：`npm run typecheck && npm run build && node --test --test-timeout=30000 dist/test/runner-contracts.test.js`（不重跑 B2 的 25 条；无 Go 改动，不跑 Go）。
- 不实现：`server.ts` main、`runLease`、真实 Pi `createAgentSession`/`session.prompt` 调用、T19 批次/审批、T20 压缩执行。
