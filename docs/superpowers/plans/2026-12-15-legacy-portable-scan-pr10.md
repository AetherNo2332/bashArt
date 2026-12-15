# 后端可移植包扫描（pr10 三档地图）— S3–S5 + Agent 施工参考存档

> **状态**：2026-12-15 存档。**执行口径 = 裁决 B（仅后端，用户 2026-12-15 拍板）**，见下节「裁决」；原文中「整包搬/套壳」措辞不得扩用到前端行与第三档。
> **扫描对象（基线钉住）**：`D:\DevProjects\pr10-agent-sdk-v2`，分支 `codex/agent-sdk-v2`，HEAD `1b8377ae5`（= `docs/greenfield/00` 锁定的只读参考基线）。**严禁修改该旧仓库。**
> **2026-12-15 复核记录**：三档提到的 43 个目录/文件抽查全部存在（含四大泥球、`bootstrap`、agent 系五包、`web/src/components/agent`、`Dockerfile`、`nginx.conf`、6 个 compose 模板、`.env.example`）；`agent/src` 实测 23 个 `.ts`，与扫描原文一致。
> **定位**：`docs/legacy-s1-2/` 414 文件底账与 `docs/distilled/` 的**补充地图**——本扫描覆盖 **S3–S5 + agent**；S1 五包（audit/policysettings/identity/assets/billing，回补中）与 S2 八域（task/generation/logicalmodel/channeladmin/protocol/provider/workbench/taskadapters，pr10 均存在）以底账、`distilled/02`、`04-slice2-w1bc-spec` 为准。注意执行摘要「pr10 与 legacy-main 不可互证」警告：S2 结论仍锚在底账的旧仓基线上。

---

## 裁决（2026-12-15 用户拍板：口径 B）

**B = 第一档后端包允许文件级字面移植进新仓，再按 Gen2 圣经「套壳改造」。** 执行边界：

1. **适用范围**：仅后端包与部署脚本模板（第一档五表中除前端行外）。
2. **第三档禁止清单不变、不受本裁决影响**：四大泥球（`handler/`、`repository/`、`service/`、`model/`、`database/`、`cmd/server/bootstrap/` Host）、退役域（`ecommerce*`、`shortplay`、`creationplatform`、`platform`）、旧画布 `canvas/`——**严禁搬，不单独审批**。
3. **第二档按扫描描述执行**：纯算法核直接搬入（允许文件级），外层剥 `Host`/`Service` 与 `cloud_agent_holding`，`ApprovalLedger`/`ReceiptJournal` 改落 DB 持久化，修净 M5/M6 七处断裂；`canvascommand` 的 `plan`/`execute`/`gate` 运行时迁归 `agent` 侧（PR12 §9.4 定性），彻底去掉 `Host.CanvasCommands()` 回环；drama/production 搬四并发池与单事务 `CommitJobTask` CAS，剥 `PlatformSubmission`/`CreationPlatform` 与 shortplay 引用，计价改调 `billing.api`；project 只搬 `ProjectRuntime`，不搬 `ProjectLegacy`。
4. **前端行不在 B 内**：`web/src/.../agent/` 统一 Agent 面板执行 **2026-12-14 版《全新项目前端施工单（greenfield）》**（今日已回退恢复；改判存档 `docs/greenfield/04-frontend-port-first-amendment-2026-12-15.md`，标准原文 `.ref-snapshot/pr13-docs/docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md`，远端 `main` 同文）：旧面板代码**只读侦察**，其状态机、消息队列、审批流、SSE 游标与 `createAgentClient` 交互模型作为**功能证据**保留；新实现按 `features/agent/` 分层从零重写，UI 走 Radix + shadcn（去 AntD），预算常量归能力声明/配置。
5. **随附纪律不变**：
   - 每个移植包登记基线（旧路径 + `1b8377ae5`）与台账条目（✅/❓/🛠️，含路径/行号证据）——台账是记账与回溯要求，不再以"全重写"为前提；
   - 移植必须验证：build / typecheck / 关键路径 smoke，未跑不能写"已通过"；
   - 不"大范围顺手重构"；不为移植顺带改 API/后端合同；
   - 移植包内的退役域残留（如 workbench `BusinessRef{Application:"ecommerce"}`、`ecommerceProjectId`、skills/tools 种子、drama 的 shortplay 引用）**同批清零**；
   - 涉及权限、计费、任务状态的新合同以新后端 `api` 为准；移植带来的旧适配层可保留但须标注待收口。
