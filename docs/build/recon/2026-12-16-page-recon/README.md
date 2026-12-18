# 老项目非-canvas 页面侦察档案（2026-12-16）

> 目的：为"在新项目复刻老项目页面功能/外观（符合新架构、后端未竟不接线）"提供只读侦察输入。
> 共享前提：[`00-shared-brief.md`](./00-shared-brief.md)（硬边界 / 新架构判据 / 8 节模板 / 写域纪律）——**先读这份**。
> 后端缺口口径：[`docs/build/frontend-migration-backlog-2026-12-16.md`](../../frontend-migration-backlog-2026-12-16.md) B-01~B-08。

## 报告索引

| 报告 | 新 feature 落点 | 老项目页面（文件数） |
| --- | --- | --- |
| [`01-creation.md`](./01-creation.md) | `creation` | create 28 + inspirations 4 + welcome 7 + conversation 6 |
| [`02-drama-shortplay.md`](./02-drama-shortplay.md) | `drama` + `shortplay`（两独立域） | projects 35 + shortplays 6 |
| [`03-ecommerce.md`](./03-ecommerce.md) | `ecommerce` | ecommerce 73（主文件 index.tsx 2703 行） |
| [`04-workbench-assets-tasks.md`](./04-workbench-assets-tasks.md) | `workbench` + `assets` + `tasks` | workbench 13 + assets 10 + tasks 11 |
| [`05-skills-account-auth.md`](./05-skills-account-auth.md) | `skills` + `account` + `app/auth-scene/` | skills 13 + plugins 8 + settings 19 + referral 2 + auth 5 + components/auth 13 |
| [`06-admin.md`](./06-admin.md) | `admin`（按配置对象分组） | admin 143（40+ 路由 / 21 子目录） |
| [`07-agent.md`](./07-agent.md) | `agent`（横切能力域） | components/agent 28 + services/agent 17 |

canvas 不在此批（已实现）：见 `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md`、`2026-12-15-feature-map/`、`canvas-frontend-parity-plan-2026-12-14.md`。

## 侦察已经证实的事实（主 agent 抽查核实）

- 7 份报告均为 8 节完整模板，写域零重叠，老仓库只读、未改任何代码。
- 证据链真实：creation-runtime.ts、灵感大厅 index.tsx（未挂载孤儿页）、admin 21 子目录、ecommerce index.tsx=2703 行、workbench image-workbench-page.tsx 均在老项目磁盘上且行号吻合。

## 跨域结论：哪些能真接后端、哪些只能外壳占位

| 类别 | 域 / 功能 | 依据 |
| --- | --- | --- |
| **可真接现有 capability** | `assets` 读/上传/配额/访问解析（catalog/ingest/access/quota/offload + surface/http 已建）；`account`/`auth-scene` 登录注册会话/OIDC/验证码/头像改密（identity 已建）、功能开关/运行时策略（policysettings）、额度与返佣（billing）；`admin` 支付/额度/用户/用户组/登录日志/审计/存储资源/功能开关组 | 后端已有 5 个 capability；报告 04/05/06 标注 |
| **只能外壳 + disabled 占位** | creation/drama/shortplay/ecommerce/workbench 的生成提交与结果、agent 面板对话、skills 执行、tasks 进度订阅、admin 的模型/渠道/技能策展/公告/诊断等 | 依赖 generation/task/eventbus/logicalmodel/provider/skills/tools（全缺）；后端 B-03/B-04/B-05/B-06/B-02 |
| **纯前端可独立实现** | 各域页面骨架、外观、表单/列表/卡片、空态/加载态、本地草稿与投影、灵感静态精选、auth-scene 双栏外观、agent UI 外壳 | 不依赖后端合同 |

## 建议的施工优先级（先做可闭环的）

1. **P1 横切底座**：`assets` wire 适配（唯一可真接后端、被多域消费）+ `agent` UI 门面外壳（各域要先有注入点）+ `account`/`auth-scene` 真接 identity/policysettings/billing。
2. **P2 纯前端外壳**：`creation`、`workbench`、`skills` 的页面骨架与外观（生成/技能部分 disabled 占位），可直接复用现有 `shared/ui` + token + 双主题，无需等后端。
3. **P3 等后端合同再接**：`drama`/`shortplay`/`ecommerce` 的业务读模型 + `tasks` 中心 + admin 的 generation/provider 相关组——按 B-03/B-04/B-05/B-06 交付节奏逐项解除占位。

每批收尾按 AGENTS §7.9：typecheck + 窄测试 + build + 守卫 + 体积对比；不跑全量、不做 E2E。每接一个占位删一条缺口标注。
