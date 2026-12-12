# 故障隔离统一包设计：foundation 层 runner + 控制反转（2026-12-09）

> **现状校正（2026-12-11）**：文中 `backend/internal/app/task_worker.go`、`service.go`、`video_transcode.go` 等路径已随 `internal/app` 删除（step 18，`9aada8da2`）；`Worker.GoLoop` / `GoTask` 现位于 `backend/internal/platform/worker_runtime.go`。文首「落地须与 app 拆空同批协调」的前提已结束。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)。

> 性质：设计裁决与施工边界。本文只定义目标形态、证据与守卫口径，不改生产代码。
> 输入：本轮对单进程故障域、panic 边界与统一入口的调研；与 `app-composition-root-cutover-plan.md`、`special-case-layer-cutover-implementation.md` 的拆空/门面原则一致。
> 边界：不新建 capability 包；不触碰并发 session 的写集；落地须与 app 拆空同批协调，避免 `internal/app` 写集冲突。

## 0. 结论先行

| 结论 | 落地口径 |
| --- | --- |
| 可做且应做 | 把"正确做法"收敛为一个 foundation 层统一包，所有后台执行经它启动；但消费方式是**运行时包装 + 控制反转**，不是让各模块 import 后自行调用。 |
| 不新建能力包 | 在 `package_roles.go` 中属 `roleFoundation`（与 `apierr` / `retrypolicy` / `kernel` 同级），不是 `roleCapability`；不依赖任何业务概念。 |
| 复用而非另起炉灶 | 以 `platform.Worker` 为雏形升格改造：补 panic 边界、必填终态回调、把 `platform` 从 `roleBusinessDomain` 迁到 foundation 归属。 |
| 统一机制，不统一语义 | recover / 超时 / 观测 / 生命周期统一；终态、重试、fail-closed 与降级由回调交回各模块，runner 不解释业务语义。 |
| 守卫冻结入口 | 守卫只禁止"绕过统一入口的新增裸 goroutine"，存量登记 baseline 只减不增；语义正确性交给回调与契约测试。 |

**一句话**：把后台执行的正确写法做成 foundation 层的统一 runner，模块只提供 `fn` 与终态回调；守卫冻结绕过入口，语义留在回调，不新建能力包。

---

## 1. 为什么是分层故障域，而不是拆进程

单进程下真正的"共享命运"来自 goroutine panic：Go 中任何 goroutine 的 panic 若未被 recover，会终止整个进程，不是只影响某个模块。因此故障隔离的粒度应是**进程内的故障域**，而非进程数量。

| 故障域 | 隔离机制 | 现状 | 判断 |
| --- | --- | --- | --- |
| 进程域 | 独立进程 + 内存上限 | agent 为独立 Node 进程，`docker-compose.deploy.yml` 中 `mem_limit: 1g`、`CANVAS_AGENT_MEMORY_BUDGET_MB=768`、`EVENT_LOOP_LIMIT_MS=250` | 唯一能防 OOM / 资源耗尽的手段，已做对 |
| 请求域 | Recovery 中间件 | `backend/cmd/server/main.go:97` 的 `logging.Recovery()` | 到位，请求间互不影响 |
| 后台任务域 | goroutine 边界 recover | `backend/internal/platform/worker_runtime.go:31,47` 的 `GoLoop` / `GoTask` 只有 `defer wg.Done()`，**无 recover** | **缺口：panic 会崩全进程** |
| 单任务域 | 超时 + lease + 终态收敛 | `backend/internal/app/task_worker.go:185` 起 3s 策略超时、`taskExecutionTimeout`、15s 续租 / 45s lease；`backend/internal/app/video_transcode.go:104` 有局部 recover 落 `failed` | 正确但只是局部样板 |
| 扩展点域 | panic → error | `backend/internal/authz/scope_registry.go:155,165` 把外部 resolver panic 转成 `ErrScopeResolverFailed` | 教科书式做法，应推广 |
| 语义域 | fail-closed + 事务边界 | 计费读失败 fail-closed、nil grantor 拒绝、`canvas.write` 零容忍守卫 | 到位，负责模块间语义不串味 |

