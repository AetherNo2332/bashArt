# app 拆解波次台账（2026-12-07 实测）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 性质：施工台账。约束来自 [app 拆除与抽包/拆包的先后顺序](app-teardown-vs-extraction-ordering.md) 与 [app 拆空规划](app-composition-root-cutover-plan.md)。
> 实测口径：`backend/internal/app` 生产 Go 文件（排除 `_test.go`），`git` HEAD `ffd3db759`。
> 用法：每波开工前重测本表；每波结束报告新增/删除的 app 生产文件与清单变化。

## 0. 建包批次的交付边界（2026-12-07 裁决，测试口径按 2026-12-11 更新）

**建包批次只做侦查、能力包创建、门面收窄和 DTO/公共协议定义。消费者行为迁移和行为验收留给后续的消费者专项批次；测试不留给后续——本批搬迁或改契约触及的测试必须同批迁移/改写（`AGENTS.md` §10.11），可以单独派测试子 agent。**

| 做 | 不做 |
| --- | --- |
| 新建或扩展能力包（`internal/<domain>`） | 把 canvas/ecommerce/drama/shortplay/cloud agent 等消费者切到新包 |
| 定义 DTO、公共协议、类型、错误语义、授权/幂等契约 | 端到端打通消费链路、替换旧调用点 |
| 在 `app` 里把对应实现收为门面或删除无调用包装 | 为迁移而改造消费者内部状态机或数据结构 |
| 侦查调用点、依赖和风险，登记迁移债务与退出阶段 | 跑未迁移消费者的全量验收或证明其行为 |
| 同批迁移/改写本批搬迁或改契约触及的测试（可单独派测试子 agent） | 把测试留给后续维护者补齐 |
| 允许后续开发者修改本 PR 产出的包、门面和 DTO | 把当前形态当成不可改的最终实现 |

因此下面各波的退出条件按“包、门面、DTO/协议成立 + 本波测试同批改完并跑通专项”判定，不再要求 `app` 文件数下降或消费者迁移完成。`app_shrink` 仍然硬拦新增生产文件，但**不设缩减数量目标**；它只防止在 app 里继续做增量实现。本波搬迁或改契约触及的测试必须同批改；只有未迁移消费者的既有测试可以不动，并如实记录。

## 1. 当前基线

| 指标 | 值 | 说明 |
| --- | --- | --- |
| `internal/app` 生产文件 | 624（2026-12-07 历史值；该目录已于 step 18 删除，现为 0） | 全部是待拆解对象，不是可长期保留的组合根 |
| 直接 import `internal/model` | 382 | 业务编排直接持有持久化实体 |
| 直接 import `internal/repository` | 188 | 业务编排直接持有 GORM 仓储 |
| 直接 import `internal/database` | 0 | 这一层已收口 |
| app 生产文件清单 | 624（历史值；现为 `target: 0`、`files: []`） | 唯一门禁是不得新增 `internal/app` 生产 `.go` 文件；行数、导出声明和测试文件不参与守卫 |

**根因**：`app` 同时承担组合根、业务编排和持久化适配，`model`/`repository` 因此成为业务代码的直接依赖。拆包必须与 app 拆除同批完成，否则新包会复制同一套耦合。

## 2. 域簇实测

按文件名首段归簇，仅统计生产文件：

| 域簇 | 文件 | import model | import repository | 波次 |
| --- | ---: | ---: | ---: | --- |
| cloud | 261 | 109 | 104 | W6（B5，最后拆，内部再分子批） |
| ecommerce | 51 | 42 | 6 | W5c（B4） |
| provider | 34 | 18 | 2 | W4（B4，media/recovery 同批） |
| drama | 30 | 26 | 7 | W5b（B4） |
| agent | 23 | 16 | 9 | W7（B5 后，与 cloud 分开） |
| task | 21 | 18 | 4 | W0（B2，当前活跃） |
| shortplay | 14 | 11 | 11 | W5a（B4） |
| model | 14 | 10 | 2 | W7 |
| channel | 13 | 11 | 5 | W3（B4，先拆，守卫红项最多之一） |
| admin | 12 | 12 | 9 | W3 |
| canvas | 10 | 5 | 4 | W2（B3） |
| project | 9 | 8 | 3 | W7 |
| creation | 9 | 7 | 3 | W7 |
| resource | 8 | 6 | 1 | W4（与 assets 能力合并） |
| payment | 8 | 6 | 2 | W4 |
| ark | 7 | 6 | 4 | W1（B1） |
| text | 7 | 4 | 1 | W5c |
| generation | 3 | 1 | 0 | W1（B1） |
| billing | 2 | 1 | 1 | W4 |
| 其余单文件簇 | 50 | 约 38 | 约 12 | 按归属并入 W3–W7，不单独开波 |

