# PR3 基础能力缺口侦察报告

> **现状校正（2026-12-11）**：本文是 2026-12-06 的持久作业侦察快照。侦察建议的 claim/lease/attempt/terminal 原语已落地为 `backend/internal/durablejob`；运行时 worker 在 `backend/internal/platform/worker_runtime.go`；文中 `app/*.go` 证据路径已随 `internal/app` 删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 日期：2026-12-06  
> 工作树：`F:\Trae projects\open-ai-canvas-pr3`  
> HEAD：`827416222ce323d81f3d33a60f33cc6d049719c3`  
> 范围：`backend/` 的持久作业、租约、重试、inbox 与定时同步基础能力；只读审计，除本文件外未修改代码、文档或 Git 状态。  
> 结论：task 控制面方案解决 task 自己的状态机、授权、租约和 outbox，但没有覆盖资源补传、短剧作业、支付通知、戏剧调度、Agent 工具重试和外部同步等后台执行面的通用持久作业底座。最值得先补的是“数据库 claim/lease/heartbeat/attempt/terminal CAS”窄原语，以及 payment inbox 的 claim/fencing；不应再建第二个 task 控制面、第二套事件总线或第二套媒体交付模块。

## 0. 结论先行

| 结论 | 证据与边界 |
| --- | --- |
| task 控制面不是通用 job queue | task 方案只定义 task 生命周期、lease 和 outbox；`internal/platform.Coordinator` 是 Redis/进程槽位并发租约，不是数据库持久 job；`internal/creationplatform` 是合同和 ports，不是 worker 实现。 |
| 真实的重复是 claim/lease 语义，不是业务 payload | `resource_offload`、`resource_deletion`、`repository_tasks`、agent message、agent tool operation、shortplay 各自实现状态条件、attempts、lease、退避或终态写入；语义和数据库方言分支并不一致。 |
| 目前最明确的安全/一致性缺口 | shortplay 的 `FinishShortplayJob` 按 id 无条件写终态；payment notification 没有 claim token/lease，且 callback 与 worker 可并发；resource offload 的 lease 不续租，资源切换也没有按当前 claim 做条件写。 |
| Agent message queue 不是缺口，反而是参照 | 它已有 `dispatch_token`、revision、`lease_until`、`attempts`、`next_attempt_at` 和有界退避（`app/agent_message_dispatch.go:167-180`、`repository/agent_message_queue.go:443-491`）。不应把它推倒重做，只应把可复用规则抽成窄 helper。 |
| 事件总线、媒体本地优先、D2 SessionScope 已被别案占用 | 事件总线提案把范围限在传输/游标/订阅/scope；媒体设计拥有本地优先、`assets.Decide`、上传/签名/删除；D2 review 把前端锁、存储 scope、同步运行时归入同步基础能力。本报告只处理持久后台执行，不重复这些模块。 |
| 需要的是窄基础能力，不是“大一统 scheduler” | 域内仍保留 job 类型、优先级、payload、错误分类、业务终态和 source cursor；公共层只提供 claim token、租约续约、due/attempt、终态 CAS、inbox/outbox fencing 和纯 retry policy。 |

## 1. 方法与证据边界

### 1.1 方法

1. 先读 task 控制面施工方案、task 独立评估和半收口旁路审计，建立“task 自己拥有什么、其他模块不应重复什么”的边界。
2. 用 `rg` 按 `Claim`、`lease`、`attempt`、`next_attempt`、`TryLock`、`ticker`、`backoff`、`jitter`、`Retry-After`、`outbox`、`inbox` 等关键词枚举候选。
3. 使用现有 codegraph 索引作为召回辅助（当时为 4,910 files / 84,437 nodes / 301,032 edges），但每条结论都用源码和调用点重新核对；不把 codegraph 单条边当证据。
4. 在 `backend` 下执行 `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/platform ./internal/creationplatform ./internal/shortplay ./internal/repository ./internal/app` 确认包关系和依赖面；不运行测试、构建或全量扫描。
5. 只在当前工作树做静态推理；没有启动多实例、Redis、PostgreSQL 或真实支付/对象存储来复现竞态。所有“可能”均明确标为静态反例，不冒充运行结果。

### 1.2 证据边界

