# app 拆除与抽包/拆包的先后顺序：PR #4 取证与裁决建议

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-07
> 性质：分析报告 + 落地建议；不改生产代码、不改配置/测试、不 push。
> 证据基线：主工作区 `replay-4ai-base` / HEAD `d2a9b092a`；PR #4 = `AetherNo2332/bashArt#4`，head `codex/pr3-takeover` / `828e8fd42`，base `bashart/main` / `6a19bbe6a`，`merge-base = 6a19bbe6a`；384 个改动文件。
> 一手材料：`docs/design/app-composition-root-cutover-plan.md`、`foundational-capability-prerequisites.md`、`foundational-capability-construction-2026-12-06/BREAKPOINT-2026-12-06.md`（均在 PR #4 head 中，本地 worktree `F:/Trae projects/open-ai-canvas-pr3`）。
> 取证方式：本地 `git diff 6a19bbe6a..codex/pr3-takeover` 与源码通读；GitHub 动态页无法直取，故以本地 worktree 的同 SHA 对象为准。
> **口径对齐（2026-12-07 审计 §12 / 12-08 设计；见 `agent-cloudagent-capability-split-audit-2026-12-07.md` §12 与 `AGENTS.md` §3）**：本文是 2026-12-07 的历史取证与分析。现行口径：`internal/app` 是迁移债务容器、终态清零（2026-12-11 补记：该目录已在 step 18 删除）；`cmd/server` 是唯一组合根、基础能力装配归它；能力/功能独立成包 + 门面消费，业务包直接 import 能力包门面；目录三分（业务域 / 能力域 / `internal/agent`）+ `foundation/protocol`，O3 依赖方向守卫。下文引用的「app 只做组合根」是 12-06 文档原文快照，非现行口径。

## 0. 结论先行

| 问题 | 结论 |
| --- | --- |
| PR #4 的 md 有没有涉及 app 拆除？ | **有，而且是核心文档之一。** `docs/design/app-composition-root-cutover-plan.md`（M）就是 B1–B5 拆空路线图；本次 PR 把它从「规划方案 / 未实施」升级为「执行计划」，并新增「2026-12-06 裁决」节。 |
| "md 更多是拆包抽包，很少涉及 app 拆除"这个印象对吗？ | 数量上拆包/抽包文档压倒性多（约 20+ 份 `foundational-capability-*`），但性质上 app 拆除已被写死为既定目标，不是待评估方案。二者不是两条独立路线。 |
| app 拆除与抽包/拆包谁前置？ | **不是二选一。** 是三层嵌套：横切共享合同前置先立；抽包与拆 app 在同批内一起完成；守卫（app-shrink 棘轮 + capabilityRules + baseline 只减不增）全程贯穿。 |
| app 拆包应在抽包过程中一起做掉吗？ | **是。** 文档把抽包和拆 app 定义为同一批的同一动作；把它们拆成两个时间阶段反而会制造棘轮冲突（见 §4 实证）。 |

一句话：先把会随包边界扩散的横切不变量收口成窄合同，再按 B1–B5 一批批"门面进生产 → service 改指向 → 守卫冻结 → 窄测"推进，每批同时完成抽包与 app 瘦身，守卫全程锁住 app 只减不增。

## 1. PR #4 中的 app 拆除规划取证

`git diff --name-status 6a19bbe6a..codex/pr3-takeover -- '*.md' '*.mdx'` 实测 32 份 md/mdx 变更，按与 app 拆除的关系分类：

| 类别 | 文档 | 与 app 拆除的关系 |
| --- | --- | --- |
| **app 拆除主文档** | `docs/design/app-composition-root-cutover-plan.md`（M） | B1–B5 拆空路线图；本次把标题改为「app 拆空规划方案」、状态改为「执行计划」，新增「2026-12-06 裁决」节 |
| 基础能力前置 | `foundational-capability-prerequisites.md`（A）+ recon 7 份 + construction 11 份 + `BREAKPOINT-2026-12-06.md` | §2.1「包落点硬规则：app 只做组合根」（12-06 原文快照，非现行口径；现行：app 是迁移债务容器、终态清零，唯一组合根在 `cmd/server`），新能力禁落 `internal/app/...`；§8 Phase 2 才允许"拆包/拆 app"开始 |
| 配套轨道 | `task-control-plane-construction.md`、`task-control-plane-handoff-2026-12-06.md`、`canvas-command-events-public-read.md`、`architecture-overview-facade-narrow-testing-roadmap.md`、`backend/internal/architecture/README.md` | task 控制面是并行前置轨；守卫口径同步 |

主文档「2026-12-06 裁决」的关键原文：

