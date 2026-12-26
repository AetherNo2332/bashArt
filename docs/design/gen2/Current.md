# Current.md · 当前状态热档（2026-12-25）

> **性质**：本文件是仓库「现在在哪、下一步做什么」的唯一热档（<10KB）。稳定判据在根 `AGENTS.md`；历史 / 已落地 / 口径出入 / 提交哈希在 `docs/design/gen2/Archive/` 与既有台账。**更新纪律**：每次收口由账本 owner 更新本文件一次（不写进 AGENTS.md）；只写活跃里程碑与在办项，完成的里程碑压成一行并指向台账。
> **读取基线**：2026-12-25 14:31，HEAD `b7c5ff5bf`。行号与提交以实读为准；提交哈希只作证据指针。
> **状态词**（沿用 `admin-rulings-2026-12-24.md` 词表）：`已裁定` / `已落盘·已提交` / `施工中（面控）` / `移交 channel 专项` / `待用户` / `待裁定` / `排除不碰`。

---

## 里程碑 1（活跃）· 管理员面 · 阶段一 波次 2 收口

**目标**：管理员面后端波次 1 已落盘，前端波次 2（七面控）与 account 面收口，channel 侧移交项由 channel 专项并行落地；总体裁定与移交明细见两张账本，本文件不复制表格。

| 项 | 状态 | 证据 / 指针 |
| --- | --- | --- |
| 后端波次 1（13 包 + 迁移 `00082`–`00088` + assembly 接线 + `G5-AUDIT-VOCAB`） | 已落盘·已提交 | `admin-handoff-2026-12-24.md` H-INTEG-01/04/05/06；提交 `5f8a87513`、`04b9fd019`、`e5b435e7b` |
| 前端波次 2（七面控：框架 / 用户与分组 / 交易 / 营销 / 日志与反馈 / 站点设置 / 公告与资源） | 施工中（面控）→ 首批与主体已提交 | 首批 `10f404738`；主体 `00c4c8132`（12-24 23:25，`feat(admin): wave2 frontend`） |
| account 面（H-ACCOUNT-01 前端入口 / 02 `feedbacks-pane` 清理 / 03 营销用户侧入口） | 施工中（account 面控） | handoff §H-ACCOUNT |
| 守卫与声明面（H-INTEG-02：`G5-PS-WIRED-PORT` / `G5-PROJECTION-WIRE`(advisory) / 前端 G45 / G46 / G26b；`G5-PS-KEY-SOURCE` 已扩至 `cmd/**` 与 policysettings 自身） | 进行中（专项集成 agent） | 提交 `2c088cce4`、`10f404738`；handoff H-INTEG-02 |
| 声明三件套 `DEBT-ADMIN-DECL-01`（五组：audit 词表 / 公告枚举长度 / 存储驱动枚举 / 策略三段 / 营销策略键） | 挂中期债（前端消费方落地后统一补生成链） | handoff H-INTEG-03、H-EXCL-07；`declaration-ledger.md` §2 |
| channel 专项（H-CHANNEL-01..19：api-logs 恢复 / 读投影 / 概览 O1–O9 / 三件套常量 / 迁移 `00086`） | 已部分落地（按提交）：logicalmodel U9–U13、P8、A7 与 `00086` 已提交；其余仍归 channel 专项 | 提交 `6ceec1961`、`8d77ec66f`、`5f803733c`、`cf01f8218`、`d2f1439f7`、`63efe5032`；**handoff 对应状态行待账本 owner 销项回填**（状态漂移，以提交与代码为准） |
| gateway / feedback 收口（`DEBT-ADMIN-REQID-01` 已销；用户轴挂 `/feedback`；pg_live 断言更新） | 已关闭 | 提交 `8cf09baa3`、`2c5a8e00c`、`d2b23bac4`、`61809cc90`；handoff H-GATEWAY-01、H-ACCOUNT-01 路由家族 |

**下一步触发点**：account 面控与守卫声明面收口 → 账本 owner 一次回填 `admin-handoff-2026-12-24.md` / `docs/build/2026-12-24-admin-remaining-todo.md`；`H-INTEG-03` 等前端消费方齐备后再排生成链。

---

## 里程碑 2（活跃）· 守卫与质量观察（2026-12-25 优化台账 + 文档/测试纪律）

**目标**：把 12-25 优化粗台账的分诊结论落成可执行项，并给「大文件 / 文档体积 / 历史标记」加只报不拦的观察线；修正最脆弱的结构型断言。

