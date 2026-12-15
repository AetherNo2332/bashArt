# `application/replay_contracts.go`

> 域：task · 角色：文本回放限制与接口契约 · 迁移判断：收敛合并 · 代码量：约 65 行

## 1. 角色（承担什么）

文本回放（text replay）的常量、错误、DTO、依赖接口声明；不含实现。

## 2. 业务逻辑（可验证的事实）

- ✅ 限制：`ReplayMaxEventBytes=64KiB`、`ReplayMaxTaskBytes=2MiB`、`ReplayMaxUserBytes=64MiB`、`ReplayMaxTaskEvents=4096`（`application/replay_contracts.go:11-16`）。
- ✅ 错误哨兵：Unavailable/NotFound/Quota/Closed/CacheBusy（`:18-24`）；DTO：TextReplayResult（deltas/textDraft/finalText/complete/status/stage/progress/error）、ReplayLimits、ReplayStats（event/task/byte 数、oldestAt）（`:26-42`）。
- ✅ `ReplayStore`：TaskForUser/AppendTextDelta/CompleteReplay/CompactTextDeltas/CleanupTextDeltas/TextReplayStats + 嵌入 `text.ReplayStore`（`:43-51`）；Effects：RequireAdmin/Log/RunLoop（`:60-64`）。
- 与蒸馏台账 `LoadReplay` 上限 1000 条、成功保留 24h、失败/取消 7d（`provider/text` 侧常量）配套；本文件只给 task 侧字节/事件上限。

## 3. 连接（谁用它 / 它用什么）

上游：`replay_service.go`、`replay_cache.go`；下游：provider/text、model。跨域边：task → provider/text。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：字节/事件双层配额（任务 2MiB、用户 64MiB、单条 64KiB、4096 事件）明确防滥用。问题：契约里直接嵌 `text.ReplayStore`，task 的文本回放与 provider/text 强耦合；这属于独立子域。

## 5. 绿地重写落点（What if rewriting）

不迁入 task；作风格参考。若独立 textreplay：保留这些上限与 5 个错误语义，`ReplayStore` 自有端口不嵌 provider/text。

## 6. 证据

`backend/internal/task/application/replay_contracts.go:11-69`；`PR13 docs/distilled/02-task-generation-models.md:30`（1000 条/24h/7d）。
