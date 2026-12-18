# 00 共享简报：老项目非-canvas 页面侦察（2026-12-16）

> 本文件是所有侦察子 agent 的**唯一共享前提**。开工前先读完整份，再读自己的派发单（派发单只说"你负责哪几个页面域"，不重复这里的规则）。
> 本次目标：为"在新项目前端复刻老项目页面功能/外观（符合新架构）"提供只读侦察输入。**不迁移代码，不接线未完成的后端。**

---

## 0. 背景与已就位基建

新项目 `F:\Trae projects\bashArt-greenfield` 是 greenfield 重写。当前前端**已完成**：
- `features/canvas/` 全套（ui/hooks/model/api/messages）——本次不碰、不侦察 canvas。
- **深浅双主题**：`web/src/styles.css`（`:root` light / `.dark` dark / `@theme` 导出）+ `app/providers/theme-provider.tsx`（light/dark/system）。
- **一套设计系统**：`web/src/shared/ui/*`（Radix + shadcn 原语：button/input/textarea/dialog/dropdown/tooltip/popover/switch/segmented/select/tag/input-number）、统一 token。
- 装配层 `app/`（router/providers/layout/mock）、`services/api/canvas.ts`（wire 合同范式）、`i18n/`（模块共置 messages + codegen）。

**因此**：侦察报告里凡老项目用 AntD / 自建控件 / 老主题实现的页面外观，一律映射为"新项目用现有 `shared/ui` + token 实现"，**不要**建议引入 AntD 或第二套主题。

---

## 1. 硬边界（违反即作废）

1. **老仓库只读**：`F:\Trae projects\open-ai-canvas-pr3` 下不写、不 install、不 build、不跑测试、不 git 操作。只用静态阅读 + 可选 codegraph。
2. **新仓库只写自己那一份报告**：只写 `docs/build/recon/2026-12-16-page-recon/` 下派发单指定的那一个 `.md`，不改其它任何文件（尤其 `AGENTS.md`、`docs/design/gen2/**`、`web/**`、`backend/**`、别人的报告）。
3. **不复刻/不迁移/不兼容**：严禁建议"搬老代码""保留老接口""加兼容层"。项目未上线 cutover，没有存量。只抄**功能清单、外观规格、交互规则、字段语义**。
4. **不接线未完成后端**：后端当前只有 5 个 capability（assets/audit/billing/identity/policysettings）+ canvas 域内核；generation/task/eventbus/logicalmodel/provider/skills/tools **不存在**。凡依赖这些的页面，报告里标注"前端先做外壳 + disabled 占位 + 缺口文案，后端合同到位再接"，**不要**设计本地假数据提交链路（canvas 的 dev mock 是特例，不推广）。
5. **证据制**：每条结论带 `file:line` 或符号名；查不到写 **`未验证`**。数字（行数/文件数）只作观测，不作结构判据。
6. **不越界**：只侦察自己负责的页面域；遇到跨域交界（如 ecommerce 引用 agent 面板），只记"本域依赖什么合同"，一句话带过，不展开对方域。

---

## 2. 目标态：新前端架构判据（来自 AGENTS.md §7 / frontend-standard §6）

### 2.1 13 域划分（本次涉及的落点）

| 新 feature | 老项目来源 | 域不变量 |
| --- | --- | --- |
| `creation` | create + inspirations + welcome + conversation | 一次创作会话与灵感 |
| `drama` | projects（含 episode 层级） | 一部短剧的项目/剧集/分镜树 |
| `shortplay` | shortplays（无 episode 层级，独立产品线） | 另一条产品线的作品生命周期 |
| `ecommerce` | ecommerce（+ admin/ecommerce 是后台配置，归 admin 域） | 一个商品/营销活动的资产流 |
| `workbench` | workbench（toolbox/image + toolbox/video） | 一次独立的工具型生成任务 |
| `assets` | assets + plugins/eagle | 一份资源的唯一标识与引用归一 |
| `tasks` | tasks | 一次异步任务的生命周期 |
| `skills` | skills + plugins（合域） | 一个可复用能力单元的声明与执行 |
| `account` | settings + referral + wallet（wallet 路由 element=null，不建页） | 用户配置与额度的真源 |
| `admin` | admin（40+ 子页，按配置对象分组，不按页面切） | 平台管理配置 |
| `agent`（横切） | components/agent + services/agent | 一套完整 UI + 多适配器；禁止各域复制消息列表/输入器/历史/队列 |
| `app/auth-scene/` | auth（login/register/forgot-password + 分享页） | 路由场景 + 表单，不独立成域 |

