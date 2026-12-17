# S4 · T16-G1/G2、T18-G1、T20-G1 恢复契约：单一真源、历史投影、工具/回执配对

日期：2026-12-17 · 执行：lead（dsh）· 范围：只做设计/契约/测试骨架，不启真实执行；不改 S2B、不扩三域。
落点：`contracts/agentprotocol/agentprotocol.schema.json`、`examples/cases.json`、`backend/foundation/agentprotocol/protocol.go`、`agent/src/protocol.ts`、`agent/test/protocol.test.ts`、`protocol_test.go`。

## 1. 单一恢复真源与历史投影

- **唯一恢复真源**：`snapshot.result.snapshot.recovery`（`agent-recovery/v1`）。Worker 重启/接管重建 Pi 会话时，只读它：有效分支、工具调用↔结果配对、已注入消息、检查点、已确认事件位置（`confirmed_seq`）。
- **历史投影**：`snapshot.history[]`（role/content）只供展示，**不得用于重建上下文**。它不携带 entry id/parent、tool_call_id、tool_calls、asset 版本。投影与恢复不一致时以 recovery 为准。
- `recovery` 为 `snapshot` 的**纯新增可选字段**：**新版**解码器仍能解码不带 `recovery` 的老快照；但旧严格解码器读不了带新字段的快照（`unknown_field`），所以滚动升级须先升级解码器。带 `recovery` 时即为唯一恢复依据。Go 对任何 queued/恢复中的 run 必须下发 recovery（空账本也下发，见 §2）。**可执行 Run 缺 `recovery` 或 format 不受支持时必须停止，不得回退 `history`**（列入后续接线验收）。`recovery.format` 独立版本 `agent-recovery/v1`。
- **版本判定**：本次只加可选字段、加 error code 枚举值（stop）与新 `$defs`，没有删除/改名/收紧既有 v1 帧的必填字段或语义；按 Alignment 02 "纯新增不 bump"，`protocol` 仍为 `agentprotocol/v1`。`recovery.format` 是单独命名空间，便于未来破坏性升级。
- T17-G1 **仅记录**：正式 runner 的 Pi 运行用每次 run 的临时隔离目录（`mkdtemp`，放系统 tmp 而非仓库/旧树）；结束时 finally 删除；临时目录不写回快照，不共享全局 state。本次不实现。

## 2. `recovery` 形状

```json
{
  "format": "agent-recovery/v1",
  "entries": [
    {"id":"e_01","parent_id":null,"run_id":"run_00","role":"user","message_id":"msg_01",
     "content":[{"type":"text","text":"把标题改短"},
                {"type":"asset","ref":"asset_01","version":"v3","kind":"image","mime_type":"image/png"}]},
    {"id":"e_02","parent_id":"e_01","run_id":"run_00","role":"assistant","content":[{"type":"text","text":"正在修改"}],
     "tool_calls":[{"call_id":"call_01","name":"canvas.node.set",
                    "args":{"node_id":"node_7","path":"title","value":"短"},"receipt_id":"rcpt_01"}]},
    {"id":"e_03","parent_id":"e_02","run_id":"run_00","role":"tool","content":[{"type":"text","text":"{\"ok\":true}"}],
     "tool_call_id":"call_01","name":"canvas.node.set","is_error":false,"receipt_id":"rcpt_01"},
    {"id":"e_04","parent_id":"e_03","run_id":"run_00","role":"injected","message_id":"msg_02",
     "content":[{"type":"text","text":"系统上下文"}]}
  ],
  "leaf_id":"e_04",
  "injected_message_ids":["msg_01","msg_02"],
  "confirmed_seq":12,
  "checkpoint":{"id":"ckpt_01","summary":"摘要","through_entry_id":"e_02","confirmed_seq":10}
}
```

