# `text/task_result.go`

> 域：provider · 角色：文本结果 DTO 与 usage/output 投影工具 · 迁移判断：收敛合并 · 代码量：约 33 行

## 1. 角色（承担什么）

定义文本结果内部形状 `TextResult{Text, Reasoning, Usage}`，并提供三个小工具：从原始 map 取 `usage`、把 `TextResult` 组装成任务结果 map（`mode:"text"`）、以及可选的输出 token 上限字段写入。属于纯类型/投影辅助层。

## 2. 业务逻辑（可验证的事实）

- ✅ `ProviderTextTaskResult` 固定产出 `{"mode":"text","text":...}`；`Reasoning` 仅在 `strings.TrimSpace != ""` 时写入 `"reasoning"`，空/纯空白不落字段（`task_result.go:20-24`）。
- ✅ usage 经过 `ProjectManifestUsage(result.Usage)` 投影后由 `AttachPiUsage(payload, ...)` 挂到结果（`task_result.go:25`）；投影/挂载细节在 `wire_usage.go`。
- ✅ `ProviderResultUsage` 只接受 `result["usage"]` 为 `map[string]any`，否则返回 `nil`（`task_result.go:13-18`）。
- ✅ `ApplyTextOutputLimit` 仅当 `limit > 0` 时把 `body[field] = limit`（`task_result.go:29-33`）；`field` 由各协议选（如 `max_output_tokens` / `max_tokens`）。
- ❓ `mode:"text"` 的下游消费者与是否还有别的 mode（如 agent/plan 结果）需看 task 侧；本文件只知道文本结果带该标记。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.go:34,46,56,61,77,82,111`、`task_stream.go:25,43`、`task_create.go:63` 使用 `TextResult` / `ProviderResultUsage` / `ProviderTextTaskResult` / `ApplyTextOutputLimit`。
- 下游：`ProjectManifestUsage` / `AttachPiUsage` 定义在 `wire_usage.go`；无 IO、无表。
- 跨域边：结论形状（`mode`/`text`/`reasoning`/`usage`）是 `provider → task` 的结果契约，task 的文本增量与结算消费它。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：空 reasoning 不落字段、只对正数 limit 写入、usage 走统一投影，这些是结果契约的稳定细节。
- 反例：结果用无类型 `map[string]interface{}` 约定字段名，`"text"`/`"reasoning"`/`"mode"` 等魔法字符串散落多个文件（`task.go`、`task_stream.go`、`task_create.go` 都从 map 取 `text`/`reasoning`），字段类型与必填性无法编译期校验。
- 反例：`ProviderTextTaskResult` 在 wire 层拼装最终任务结果，渗透了 task 的结果投影职责；`mode:"text"` 是 task 领域语义。

## 5. 绿地重写落点（What if rewriting）

- 落点：结果类型放 `capability/provider/text` 的 `api` 或 `text` 门面导出（受 G1 符号数限制），或直接复用 `capability/protocol` 的 `Result` 类型；task 侧只认协议结果 DTO，不认 `mode` map。
- 必须改变：用强类型结构体 + JSON tag 取代 `map[string]interface{}` 魔法键；`ApplyTextOutputLimit` 移到各协议 Build 内部；`mode` 由 task 侧在投影时添加。
- 最小测试点：空/空白 reasoning 省略；limit=0 不写、limit>0 写入；usage 投影后字段一致。

## 6. 证据

- `backend/internal/provider/text/task_result.go:7-33` — DTO 与三个工具的全部语义。
- `backend/internal/provider/text/task.go:34,46,56,61,77,82,111` — 调用 `ApplyTextOutputLimit` 与 `ProviderTextTaskResult`。
- `backend/internal/provider/text/task_stream.go:25,43`、`task_create.go:63` — 从 map 读 `text`/`reasoning`/`usage` 的同类调用。