- 拆空 `backend/internal/app` 是既定目标，不再是待评估方案；`cmd/server` 是唯一组合根。
- 新增 app-shrink 守卫（`internal/architecture/app_shrink.go` + `app_shrink_baseline.json`）：唯一硬规则是 `internal/app` 不得新增生产 `.go` 文件。守卫是文件清单门禁，不统计行数、导出声明或测试文件。
- 迁移期 `service` 保持 handler 稳定导入面，但别名最终直接指向域包；`app` 只保留未迁移实现，新增接线一律写在 `cmd/server` 与对应域包。

对照 diff 证据：标题由「app 组合根拆空规划方案」→「app 拆空规划方案」；状态由「规划方案，未实施」→「执行计划」；B2 细则新增"先落 app-shrink 守卫，冻结当前 `app` 的生产文件清单，再迁 task"。

## 2. 三者关系：前置 / 施工 / 守卫

```
[前置] P0 横切合同（先立，不要求全量消费者迁完）
   错误/重试 · 关联/审计/脱敏 · durablejob · 配置/策略 · 资源生命周期 · Agent runtime
        │  门槛：门面进生产 + 1 个真实消费者过负例门禁
        ▼
[施工] 每批同一动作：抽包与拆 app 同批完成
   门面进生产 → service 别名改指向 → capabilityRules 冻结 → 窄测 + baseline 下调
   B1 generation+ark → B2 task → B3 canvas → B4 billing/media/drama/ecommerce → B5 cloud_agent
        │
        ▼
[守卫] 全程贯穿（不只施工期）
   app 只减不增 · 新能力禁落 internal/app/... · 新包登记 package_roles · baseline 只降不升
        │
        ▼
[终态] app 清零 · cmd/server 唯一组合根 · service 别名直指域包
```

### 2.1 前置：哪些必须先立，立到什么程度

`foundational-capability-prerequisites.md` §0/§1.2/§8 给出的口径：

| 要点 | 内容 |
| --- | --- |
| 为什么前置 | 拆包会把"同一文件里的重复"升级为"多个包之间的协议分叉"；先拆包再补合同会让每个新包复制一套 reason、claim、resource ref、config、tool metadata。 |
| 前置到什么程度 | 不要求所有消费者迁完，也不要求第一版完美。每个能力达到 6 条即可进入拆包：唯一 owner、类型化公共契约 + 错误/降级语义、至少一个真实生产消费者接入、硬门禁负例可运行、架构守卫阻止新绕过、其余消费者有迁移清单和删除条件。 |
| P0 必须成立的能力（F1–F6） | API 错误/reason/重试；关联/审计/脱敏；durable job 原语；资源引用/生命周期；配置/策略/feature 快照；Agent 运行时能力。 |
| 并行前置轨 | task 控制面（task 身份、状态机、ExecutionLease、结果路由）与 identity/authz，由并发会话负责，本文不重复施工。 |
| 前置的完成态 | 首批 S1/S5/S3/S2 四面已落地（8 新包 / 43 文件 / 2983 行生产 + 1446 行测试，窄检查全绿），其余面仍为规划。 |

### 2.2 施工：抽包与拆 app 是同一批的同一动作

`app-composition-root-cutover-plan.md` §3.1–§3.3 的分批路线，每批都按"门面进生产 → service 改指向 → capabilityRules 冻结 → 登记 mapping → 窄测"收口：

| 批 | 迁出对象 | 前置门面 | 验收标准 |
| --- | --- | --- | --- |
| B1 | generation 能力规则（双真相合并）+ ark 整簇 | `generation-capability-consolidation-analysis.md` | 生产零 `ModelCapabilityConfig` 副本；`NewEngine` 已接线；前端 canvas 组件 capability 字段 round-trip 同步 |
| B2 | task 业务编排 + `canvas/tasks` 整包归位 | `task-module-independence-assessment.md` + 施工文档 §3/§4 | `TaskForUser` 51/31 冻结后下降；先落 app-shrink 棘轮再迁 task |
| B3 | canvas 读/写业务、三面 adapter | `canvas-unified-crud-facade-plan.md` 等 | `CanvasProjectForUser` 30/22 下降；画布写出口零容忍 |
| B4 | billing / media / drama / ecommerce / workflow | 各域包门面分析 | 各域包可独立窄跑；计费 fail-closed / 脱敏测试全绿 |
| B5 | cloud_agent orchestration（2,834 符号 / 220 测试文件，最大头） | 前述门面全部进生产 | app 生产实现清零；`app/service.go` 从 `backendShared` 移除 |

**关键结论**：抽包在文档里从来不是"先建一个包、以后再让 app 迁进去"的独立阶段。每个批次的产物就是"新域包 + app 对应实现消失 + service 别名改指"，三者在同一提交里完成。

### 2.3 守卫：全程贯穿，不是施工期附属