| 字段 | 规则 |
| --- | --- |
| `format` | 必须 `agent-recovery/v1`；错值 `invalid_value` |
| `entries[]` | append-only 账本；每条含 `id`（唯一）、`parent_id`（null 或既有 entry id）、`run_id`、`role=user\|assistant\|tool\|injected`、`content[]`（有序多模态 parts） |
| `entries[role=assistant]` | 必须有 `tool_calls[]`（可为空）；每 call `{call_id,name,args}`，可选 `receipt_id`（回执账本 id） |
| `entries[role=tool]` | 必须有 `tool_call_id`、`name`、`is_error`、`content[]`；可选 `receipt_id`（与对应 call 的 `receipt_id` 配对） |
| `user`/`injected` | 可选 `message_id`（= 队列消息 id）；`injected_message_ids` 里的 id 必须匹配活动分支上的 user/injected entry.message_id |
| `content[]` parts | 有序；`{"type":"text","text":"..."}` 或 `{"type":"asset","ref":"<asset_id>","version":"<钉住版本>","kind":"image\|video\|audio\|file","mime_type?","alt?"}`。**asset ref 是 Go 在生成 snapshot 时按 scope 授权铸造的不透明引用**；Worker 只按顺序透传，不拼 URL、不换版本、不自行取权；不存任何 URL/凭据。T18-G1 的模型 canonical→model-step 映射保留同一顺序与同一 ref/version |
| `leaf_id` | 活动分支叶；`null` 仅表示空分支（legacy/Pi 的显式空叶）；未知 id ⇒ `broken_link`。有效分支 = leaf→parent→…→根，再反序；兄弟分支保留但不参与恢复，**绝不回落到最后一条 entry** |
| `injected_message_ids[]` | 已注入上下文的队列消息 id 列表（有序、唯一）；重复 `duplicate_id`；不在活动分支 `invalid_value`；恢复时已注入的不再追加（避免重复真人消息） |
| `confirmed_seq` | 服务端已确认事件的最高 seq（integer≥0）；检查点与已确认事件位置绑定 |
| `checkpoint` | `null` 或 `{id,summary,through_entry_id,confirmed_seq}`；仅当 `through_entry_id` 在活动分支且 `checkpoint.confirmed_seq <= recovery.confirmed_seq` 时有效，否则 `stale_checkpoint`（**stop**：不得静默忽略或从头重放） |

### 2.1 配对/分支/断链的校验规则（Go 与 TS 完全一致）

1. `id` 重复 → `duplicate_id`。
2. 任一条 `parent_id` 在账本中不存在 → `broken_link`（包括非活动分支；断链是数据损坏，不是"链结束"）。
3. `leaf_id` 不存在 / parent 链成环 → `broken_link`。
4. 活动分支上 assistant 的 `call_id` 重复 → `duplicate_id`；同一 `call_id` 的 tool 结果重复 → `duplicate_id`。
5. 活动分支上 tool 的 `tool_call_id` 找不到更早 assistant call → `tool_call_mismatch`（错配）。**历史脏分支（非活动）可复用 call id**，因为重试会产生兄弟分支；只校验活动分支，避免把废弃分支的调用当成已执行。
6. 检查点 through entry 不在活动分支 / `checkpoint.confirmed_seq > recovery.confirmed_seq` → `stale_checkpoint`。
7. 传入未知字段/缺必填/错类型沿用 `unknown_field` / `missing_field` / `invalid_type` / `invalid_value`。
8. "是否已执行"由活动分支上是否存在对应 tool 结果 + `receipt_id`（T11 ReceiptJournal）判定；**pending 的未配对 assistant tool_call 不得重放已完成结果**（工具执行在 T19 才接线）。

## 3. 新错误码（均 stop，纯新增枚举）

`duplicate_id`、`broken_link`、`tool_call_mismatch`、`stale_checkpoint` 已加入 Go `ClassOf`/schema error enum 与 TS STOP 集合。

## 4. 共享样例（`examples/cases.json`，共 55 条；按 5b2a084→3fbfdc9 name 差集新增 16 = 3 正 + 13 反，原 39 条均保留）

- 正例：`snapshot_recovery_valid`（含多模态 asset 顺序、tool_call/result/receipt 配对、injected ids、checkpoint）、`snapshot_recovery_empty_valid`、`error_stale_checkpoint_stop_valid`。
- 反例：`snapshot_recovery_duplicate_entry`、`snapshot_recovery_broken_parent_link`、`snapshot_recovery_unknown_leaf`、`snapshot_recovery_tool_result_mismatch`、`snapshot_recovery_duplicate_call`、`snapshot_recovery_stale_checkpoint_off_branch`、`snapshot_recovery_stale_checkpoint_ahead_of_confirmed_seq`、`snapshot_recovery_duplicate_injected_message`、`snapshot_recovery_injected_message_not_on_branch`、`snapshot_recovery_bad_format`、`snapshot_recovery_asset_missing_version`、`snapshot_recovery_user_role_unknown_field`、`snapshot_recovery_tool_args_not_object`。

## 5. 仍未定 / 后续

- `receipt_id` 只是引用；回执状态机/幂等键由 T11 `ReceiptJournal` 定义（依赖 A）。`assistant.tool_calls[].receipt_id` 与 tool entry 的 `receipt_id` 允许同一回执；校验器只验证它是合法 id，不验证存在性（账本不在 snapshot 里）。
- 过期语义取"不在活动分支 或 confirmed_seq 超前"。若以后引入 TTL 过期，应新增字段并在 recovery format 内演进。
- 未实现：TS `worker/recovery.ts` 的真实分支重建/注入/审批恢复执行（T16/T17 真接线仍待 A）；本次只 Go/TS 解码器 + 共享样例 + 纯 helper 测试。
- T18-G1 尚未把 Pi canonical（图片块等）真实映射到 `model-step.request`；本次只把有序多模态 asset 引用冻进 recovery，模型请求的多模态扩展待与 Go run/contract 一起定。