> 文件数、`import model`、`import repository` 是判断边界是否成立的依据；不统计行数，行数与“该不该留在 app”无关。

## 3. 波次与退出条件

每波 = 新域包/DTO/协议 + `app` 对应实现收为门面或删除无调用包装 + 守卫登记 + 本波测试同批迁移/改写，同片完成。**同一时刻只允许一波写代码。** 消费者行为迁移不在建包批次范围（见 §0）；测试按 §0 同批改。

| 波 | 范围 | 前置 | 退出条件（全部满足） |
| --- | --- | --- | --- |
| W0 | B2 task 尾：R6d-2 worker、R6d-3 submit、R6d-4 teardown、R6e、R6f | R6d-1 已提交 | `internal/task` 控制面协议与实现可编译、可被消费者调用；`app` 内对应实现收为门面；迁移缺口登记为债务（`TASK-CONTROL-WIRING-01`、`TASK-DELIVERY-01` 等保持开放） |
| W1 | B1 generation + ark | W0 | `internal/generation`、`internal/ark` 的 DTO/协议与实现成立；`app/model_capability*`、`app/ark*` 收为门面或删除无调用包装 |
| W2 | B3 canvas | W1 | canvas 能力包/协议成立；`app/canvas_*` 收为门面；旧 `canvas/tasks` 直写路径登记为迁移债务 |
| W3 | B4a channel + admin | W2 | `internal/channeladmin` 成立；`admin_*`、`channel_*` 超限文件收为门面 |
| W4 | B4b provider + media/recovery + resource + payment + billing | W3 | 对应能力包与协议成立；计费/恢复的 fail-closed 语义成立；旧直写登记为迁移债务 |
| W5a | B4c shortplay | W4 | shortplay 适配器协议与实现成立；生产 materializer 接线登记为迁移债务 |
| W5b | B4c drama | W5a | drama 同上 |
| W5c | B4c ecommerce + text | W5b | ecommerce/text 能力包与协议成立；materializer 闭环登记为迁移债务 |
| W6 | B5 cloud_agent（内部按 conversation / run / storyboard / media / tools 分子批） | W5c | cloud agent 子域能力包与协议成立；`app` 内实现收为门面 |
| W7 | agent / model / project / creation / 残余单文件簇 | W6 | 能力包与协议成立；剩余 `app` 文件登记为 PR 后迁移范围 |

## 4. 各波待迁出文件

守卫是文件清单门禁：唯一硬规则是 `internal/app` 不得新增生产文件，行数、导出声明和测试文件都不参与判定。下表是各波计划迁出的 app 生产文件，迁出后从 `app_shrink_baseline.json` 删除对应条目：

| 波 | 文件 |
| --- | --- |
| W0 | `task_media_recovery.go` |
| W2 | `canvas_storyboard_split.go`、`canvas_task_submitter.go` |
| W3 | `admin_audit.go`、`admin_channels.go`、`channel_models.go`、`channel_presentation.go`、`channel_transfer.go`（已迁出实现，app 只剩门面，文件仍占清单） |
| W4 | `provider_task_recovery.go`、`media_transport.go`、`errors.go`、`diagnostics.go`、`diagnostics_headers.go` |
| W6 | `cloud_agent.go`、`cloud_agent_conversation.go`、`cloud_agent_run_create.go`、`cloud_agent_run_state.go`、`cloud_agent_runtime.go`、`cloud_agent_storyboard_split.go` |

每波只允许删除自己文件的清单条目，不得新增。

## 5. 每波报告模板

```markdown
### W<n> <范围>

- 起始 / 结束 HEAD：
- app 生产文件：<前> → <后>
- app import model：<前> → <后>
- app import repository：<前> → <后>
- app 生产文件数：<前> → <后>
- 新域包：
- 删除的 app 实现：
- service 别名改指：
- 真实执行命令与输出：
- 未通过项与债务 ID：
- 是否触碰其他写域：否
```

## 6. 边界