- 行号对应 HEAD `8274162` 的当前工作树；其他 session 尚未提交的文件可能让行号在后续提交中漂移。
- 工作树原本已有 `AGENTS.md`、PR189 文档、多个 `web/` 文件等未提交修改；本次没有触碰、格式化、`git add`、commit 或 push。
- shortplay 当前没有生产取消入口；因此“取消结果被迟到 worker 覆盖”是机制上的潜在风险，不是本报告声称已在现有 UI 路径复现的事实。
- payment 的 `applyPaymentResult` 已有幂等保护，重复通知通常不会重复加积分；本报告指出的是 inbox claim、attempt 与处理状态被并发改写的风险，不是二次入账的已证事实。
- “多实例会重复执行”是根据数据库查询、条件更新和跨实例 worker 循环做的静态推断；没有实际多实例运行日志。

## 2. 候选表（8 条，按建议优先级）

| # | 缺口/现象 | 源码证据（精确位置） | 受影响消费者 | 为什么是基础能力而非业务规则 | 风险 | 置信度 | 与现有计划关系 | 建议的最小基础能力 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | **缺少通用数据库 job claim/lease/due/attempt/terminal CAS；同类实现多份且语义分叉** | `backend/internal/repository/resource_offload.go:25-63`；`resource_deletion.go:12-53`；`repository_tasks.go:61-110`、`:400-425`；`agent_message_queue.go:443-491`；`agent_scheduler.go:169-199`；`repository_shortplay_jobs.go:204-249` | 资源补传、资源删除、task worker、Agent 消息/工具、短剧作业 | 它是并发领取、租约、attempt、due time、终态 fencing 的机械规则；业务模块仍应拥有 job kind、payload、优先级和结果处理 | 重复实现不同的 SQLite/PostgreSQL 条件、不同的 lease/attempt 语义和不同的终态检查；部分路径可被过期 worker 写入，迁移时容易只修一条队列 | 高（结构重复已核实）；具体生产影响低到中，因各路径保护程度不同 | **新发现（超出 task 控制面）**；`platform.Coordinator` 只提供 Redis/本地槽位（`platform/coordination.go:149-249`），`platform.Worker` 只做启动/drain（`platform/worker_runtime.go:9-89`） | `internal/durablejob` 或等价窄包：`Claim`、`Renew/Heartbeat`、`Retry`、`Finish`，按 dialect 处理 `SKIP LOCKED` 与 SQLite 条件更新；不接管 task、短剧或 Agent 的状态机 |
| 2 | **短剧 job 没有 claim token/lease，终态写入无 status/claim CAS** | `backend/internal/repository/repository_shortplay_jobs.go:56-68`（running 查询不 claim）；`:204-232`（只把 queued 改 running，无租约）；`:238-249`（`FinishShortplayJob` 只按 id 更新）；`:252-258`（release 只查 running + 空 task）；`backend/internal/app/shortplay_asset_image.go:123-160` | shortplay extract、asset image、asset audio 三种 worker | 这是“同一 job 的执行权、终态和迟到写入”的基础状态机问题，不是短剧提示词、资产规则或出图业务规则 | 多个实例可同时读取并推进同一条 running job；迟到的 writer 可能覆盖 `status`、`payload_json`、`last_error`；重复提取/资产生成和审计噪声；未来增加取消入口后会出现取消覆盖竞态 | 高（无 fencing 是静态事实）；当前生产触发范围中等（现有短剧没有取消 API，且资产写回有部分 CAS） | **新发现/候选 #1 的领域消费者**；task 控制面不会自动覆盖 shortplay job，P8 只讲消费者迁移 | claim token/version；终态 `WHERE status='running' AND claim_token=?` 的 CAS；`attempt/next_attempt_at`；结果幂等键；保留现有短剧业务校验 |
| 3 | **Payment notification durable inbox 没有 claim token/lease，callback 与 worker 可并发处理同一行** | `backend/internal/model/models_payment.go:144-159`（有 event 唯一约束、attempts、next_attempt，无 lease/claim）；`backend/internal/repository/payment.go:264-286`（扫描后按 id Complete/Retry）；`backend/internal/app/payment_worker.go:61-72`；`backend/internal/app/payment.go:360-389`（保存 inbox 后立即 process） | 支付回调、支付 worker、通知重试 | 这是 inbox 领取、租约、attempt CAS、processed/failed 终态 fencing；支付金额、验签、订单状态和幂等入账仍属于 payment 域 | callback 与 15 秒 worker 可同时处理同一通知；不同实例可同时扫描同一批行；无条件 `Complete/Retry` 可能让一个 worker 把另一 worker 的 processed 改回 failed，或丢失 attempts 更新；`applyPaymentResult` 的幂等性只能阻止重复入账，不能修复 inbox 状态竞争 | 高 | **新发现**；事件总线提案只做传输/游标，不定义 durable inbox；task outbox 也不覆盖 payment notification | inbox claim：唯一 `provider_event_id` + `processing` 状态 + claim token/lease + attempt CAS；`Complete/Retry` 必须匹配 token/状态；保留现有验签和 `applyPaymentResult` |
| 4 | **Resource offload/deletion 有 lease 但没有 heartbeat；offload 的最终资源切换不对 claim 做 fencing** | `backend/internal/app/resource_offload_worker.go:22-23`（15 分钟 lease、10 分钟上传超时）、`:63-74`（claim 后直接执行）、`:151-166`（上传后 switch）；`backend/internal/app/resource_deletion_worker.go:14`（2 分钟 lease）、`:171-194`；`backend/internal/repository/resource_offload.go:75-80`（终态只匹配 owner）、`:85-101`（switch 只匹配资源当前状态，不匹配 claim）；`resource_deletion.go:12-67` | 本地兜底媒体补传、对象存储删除、资源访问与清理 | 它是长任务租约续约、过期接管、终态写入 fencing 的基础规则；OSS 配置、播放副本和资源删除业务校验留原处 | 进程暂停、网络/对象存储慢于 TTL 或 tick 延迟时，租约过期后另一实例可接管；旧 worker 仍可能在 `SwitchResourceToObjectStorage` 中改资源行，而 job 已归新 owner；导致重复上传、job 状态与实际资源不一致或残留本地文件 | 高（未调用 Renew 已核实）；实际数据损坏取决于时长和交错，评估为中 | **候选 #1 的具体消费者**；媒体本地优先/`assets` 门面拥有字节策略，不负责后台 job 租约 | 子 TTL 续租；claim token/epoch；switch、完成、重试都带当前 lease 条件；上传侧效果用唯一对象键/幂等写保护 |
| 5 | **Drama 项目调度用固定 TTL Redis 锁、没有续租；running/finished job 仍有整行 `Save`** | `backend/internal/app/drama_orchestrator.go:20`（`dramaLeaseTTL=2m`）、`:75-84`（Acquire 后执行 tick）；`backend/internal/repository/repository_drama_queries.go:247-249`（`SaveDramaJob` 整行 Save）、`:272-285`（提交绑定时有 CAS，可作对照）；`backend/internal/app/drama_orchestrator.go:253-254`、`:323-324`（终态 Save） | drama scheduler、各生成池、结果同步与失败回写 | 项目级互斥租约、作业 claim 和终态 CAS 是基础能力；分池、优先级、等待原因和业务预算留在 drama 域 | tick 超过 2 分钟或进程暂停时另一实例可进入同一项目；两边可能重复规划/同步，最后整行 Save 覆盖对方的状态、attempt、cost、finished_at；现有 `BindDramaJobTask` 和 `RecordDramaJobCost` 只能保护部分阶段 | 中高（TTL 无 Renew 与整行 Save 已核实；现网是否超过 TTL 未实测） | **候选 #1 的领域消费者**；task 方案 P8 不会自动解决项目锁；事件总线与此无关 | tick 期间续租或每 job claim token；终态/重试用字段级 CAS，不用整行 Save；保留 drama 分池优先级和等待文案 |
| 6 | **Agent tool operation 是独立扫描重试循环，没有 attempts/next_attempt 预算** | `backend/internal/model/agent_scheduler.go:25-37`（有 lease，无 attempts/next）；`backend/internal/repository/agent_scheduler.go:163-199`（扫描 queued/pending/running，pending 固定 5 秒过期）；`backend/internal/app/agent_scheduler.go:237-300`（失败回 pending；5 分钟总超时）、`:334-370`（每 5 秒扫描）；对照消息队列的 6 次 + 指数退避在 `backend/internal/app/agent_message_dispatch.go:167-180` | Cloud Agent 工具执行、审批前后恢复、工具上游调用 | 它是“失败后下一轮何时可重试、最大几次、何时终态”的通用策略；工具参数、回执和审批规则仍在 Agent 域 | 暂时性失败的 tool op 每 5 秒重新领取，直到 5 分钟墙钟；没有指数退避、抖动或 attempts 上限，上游调用/日志/计费诊断会被放大；不是无限重试，但不能用消息队列的预算语义解释工具路径 | 高（缺少 attempts/next 字段已核实）；实际放大程度取决于失败率 | **候选 #1/重试策略的消费者**；事件总线只传状态，不管理 tool retry；Agent generation continuation 已正确复用现有 admission/lease，不应再抽一套 queue | 增加 `attempts`、`next_attempt_at`、最大尝试次数/总预算；使用有上限指数退避与 Retry-After；保留 45 秒租约续租和终态回执 |
| 7 | **Retry/backoff/jitter 分散在多个域，语义不统一** | `backend/internal/app/payment_worker.go:70`（`2^attempt * 5s`）；`resource_deletion_worker.go:197-199`（`2^(n-1) * 15s`）；`resource_offload_worker.go:27-35`（固定 1m/5m/15m/30m/1h）；`agent_message_dispatch.go:167-180`（6 次、指数、无抖动）；`cloud_agent_worker_recovery.go:229-232`（指数 + 25% 抖动 + 30s cap）；`repository/canvas_task_binding.go:153-160`（`1<<shift`）；`generation/polling/poll.go:39-75`、`:131-194`（另一套轮询/下载策略） | 支付通知、资源补传/删除、Agent 消息与工具、cloud agent recovery、画布 materialization、generation polling | 重试上限、指数基数、cap、jitter、Retry-After 和“哪些错误可重试”是可复用策略；具体哪些错误重试仍由域分类 | 同一基础设施故障在不同域等待时间差异很大；无抖动的固定/指数策略可能同步冲击上游；max attempts、Retry-After 和 cap 难以统一测试；不是直接数据损坏 | 高（重复实现和语义差异已核实）；可抽象收益中高 | **新发现**；task 的重试是 task 生命周期，不等于后台基础设施重试；不能只把 `task/retry.go` 当成通用 policy | 纯 `retry.Policy`：初始延迟、指数因子、最大延迟、最大次数、抖动、Retry-After、可重试判定接口；域内只选策略和分类错误 |
| 8 | **外部/定时同步缺少持久 sync-run 的 due/lease/attempt；进程内 mutex 和固定 ticker 仍是主要控制面** | `backend/internal/app/ecommerce_knowledge_import.go:87`（包级 `sync.Mutex`）、`:255-262`（`TryLock`）；`backend/internal/skills/skill_packages.go:219-236`（6 小时 ticker，无跨实例锁）；`backend/internal/app/ecommerce_skill_install.go:432-465`（每实例每小时扫描、按 `LastCheckedAt` 6 小时判断）；`backend/internal/poselibrary/sync.go:42-58`（明确承认并发调用可重复下载） | 电商知识同步、电商技能自动更新、GitHub 技能同步、姿势库图片同步 | 到期判定、跨实例领取、运行租约、失败退避和 last_error 是调度基础；GitHub/source 解析、游标和内容筛选属于各域 | 多实例会重复拉取 GitHub/上游、重复写包和 `LastCheckedAt`，last-writer 可能覆盖 sync 状态；失败没有统一 backoff/attempt；管理员手动同步的进程内锁不能约束其他实例 | 中高（进程内锁/无锁 ticker 已核实；重复写造成的数据破坏未实测） | **新发现**；媒体设计只规定字节落点和分发；事件总线只做通知，不提供 durable scheduled run；inspiration 已有锁/状态，可作为正例（`app/inspiration_feed_bridge.go:35`、`inspirations/sync.go:95-110`） | 通用 scheduled-run 记录：`key/due_at/lease_owner/lease_until/attempt/last_error`；或复用候选 #1 的 job 表；source parser 和内容规则仍留域内 |

