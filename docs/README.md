# bashArt 重写文档总索引（Docs Hub）

> **核心重写总则（最高指导原则）**：**复用旧代码已验证的业务逻辑与边界精度，重写实现逻辑、模块骨架与多实例并发承载。**  
> 本仓采用 **Route A 绿地重写**。`docs/design/gen2/` 否决并重写的对象是旧仓的**目录结构、`Host` 依赖袋、`*repository.Repository` 跨域穿透与单机内存态**，而不是丢弃原有业务规则；所有核心域行为与边界条件均从只读旧仓（`D:/DevProjects/pr10-agent-sdk-v2`）静态蒸馏后沉淀于 [docs/distilled/](distilled/README.md)。当历史原稿与最新执行裁决出现局部差异时，**一律以 `docs/greenfield/` 的锁定裁决与下表对齐口径为准**。

---

## 一、绿地施工执行基准（`docs/greenfield/` · 最高优先级）

| 文档 | 适用范围 | 核心内容 |
| --- | --- | --- |
| [00-overall-construction-map.md](greenfield/00-overall-construction-map.md) | 全局总图 | 已锁定的全部业务/架构裁决、五层骨架与域内平铺规范、Slice 1–5 施工路线图、并行协作与验收门禁。 |
| [05-gen2-impact-and-legacy-distillation.md](greenfield/05-gen2-impact-and-legacy-distillation.md) | 方法论 & Gen2 影响总评 | 阐明“复用旧业务、重写新实现”口径、Gen2（含 `docs/design/build/`）对 Slice 1–5 的实际影响、五维蒸馏三分类法及 Slice 1 实装核对账本。 |
| [01-slice-day0-and-w1a-spec.md](greenfield/01-slice-day0-and-w1a-spec.md) | Slice 1（已封板） | Day 0 骨架、`scripts/arch/` `G1–G7` 零豁免守卫、`foundation/*`、W1-A 五核心能力包与 `00001..00005` 迁移。 |
| [04-slice2-w1bc-spec.md](greenfield/04-slice2-w1bc-spec.md) | Slice 2（Batch 2A / 2B） | `channeladmin`、`logicalmodel`、`protocol`、`provider`、`generation`、`task`、`taskadapters`、`modules/workbench` 与 W1 端到端闭环。 |
| [02-slice4-agent-sdk-v2-alignment.md](greenfield/02-slice4-agent-sdk-v2-alignment.md) | Slice 4 设计对齐 | `foundation/toolapi`、`capability/agent`、`capability/agentcontext`、`modules/critique` 与 TS Pi Worker 合同对齐。 |
| [03-slice4-boundary-decisions.md](greenfield/03-slice4-boundary-decisions.md) | Slice 4 边界补充 | 统一面板管理 API、混合式 `AgentContext` Provider 与 `critique` 报告指纹归属裁定。 |
| [backend/ARCHITECTURE.md](../backend/ARCHITECTURE.md) | 后端工程守卫契约 | 已实装 `G1–G7` 守卫细则、驱动/迁移约定与一键验收命令。 |

---

## 二、Gen2 设计定稿归档（`docs/design/gen2/` · 来自远端 PR11 / PR12）