- 本台账只记录拆解顺序与指标，不替代各域施工文档的契约、错误语义和迁移细节。
- 波次可因真实依赖调整顺序，但不得跳过多域并行；调整必须在施工文档和本台账同一提交更新。
- 守卫只硬拦新增生产文件，不统计行数、导出声明或测试文件。代码迁出后从 `app_shrink_baseline.json` 删除对应文件，保持清单单调收缩。

## 7. 并行写域矩阵（2026-12-07）

`internal/app` 是同一个 Go package，同 worktree 内两个 agent 各改一半会互相编译失败。因此并行施工必须满足：

1. 每个波次在**独立 git worktree + 独立分支**施工，从同一基线 HEAD 检出；
2. 写域互斥，任何文件只能有一个 owner；
3. 共享文件由调度方（主 agent）在合并时统一修改，子 agent 只报告需要的变更；
4. 每个分支自行提交，不 push；调度方按波次顺序合并、跑全量构建、改版本号。

### 7.0 两级派发（2026-12-07 用户裁决）

主 agent 不再把整个波次交给一个 W 负责人单线施工。固定形态是两级：

| 角色 | 只做什么 | 不做什么 |
| --- | --- | --- |
| 主 agent（调度方） | 划定波次、分配互斥写域、合并、改共享文件、汇总验证 | 不在单个上下文里逐个文件施工 |
| W 负责人 | 拆分本波写域、派自己的子 agent、裁定本波契约、合并本波分支 | 不一个人从读代码做到全波收尾 |
| 施工子 agent | 只改一个互斥写域，初步落地、能编译、提交、报告 | 不碰其他写域，不改共享文件，不追求全绿 |

规则：

1. **W 负责人必须先分包再动手。** 接单后第一件事是输出写域拆分表（文件/包、owner、串行或并行），然后按表派发。
2. **一个子 agent 一个写域。** 同一文件只能有一个 owner；`internal/app` 同一包内互不重叠的文件才可以并行。
3. **能并行就并行，重叠就串行。** 写域无交集同时派；涉及共享 DTO、门面、`app/service.go` 或同一批文件时严格串行，后一片等前一片提交。
4. **负责人只做集成。** 合并子分支、解冲突、改共享文件、跑本波窄测与构建；不重复读子 agent 已读过的整片代码。
5. **压缩即警报。** 负责人在一个波次内多次触发上下文压缩，说明分包失败：停止施工，写断点，把剩余工作拆给新子 agent。
6. **子 agent 报告模板固定。** 改动文件、契约变化、待调度方变更、验证命令与真实结果、未完成项与债务 ID；缺一项视为未交付。

### 7.1 共享文件（仅调度方）

| 文件 | 原因 |
| --- | --- |
| `VERSION`、`CHANGELOG.md` | 多分支同时 bump 必冲突 |
| `docs/**`、`AGENTS.md` | 施工记录与口径由调度方统一写 |
| `backend/internal/architecture/package_roles.go` | 新包登记集中在一处，避免相邻行冲突 |
| `backend/internal/architecture/app_shrink_baseline.json` | 各波删除已迁出文件，合并时统一处理 |
| `backend/internal/service/**` | handler 稳定导入面，别名改指必须一次完成 |
| `backend/cmd/server/**` | 唯一组合根，当前由 W0/task 线占用 |
| `go.mod`、`go.sum` | 依赖变更全局生效 |

子 agent 需要在上述文件做的改动，以“待调度方变更清单”形式报告：精确路径、行、期望值。

### 7.2 当前可并行的波次

| 波 | 分支 / worktree | 独占写域 | 明确不碰 |
| --- | --- | --- | --- |
| W0 task | 主 worktree（其他会话） | `backend/internal/app/task_*`、`task_worker.go`、`internal/task/**`、`internal/identity/worker/**`、`cmd/server/task_runtime.go` | 其他域；共享文件由调度方提交 |
| W1 generation + ark | `codex/w1-generation-ark` | `backend/internal/app/model_capability*.go`、`ark_portrait*.go`、`generation_engine*.go`、`generation_bridge.go`、`generation_registry_bridge.go`；新增 `internal/ark/**`；扩展 `internal/generation/**` | `agent_generation_*`、`cloud_agent_generation_*`（属 cloud/agent）；`app/service.go` 仅允许删除本域字段 |
| W3 channel + admin | `codex/w3-channel-admin` | `backend/internal/app/admin_*.go`（除 `admin_agent_skill_defaults.go` 待定）、`channel_*.go`；新增 `internal/channeladmin/**` | `ark_portrait_admin_review.go`（属 W1）、`app/service.go` 仅允许删除本域字段 |