## 3. 逐项证据与最小落地边界

### 3.1 候选 #1：通用持久作业原语

**事实**

- `platform.Coordinator.Acquire` / `AcquireLease` / `SlotLease.Renew` 在 `backend/internal/platform/coordination.go:149-249`，只解决 Redis 或进程内槽位；不保存 job 状态，不提供 due 时间、attempt、最终结果。
- `platform.Worker` 在 `backend/internal/platform/worker_runtime.go:9-89` 只管理启动、drain、`GoLoop`/`GoTask` 和等待，不管理数据库行。
- `creationplatform.Platform` 在 `backend/internal/creationplatform/ports.go:12-22` 是任务/模型/计费/事件合同；其中没有通用 worker、claim 或 lease 实现。
- 资源补传和资源删除都采用“事务内选行 + PostgreSQL `SKIP LOCKED` + SQLite 条件更新 + `attempts+1` + `lease_owner/lease_expires_at`”的近似结构（`resource_offload.go:25-63`、`resource_deletion.go:12-53`）。
- task worker 的 `ClaimNextTask` 也复制了相同方言分支（`repository_tasks.go:61-110`），provider cancellation 再复制一次（`:400-425`）。
- Agent 使用另一种更成熟的 claim：消息队列有 `dispatch_token`、revision、lease、attempt、next_attempt（`repository/agent_message_queue.go:443-491`）；tool operation 有 lease/renew，但没有 attempt/next（`repository/agent_scheduler.go:169-199`）。
- shortplay 只有 queued→running 的状态 CAS，没有租约（`repository_shortplay_jobs.go:204-232`）。