拆进程只在三种情况值得：资源耗尽风险（Go 无法隔离模块间内存）、运行时不同（Node agent）、不受信任/可崩溃代码（插件、用户脚本）。其余都在进程内用故障域解决。"模块逻辑写错返回错数据"属语义隔离，拆进程也无效，靠事务边界与 fail-closed。

---

## 2. 能统一什么，不能统一什么

这条线决定包 API 的形状。统一到语义层会制造错误，而不是消除重复。

| 维度 | 能否统一 | 原因 |
| --- | --- | --- |
| panic 边界 / recover | 统一 | 纯机制，无业务语义 |
| 超时 / `ctx` 取消 | 统一 | 运行时约束，可配置 |
| 观测事件 / 归属记录 | 统一 | 横切关注点 |
| goroutine 生命周期（`wg` / drain） | 统一 | `platform.Worker` 已具备 `Start` / `BeginDrain` / `Stop` |
| panic 后落什么终态 | **不统一** | `failed` / `canceled` / 回滚 / 重试是业务语义 |
| 失败重试策略 | **不统一** | 生成任务可重试，计费不可重复扣 |
| 降级还是 fail-closed | **不统一** | 按模块风险决定 |

若把"计费失败"和"转码失败"塞进同一个 `failed`，是把纪律伪装成统一，反而制造语义错误。这与 `capability` 门面"业务语义互不透明"同源：把消费者换成另一个模块，签名仍成立才算隔离干净。

---

## 3. 目标形态：foundation runner + 控制反转

### 3.1 为什么不让模块各自 import 调用

| 方案 | 写法 | 结果 |
| --- | --- | --- |
| A · 模块自调 | 各模块 `import fault`，自行 `defer fault.Recover(...)` | 纪律仍交给每个开发者，守卫须逐 `go func` 查调用，必然漏 |
| B · 控制反转 | 所有后台执行经统一 `runner.Run(ctx, fn, onPanic)`，模块只提供 `fn` 与终态回调 | 只有一个入口，守卫只需禁裸 `go func` |

取 B。它与项目已有的 `capabilityRules`（门面符号冻结 + 禁止绕过）同构：门面进生产 → 冻结接收者 → baseline 只减不增。守卫不判断业务正确性，只冻结入口。

### 3.2 API 设计原则

- **终态回调必填**：`Run(ctx, fn, TerminalFn)` 把终态参数设为必填，让"想漏都漏不掉"。这样守卫不必查"有没有 recover"，只查"有没有绕过 `Run`"。
- **recover 必须配终态收敛**：只 recover 不做事等于把崩溃换成静默卡死。`video_transcode.go:96` 已写明"避免 processing 卡死到下次重启"，这是通用纪律。
- **runner 不解释语义**：超时时间可配置，但超时后落什么状态由回调决定；重试不在 runner 内做。
- **归属可观测**：panic 事件须带任务 ID / 模块标识，进入 `internal/observability`，否则统一入口会丢失定位信息。

### 3.3 层级归属

`package_roles.go:32-41` 的 foundation 定义包含 `apierr` / `kernel` / `retrypolicy` / `observability` / `outbound` 等横切基础设施。故障隔离 runner 属同一类：不依赖业务概念、被各域包消费、由组合根注入。

现状偏差：`package_roles.go:63` 把 `platform` 登记为 `roleBusinessDomain`，而 `platform/worker_runtime.go` 实际是通用 goroutine 运行时。升格时需把 `platform` 或其中的 runner 子包归到 foundation，避免 capability / 业务域包消费一个"业务域"里的通用运行时（当前 `channeladmin → platform` 已登记为 O3 债务，见 `capability_dependency_baseline.json`）。

---

## 4. 现状证据：统一入口的使用率