**明确不建**：`dev/*`（调试产物）、`/wallet`（element=null）、`/test-voice-recording`（归 account 诊断）、新语言扩容（保持 2 语言无 reload）。

### 2.2 feature 内部六层（报告落位建议必须按此切）

```
ui/ ──▶ hooks/ ──▶ model/ ──▶ lib 类型
 └────▶ api/ ──▶ services/api（wire 适配，端口边）
 └────▶ messages/（文案，纯数据）
index.ts ── 门面：只再导出窄接口
```
- `ui/` 只依赖本域 hooks/model/api/messages + shared；禁止跨域 ui、直接 services/api。
- `model/` 保持纯（lib/i18n 类型），不 import React/ui/hooks/api。
- 页面装配文件只做编排（路由/Provider/布局槽位），禁塞业务规则。
- 一文件一职能：JSX 不同框出现 IO / 全局监听 / 状态仓创建 / z.object 校验 / 文案表（AGENTS §7.10）。

### 2.3 跨域依赖：门面边 vs 端口边

- **门面边**：直接 import 兄弟 feature 的 `index.ts`，只用纯类型/DTO/常量。
- **端口边**：IO（fetch/localStorage/路由跳转/媒体 SDK/第三方 API）在模块声明 interface，由 `app/` 注入。
- capability 域之间禁止直接 import，统一经 `shared` 端口 + `app/` 装配。

### 2.4 状态与外观

- 服务端态 → TanStack Query（key 带 scope）；跨 feature UI 态 → Zustand；大对象/草稿 → localforage；小配置 → localStorage。三者不互换。
- HTTP 单一 `http` 门面解包信封，失败按机器可读 `reason` 分支。
- 外观一律映射到现有 `shared/ui` + `styles.css` token + 深浅双主题；禁 AntD、禁第二套主题、禁 feature 自建主题 store。
- i18n 文案随 feature 共置 `messages/<locale>.ts`；禁模块级 `translate()`；新项目 2 语言（zh-CN/en-US）+ 无 reload（不回退老项目 6 语言 + reload）。

---

## 3. 报告统一模板（每份报告必须含这 8 节，顺序一致）

```markdown
# <域>页面侦察（老项目只读）
> 负责域 / 侦察日期 2026-12-16 / 只读声明

## 1. 域概览与路由
（页面清单、路由 path、RequireFeature 开关、入口文件 file:line）

## 2. 用户可见功能清单
（按页面组织，每条"用户能做什么"，带证据；区分主路径 / 边缘功能）

## 3. 代码地图
（入口 → 组件树 → 关键 store → services/api；只记本域，跨域一句带过）

## 4. 外观与交互规格
（布局骨架、控件、token/主题用法、关键交互规则；要可测的断言，不只描述）

## 5. 新架构落位建议
（映射到新 feature + 六层切分；哪些做 ui/、哪些进 model/、哪些是 api/ 端口；
  明确复用哪些 shared/ui 组件与 token；页面装配如何只做编排）

## 6. 后端依赖标注（本次不接线）
（每个功能点标注：纯前端可独立实现 / 需哪个后端合同 / 先 disabled 占位；
  依赖 generation/task/eventbus/logicalmodel/provider/skills/tools 的一律标"先占位"）

## 7. 风险与避坑
（老项目这里哪些做法在新架构会出事；单文件多职能、第二份真源、跨域深层 import 等）

## 8. 证据索引
（关键 file:line 清单；行号仅追溯，符号名优先）
```

---

## 4. 已存在的侦察（勿重复，可直接引用）

- `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` §2/§6.8/§6.9/§10：技术栈裁决 + 13 域功能覆盖对账 + 长期规则。
- `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` + `docs/build/recon/2026-12-15-feature-map/` 6 份：canvas 域深度侦察（本次跳过 canvas）。
- `docs/build/canvas-frontend-parity-plan-2026-12-14.md`：canvas 外观对齐方案（可作为"如何写外观规格"的范例）。
- `docs/build/frontend-migration-backlog-2026-12-16.md`：后端待办 B-01~B-08（标注后端缺口时对齐这里的 ID）。

**你的报告是这些的补充，聚焦 canvas 之外的页面域，粒度到"可直接排前端施工单"。**