上述写域是 W 负责人的总写域，不是单个施工者的写域。负责人必须按 §7.0 再拆成 2–4 个互斥子片派发；例如 W1 可拆为“`internal/generation` 契约”“`internal/ark` 实现”“app 门面收窄”三片，`internal/ark` 与 `internal/generation` 可并行，app 门面收窄必须等前两片提交。

W2 canvas、W4 provider/media/recovery、W5 drama/shortplay/ecommerce 与 W0 的 task 提交/适配器写域重叠，必须等 W0 收口后再并行。

### 7.3 合并顺序

1. 先合并 W0（task 尾），因为它占用 `cmd/server` 与 `internal/service`。
2. W1 与 W3 之间无依赖，按完成顺序合并；两者的 `app/service.go`、`package_roles.go`、`app_shrink_baseline.json` 冲突由调度方手工取并集。
3. 每次合并后跑 `go build ./...`、`go test ./internal/architecture`、受影响包窄测；失败项按债务登记，不回滚对方已完成的净减。
4. 全部分支合并后统一 bump `VERSION` 与 `CHANGELOG`，避免多次 bump。

## 8. W0b 断点（2026-12-07，未闭环）

task 控制面 worker/delivery 切片由一个子 agent 承担，范围过大（契约 + app worker 改造 + 组合根注入 + 四个 consumer 路由），已按用户裁决停在断点，交给专门的 task 并行会话接手。

> 接手单：[task 控制面接手单](task-control-plane-handoff-2026-12-07.md)。下面的坐标与缺口以该接手单为准。

- 分支 / worktree：`codex/w0b-task-worker` / `F:\Trae projects\.waves\w0b-task-worker`
- 断点提交：`59bf9dbf0`（`wip(task): 控制面接线 - worker/delivery 契约与领取后围栏断点（未闭环）`）
- 断点收尾：`ade4126ad`（`wip(task): 控制面接线 - 断点整理，统一 consumer 字面量与时间线注释`），工作区已干净，`go build ./...` 通过

> 2026-12-07 更新：这两个提交已移植到施工 worktree `F:\Trae projects\open-ai-canvas-pr3`（分支 `codex/pr3-takeover`），对应 `eb33754b9` 与 `196907d15`，移植后 `go build ./...` 通过。后续 T1–T4 在 pr3 worktree 串行推进；`.waves/w0b-task-worker` 仅作历史存档，不再施工。T1 的落点侦察与 T1/T1b 拆分见接手单 §7。
- 已完成：
  - `internal/task/worker_delivery.go` 新增 `WorkerDelivery`、`WorkerBindingRepository`、`LeaseFromTask`、`DeliveryLeaseFromTask`、`FenceTask`、`DeliverTerminal`、`FenceClaimed`、`FinishClaimed`；
  - `internal/task/contract.go` 增加 `IsTerminalStatus`、`ErrLeaseBinding`、`ErrWorkerRuntimeUnavailable`、`ErrResultNotTerminal`；
  - `app/task_worker.go` 在 `processClaimedTask` 的终态分支统一走 `FinishClaimed`，`app.Service` 新增 `SetTaskWorkerDelivery`；
  - `cmd/server/task_runtime.go` 暴露 `TaskForExecution` 窄方法；
  - `cmd/server/main.go` 的 `prepareTaskServices` 已调用 `svc.SetTaskWorkerDelivery(taskRuntime)`，注入点存在。
- 未完成（不得视为可合并）：
  - 注入点虽已存在，但生产提交仍走 `app.CreateTask`，不生成 `TaskControlBinding`；`FenceClaimed` 读不到 binding 时按兼容路径返回 `fenced=false`，所以投递在生产实际上不会触发。真正缺口是提交侧未接控制面（`TASK-CONTROL-WIRING-01`），不是注入缺失；
  - `FinishClaimed` 的 consumer 在 `app/task_worker.go` 里硬编码为 `canvas`，drama/shortplay/ecommerce 的终态仍不会投递；
  - `ProcessNextTask` 从 `app.Service` 删除后，生产已无调用方，但未全量复核测试引用；
  - `ClaimNext(workerID)` 仍未绑定 worker grant，`TASK-WORKER-01/02` 未关闭；
  - 未跑 `go test ./internal/task ./internal/app` 全量，只确认 `go build ./...` 通过（两次：断点提交与收尾提交）。
