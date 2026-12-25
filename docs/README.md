# docs

本目录只放**设计定稿与施工单**，不放代码级实现说明。

## 入口

| 文档 | 内容 |
| --- | --- |
| 根 `AGENTS.md` | 稳定判据摘要 + 指针（10–20KB）：四条硬边界、§2.1 判据总则、R1–R6 / S1–S6 / 三种边、守卫零 baseline 与规则清单派生、验证纪律、文档纪律 |
| `design/gen2/Current.md` | **当前状态热档**：活跃里程碑、在办项、待用户项、状态词口径 |
| `design/gen2/Archive/` | 历史存档：压缩前 `AGENTS.md` 全文快照、退役平台（creationplatform）两篇；只读参照 |

## design/gen2/ —— 设计定稿组

| 文档 | 内容 |
| --- | --- |
| `domain-package-discipline-2026-12-14.md` | 域包与子包纪律：R1–R6、S1–S6、可执行细则、三种边、扩展点、退化检测、判定手册 |
| `subpackage-discipline-tightening-2026-12-22.md` | 子包纪律收紧：判据总则（禁/许的判据）、「单文件尽量小」的可判定翻译、前后端规则清单（硬判 / observe）、零 baseline 原则、迁移批次与前置裁决、改判台账 |
| `declaration-ledger.md` | 跨端清单台账：三件套准入、每条清单的真源 / 生成物 / 陈旧检查 / 欠账、域内自有枚举表 vs 跨端声明镜像的区分口径 |
| `frontend-greenfield-construction-standard-2026-12-14.md` | 前端施工单：技术栈裁决、资源与加载时序、i18n、严格架构与守卫、13 域切分、P0–P5 |
| `canvas2/` | 画布模块设计定稿（README + 01–09）：模块图、节点模型、槽位、投影边、门面、切换、refs、设定字段、前端本地施工 |
| `agent-sdk-v2.md` / `agent-sdk-v2-interfaces.md` | Agent SDK 2.0：门面边界、工具与上下文合同、面板管理 API、生产桥、守卫 |
| `2026-12-14-agent-session-management.md` | 面板协议冻结、会话持久化、M0–M6 施工排程 |
| `admin-rulings-2026-12-24.md` / `admin-handoff-2026-12-24.md` | 管理员面阶段一总裁定表（含 `DEBT-ADMIN-*`）/ 移交专项唯一清单 |
| `open-decisions-2026-12-23.md` | 跨域未决项唯一清单载体 |
| `technical-debt-ledger.md` | canvas 域内技术债务台账 |
| `opt-ledger-2026-12-25/` | 优化粗台账 + 分诊结论 |
| `Archive/creationplatform-decommission-decision-2026-12-12.md` | 【已归档】creationplatform 拆除裁决、消费方清单、能力包补口、不投入清单（历史） |
| `Archive/creationplatform-external-facade-decision-2026-12-12.md` | 【已归档】外部门面薄层边界、迁移顺序、防回涨守卫（历史） |

## build/ —— 施工文档

| 文档 | 内容 |
| --- | --- |
| `canvas-construction-plan-2026-12-14.md` | canvas 前后端模块划分：包清单与 DAG、端口、表、HTTP 端点、前端六层与组件子树、跨端合同 v1、S0–S6 批次与写集、并行分工、待裁定项 |
| `2026-12-24-admin-remaining-todo.md` | 管理员面剩余待办 / 裁定项 / 排除面 |

## product/ —— 产品业务手册

| 文档 | 内容 |
| --- | --- |
| `agent-product-business-prd-manual.md` | 基于 `legacy/main` 侦察的 Agent 产品业务 PRD 手册：面板、会话、队列、工具、审批、生成、Skill/记忆、画布/短剧/平台/电商与验收口径 |

## 使用方式

- 施工前先读根 `AGENTS.md`（稳定判据摘要）与 `design/gen2/Current.md`（当前状态），再按上表查原文章节。
- 时态标记（【旧·病灶】/【新·目标】/【已裁决】/【待裁定】）只存在于台账与 `Archive/`：旧证据只读，目标才是要施工的形态，倾向意见不得当裁决引用；已落地 / 已结项 / 口径出入等历史记录统一进 `design/gen2/Archive/` 或既有台账，不写进 `AGENTS.md`。
- 本目录是目标态，不是现状描述；现状以代码与守卫输出为准。
- 规则 id 清单不在文档里维护：唯一真源是 `backend/scripts/arch/rule.go` 的 `rules()` 与 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`。