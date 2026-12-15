# Web 重写 — 交接背景（给以后的另一个会话）

> 用途：以后开 **web 会话** 时丢给 lead/子代理的"已知事实 + 必读坐标"。
> **这不是 web 施工计划，也不授权现在开 web。** 现在本轮（Slice 1 回补）先把 `F:\bashart\backend` 修好。
>
> **2026-12-15 改判已回退：恢复 2026-12-14 版标准。**「移植优先」改判（`docs/greenfield/04-frontend-port-first-amendment-2026-12-15.md`）已作废、仅存档。前端施工以 2026-12-14 版《全新项目前端施工单（greenfield）》为准（见第 2 节），其硬性条款（legacy 只读侦察、不迁移不兼容不双写、Radix + shadcn 通吃、不引 AntD、零豁免守卫等）**恢复效力**。

## 1. 当前事实（2026-12-15）

- `F:\bashart` 顶层有：`backend/`（Slice 1 快照，只有 audit / policysettings / identity / assets / billing 五包 + foundation / assembly / migrations）、`docs/`、`.ref-snapshot/`、`legacy-main/`。
- **`F:\bashart\web\` 还不存在**。greenfield 规划里的前端落点 `web/src/features/*` 尚未建。
- `F:\bashart\backend` 现在只是 Slice 1 的 e71a17a 快照，正在按 `docs/superpowers/plans/2026-12-15-slice1-*` 回补；**Slice 2 的 task/generation/logicalmodel/channeladmin/provider/workbench 不在本仓**，S2 还没做。前端不能假设后端 HTTP 合同已经可用。
- `D:\DevProjects\bashArt-greenfield` 只有 `backend/` + `docs/`（没有 web；那是另一条 slice2 线）；`D:\DevProjects\bashArt-greenfield` 与 `F:\bashart` 不是同一状态，**不要混着当基线**。
- **老前端在生产基线**：`F:\bashart\legacy-main\web\`（`legacy/main@e86c28e64`）。1711 个 `src` 文件：`components` 448、`pages` 444、`lib` 471、`services` 175、`i18n` 79、`stores` 28、`hooks` 19、`styles` 21、`types` 6、`sdk` 10；另有 `public/` `test/` `scripts/`。技术栈：React 19 + TypeScript + Vite + React Router + Zustand + TanStack Query + i18next；UI 同时有 antd 6 与 radix/shadcn；画布/媒体依赖 tldraw、excalidraw、leafer、pixi、three、ffmpeg、mediapipe、live2d 等一大包。
- `legacy-main` 是**只读**参考；`legacy-main/AGENTS.md` 有老项目布局/接口约定（`{code:0,data,msg}`、`web/src/services/api/request.ts` 为 http 门面等）——可作为侦察，不能当新标准。
- 旧包业务拆解 `docs/legacy-s1-2/` 是 S1–S2 **后端**的旧包业务底账（414 文件 / 9 域），**不包含前端**；只在前端要消费 task/workbench 等 HTTP 结果时有参考价值（`L1/task.md`、`L1/workbench.md`、`02-domain-connection-map.md`）。

## 2. 必读：前端施工标准（2026-12-15 改判已回退，恢复 2026-12-14 版）

**主标准（2026-12-14 版，恢复效力）：** `F:\bashart\.ref-snapshot\pr13-docs\docs\design\gen2\frontend-greenfield-construction-standard-2026-12-14.md`（远端 `main` 分支 `docs/design/gen2/` 同文，~70KB）

**已作废的改判（仅存档）：** `F:\bashart\docs\greenfield\04-frontend-port-first-amendment-2026-12-15.md`（2026-12-15 改判，同日回退）

同一套还要按需读：
- `…\docs\design\gen2\canvas2\09-frontend-local-development.md`（本地开发）
- `…\docs\design\gen2\canvas2\` 其余 canvas2 文档（画布模块合同）
- `…\docs\greenfield\00-overall-construction-map.md`（Slice 5 = 前端垂直化 + `canvas-settings-defaults.ts` + 外围模块）
- `…\docs\greenfield\04-slice2-w1bc-spec.md`（后端 API 合同的 S2 部分，用来知道前端以后能拿到什么）
- 旧方案 `…\docs\design\gen2\domain-package-discipline-2026-12-14.md`（前端 §6 的"给加装阻力"思想来源）

**⚠️ 2026-12-15 改判已回退（先读这段，再读主标准）**：

**主标准恢复 = `F:\bashart\.ref-snapshot\pr13-docs\docs\design\gen2\frontend-greenfield-construction-standard-2026-12-14.md`**。同日稍早的「移植优先」改判（用户原话"标准过于严苛……改标准"）**已作废**：legacy `web` 恢复为**只读侦察素材**（功能清单与反面案例），默认**全新从零重写**。

**恢复效力的主标准要点**：React 19 + TS strict + Vite + React Router + Zustand + TanStack Query（单一技术栈）；全栈 Radix + shadcn、不引入 AntD（§9-② 已裁决，含后台，Table/Form 由 TanStack Table + react-hook-form + zod 补齐）；唯一稳定 `index.html`、T0–T5 渐进加载；i18n 从零/key 类型化；按不变量切 feature、零豁免守卫、空 baseline；老项目只读、不迁移不兼容不双写；不做 E2E/SSR/SSG。

- **注意**：旧标准 §6.8 的 13 域 feature 清单里有 `ecommerce` / `shortplay` / `drama` 等老页面域；但 `docs/greenfield/00` 已锁定 `ecommerce*` / `shortplay` 整体退役（"彻底淘汰清单"）。**改判回退后不存在「移植复活」选项**：这两域前端同样不建。

## 3. 旧 web 的目录与"只读侦察"入口

`F:\bashart\legacy-main\web\src\`：
- `pages/` 444 文件（canvas 58、create 24、projects 33、ecommerce 60、workbench 12、assets 10、tasks 10、skills 11、plugins 5、shortplays 6… — 引自前端标准 §6.8，只作侦察）
- `components/` 448（canvas 212、agent 26…）
- `lib/` 471（canvas 算法、协议转换、token…）
- `services/` 175（`services/api/` 业务 API / 模型协议 / 资源；`http` 门面在 `web/src/services/api/request.ts`）
- `stores/` 28（canvas/、use-asset-store 等）；`i18n/` 79（`areas.ts`、`resources.ts`、`messages/areas/*`）
- 旧 router：`web/src/router.tsx`；旧 i18n：`web/src/i18n/`；旧架构守卫：`web/scripts/architecture-guard.mjs`
- 老 `package.json` 在 `F:\bashart\legacy-main\web\package.json`；老 `AGENTS.md` 在 `F:\bashart\legacy-main\AGENTS.md`（§3-§8 有关前端目录/API 约定/验证）
- 旧前端现在最重的问题（标准 §2 的"错误做法"）：一套能力多实现（antd + shadcn 并存）、首屏串行加载、i18n 按语言拆整块但模型未收敛、分层只有方向没有 features 边界。**别照抄。**

## 4. 建议 web 会话的开工问法（先问，别直接动代码）

1. 第一批点亮哪些页面/域？按 2026-12-14 标准 §8 分批：P0 = 地基冻结（唯一 HTML 壳、技术栈与依赖台账、i18n 内核、守卫），再逐批 feature。
2. 新代码落点：`F:\bashart\web`（尚不存在）还是别的目录？包名身份与项目正式名一致，不继承老仓残留名。
3. 后端哪些 HTTP 合同可用？本仓只有 Slice 1，Slice 2 未开工；是否等 S2 的 `/api/workbench/tasks`、`/api/tasks` 等？没有合同前先做纯 UI + mock，别自造业务。
4. `ecommerce` / `shortplay` 后端已退役、标准锁定不新建——前端同样不建，无需再问。

## 5. 相关文件（别丢）

- 本轮后端回补总览/计划：`docs/superpowers/plans/2026-12-15-slice1-backfill-overview.md`、`…-master.md`、`…-d6-refund-restore.md`
- 后端缺口总报告：`s1-greenfield-business-logic-gap-2026-12-15.md` + `.s1-gap/*.md`
- 绿色架构总图：`docs/greenfield/00-overall-construction-map.md`（§三路图 S5）。
- 老三件审计：`slice1-2-audit-report-2026-12-15.md`、`slice2-legacy-codegraph-verification.md`、`slice2-remediation-triage.md`。
- PR13 快照根：`F:\bashart\.ref-snapshot\pr13-docs\docs\`（`greenfield/`、`distilled/`、`design/gen2/`）。