- 接手顺序：先把提交侧接到 `task.ControlService.Submit` 并落 `TaskControlBinding`，再让 `FinishClaimed` 从 binding 读取 consumer、去掉 `canvas` 硬编码，然后补 worker grant 绑定，最后删除 `app` 内的临时硬编码；不要在这个断点上继续加 app 生产文件。

## 9. 本轮已完成波次

| 波 | 状态 | 提交 | 说明 |
| --- | --- | --- | --- |
| W3 channel + admin | 已合入 `codex/pr3-takeover` | `76df5311e` + `8447f2afb` | `internal/channeladmin` 新包；5 个 app 文件收为门面；`package_roles` 登记与 baseline 清理由调度方完成 |
| 守卫形态 | 已合入 | `189079114` + `b7a0609f8` | app-shrink 改为纯文件清单门禁，移除行数与导出指标 |
| W0b task worker/delivery | 已移植到 W0 施工分支 | `eb33754b9` + `196907d15`（`codex/pr3-takeover`） | 原 `59bf9dbf0` + `ade4126ad` 仅作存档；后续 T1–T4 在 pr3 worktree 串行推进，见 §8 与 [接手单](task-control-plane-handoff-2026-12-07.md) |
| W9 systeminfo | 已合入 `codex/pr3-takeover` | `ca9c6c01a` + `d316ac793` | `internal/systeminfo` 新包；包角色登记与 app 清单下调由调度方完成 |
| W11 timeline | 已合入 `codex/pr3-takeover` | `e1717db53`（merge `c14400a0e`） | `internal/timeline` 新包承接渲染计划；`app/timeline_render_plan.go` 收为门面，复杂度额度以 `baseline-moves.json` 迁到新包 |
| W10 billing/video | 已合入 `codex/pr3-takeover` | `094d1328b`（merge `bae0366ba`） | 视频计费落 `internal/billing/video`，`internal/billing` 作为域门面；token 计费复杂度额度随函数迁移 |
| W8 appearance | 已合入 `codex/pr3-takeover` | `938d98948`（merge `efac62d2d`） | `internal/appearance` 新包；6 个 app 文件收窄为门面，5 条行数/复杂度额度删除 |
| W1 generation + ark | 已合入 `codex/pr3-takeover` | `6485fee33`（merge `21b287584`） | `internal/ark` 新包 + `internal/generation` 能力契约；app 删除 5 个生产文件，6 条额度删除、1 条下调 |

本轮合并顺序 W11 → W10 → W8 → W1，唯一冲突是 `backend/internal/service/aliases_types.go` 的 import 块（W3 的 `channeladmin` 与 W1 的 `ark`/`generation` 取并集）。四个分支写域互不重叠，没有文件级冲突。

## 10. 本轮技术债登记（2026-12-07）

本 PR 只交付包、门面、DTO/协议；下面各项在合入后由主仓库维护者按专项处理，不作为本 PR 的交付条件。

> **测试口径更新（2026-12-11）**：自本裁决起，搬迁或改契约触及的测试必须在同一批迁移/改写（`AGENTS.md` §10.11），不再作为可延后的存量项；表中 `W1-ARK-03` 等既有测试缺口按债务继续销账，不再作为新批次的豁免依据。

| ID | 问题 | 影响 | 承接阶段 |
| --- | --- | --- | --- |
| W1-ARK-01 | `ark` 控制面用独立 `outbound` 客户端，不继承 provider 的熔断、并发槽与审计 | 方舟私有资产调用的限流与可观测性与主链路不一致 | ark 专项 |
| W1-ARK-02 | `ark.EnsureAsset` / `SyncResource` 在域包内没有单测 | 资产同步回归风险只在 app 侧测试覆盖 | ark 专项 |
| W1-ARK-03 | `ark_portraits_test.go` 仍是 app 侧测试，未随包迁移 | 域包行为验证依赖 app 测试夹具 | ark 专项 |
| W1-ARK-WIRING-01 | `cmd/server` 仍经 app 惰性 `ark.New`，未在组合根显式装配 | 组合根看不到 ark 依赖，拆除 app 时需重新接线 | 组合根收口 |
| W1-GEN-02 | `NormalizeAutoDLVideoScreenSpec` 仍从 app 读插件包 | generation 契约对 app 有反向依赖，拆包时需下沉插件读取 | generation 专项 |
| W1-GEN-03 | `generation.CapabilityView` 别名只有一处使用 | 别名层是否保留待消费者迁移后确认 | generation 专项 |
| W10-BILLING-01 | `internal/billing` 目前只有 video 子域 | credit/order/payment/settlement 仍在 app，billing 尚不是完整域 | billing 专项 |
| W8-APPEARANCE-01 | `appearance` 仍直接依赖 `model.SystemSetting` / `model.Resource`，资源上传、鉴权与存储读写留在 app 门面 | 域包只覆盖规则与校验，持久化边界未下沉 | appearance 专项 |
| W9-SYSTEMINFO-01 | linux/darwin 采集仅交叉编译，未真实运行 | 非 Windows 平台指标正确性未验证 | 平台验证 |