- **app-shrink 守卫**：从 git HEAD 归档扫描 `internal/app`，按 `app_shrink_baseline.json` 冻结生产文件清单；新增文件失败，删掉文件后清单收紧。B2 明确要求它"先于第一批迁移"落地。
- **capabilityRules 冻结**：新门面进生产组合根后才开对应规则；规则含 `Owner / FacadeSymbols / Forbidden / Receivers / BaselineID`。
- **baseline 只减不增**：迁移与旧条目删除/下调在同一提交；"改善后回涨"视为回归。
- **落点硬规则**：新基础能力放 `backend/internal/<capability>`，已有域包扩展放该域包子面；禁止在 `internal/app` 下建同名目录或新增子目录；新包必须登记 `architecture/package_roles.go`。

## 3. 为什么"先抽包后拆 app"是错的

不是风格偏好，而是文档明确判定的反模式：

| 反模式 | 后果（文档原文口径） |
| --- | --- |
| 先拆包，后补共享合同 | 每个新包复制一套 reason、claim、resource ref、config、tool metadata；后续回收成本成倍增加。 |
| 把接线塞回 app 过渡 | 撞 app-shrink 棘轮，硬门禁失败，且 app 变成永久桥接层。 |
| 把新包放进 `internal/app/...` | 违反 §2.1 落点硬规则；app 无法清零。 |

因此把"app 拆除"和"抽包/拆包"拆成两个时间先后阶段，恰好踩中前两条反模式。

## 4. 实证：一次正面撞击（BREAKPOINT §4）

`BREAKPOINT-2026-12-06.md` §4 记录了基础能力线的真实阻塞：

- 该线在 `internal/app` 有 30 个文件被修改，其中 **24 个净增长、合计 +485 行**（按 HEAD 归档口径，含测试文件）。
- 典型超限：`provider_task_recovery_test.go` 292 > 137（+155）、`provider_task_recovery.go` 500 > 442（+58）、`admin_channels.go` 376 > 322（+54）。
- 按面归属：S2 有 22 个 app 文件增长合计 +470 行，S1 有 2 个合计 +15 行；即使只提交 S1，仍会触发 2 个 app 文件行数超限。
- `TestAppShrinkBaselineMatchesHEAD` 变红，登记为债务 `CAPABILITY-APP-SHRINK-01`，归属"基础能力线 S2 与 app 拆空轨道共同所有"。
- 文档给出的正确处理：把 correlation/audit/redact 接线从 app 迁到 `cmd/server` 或对应域包，app 只保留转发；禁止通过放宽基线、删除断言、把新文件登记进 `app_shrink_baseline.json` 来"修绿"。

这件事的结论正是：**抽包时"接线先塞回 app 过渡"这条路被守卫堵死了**。抽包与拆 app 必须绑在一起推进，否则返工。

## 5. 落地建议

1. **不要单独起"先抽包"阶段**。直接按 B1–B5 走，每批把门面、service 改指向、守卫登记、窄测一起提交。
2. **前置只做 6 类横切合同**（F1–F6），完成线定为"1 个真实消费者过负例门禁"，不等全量迁移。剩余 P1/P2 面按施工编排串行推进。
3. **棘轮必须先于第一批迁移落地**（B2 前置条件），否则迁移期接线会把 app 撑大，最后返工。
4. **新包一律落 `backend/internal/<capability>` 或既有域包子包**，绝不落 `internal/app/...`；新顶层包先登记 `package_roles.go`。
5. **观察进度看硬指标**：`TaskForUser` 51/31、`CanvasProjectForUser` 30/22 单调下降；`generation.NewEngine` 生产接线非 0；`app/service.go` 最终从 `backendShared` 移除。

## 6. 证据索引

| 材料 | 位置 / 取证方式 |
| --- | --- |
| PR #4 md 清单 | `git diff --name-status 6a19bbe6a..codex/pr3-takeover -- '*.md' '*.mdx'`，32 份 |
| app 拆除裁决原文 | PR #4 head `docs/design/app-composition-root-cutover-plan.md` §「2026-12-06 裁决」 |
| 前置/后置判定 | `foundational-capability-prerequisites.md` §0、§1.2、§2.1、§8 |
| 分批路线与每批动作 | `app-composition-root-cutover-plan.md` §3.1–§3.3 |
| 棘轮冲突实证 | `BREAKPOINT-2026-12-06.md` §4、§9.4 债务 `CAPABILITY-APP-SHRINK-01` |
| 本地 worktree | `F:/Trae projects/open-ai-canvas-pr3`（`codex/pr3-takeover` / `828e8fd42`） |

## 7. 边界声明

- 本文是分析与建议，未改生产代码、配置或测试；未在主工作区 add/commit/push。
- 所有数字与原文均来自上述 PR #4 head 文档；实际落地按当时分支重新取证，遵守默认不 push 纪律。
- 与 PR #4 现有文档冲突时，以 PR #4 一手文档为准；本文只做关系澄清与顺序裁决建议。