6. 「使用前校准」三条（见下）照常执行。

---

## 原扫描（三档划分，2026-12-15 存档；【裁决B批注】为存档时加注，非原文）

### 一、可以直接整包搬过来按圣经改造（性价比最高）

| 旧仓目录 | 体量 / 特点 | 搬到新仓后的改造动作（按 Gen2 圣经） |
| --- | --- | --- |
| **`agent/`（TS Pi Worker 整目录）** | 23 个 `src/*.ts`（`bridge.ts`、`pi-stream.ts`、`native-compaction.ts`、`native-skills.ts`、`capability-directory.ts`、`interjection.ts`、`worker-runtime.ts`、`resource-budget.ts` 等） | **独立 Node 进程，零 Go `Host` 耦合**，几乎可整包搬过来。只需把入出参校验对齐 `contracts/agentprotocol/`、接通 `engine` 统一执行、修复 SSE 终态与重连即可。 |
| **`backend/internal/eventbus/`** | `contract`/`frame`/`transport`/`bus` 分层本身正确（`domain-package-discipline` §8 已肯定） | 套上能力包外壳（`api/` + `facade.go` + `module.go` + `store/` + `surface/sse/`），清掉假消费者（如 `zip` 借 `Flush()`），即可直接用于 Slice 3。 |
| **`web/src/.../agent/`（统一 Agent 面板逻辑）** | “一套完整 UI + 多适配器”形态已被 Gen2 前端总纲 §2 保留 | 保留状态机、消息队列/审批流/SSE 游标逻辑与 `createAgentClient` 交互模型；按 `features/agent/` 六层改造，UI 替换成 Radix + shadcn（去 AntD）、去硬编码预算常量。【裁决B批注：此行前端**不在 B 内**，按裁决第 4 条只读侦察 + 重写】 |
| **独立小体量辅助域**（Slice 4/5 按“三选一准入”核定后搬） | `timeline/`、`poselibrary/`、`prompts/`、`inspirations/`、`skills/`、`tools/`、`ark/`、`appearance/`、`announcement/`、`hostupdate/`、`emailtpl/`、`sms/`、`emailidentity/`、`buildinfo/`、`observability/` | 它们业务规则集中、无巨型交叉依赖：把 `*repository.Repository` 拆进各自 `store/`，把 `os.Getenv` 迁进 `policysettings`，给 `skills` 同步补上 Redis 分布式锁，再按平铺子包拆一下即可。【批注：`hostupdate` 降为待确认；email 系先对照 Slice 1 实装状态，见「校准」】 |
| **部署与工程脚本模板** | `Dockerfile`、`nginx.conf`、`docker-compose*.yml`、`.env.example` | 直接搬框架再按新仓模块列表删减端口与环境变量。 |

### 二、只搬“核心纯算法/状态机”，外层按圣经重写边界（Slice 4）

- **`backend/internal/agent/` + `agentcontext/` + `agentmemory/` + `agentprofiles/` + `agentreceipt/` + `agentmanagement/`**：
  - **直接搬纯算法核**：`budget/`、`context/pressure.go`、`compaction_plan.go`、`working_history.go`、`sdkapp/approval_ledger.go`（参数规范化哈希）、`sdkapp/executor.go` 等纯逻辑非常扎实；
  - **外层改造**：剥掉 `Host`/`Service` 与 `cloud_agent_holding`，把 `ApprovalLedger` 与 `ReceiptJournal` 改落 DB 持久化，修净 M5/M6 的 7 处断裂。
- **`backend/internal/canvascommand/`**（仅参考形态，**运行时迁归 `agent` 侧**）：
  - `plan`/`execute`/`gate` 的编译与审批门控逻辑很干净，可直接借鉴/搬移到 Slice 4 `agent` 侧做命令组合层，彻底去掉 `Host.CanvasCommands()` 回环。