| 专题 | 归档文件 | 说明 |
| --- | --- | --- |
| **后端两级纪律与边界台账** | [domain-package-discipline-2026-12-14.md](design/gen2/domain-package-discipline-2026-12-14.md) | R1–R6、S1–S6、§4A 12 项细则、§6.4 工具三平面、§7.1 门面边/端口边分流守卫、门面准入三选一判据、`canvascommand` 最新定性。 |
| **前端绿地施工标准** | [frontend-greenfield-construction-standard-2026-12-14.md](design/gen2/frontend-greenfield-construction-standard-2026-12-14.md) | 技术栈单一化（Radix + shadcn 通吃含后台）、i18n 无 reload 原地重渲染、前端 `features/` 与门面/端口守卫、分批施工 P0–P5。 |
| **Canvas 2.0 设计九篇** | [canvas2/README.md](design/gen2/canvas2/README.md) · [01](design/gen2/canvas2/01-module-map.md) · [02](design/gen2/canvas2/02-node-model.md) · [03](design/gen2/canvas2/03-asset-bindings.md) · [04](design/gen2/canvas2/04-connection-projection.md) · [05](design/gen2/canvas2/05-facades-and-consumers.md) · [06](design/gen2/canvas2/06-cutover.md) · [07](design/gen2/canvas2/07-reference-resolution.md) · [08](design/gen2/canvas2/08-settings-fields-and-defaults.md) · [09](design/gen2/canvas2/09-frontend-local-development.md) | 节点与结构字段统一声明、三面同级 `op`、字段级 LWW + 结构/引用 CAS、编辑层与任务快照分离、纯投影连线、切模型保留/回退及前端本地开发规范。 |
| **Node 数据模型前序裁决** | [canvas-node-data-model-2026-12-12.md](design/canvas-node-data-model-2026-12-12.md) | Canvas 2.0 四域分层与扁平暴露面出处。 |
| **`creationplatform` 拆除定稿** | [creationplatform-decommission-decision-2026-12-12.md](design/gen2/creationplatform-decommission-decision-2026-12-12.md) | 全量消费盘点、`TSK-01..05`、`GEN-01..03`、不投入收敛清单；[外部门面方案](design/gen2/creationplatform-external-facade-decision-2026-12-12.md) 已标记 `SUPERSEDED` 仅供追溯。 |
| **Agent SDK 2.0** | [agent-sdk-v2.md](design/gen2/agent-sdk-v2.md) · [agent-sdk-v2-interfaces.md](design/gen2/agent-sdk-v2-interfaces.md) · [2026-12-14-agent-session-management.md](design/gen2/2026-12-14-agent-session-management.md) | 会话管理、Go/TS 工具接入协议、首发事务与 M0–M6 计划原稿。 |

---

## 二之补充、旧仓业务逻辑蒸馏台账（`docs/distilled/` · ✅沿用 / ❓待确认 / 🛠️改判）

| 分册 | 对应业务支柱 | 核心内容 |
| --- | --- | --- |
| [distilled/README.md](distilled/README.md) | 总索引与全域裁决速查 | 退役域边界、已主动改判规则（`15m/40m`、`"income"`、弃 `cloud_agent_holding` 等）速查。 |
| [01-identity-billing-assets.md](distilled/01-identity-billing-assets.md) | 身份、计费、支付、资产存储 | 密码 `72B`/PKCE/Grant、`big.Int`/Seedance 公式/`yingce.payment/v1`、7d 宽限/先物理再 DB/`moov` 与多实例替换。 |
| [02-task-generation-models.md](distilled/02-task-generation-models.md) | 任务、生成与模型渠道 | `SubmitForPrincipal` 授权前置、并发租约围栏、`RouteAttempt`、`generation` 轮询与终态退款矩阵、SSRF 防护。 |
| [03-canvas-project-timeline.md](distilled/03-canvas-project-timeline.md) | 画布、项目、时间线与姿势库 | 节点验证与公开分享脱敏边界、项目在途保护、`timeline`/`poselibrary` 阈值及 Canvas 2.0 覆盖对照。 |
| [04-drama-workbench-ark-retired.md](distilled/04-drama-workbench-ark-retired.md) | 剧集、工作台、方舟与退役边界 | `drama` 四并发池/CAS、`workbench` 批次台账、`ark`/`prompts`/`skills`/`inspirations` 与 `ecommerce`/`shortplay`/`creationplatform` 彻底退场。 |
| [05-agent-runtime-panel-worker.md](distilled/05-agent-runtime-panel-worker.md) | Agent 运行时、面板与 Pi Worker | 上下文/压缩预算、`RunGrant`/审批摘要、队列 CAS 与 SSE、M5/M6 7 处断裂及弃 `cloud_agent_holding` 方案。 |