**结论**：重复不是“所有代码完全一样”，而是同一条基础协议被反复手写，且保护程度不同。公共包不应抽象业务 job 结构；应只抽象可证明的数据库操作、租约和状态转换。任务控制面的 `ExecutionLease` 可以由这个窄原语实现，但 task 仍是 task 表的唯一业务所有者。

**建议验收**

- SQLite/PostgreSQL 各自的条件更新测试：两个 claimant 只能有一个成功。
- 租约过期后可接管；旧 claim 的 `Renew`、`Finish`、`Retry` 必须失败。
- `Finish`/`Retry` 的 status/token/attempt CAS；重复调用幂等。
- 不改变任意域现有 job kind、优先级、payload、错误码或用户可见文案。

### 3.2 候选 #2：shortplay 终态 fencing

**事实**

- `RunningShortplayJob` 只是按 `kind/status/task_id <> ''/updated_at` 选择一条 running 行（`repository_shortplay_jobs.go:56-68`），没有 claim。
- `ClaimShortplayJob` 先选候选，再用 `id + status=queued` 做条件更新；成功后只把内存行改成 running，没有生成 claim token（`:204-232`）。
- `FinishShortplayJob` 的更新条件只有 `id = ?`（`:238-249`）。`ReleaseShortplayJob` 只检查 `status=running` 和 `task_id=''`（`:252-258`）。
- 三个 worker 都可能从 `RunningShortplayJob` 读到同一行并继续推进（`app/shortplay_extract_worker.go:120-148`、`app/shortplay_asset_image.go:123-160`、`app/shortplay_asset_audio.go:88-127`）。
- 现有短剧没有生产取消入口；不要将“取消被覆盖”写成已复现事实。更准确的静态反例是：多个实例同时推进一个已提交任务，或者在资产 CAS 冲突/失败时，后到的 writer 可以覆盖已有的 `status`、`payload_json`、`last_error`。