- **`backend/internal/drama/` + `production/`**：
  - 搬四并发池与单事务 `CommitJobTask` CAS；剥离 `PlatformSubmission`/`CreationPlatform` 与任何 `shortplay` 引用，计价改调 `billing.api`。
- **`backend/internal/project/`**：
  - 只搬 `ProjectRuntime`（在途任务保护、`DeleteProject` 约束），**不搬 `ProjectLegacy`**。

### 三、绝对不能搬（严禁复制）

1. **四大泥球与容器层**：`handler/`、`repository/`、`service/`、`model/`、`database/`、`cmd/server/bootstrap/`（`Host`）。
2. **已彻底退役域**：`ecommerceagent/`、`ecommercecatalog/`、`ecommerceknowledge/`、`ecommerceskills/`、`shortplay/`、`creationplatform/`、`platform/`。
3. **旧画布 `canvas/`（8.7 万行）**：按 `canvas2`（`docs/design/gen2/canvas2/*`）全新绿地实现，仅参考旧仓的数值上下限与公开分享脱敏字段清单。

---

## 使用前校准（2026-12-15 复核）

1. **`emailidentity` / `sms` / `emailtpl`**：`distilled/01` 已把验证码、邮件日志等归 `capability/identity` 自管（Slice 1 已实装）。是否还有剩余面要搬，**先对照 Slice 1 实装状态**，不当开放题重复立项。
2. **`hostupdate`**：`distilled/04` 的 ❓ 未决（绿地生产部署是否仍需宿主机 daemon）。**从「搬」降为「待确认」**，首批不做。
3. **覆盖边界**：本扫描不含 S1 五包与 S2 八域（定位见头部「定位」）。小辅助域「三选一准入」与 00 图 S5 一致；且按 00 图要求，**先核对 `inspirations`/`poselibrary`/`timeline` 数据所有权**再落 `capability` 或并包。

---

## Slice 落位速查（按裁决 B 执行）

| Slice | 本扫描提供的内容 | 硬性规则 |
| --- | --- | --- |
| **S3 画布垂直化** | `eventbus` 能力包套壳；canvas 本体按 `canvas2/*` 绿地 | 旧画布 8.7 万行只读侦察（数值上下限 + 分享脱敏字段清单）；eventbus 假消费者同批清 |
| **S4 Agent SDK 2.0** | `agent/` TS worker 整包移植；agent 系六包纯算法核；`canvascommand` 运行时迁归 agent 侧；drama/production 并发池与 `CommitJobTask` CAS；project 只搬 `ProjectRuntime` | 剥 `Host`/`cloud_agent_holding`；`ApprovalLedger`/`ReceiptJournal` 落 DB；修 M5/M6 七处断裂；TS 侧合同对齐新后端 `foundation/toolapi` 与统一 `engine` |
| **S5 外围模块** | `timeline`/`poselibrary`/`prompts`/`inspirations`/`skills`/`tools`/`ark`/`appearance`/`announcement`（siteops 归组）；`buildinfo`/`observability` 按准入；部署脚本模板 | 三选一准入 + 数据所有权核对；`*repository.Repository` → `store/`；`os.Getenv` → `policysettings`；`skills` 同步补 Redis 分布式锁 |
| **待确认** | `hostupdate`（❓） | 不立项，等部署方案裁决 |

---

## 与既有文档的关系

- `docs/greenfield/00-overall-construction-map.md` — 头部已加注本裁决（2026-12-15 后端可移植包裁决 B）。
- `docs/greenfield/04-frontend-port-first-amendment-2026-12-15.md` — 前端已于今日回退，按 2026-12-14 版严格标准执行；**裁决 B 不改变前端口径**。
- `docs/legacy-s1-2/`、`docs/distilled/` — S1/S2 域底账与五支柱蒸馏；行为结论继续按 ✅/❓/🛠️ 三分类记账，裁决 B 只改变「代码文件能否直接进新仓」，不改变记账与验证纪律。
- 前端标准原文：本地 `.ref-snapshot/pr13-docs/docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md`（远端 `main` 同文）。
