# `text/publisher.go`

> 域：provider · 角色：文本流增量的内存缓冲与批量持久化（恢复辅助）· 迁移判断：收敛合并（迁至 task/回放存储侧）· 代码量：约 89 行

## 1. 角色（承担什么）

`Publisher` 是流式文本增量的批处理器：`Publish(delta)` 把增量写入内存缓冲，达到 **2 KiB** 或**距上次排程 500ms** 时调用注入的 `Append` 落库；`Append` 失败即禁用后续持久化并 `Warn`，但**不影响上游生成**。它不广播 SSE、不做事件编号，只把增量交给文本回放 / agent 流存储（见 `generation_streaming.go.md`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：`PublisherFlushBytes = 2<<10`（2048 字节）、`PublisherFlushInterval = 500ms`（`:10-11`）。
- ✅ `Publish`：nil 接收者、空串、已 `disabled` 或已 `closed` 均直接忽略（`:32-40`）；否则在互斥锁内追加缓冲。
  - 缓冲长度 ≥2048 → **立即** `flushLocked()`（`:41-45`）；
  - 否则若尚无定时器，用 `time.AfterFunc(500ms, p.flush)` 排一次（`:46-48`）。
- ✅ `Close`：置 `closed=true` 后 `flushLocked()`；关闭后的 `Publish` 被丢弃（`:50-58`）。`flushLocked` 先停掉并清空定时器，再检查 disabled/空缓冲（`:67-74`）。
- ✅ `flushLocked`：取出缓冲字符串并 `Reset`；`append == nil` 时构造错误“text publisher append is unavailable”；调用 `append(content)`；**任何错误 → `disabled=true` 并调用 `warn(err)`（非 nil 时）**（`:75-88`）。即首次失败后剩余增量全部丢弃，不再重试；Close 也不会再刷（因 disabled）。
- ✅ 设计意图（注释 `:18-19`）：增量持久化是**可选恢复辅助**，“失败的 append 禁用后续持久化而不使上游生成失败”。这是 fail-open 降级，不是计费/结算路径。
- ❓ `flushLocked` 在 append 期间持有 `p.mu`：慢存储会阻塞 `Publish` 回调，从而阻塞上游流式读取；两条 publisher（output/reasoning）各自独立缓冲与定时器，**跨 kind 的落库先后顺序不保证**（`generation_streaming.go:61-68`）。是否可接受取决于回放侧是否只按 kind/序号重排，未在本文件证明。

## 3. 连接（谁用它 / 它用什么）

- 上游：仅 `generation_streaming.go:49-60` 的 `publisher(kind)` 工厂创建；回调最终进 `bootstrap/generation_runtime.go:303-309` 的 `AppendTaskTextDelta` 或 `agentstream.Append(piStore.StreamStore{...})`；`Warn` 落任务日志。
- 下游：只依赖标准库（`errors`/`strings`/`sync`/`time`）与注入的 `Append`/`Warn` 闭包；不 import 任何域包。
- 跨域边：`provider/text（流式回调）→ task（文本回放 / agent 流存储）`，经闭包而非直接包依赖。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：2KB/500ms 的批量阈值与“先刷大块、再定时刷小块”的策略是真实的落库成本控制；`Close` 时强制刷出尾块；`nil` 接收者安全；互斥锁保证并发回调不撕裂缓冲。这些语义可保留为 task 侧 `replay` 写入器的实现参考。
- 反例（归属）：增量持久化与回放是 `task`（文本回放表）/agent 会话流的业务职责，放在 `provider/text` 让协议适配器承担了恢复存储的批处理与失败降级；绿地 provider 只应产出 typed delta 事件，由订阅方决定缓冲与持久化。
- 反例：失败一律 `disabled` 且不重试、只 warn——单次存储抖动会永久关闭本任务后续所有增量，恢复能力静默消失；在锁内同步 `append` 会把存储延迟传导到流式回调；双 publisher 并行使跨 kind 顺序无保证。
- 反例：可观察性只有 `Warn` 文本，没有丢多少字节/多久的计数，无法在任务终态里区分“无回放”与“回放残缺”。

## 5. 绿地重写落点（What if rewriting）

- 落点：迁至 `capability/task` 的文本回放 / 增量存储子包（或 agent 流模块）内部的 writer；`capability/provider/text` 的流式路径只暴露 `OnDelta(kind, text)` 回调类型。
- 必须改变：写入失败要有可见降级状态（计数/标记写入任务或回放元数据），并考虑有限重试或按批重试；不要让存储延迟在流式回调的锁内阻塞；明确同一任务的跨 kind 顺序（例如统一序号或单写入队列）。
- 要保留的语义：2KiB / 500ms 阈值、Close 刷尾、失败不使生成失败（恢复辅助定位）、空增量忽略、并发安全。
- 最小测试点：小增量 500ms 后落一次；累计 ≥2048B 立即落；Close 刷出剩余；append 失败后后续 `Publish` 不再调用 append 且 `Warn` 只触发一次；空串/nil 安全。

## 6. 证据

- `backend/internal/provider/text/publisher.go:10-31` — 阈值常量与 `Publisher` 结构。
- `backend/internal/provider/text/publisher.go:32-58` — `Publish`/`Close` 的缓冲、定时与关闭语义。
- `backend/internal/provider/text/publisher.go:67-88` — 刷出、append 失败禁用与 warn。
- `backend/internal/provider/text/generation_streaming.go:49-74` — 两条 publisher 的创建与 cleanup。
- `backend/cmd/server/bootstrap/generation_runtime.go:303-313` — 持久化与 warn 的实际去向。