| 信号 | 实测 |
| --- | --- |
| `Worker.GoLoop` / `GoTask` 生产调用点 | 仅 2 处，均在 `backend/internal/app/service.go:363,367` |
| 裸 `go func` 生产起点 | 15 处（含 runner 自身 3 处），其中 12 处绕过统一入口 |
| 绕过点分布 | `app` 6 处（agent_scheduler / cloud_agent_media_batch_runner / ecommerce_agent_page_generation / ecommerce_planning_batches / provider_task_recovery / task_worker）、`handler` 2 处、`eventbus` 1 处、`observability` 1 处、`poselibrary` 1 处、`outbound/outboundtest` 1 处 |
| recover 现状 | `worker_runtime.go` 3 个 goroutine 起点均无 recover；局部 recover 仅见 `video_transcode.go:104`、`authz/scope_registry.go:155,165` |

结论：统一入口已存在但几乎没被使用，缺口集中在"覆盖率"而非"有没有机制"。

---

## 5. 守卫方案与能力边界

### 5.1 守卫能查（AST，机械规则）

- 哪些包出现裸 `go func` / `go fn()`，新增即失败，存量登记 baseline 只减不增。
- 直接 import `sync.WaitGroup` 自建 goroutine 生命周期的新增点。
- 调用 runner 时终态回调是否传入（API 设计成必填后即可静态判定）。

沿用 `internal/architecture` 的 baseline 纪律：精确 ID、冻结值、只减不增；改善后回涨视为回归。

### 5.2 守卫查不到（语义，交给契约测试）

- recover 里终态收敛是否正确。
- 该 fail-closed 还是降级。
- 重试次数与幂等是否合理。

因此守卫 + 契约测试必须成对上，不能只靠守卫。契约测试覆盖：panic 注入后任务落预期终态、超时后回调被调用、观测事件带归属、drain 期间不新起任务。

---

## 6. 落地批次

| 批 | 动作 | 验收 |
| --- | --- | --- |
| 1 | `platform.Worker` 补 panic 边界：goroutine 起点统一 recover，配必填终态回调；补契约测试 | panic 注入后任务不卡 processing、观测事件带归属、`go test ./internal/platform` 全绿 |
| 2 | `package_roles.go` 把 runner 归属迁到 foundation；登记 `roleFoundation` 消费规则 | `architecture` 守卫对新增 capability / 业务域 → foundation 的依赖放行，对 runner 反向依赖业务包失败 |
| 3 | 新增"裸 `go func`"守卫，存量 12 处登记 baseline 只减不增 | 负例测试证明新增加裸起点即失败 |
| 4 | 按 baseline 递减迁移 12 处绕过点，优先 `app` 6 处；与 app 拆空同批协调写集 | 所有后台执行经统一 runner，baseline 归零 |
| 5 | 推广 `authz/scope_registry.go` 的 panic → error 模式到外部 resolver / plugin 扩展点 | 扩展点 panic 不逃逸，契约测试覆盖 |

### 6.1 纪律

- **不动语义层**：终态、重试、fail-closed 留在回调，runner 不碰；每批只搬机制不改业务行为。
- **与 app 拆空同批**：`app` 目录存在并发写集，迁移与拆空协调批次，避免冲突。
- **不新建第二执行路径**：runner 是唯一后台 goroutine 入口；既有 `go func` 只迁不改语义。
- **守卫与测试同提交**：新守卫与负例测试同批落地，baseline 冻结与迁移同提交。

---

## 7. 边界声明

- 本文是设计裁决与施工边界，未改生产代码、未改配置、未动守卫 baseline。
- 落地时按当时分支重新取证，尤其 `package_roles.go`、`worker_runtime.go` 与裸 `go func` 清单可能已被并发 session 改动。
- 与 `app-composition-root-cutover-plan.md` 的 B1–B5 批次对齐：本改造属接线/机制层，不改变业务编排归属，不提前拆进程。