---

## 三、Gen2 原稿与本新仓已锁定裁决的对照修正表（必读）

> `docs/design/gen2/` 为原仓库 PR11/PR12 同步迁入的设计原稿（保留原作者语义），以下条目在本绿地新仓中已由用户进一步拍板收口，开发时**以右列新裁决为准**：

| 议题 | Gen2 原稿中出现过的旧口径 | 本绿地仓最终执行口径（已锁定） |
| --- | --- | --- |
| `ecommerce*` / `shortplay` | `domain-package-discipline` §9.1 及 `frontend-greenfield` §6.8 曾列为覆盖域 | **彻底退役，前后后端均不新建这两域**；`shortplay` 独有「自由画布资产收录」与「角色音色样本」不迁入 `modules/drama`。 |
| `CreationRun` / `/api/creation-runs` | `creationplatform-decommission` §9 在旧仓语境下暂落 `canvas/creationrun` | **新仓不建 `/api/creation-runs` 与 `/platform/v1`**，直接由 **Canvas 2.0 + Agent SDK 2.0 + `modules/critique`** 取代。 |
| Agent 步计费（`cloud_agent_holding`） | 旧仓/部分草稿保留首步占位与 Step 1 置换 | **彻底弃用 `cloud_agent_holding`**；改为**按每步预算直接预留**，使用统一 `task`/`billing` 状态机。 |
| `canvascommand` | 早期草案曾将其视为与 `tools/` 并列的第二条旁路 | 按最新 PR12 §9.4 定性：**`agent` 操作面之上的命令组合层**，`plan`/`execute`/`gate` 运行时归 **`agent` 侧**，canvas 域内仅留声明或空位。 |
| `billing` 口径与 `assets`/多实例 | 旧仓 `15m` vs `40m` 分裂、`"income"` 漏充值/返佣、多处进程内内存态 | `15m` 巡检告警 + `40m` 自动退款门槛；`"income"` 包含 `payment_topup` 与 `referral_commission`；Day 0 起全部落 Redis/DB 多实例无状态。 |
| W1 渠道范围 & `canvas2/08` D1–D3 | `08` 文末与 `canvas-construction-plan` §8.2 #6 列为待裁定/排期 | W1 先落 `logical_model + system_channel`（`/api/ai/custom` 与 `ModelProbe` 延后）；切模型保留/回退进后端写核、能力不可用 `fail-closed`、持久化 `settings.sizeSource`。 |
| `canvas-construction-plan` 本仓对齐 | `github.com/yyvan/bashcanvas-tmp`、`foundation/submission`、`capability/authz` | 本仓 module 为 `bashart/backend`；`Authorizer` 对接 `capability/identity/api.TargetAuthorizer`；`submission` 合同须与 Slice 2 `task`/`generation` 提交快照对齐；采纳其 §3.2 两项守卫复核（`module.go`/`surface/*` 允许引 `facade.go` 与同域 `api/deps`；`store/` 结构匹配不直接 import `api/deps`）。 |

---

## 四、Canvas 施工方案（`docs/design/build/` · 施工口径）

| 文档 | 适用范围 | 核心内容 |
| --- | --- | --- |
| [canvas-construction-plan-2026-12-14.md](design/build/canvas-construction-plan-2026-12-14.md) | canvas 域前后端施工 | 仓库落点、后端包清单与依赖 DAG、端口与表、HTTP 端点、前端六层与组件子树、跨端合同 v1（字段形状只声明一次）、S0–S6 批次与写域、并行写域、派发单（波次/门禁/开工单/侦察索引）、后端外协切分。图示见 [`diagrams/`](design/build/diagrams/)，由 `scripts/diagrams/draw_canvas_arch.py` 生成。 |