**为什么仍应修**：短剧作业已经有独立队列、孤儿恢复、dedupe key 和 in-flight 资产状态，缺的恰好是通用执行权 fencing；把它继续留在短剧域会增加每个 writer 自行猜条件的风险。最小修法是 claim token/version 与终态 CAS，不是重写短剧解析、提示词或资产模型。

### 3.3 候选 #3：payment notification durable inbox

**事实**

- 模型有 `ProviderID + ProviderEventID` 唯一索引、`Attempts`、`NextAttemptAt`，但没有 claim owner、lease 或处理中状态（`models_payment.go:144-159`）。
- worker 每 15 秒调用 `PendingPaymentNotifications(32)`，逐条 `processPaymentNotification`，失败后按 id 调 `RetryPaymentNotification`（`app/payment_worker.go:61-72`）。
- 查询只按 `status IN (pending, failed) AND next_attempt_at <= now AND attempts < 20` 选行，没有 claim（`repository/payment.go:264-273`）；`CompletePaymentNotification` 和 `RetryPaymentNotification` 都只按 id 更新（`:275-286`）。
- webhook 保存 inbox 后立即在当前请求中 process（`app/payment.go:360-389`），与后台 worker 存在并行窗口。
- `processPaymentNotification` 先 `applyPaymentResult`，再 `CompletePaymentNotification`；`applyPaymentResult` 的幂等 ledger 保护是重要的正确性底线，不能因为“入账幂等”就认为 inbox 不需要 fencing。

**建议验收**