## PR #9 Step 8 · 2026-12-09 施工记录

按本轮授权继续迁移消费者，20 个 cloud_agent_previs 生产文件与 12 个独立 cloud_agent_storyboard 生产文件迁入 canvas/agentadapter 子包。生成、模型选择和拆分宿主保留在 app 既有文件，权限、事务仓库、快照哈希、CAS、历史、事件和撤销通过显式端口传递。原分镜测试仍覆盖宿主集成，纯预演测试随规则迁移。适配器新增缺失依赖拒绝、归属、事务传递、错误原因链与失败回滚测试。

会话范围三个函数、消息队列三个路由注册函数从 service 参数改为窄端口，实际 handler_service_ratchet 为 141 → 135。app_shrink 为 518 → 486，删除 32 个生产路径且未新增 app 生产文件。预演预览复杂度 25 精确迁移，分镜创建校验抽入适配器后移除旧复杂度豁免。最终 commit 后由 VM3 执行本轮指定检查与定向回归。


## PR #9 Step 9 · 画布工具运行规则与执行端口

当前批次在原 composition-guard 工作树接续 Step 8。根因是命令规划、读账本、工具目录/预检/纠错规则与运行检查点混在 app，且 HTTP handler 的执行分组直接接收具体 Service。迁出规则的责任边界是 canvas 的 Agent 适配器；账号访问、模型准入、媒体收费、运行检查点与事务持久化继续由现有宿主负责。cmd/server 负责将旧 Service 视图转换为执行端口 DTO，handler 负责 HTTP 解码和响应。

目标依赖为 `handler -> 窄执行端口 <- cmd/server -> service/app` 与 `app 宿主 -> canvas/agentadapter/canvasruntime`，领域包不反向依赖 app。44 个 app 生产文件迁入 canvasruntime（canvas 23 个、tool/node/read 21 个），app 文件清单 486 → 442，桥接保持 0；公开/内部 Agent 17 处具体 Service 参数消除，handler 棘轮 135 → 118。

所有新跨包宿主与执行端口按现有协议守卫收窄为强类型 DTO 或 json.RawMessage，组合根/宿主转换旧结构；不修改守卫、不增加 untyped_protocol_map 豁免。原协议字段、状态码、SSE 游标、授权先后与序列化规则必须保持。工具 schema/text/contracts 仍由迁移包统一编译，余下批量工具以宿主端口注入；工具描述 Markdown 的权威副本在迁移包。

ToolState 是单次同步调用的 view，所有返回路径写回 map/slice 头、admissions、计数、scope、repair/environment map 和清除审批；Host 副作用执行前写回、结束后刷新，防止旧 Canonical 覆盖图片 flush 等新消息。Snapshot conflict 使用同一个 sentinel，错误构造器保留 cause；CanvasAtomicWrite 内的保存、mutation recorder 与检查点共用原事务仓库，失败整体回滚。

