# `text/replay.go`

> 域：provider · 角色：文本回放读取规则与缓存计量（保留期、游标、终态、结果正文）· 迁移判断：收敛合并（应归 `capability/task` 文本回放）· 代码量：约 140 行

## 1. 角色（承担什么）

文本回放（前端自管的前端直连模型流式生成的“存档/续读”任务）的**纯规则与契约**：保留期常量、增量/快照/结果类型、`ReplayStore` 读端口、`replay=true` 请求识别、`LoadReplay` 读流程、终态判定与有界读缓存的字节估算。文件注释明确：任务状态机、归属校验、数据库访问都留给调用方的 `ReplayStore`，这里“只定义读取规则和缓存计量”（`:12-14`）。

## 2. 业务逻辑（可验证的事实）

- ✅ **保留期**：成功任务 `ReplaySuccessRetention = 24h`；失败/取消草稿 `ReplayDraftRetention = 7d`（`:16-21`）。`task/application/replay_service.go:103-105` 据此选期；`replay_service.go:85` 追加增量时用 7d 过期。
- ✅ **增量语义**：`ReplayDelta` 带 `ID/UserID/TaskID/Sequence/Content/ByteCount/CreatedAt/ExpiresAt`；游标是 `Sequence`（`after`），读取按 `(userID, taskID, after, limit)`（`:24-33,58-61`）。
- ✅ **请求识别** `IsReplayRequest`：`input["replay"]` 为 bool `true`，或字符串去空白后大小写不敏感等于 `"true"` → true；其它（false、其它字符串、缺键、非 bool/string）→ false（`:65-78`）。注释：这类任务由前端直连模型流式生成，后端只做正文存档与回放，**不进 worker 队列**（`:63-64`）。调用点：`task/application/input_rules.go:113`、`creationplatform/application/application.go:187`。
- ✅ **`LoadReplay`**（`:92-110`）：先 `ReplaySnapshot`，再 `ReplayDeltas(after, 1000)`（**单次上限 1000 条**）；组装 `Deltas/TextDraft/Complete/Status/Stage/Progress/Error`。`Complete = ReplayComplete(status)`；**仅当 status 为 `succeeded` 时才**从 `ResultJSON` 经 `TaskResultText` 取 `FinalText`（`:106-108`）。任一读失败原样返回错误。函数自身不做归属校验——由 `ReplayStore` 实现负责（`:57`）。
- ✅ **终态判定** `ReplayComplete`：`succeeded`/`failed`/`cancelled` → true；其余（含 `queued`/`running`/`submission_uncertain`，以及 `TaskStatusTextReplay`）→ false（`:113-120`）。
- ✅ **结果正文提取** `TaskResultText`：只解顶层 `{"text": string}`；非法 JSON 或空 → `""`（`:81-89`）。`ecommerceagent/application/task_materializer.go:81-105` 也直接复用它。
- ✅ **有界读缓存计量** `EstimateReplayBytes`：nil → 0；基础 `512` 字节 + `TextDraft/FinalText/Error/Stage` 长度；每条 delta `256` 字节 + `Content/ID/UserID/TaskID` 长度（`:123-132`）。
- ✅ **缓存键** `ReplayCacheKey{UserID,TaskID,After}`：userID 进键防跨账号串数据；游标进键防重连读到已被其它客户端越过的窗口（`:134-140`）。
- ❓ `text.ReplayCacheKey` 在非测试代码里**没有消费者**：`task/application/replay_contracts.go:52` 另定义同名 `ReplayCacheKey`，`task/application/replay_cache.go:15` 用的是后者；本文件的结构只在 `replay_test.go:92-97` 被断言。属重复类型/漂移点。另：`after` 无上限校验、无 `hasMore`/分页信号（固定 1000 条），`EstimateReplayBytes` 的字节常数是经验值。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task/application/replay_service.go:85,95,103-105`（`LoadReplay`、两个保留期常量）；`task/application/replay_cache.go:16,20`（`LoadReplay`、`EstimateReplayBytes`）；`task/application/input_rules.go:113` 与 `creationplatform/application/application.go:187`（`IsReplayRequest`）；`ecommerceagent/application/task_materializer.go:81-105`（`TaskResultText`）。
- 下游：只 import `model`（任务状态枚举）与标准库；数据访问由调用方实现 `ReplayStore`（`replay_contracts.go` 的适配器）；SSE 传输、游标解析、归属校验都在 handler/task 侧。
- 跨域边：`task → provider/text`（回放规则目前寄居在 provider/text）；`provider/text → model`（任务状态字符串）；`ecommerceagent → provider/text`（结果正文提取）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：保留期 24h/7d、游标后增量、单次 1000 条、终态三值、`succeeded` 才取最终正文、缓存键含 userID+游标——这些是线上文本续读的业务精度，必须保留。
- 反例（归属）：回放规则完全属于 **task** 域（任务状态、归属、SSE 续读），却定义在 `provider/text`，导致 task/ecommerceagent/creationplatform 反向依赖 provider 的字符串规则；`task/application` 还复制了一份 `ReplayCacheKey`/结果类型（`taskapp.ReplayCacheKey`、`TextReplayResult`）形成两套模型。绿地把整个文件迁到 `capability/task` 的 `replay` 子包（或 `capability/task/internal/replay`），provider 不应认识“回放”。
- 反例：`ReplayComplete` 不把 `submission_uncertain` 当终态；`TaskResultText` 只认顶层 `text` 字段，正文结构变化即静默为空；固定 1000 条无“还有更多”信号，客户端只能盲目轮询；按 `After` 分键的读缓存会随游标数放大条目。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task` 的文本回放子包：`replay/internal`（保留期/终态/字节估算等纯规则，可无 DB 测试）+ `replay/store`（`ReplayStore` 的 SQL 实现，负责归属校验）+ `surface/http`（SSE 游标 `?after=`/`Last-Event-ID`、750ms 轮询、15s 心跳依 PR13 `greenfield/04`）。
- 必须改变：类型与常量收归 task 一处，删除 provider 侧副本；`EstimateReplayBytes` 的缓存常量与 1000 条上限可配置化；`LoadReplay` 返回“是否还有更多/下一游标”；归属校验写成 store 合约的必选断言（跨用户访问必须失败）；`submission_uncertain` 的完成态按任务状态机明确定义。
- 要保留的语义：24h/7d 保留、游标后增量、`succeeded` 才给 `FinalText`、缓存键含 userID 与游标、`replay=true` 的任务不进 worker。
- 最小测试点：`IsReplayRequest` 的类型/大小写表；`ReplayComplete` 全状态枚举；`LoadReplay` 的成功/失败/未完成快照与 `FinalText` 仅在成功时填充；字节估算 nil 与增量累加；跨 user 的 store 必须拒绝。

## 6. 证据

- `backend/internal/provider/text/replay.go:12-61` — 注释定位、保留期、类型与 `ReplayStore`。
- `backend/internal/provider/text/replay.go:65-120` — 请求识别、正文提取、`LoadReplay`、终态判定。
- `backend/internal/provider/text/replay.go:122-140` — 字节估算与缓存键。
- `backend/internal/task/application/replay_service.go:85-105`、`replay_cache.go:15-20` — task 侧消费与重复类型。
- `PR13 docs/distilled/02-task-generation-models.md:29-30` — SSE 游标与重放上限/保留期的蒸馏口径。