- claim 只允许一个 owner，领取后状态为 `processing`；其他 owner 不能扫描。
- `Complete` 和 `Retry` 必须匹配 claim token/状态；processed 不能被迟到的 failed 回退。
- 重复 provider event 保持唯一；重复 apply 不重复加积分。
- callback 立即处理失败后仍保留可重试 inbox，且 worker 能接管过期 lease。

### 3.4 候选 #4：resource offload/deletion 的续租与 fencing

**事实**

- offload lease 为 15 分钟，上传 context 为 10 分钟，且 `startResourceOffloadWorker` / `processResourceOffloadJob` 没有 Renew 调用（`app/resource_offload_worker.go:22-23`、`:63-74`、`:151-166`）。
- `ClaimNextResourceOffloadJob` 写入 attempts、lease owner、lease expiry（`repository/resource_offload.go:25-63`）；`FinishResourceOffloadJob` 只匹配 owner（`:75-80`），但 `SwitchResourceToObjectStorage` 只匹配资源行当前状态和本地 object key（`:85-101`）。
- deletion lease 只有 2 分钟，worker claim 后直接执行 `deleteStoredResourceObject`（`app/resource_deletion_worker.go:14`、`:171-194`）；完成/重试同样只匹配 owner（`repository/resource_deletion.go:52-67`）。

**静态反例**：A 领取 offload，上传慢于 lease；B 接管并把 job 归到自己 owner。A 仍能按资源行条件完成 `SwitchResourceToObjectStorage`，于是资源已被切换，但 job 的最终归属/清理状态可能由 B 的取消或重试路径决定。这里不是“必然丢失用户文件”，而是资源状态和 job 记录可能不一致，且本地副本清理时机难以推理。

**边界**：媒体本地优先和对象存储策略仍由 `assets`/存储域决定；本候选只补 lease heartbeat、claim token 和最终资源切换的 fencing。

### 3.5 候选 #5：drama 项目锁和整行写

**事实**

- `dramaLeaseTTL` 为 2 分钟（`app/drama_orchestrator.go:20`）；`tickDramaProductions` 用 `coordinator.Acquire` 取得项目锁后同步执行 `tickDrama`，循环结束才 release（`:75-84`），没有 `SlotLease.Renew`。
- 派发阶段有 `BindDramaJobTask` 的 expected status/taskId CAS（`repository_drama_queries.go:272-285`），`RecordDramaJobCost` 也有 attempts_json 条件更新（`:252-263`），说明代码已经知道需要局部 fencing。
- 但后续同步/成功/失败仍调用 `SaveDramaJob`（`repository_drama_queries.go:247-249`），并使用整行 `Save`；调用点在 `app/drama_orchestrator.go:253-254`、`:323-324`，另有续作路径 `:244`。

**判断**：drama 的分池、优先级和等待原因必须留在域内；公共层只应提供“项目级 lease 续约”或“单个 job claim token + 字段级 CAS”。如果只加强 task 控制面而不处理这个项目锁，P8 迁移消费者后仍可能重复调度。

### 3.6 候选 #6：Agent tool operation 重试预算

**事实**

- `AgentToolOperation` 只有 `LeaseOwner/LeaseExpiresAt`，没有 attempts 或 next_attempt（`model/agent_scheduler.go:25-37`）。
- `AgentToolOperations` 扫描 queued/pending/running 且 lease 为空或过期；`ClaimAgentToolOperation` 领取后固定 45 秒 lease（`repository/agent_scheduler.go:163-173`）。`FinishAgentToolOperation` 对 pending 只把过期时间设为 5 秒后（`:185-199`）。
- 工具执行失败在 `runAgentToolOperationTask` 中转为 pending（`app/agent_scheduler.go:237-280`）；扫描 ticker 为 5 秒（`:334-370`）；单 op 总超时为 5 分钟（`:23-26`、`:268`）。
- 同一 Agent 的消息队列有明确预算：`Attempts >= 6` 终态化，延迟按 `1<<attempt`（`app/agent_message_dispatch.go:167-180`）。工具路径没有对应的可观察预算。

**结论**：这不是“工具业务失败分类”的基础化，而是“重试次数、下一轮时间和终态”的基础化。保留现有 lease/renew、回执和审批语义，只加入 attempt/backoff/max budget。

### 3.7 候选 #7：纯 retry/backoff policy

**事实**

