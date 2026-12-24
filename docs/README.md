# docs

本目录只放**设计定稿与施工单**，不放代码级实现说明。

## design/gen2/ —— 设计定稿组

| 文档 | 内容 |
| --- | --- |
| `domain-package-discipline-2026-12-14.md` | 域包与子包纪律：R1–R6、S1–S6、§4A 可执行细则、三种边、扩展点、退化检测、判定手册 |
| `subpackage-discipline-tightening-2026-12-22.md` | 子包纪律收紧：判据总则（禁/许的判据）、「单文件尽量小」的可判定翻译、前后端规则清单（硬判 / observe）、零 baseline 原则、迁移批次与前置裁决、改判台账 |
| `declaration-ledger.md` | 跨端清单台账：三件套准入、每条清单的真源 / 生成物 / 陈旧检查 / 欠账、域内自有枚举表 vs 跨端声明镜像的区分口径 |
| `frontend-greenfield-construction-standard-2026-12-14.md` | 前端施工单：技术栈裁决、资源与加载时序、i18n、严格架构与守卫、13 域切分、P0–P5 |
| `canvas2/` | 画布模块设计定稿（README + 01–09）：模块图、节点模型、槽位、投影边、门面、切换、refs、设定字段、前端本地施工 |
| `agent-sdk-v2.md` / `agent-sdk-v2-interfaces.md` | Agent SDK 2.0：门面边界、工具与上下文合同、面板管理 API、生产桥、守卫 |
| `2026-12-14-agent-session-management.md` | 面板协议冻结、会话持久化、M0–M6 施工排程 |
| `creationplatform-decommission-decision-2026-12-12.md` | creationplatform 拆除裁决、消费方清单、能力包补口、不投入清单 |
| `creationplatform-external-facade-decision-2026-12-12.md` | 外部门面薄层边界、迁移顺序、防回涨守卫 |

## build/ —— 施工文档

| 文档 | 内容 |
| --- | --- |
| `canvas-construction-plan-2026-12-14.md` | canvas 前后端模块划分：包清单与 DAG、端口、表、HTTP 端点、前端六层与组件子树、跨端合同 v1、S0–S6 批次与写集、并行分工、待裁定项 |

## product/ —— 产品业务手册

| 文档 | 内容 |
| --- | --- |
| `agent-product-business-prd-manual.md` | 基于 `legacy/main` 侦察的 Agent 产品业务 PRD 手册：面板、会话、队列、工具、审批、生成、Skill/记忆、画布/短剧/平台/电商与验收口径 |

## 使用方式

- 施工前先读根 `AGENTS.md`（纪律摘要），再按上表查原文章节。
- 文档内 `【旧·病灶】` / `【新·目标】` / 【已裁决】 / 【待裁定】 是时态标记：旧证据只读，目标才是要施工的形态，倾向意见不得当裁决引用。
- 本目录是目标态，不是现状描述；现状以代码与守卫输出为准。