| 债务 ID | 状态与证据 | 根因/归属 | 门禁与退出 |
| --- | --- | --- | --- |
| PR9-S9-SCHEMA-43 | 既有 decodeCloudAgentCanvasArgs 复杂度 43 迁移 | 工具参数分支，canvasruntime | 软门禁存量额度原值迁移；后续工具规则简化后删除，负责人后续主仓库维护者 |
| PR9-S9-REPAIR-26 | 既有 cloudAgentTrackToolRepair 复杂度 26 迁移 | 工具纠错分支，canvasruntime | 软门禁存量额度原值迁移；后续纠错规则简化后删除，负责人后续主仓库维护者 |
| PR9-S9-PROMPT-26 | 旧交接结构扫描含闭包统计为 26；仓库守卫将闭包分别计量，原基线无此项 | 提示词引用编排，canvasruntime/canvas_run_inputs.go | 不为不同统计口径新增额度；以 VM3 仓库扫描为硬依据，后续提示词改动重新检查 |
| PR9-S9-ACCEPTANCE | 浏览器、真实 PostgreSQL/Redis/Worker 与外部模型未联调 | 跨进程/产品验收 | 汇总阶段补齐；本阶段仅指定定向检查，禁止据此声称全量验收 |

阶段验证顺序：VM3 最小编译 → 迁入规则及事务/归属/错误链、ToolState 回归 → 守卫与基线收紧 → 本地提交 → 在最终 HEAD 上 gofmt 检查、architecture 与 check-baseline、origin/main 基线比较、handler/server/agent/canvas 定向、app 定向、vet 和 build。禁止 app 全量测试与 git push。回滚按该阶段独立提交执行，不覆盖其它阶段或用户修改；Step 10 由 Antigravity 主协调继续派发。

提交前的 VM3 集成证据：canvasruntime 全包与 handler/server 最小编译通过；app 迁移、ToolState、ToolHost 与节点宿主回归通过（0.811s），扩大至画布、CLI、工具制品、节点、读账本及能力准入的定向回归通过（72.765s）；本批 155 个 Go 文件经 VM3 gofmt，格式化后的架构扫描通过（2.346s）。最终提交上的复验结果由交付回执记录。并发编译 app 测试曾被系统终止，改为 GOGC=40、单包低并发后通过，不将资源终止记作测试通过。

## PR #9 Step 10 · 剩余无 Service 文件与任务读取端口

起点为 Step 9 提交 `7d87f5872`，侦察确认 app 中有 55 个无 `*Service` 依赖的 cloud_agent 生产文件。现象是通用运行规则、画布规则与局部装配混在同一私有包；没有 Service receiver 并不代表规则属于通用 Agent。责任按函数语义分流：执行限制、上下文、Pi 历史和停止规则进入 Agent；节点、引用、绘图、画布预执行与读集策略进入 Canvas；角色与媒体的产品特例留相应域适配器，能力本体落既有能力包。通用 Agent 不得依赖 business_domain。

本批 55 个候选生产文件已迁出，app 清单 442 → 387。原宿主只保留类型投影和必要接线；不新增 app 生产文件，不为迁移新增协议 map、依赖或复杂度额度。任务列表/详情继续使用既有 TaskCenterQuery 的主体授权；七个任务媒体方法用 assets 强类型合同，Relay 只消费身份与错误展示端口，组合根注入同一服务。handler service 棘轮 118 → 103。

阶段验证按本轮最新裁决调整：全部迁移清零前暂停 handler/server/agent/canvas/app 业务套件、PostgreSQL 和 SIGTERM 验收。每批本地提交后在 VM3 执行本批文件 gofmt、architecture/check-baseline 测试、origin/main 基线比较、全仓 vet/build（并发上限 4）。业务负例与完整联调保留到汇总阶段，当前不能据快速检查宣称行为验收通过。

| 债务 ID | 状态、影响与归属 | 门禁与退出 |
| --- | --- | --- |
| PR9-S10-ACCEPTANCE | 按用户裁决暂停业务验证；涉及 checkpoint、停止重试、画布读写和媒体合同的回归由汇总负责人承接 | 汇总阶段统一运行业务与跨账号/幂等/租约/计费负例、PostgreSQL/Redis/Worker 与进程验收；快速构建只证明可编译及静态边界 |
| PR9-S10-INTEGRATION | 施工中：五个互斥写域的窄 DTO、别名与宿主适配，由本阶段集成者统一接入 | 所有迁出路径的生产调用能构建，守卫及累计基线通过后退出；阶段独立提交可回滚 |

集成静态证据：VM3 build6 构建通过，workspace architecture 与累计 origin/main 基线检查通过。共享限制由无依赖的 agent/limits 唯一定义，runtime/platform 同源引用以消除依赖环。原 batch table 30/66/165、generation spec22、character create29 五条债务原值迁移；anchor22 因降到门限内而删除，media文件额度647 → 606。最终提交上的五项快速复验结果以完成回执为准。