- payment 使用 `math.Pow(2, attempts)`，上限按 attempts=8 夹紧（`app/payment_worker.go:70`）。
- resource deletion 使用 `2^(attempts-1) * 15s`，最大约 64 分钟（`app/resource_deletion_worker.go:197-199`）。
- resource offload 使用固定档位 `1m,5m,15m,30m,1h`，之后 2 小时（`app/resource_offload_worker.go:27-35`）。
- Agent message 使用 6 次上限和 `1<<attempt`，无 jitter（`app/agent_message_dispatch.go:167-180`）。
- cloud agent recovery 使用指数 + 25% jitter + 30 秒 cap（`app/cloud_agent_worker_recovery.go:229-232`）。
- canvas materialization 使用 `1<<shift` 秒（`repository/canvas_task_binding.go:153-160`）；generation polling 另有 `Policy`、`Retry-After`、transient/malformed/not-found 计数（`generation/polling/poll.go:39-75`、`:131-194`）。

**边界**：不能把“哪些错误应重试”也塞进公共 policy；域内要保留错误分类和用户可见原因。公共层只提供可注入的延时策略，输出一致的 next time/是否耗尽。

### 3.8 候选 #8：定时同步 run 记录

**事实**

- 电商知识同步用手写包级 `sync.Mutex` + `TryLock` 拒绝并发（`app/ecommerce_knowledge_import.go:87`、`:255-262`）；它是单进程互斥，不是跨实例租约。
- GitHub 技能 worker 每 6 小时直接读取 `AutoUpdatingGitHubSkills` 并逐个同步（`skills/skill_packages.go:219-236`），没有跨实例 lock/claim。
- 电商技能安装 worker 每实例每小时扫描，每个 item 用 `LastCheckedAt` 做 6 小时判断（`app/ecommerce_skill_install.go:432-465`）；两个实例可在同一窗口处理同一 item。
- 姿势库同步注释明确承认并发调用最多重复下载同一条目（`poselibrary/sync.go:42-58`）。
- 正例：inspiration 通过 `app/inspiration_feed_bridge.go:35` 注入 Coordinator lock，并在 `inspirations/sync.go:95-110` 内置状态/锁；这说明“持久 due + 跨实例锁”不是不能做，只是尚未统一。

**建议**：先用一张窄 scheduled-run 表或复用候选 #1 的 job 表，记录 due/lease/attempt/last_error；source 解析、内容过滤和 cursor 留在各域。不要把 GitHub 解析、电商知识 schema 或姿势库下载逻辑搬进公共包。

## 4. 反例与不单列项

### 4.1 已看过但不建议抽通用包的实现

| 实现 | 为什么不单列 |
| --- | --- |
| Host Updater | `backend/internal/hostupdate/manager.go:70` 是单进程 mutex，`:110-131` 启动恢复；`docs_state.go:35-50` 是双文件 journal。它是单机部署编排状态机，通用 job 包不能改善其磁盘/进程边界。 |
| Agent generation continuation | `backend/internal/app/agent_generation_continuation.go:1-8` 明确复用现有 queue/dispatch/admission/lease，不新建第二套 run admission；这是正确的组合，不应再抽队列。 |
| Drama 分池优先级、等待原因 | `backend/internal/app/drama_dispatch.go:10-60` 是业务调度策略（文字/图片/视频/合成池和集号优先级），不是通用 job 规则。 |
| Ecommerce 三路分批重试 | `backend/internal/app/ecommerce_planning_batches.go:100-150` 是请求级并行与批次业务边界，不应当当作后台 durable job。 |
| 事件总线 | `docs/design/universal-event-bus-module-proposal.md:20-25` 明确只统一传输、游标、订阅、scope、去重、心跳；post-commit 语义和业务事件仍留域。durable job/fencing 不在其范围。 |
| 媒体本地优先 | `docs/design/browser-first-media-delivery-design.md:16-22` 已把字节落点、浏览器缓存、`assets.Decide`、签名与删除分给媒体模块；本报告只指出资源 worker 的 lease，不改媒体交付。 |
| D2 SessionScope | `docs/design/pr189-d2-independent-review.md:27`、`:231-237` 已把前端锁/存储 scope/降级镜像归同步基础设施；不要把这些内容重新塞进后台 job 包。 |
| Task 控制面本身 | `docs/design/task-control-plane-construction.md:356-378` 的 `ExecutionLease` 是 task 的核心能力；本报告不要求另建 task queue，只要求把非 task 的后台执行面也纳入同一套窄原语。 |

### 4.2 已覆盖或暂不值得新立项的项