| 项 | 状态 | 证据 / 指针 |
| --- | --- | --- |
| 优化粗台账分诊（20 条：真问题 0 / 部分成立 14 / 不成立 5 / 需裁定 1） | 已完成分诊，按 P1–P2 排期 | `opt-ledger-2026-12-25/README.md` 与四份 `triage-*.md` |
| OPT-I-04 路由授权（`G5-OBS-ROUTE-AUTH` 候选 → 硬判 `G5-ROUTE-AUTH` + 公共路由白名单） | 已落地 | 提交 `b7c5ff5bf`；`backend/scripts/arch/route-auth-public.txt`；`route-auth-triage-2026-12-25.md` |
| OPT-I-06 声明式路由表 + assembly 薄包装 | 需裁定（记账、未排施工） | `opt-ledger-2026-12-25/02-implicit-invariants-structural.md` |
| 文档体积 / 历史标记观察（AGENTS.md >20KB，或出现 40 位提交哈希 /「旧·病灶」→ observe） | 本轮落地（只报不拦，不改退出码；提交 `37223441c`） | 规则 id 见 `web/scripts/guard.mjs` 的 `ADVISORY_RULES` 与 arch 侧 `bigfile_advisory.go`（不在此抄清单） |
| 生产文件行数观察线（手写生产文件 >800 行 → observe，含路径与行数；生成物排除：`web/src/i18n/generated/**`、`*_gen.go`、`zz_generated*`、`generated/**`） | 本轮落地（只报不拦；提交 `37223441c`） | 已知超线对照：`web/src/app/adapters/admin-capability-ports.ts`(3568)、`backend/capability/assets/store/store.go`(2562)、`web/scripts/guard.mjs`(2543)、`assets/surface/http/handler.go`(1605)、`identity/module.go`(1589)、`drama/module.go`(1488)；生成物 `web/src/i18n/generated/registry.ts`(4548) 必须被排除 |
| AGENTS.md 压缩（133KB → 10–15KB）+ 历史迁 Archive + 新增本热档 + 验证纪律（外部 `_test` 包 / 私有状态注不变量 / 结构计数断言注「锁数据事实而非行为」） | 本轮落地（提交 `75cf6ad0e`） | `AGENTS.md` §10；`Archive/AGENTS-full-snapshot-2026-12-25.md`；`Archive/README.md` |
| `TestMaintenance_JobTableIsTheTwelveScheduledSweeps` 去数量化（按 job 名称集合与调度/幂等不变量）+ 漂移注释修正 + 同类结构断言清单 | 本轮落地（提交 `1f612078f`；清单见回报） | `backend/assembly/maintenance_jobs_test.go`、`maintenance_test.go`、`cmd/server/maintenance_wiring_test.go`、`billing/wallet/internal/logic_test.go` |
| 大文件问题定性 | 结论：大文件**本身不违规**（行数不是结构判据，只 observe）；判违规看是否一文件多轴 / 多职能（§2.1 / §7.10）。上述超线文件多属承担集成 / 声明 / 注册表职能，按「承担几条不变量、为什么不拆」在评审解释 | `AGENTS.md` §2.1、§7.10 |

---

## 在办 / 阻塞 / 待用户（跨里程碑）