- **通用 idempotency registry**：task、creationplatform、agent message、payment 各自已有唯一键/指纹；逐个抽成公共 registry 的收益低于本轮 job/inbox 缺口，且容易把业务幂等语义抽空。若后续创建多个非 task consumer，再在现有 key/fingerprint 规则上评估。
- **上传配额/预留**：已有事务和条件更新，配额语义属于计费/资源域，不适合为了“统一 reservation”抽象。
- **Host Updater 文件 journal**：单机更新状态机，不应与集群 job queue 混用。
- **Agent wake 事件总线**：提案和 D2 已明确排除/单独归属；不要把 wake 当作本报告的通用 outbox。

## 5. 建议的收敛顺序

1. **先做候选 #1 的最小 claim/lease/terminal CAS 契约和 SQLite/PostgreSQL 测试**，不迁移任何业务 job 表。
2. **用候选 #2/#3 做两个真实消费者验收**：shortplay 先补 claim token + 终态 CAS；payment 先补 inbox claim + processed/failed 条件写。两者都能用小范围测试证明 fencing。
3. **让候选 #4/#5 的域消费者接入续租/最终提交 fencing**；先修资源 offload 的 switch 条件，再给 drama tick 加续租或 job token。
4. **最后抽候选 #7 的纯 retry policy**，替换明确重复的算式；保留 `generation/polling` 现有的 `Retry-After` 和错误分类。
5. **候选 #8 单独按 scheduled run 评估**，不要把所有来源 parser 迁到公共层；优先解决跨实例重复和失败的 attempt/due 可观测性。

## 6. 读过的文档与源码范围

### 6.1 设计文档

- `docs/design/task-control-plane-construction.md`（完整阅读；重点是 §2–§5、§8–§10 的 task/lease/outbox 和 P4/P8）
- `docs/design/task-module-independence-assessment.md`（完整阅读；task 独立方向、消费者和迁移风险）
- `docs/design/partial-consolidation-bypass-audit.md`（完整阅读；半收口、去重和“不重开已覆盖计划”的方法）
- `docs/design/universal-event-bus-module-proposal.md`（完整阅读结论、§1–§6；确认传输层与 business event 的边界）
- `docs/design/browser-first-media-delivery-design.md`（阅读结论、§2–§3、§5–§6；确认媒体本地优先和 `assets` 门面不重叠）
- `docs/design/pr189-d2-independent-review.md`（阅读 §1–§3、P1-D2-01、§14–§16；确认 SessionScope、锁、降级镜像归同步基础设施）

### 6.2 源码与配置

- `backend/internal/platform/coordination.go`、`worker_runtime.go`
- `backend/internal/creationplatform/contract.go`、`ports.go`
- `backend/internal/repository/repository_tasks.go`、`resource_offload.go`、`resource_deletion.go`、`repository_shortplay_jobs.go`、`agent_message_queue.go`、`agent_scheduler.go`、`repository_drama_queries.go`、`payment.go`、`canvas_task_binding.go`
- `backend/internal/app/shortplay_job_recovery.go`、`shortplay_extract_worker.go`、`shortplay_asset_image.go`、`shortplay_asset_audio.go`、`payment_worker.go`、`payment.go`、`resource_offload_worker.go`、`resource_deletion_worker.go`、`drama_orchestrator.go`、`drama_dispatch_submit.go`、`drama_task_persistence.go`、`agent_scheduler.go`、`agent_message_dispatch.go`、`cloud_agent_worker_recovery.go`
- `backend/internal/model/models_shortplay.go`、`agent_scheduler.go`、`agent_message_queue.go`、`models_payment.go`、`models_resource_offload.go`、`models_project.go`、`models_drama.go`
- `backend/internal/skills/skill_packages.go`、`backend/internal/app/ecommerce_knowledge_import.go`、`ecommerce_skill_install.go`、`backend/internal/poselibrary/sync.go`、`backend/internal/inspirations/sync.go`、`backend/internal/app/inspiration_feed_bridge.go`
- `backend/internal/generation/polling/poll.go`

### 6.3 方法与边界复核

- 执行过 `go version`：`go1.25.14 windows/amd64`。
- 执行过 `go list` 的包依赖检查；没有执行 `go test`、`go vet`、`go build` 或仓库全量测试。
- 没有连接 PostgreSQL、Redis、支付 provider 或对象存储；没有做多实例运行验证。
- 没有修改本报告以外的文件；没有 `git add`、commit、push；工作树原有并发修改保持未触碰。