| 编号 | 事项 | 归属 / 状态 | 指针 |
| --- | --- | --- | --- |
| H-USER-01 | PostgreSQL live 验证（feedback / 迁移 `00080`/`00081`/`00083`；`BASHART_TEST_PG_DSN` 未设置） | 待用户提供 DSN | handoff §H-USER；remaining-todo T2 |
| H-USER-02 | push 远端 + GitHub Actions `guards.yml` 首跑（`arch --decl` 取 node / bun） | 待用户执行或授权 | handoff §H-USER；remaining-todo T3 |
| OP-ADAPTER-01 | 适配器减薄 / 契约对齐批次（7.1–7.6 全 A + §8 预留判别完成；`resources.provider/bucket/public_url` 三列按建议延后冻结不删；§9 声明三件套七项已拍板（2026-12-25 用户确认，§9.10）；§10 延后项已转 handoff：H-CHANNEL-20~23 / H-EXCL-09 / H-ACCOUNT-04 / H-INTEG-07；已切换生成物链三包：audit（`902fc7716`/`c0ccad4a1`）、feedback（`13f4d45bf`/`e17445238`；查询投影收口 `aa5462189`）、mail（`d24dbb39e`/`902961113`；`sendTest` DTO 进真源 `868697b06`），口径巡检与文档校正已提交（`8ebb6d6e8`/`3f97160a5`）；本轮落盘待提交：① G `backend/scripts/tsdeclgen` 能力补齐（`tsdeclgen.go` + 新 `tsdeclgen_test.go` 16 窄例：匿名嵌入按 Go JSON 提升展平 + 带 tag 嵌套 + 同深度歧义 fail-closed；命名基础类型 string/bool/数值映射；surface 引用 api 接口时跟随方法签名类型作根——observability handler 无需改；audit/feedback/mail 生成物逐字节未变）；② O observability 纵向切片（B1：`observability/api/declgen_test.go` 新 + `web/src/capabilities/observability/generated/contracts.ts` 7 接口，`Snapshot` 展平含 `collected_at/process/build/status: string/database/redis`、`last_gc_at?: string`、`subsystems?: string[]`，`declaration_stale.go` +1 条 `TestObservabilityContractsArtifactCurrent`，contract.go 与 handler 零改动；B2：`observability/contracts.ts` 改 `*Wire` 转发 + DTO 派生自生成物，`PerformanceSnapshotDTO` 保留 `status` 窄联合 `ObservabilityStatusDTO`，adapter/ports/index/test 零改动）；验收：`go test ./scripts/tsdeclgen/...`、`go test ./capability/observability/...`、四包 api 陈旧比对、`bun test --isolate src/capabilities/observability`、`bun run typecheck`、`node scripts/guard.mjs`、`go run ./scripts/arch --quiet` 全绿；下一步按既有裁定推进（announcements 按 §7.1/§9.10 #1/#5 直接补 Query/Input tag 与 mark-read/banners 包装 DTO；billing/payment/affiliate 按 §7.2 A 统一 `int64` microcredits 纵向切片、billing 外域改动提交后再派；storagequota 候补；identity/assets/task 暂缓；channeladmin/logicalmodel/providercatalog 归 channel 专项）） | 施工中（Step 2 逐包切换：前三包已切换、第四包 observability 落盘待提交；下一批待派） | `adapter-contract-alignment-2026-12-25.md` §7–§10（§9.10 已拍板 / §9.1/§9.6/§9.8/§9.9 进度注）；`declaration-ledger.md` DEBT-DECL-HTTP-01；`admin-handoff-2026-12-24.md` |
| 工作区 | 存在外域在途未提交改动（`billing`、`channeladmin`、`providercatalog`、`task` 等，属其他在办施工面） | 无关任务**不得**提交 / 回退 / checkout 这些文件；提交只按显式路径带自己写域 | `git status --short` |

> **OP-ADAPTER-01 2026-12-26 状态刷新**：H-CHANNEL-20/21/22 已落地并提交（`ab848e55c` logicalmodel + `00092`、`963063b41` channeladmin、`3453fc265` providercatalog、`e154d5554` 前端契约、`d3b32ad89` assembly、`aec1a4ae4` web-admin）；契约声明试点现有状态：audit/feedback/mail 已切换生成物链（feedback 查询投影 `aa5462189`、mail `sendTest` `868697b06`），observability 仍待派、未开工。本轮实测验收：`bun run typecheck` 0 错、`bun run i18n:check` 通过、`go run ./scripts/arch --quiet` 0 findings。交接台账与 rulings 已回填 H20–22 已落地状态。

**排除面（不碰）**：`agent` / `skills` 族（外部协作者）；`workbench` / `drama` / `ecommerce`（暂缓，待产品形态重设计）；`ark-private-assets`（单独立项）；六个不迁项（plugins / pose-library / prompt-templates / system-update / LibTV / inspirations）；`model` / `logicalmodel` / `channel` / `provider-catalog` / `model-defaults` 整块（channel 专项，除已移交我方前端切片）。见 `admin-rulings-2026-12-24.md` §0 / §3、`admin-handoff-2026-12-24.md` §H-EXCL。

---

## 账本与热档指针（状态只在单一总账更新）

| 载体 | 管什么 |
| --- | --- |
| `AGENTS.md` | 稳定判据摘要 + 指针（10–20KB，不写现状、不写规则 id 清单） |
| `docs/design/gen2/Current.md`（本文件） | 当前活跃里程碑、在办项、待用户项 |
| `docs/design/gen2/Archive/` | 历史存档（压缩前 AGENTS.md 全文、退役平台两篇）；只读参照 |
| `docs/design/gen2/admin-rulings-2026-12-24.md` | 管理员面阶段一总裁定表 + `DEBT-ADMIN-*` 债务表（§7） |
| `docs/design/gen2/admin-handoff-2026-12-24.md` | 管理员面移交专项唯一清单（H-CHANNEL / H-ACCOUNT / H-GATEWAY / H-USER / H-EXCL / H-INTEG） |
| `docs/build/2026-12-24-admin-remaining-todo.md` | 管理员面剩余待办 / 裁定项 / 排除面 |
| `docs/design/gen2/open-decisions-2026-12-23.md` | 跨域未决项唯一清单 |
| `docs/design/gen2/technical-debt-ledger.md` / `declaration-ledger.md` | canvas 域内债务 / 跨端清单三件套台账 |
| `docs/design/gen2/opt-ledger-2026-12-25/README.md` | 优化粗台账与分诊结论 |