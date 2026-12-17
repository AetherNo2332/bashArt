# 老项目非-capability 页面重放：模块 / 页面清单与分批施工计划（2026-12-16）

> 定位：把 `docs/build/recon/2026-12-16-page-recon/` 的 7 份只读侦察 + `frontend-greenfield-construction-standard-2026-12-14.md` §6.8 / §7 的 13 域切分，落成**可派发的前端施工单**。
> 范围：`web/src/**` 前端。老项目 `F:\Trae projects\open-ai-canvas-pr3` 只读；不复刻老目录 / AntD / 6 语言 / 第二套主题；后端未完成的合同一律「外壳 + disabled 占位 + 缺口文案」，不造本地上报假链路（canvas dev fake 是特例）。
> 现状：`web/src/features/` 仅有 `canvas/`；装配层只有 `/canvas/:canvasId` 一条业务路由。

---

## 0. 开工必读（守卫与体系约束）

| 约束 | 落点 | 要点 |
| --- | --- | --- |
| 守卫 G1–G16 | `web/scripts/guard.mjs` | G1 深层 import（只允许 `@/features/<x>` 门面）；G2 features 不 import `@/app`；G3 `model/` 纯净（不碰 React/services/兄弟层）；G4 features 内禁 IO（fetch/localStorage/localforage/crypto.randomUUID/EventSource…）；G5 禁模块级 `t()`；G6 features 与 app 非 messages 文件禁中文字面量；G7 `index.ts` 只能 `export … from`；G8 域根禁 `domain/application/adapters/ports/shared/common/pkg/utils`；G9 `t('literal')` 必须已注册，禁模板 key；G10 services/shared/lib 不得 import features；G11 token 双主题齐备；G12 禁色值字面量（#hex/rgb/hsl/oklch）；G13 禁 Tailwind 调色板类（zinc-500、bg-white…）；G14 主题状态只在 `app/providers/theme-*`；G15 `var(--token)` 必须已声明；**no-hardcoded-type**：字号只用 `text-label/caption/ui/body/heading/title/display` 等语义类，禁 `text-sm`/`text-[13px]`/`leading-[…]`/`fontSize`；G16 单一职责（JSX 不与 IO/全局事件监听/`create()` 状态仓/`z.object(`/成组 locale 字面量共现；hooks 不反向 import ui；ui 不直接取 model 写函数；api 只做线格式适配；`ui/*page*.tsx` 与 `app/pages/**` 页面装配只做编排，不能含取数/zod/深层 import） |
| i18n | `web/src/i18n/` + `web/scripts/gen-i18n.mjs` | 唯一内核，zh-CN 源语言 + en-US，各 feature 自置 `messages/zh-CN.ts`、`messages/en-US.ts`；行格式 `'<feature>.<key>': '文案',`（单引号、key 以 feature 名开头，如 `creation.home.title`）；占位符 `{name}` 两语言一致；改完运行 `bun run i18n:gen` 重生成 `i18n/generated/registry.ts`（共享产物，仅集成者收尾跑）；切语言不 reload；`t()` 只能在渲染期/事件内调用；`useT()` / `useLocale()` 来自 `@/i18n/react` |
| 主题 / 设计系统 | `web/src/styles.css` | 只有一套 token（`:root` light / `.dark` dark / `@theme inline` 投影）。语义色 utility：`bg-app/surface/raised/sunken/overlay`、`text-fg/muted/faint/inverse`、`border-line(-subtle/-strong)`、`bg-accent(-hover/-active/-soft)`、`text-accent(-fg)`、`text-success/warning/danger/info` 及 `-soft`、`bg-control-surface(-hover/-active/-disabled)`、`bg-switch-on/off`、`bg-control-selected-bg`、`shadow-xs…xl`、`r-xs/md/lg/2xl`。组件里不写 `dark:` 分支；不建第二套主题 |
| UI 原语 | `web/src/shared/ui/*` | 已有：button、input、textarea、input-number、select、switch、segmented、tag、dialog、dropdown、tooltip、popover、cn；浮层「点外面收起」统一用 `web/src/shared/hooks/use-dismiss-on-outside.ts`（Radix 自带 DismissableLayer 的不再接）；缺口控件（如 table/tabs/toast/badge）先落在 `shared/ui` 并由集成者批准，feature 内不许自造第二套 |
| 技术栈 | `web/package.json` | React 19 + TS strict + Vite + Tailwind 4 + Radix（仅已装的 5 件）+ lucide-react + motion + TanStack Query + Zustand + localforage + zod + react-router-dom 7；**不引入 AntD / 第二套状态库 / 动效库**；新增依赖须过 AGENTS §7.5 四问 |
| 门面 / 层 | AGENTS §7.2 / §7.3 | 每域固定六层 `ui/ hooks/ model/ api/ messages/ index.ts`；跨域只用 `@/features/<x>` 门面或 `app/` 注入的端口；IO 只在 `services/**` 与 `app/` 适配器 |
| 门禁 | `web` scripts | 每域收尾：`bun test <域目录>`（窄测）+ `bun run typecheck`（集成者）+ `bun run i18n:gen && bun run verify`（集成者，含 i18n:check/typecheck/test/build/guard/size）；不跑 E2E |

---

## 1. 模块与页面总清单

图例：后端列 = 「真接」现有 capability 可接真实后端 / 「占位」依赖未建能力包（generation/task/eventbus/logicalmodel/provider/skills/tools），外壳 + disabled；批次 = 建议施工批次。

### 1.1 装配层 / 横切底座（第一批，集成者 + 专项 agent）

| 落点 | 路由 | 页面与主要区块 | 老项目来源 | 后端 | 批次 |
| --- | --- | --- | --- | --- | --- |
| `app/` 外壳 | 全部 | `AppShell` 侧栏/顶栏导航（创作/画布/资产/任务/工作台/短剧/电商/技能/设置/后台入口 + 主题/语言控件）、`RequireAuth`/`RequireFeature` 守卫槽位、路由集中注册；`/` 回到创作首页 | `components/layout/*`、`router.tsx` | 纯前端 | B0 |
| `app/auth-scene/` | `/login`、`/register`、`/forgot-password` | 双栏 AuthScene（左品牌影片区 + 右表单 max-w 460）、登录/注册一体表单（密码 + 短信/邮箱/双通道验证码 Tab、原地补注册、429 倒计时、OIDC 按钮、协议标题）、忘记密码两阶段、登录弹窗宿主、`/share/canvas/:token` 只读分享场景壳 | `pages/auth/` + `components/auth/` | 真接 identity / policysettings | B1 |
| `app/routes/` | — | 各域路由文件（懒加载 + Suspense + 页面装配），只经 `@/features/<x>` 门面 | `routes/workspace-route-modules.ts` | — | B0/B1… |

### 1.2 横切能力域

| 域 | 路由 | 页面 / 内存页面（用户可见区块） | 老项目来源 | 后端 | 批次 |
| --- | --- | --- | --- | --- | --- |
| **account** | `/settings`、`/referral` | 设置主壳（左侧四组 + 11 分组，`?section=` 深链）：`profile`（头像/改邮箱/改密/通知/OIDC 重绑）、`preferences`（语言/通知/默认张数/Agent 偏好）、`models`（按能力分组单选）、`prompts`（模板读/存/重置）、`agent-memory`（条目 CRUD + 修订）、`channels`（自定义渠道 + 拉取模型 + 校验）、`runninghub`（Key + workflow）、`storage`（OSS 表单）、`ark-assets`（分组/认证组）、`feedbacks`（我的反馈）、`diagnostics`（时间窗/计数/导出诊断包）；推广页（链接/码、4 项统计、双 Tab 分页）。`/wallet` 不建页、`/test-voice-recording` 归诊断 | `pages/settings/` 19 + `pages/referral/` 2 | 部分真接 identity/billing/policysettings；模型/渠道/存储/方舟/诊断占位或端口 | B1 |
| **assets** | `/assets`、`/plugins/eagle` | 素材库：页头 + 存储用量条 + 新建/批量上传/ARK/更多；搜索/密度/批量选择；左筛选（类型/业务分类/文件夹/回收站）；网格卡（连选、菜单）；档案抽屉（类型化预览/标签/认证/规格/来源）；新建编辑表单；批量上传弹窗（4 并发/重试）；ARK 认证弹窗；导入导出 zip；回收站；Eagle 外部素材源页（占位） | `pages/assets/` 10 + `components/assets/` + `pages/plugins/eagle.tsx` | 真接 capability/assets（catalog/ingest/access/quota/offload）；Eagle 占位 | B1 |
| **agent** | 无路由（全局宿主） | `AgentPanelHost`（`Ctrl/⌘+J` 开合、账号切换关闭）；唯一 `AgentPanel`：消息列表（Markdown 流式/思考折叠/工具调用卡/操作段/错误卡/附件网格/复制）、输入器（自适应 textarea、`@`/`/` 候选、附件拖拽粘贴、queue/interject 发送、待发队列）、提问条、执行计划条、审批卡、上下文预算环、模型/推理/权限控件、会话侧栏/抽屉、设置页、技能库弹窗；**适配器声明差异**（platform/canvas/drama，新接 ecommerce/creation 时只加声明与适配器，不复制 UI） | `components/agent/` 28 + `services/agent/` 17 | 仅 UI 外壳 + 端口注入（B-03/B-06）；canvas 适配器由 canvas 侧接线 | B1 外壳 / B2 适配 |
| **tasks** | `/tasks` | 任务中心：页头 + 新建；状态筛选（计数）+ 按画布分组 + 列表/网格切换；搜索 + 画布/类型/模型筛选；列表行/网格卡/分组头；详情弹窗（结果画廊/提示词/日志/参数/原始结果/重试/导出诊断）；媒体同步三级规则弹窗；轮询/可见性刷新（外壳占位） | `pages/tasks/` 11 | 占位（等 task B-04） | B2 |
| **skills** | `/skills`、`/skills/:skillId/edit`、`/plugins` | 技能库（四范围 public/mine/created/favorites、分类 rail、搜索/排序/分页、技能卡 + 加入/收藏、详情弹窗文件树 + Markdown/源码、安装弹窗 Markdown/ZIP/GitHub、编辑抽屉、分类管理）；技能工作台 IDE（资源管理器、标签页、编辑/分栏/预览、状态栏、保存冲突、快捷键、只读模式占位）；插件中心（分类 rail、搜索/状态/来源筛选、插件卡 + 启用开关、按 manifest 动态设置弹窗）；Eagle 归 assets | `pages/skills/` 13 + `pages/plugins/` 8 | 占位（等 skills/tools B-05） | B2 |
| **admin** | `/admin` + 40+ 子路由 | 按**配置对象**分组（不按页面切）：A 用户/权限（users、user-groups、login-logs、email-logs、feedbacks）；B 渠道/模型（channels、models）；C 支付/额度（payments、credit-operations、redemption-codes、referral）；D 技能/扩展（plugins、workbench-tools、pose-library、skills、skills/:id/edit、skill-curation、prompt-templates）；E 电商配置（ecommerce/agent、ecommerce/library、library/skills、library/categories）；F 系统设置（appearance、drawing-engine、runtime-policy、features、agent、access、email、storage、ark-private-assets、response-interception、third-party、system-update、system-performance）；G 公告/资源/记忆（announcements、banner-announcements、agent-lessons、resources）；H 分析看板（`/admin` 总览、`/admin/logs`）。老地址重定向不迁 | `pages/admin/` 143 | 部分真接（支付/额度/用户/用户组/登录日志/审计/存储资源/功能开关组）；B/D/E/F 多数占位 | B3 |
| **drama** | `/projects`、`/projects/new`、`/projects/:projectId`、`/projects/:projectId/e/:episodeId` | 短剧列表（拖拽建档/搜索/状态筛选/分页/卡片/删除确认/五步流水线空态）；新建页三栏（原文与选章/素材与分集/制作配置 + 报价预估 + 三档审阅）；制作台（顶栏进度 + 四视图、剧集 rail 四段进度点、单集三标签剧本/分镜/成片、段详情弹窗、设定面板角色/道具/场景/造型/音色、待处理收件箱、剧集增删插、底部队列条、精修画布互操作入口）；**与 shortplay 不合并** | `pages/projects/` 35 | 占位（等 B-03/B-04/B-05/B-06） | B3 |
| **shortplay** | `/shortplays`、`/shortplays/new`、`/shortplays/:projectId` | 列表（卡片网格/空态/删除确认）；新建（作品名 + 5 档画幅 + 多集原文每集 ≤12000 字 + 风格/语言）；详情三标签（分集列表 + 进精修画布、资产与提取面板、设置含 7 模型槽/参考图方案） | `pages/shortplays/` 6 | 占位（等 B-04/B-05/B-06） | B3 |
| **ecommerce** | `/ecommerce` | 单页创作流（按六层拆，不再单文件）：选场景 6 档 → 参考素材上传 8 类（上限 24-模特数，拖拽/粘贴/参考方式）→ 商品名 + 快捷短语 + prompt → 投放平台/语言/地区选择器（38 平台 · 12 语言）→ 模型/比例/清晰度/张数/模特开关 → 文案与视觉创意项 → 确认配置弹窗（9 项 + 预估积分）→ 四套视觉方向推荐 → 图片方案审阅（商品分析/事实核对/逐张编辑）→ 生成进度与作品画廊 → 交付导出（ZIP/长图/商品视频跳转/下一组/资产库）；草稿/历史项目弹窗；失败重试；URL 入参端口 | `pages/ecommerce/` 73（index.tsx 2703 行） | 占位（等 B-03/B-04/B-05/B-06） | B3 |
| **workbench** | `/toolbox/image`、`/toolbox/video` | 单页双壳（`kind=image|video`）：出品场景库弹窗、多槽位参考素材（首帧/尾帧/参考 + 素材库）、@ 引用 prompt 编辑器 + 预设/词组 tabs、模型与规格、数量 stepper（受并发约束）、积分预估、提交（placeholder）、批次画廊（状态筛选/搜索/刷新/操作）、查看器（下载/用作参考/做成视频） | `pages/workbench/` 13 | 占位（等 B-03/B-04） | B2 |
| **creation** | `/`、`/create`、`/welcome` | 创作首页空态着陆（主输入、模式下拉 图片/视频/文本/Agent、模型选择、素材/语音入口、快捷提示词胶囊、模板画廊 + 详情/收藏/使用、底部 footer、Agent 建画布入口 disabled）；会话流态（顶部时间线轨道/继续到画布/新建/历史、消息流与结果卡、底部 composer 含参考轨道/模式页签/设置/报价）；会话历史抽屉（搜索/分组/重命名/删除/导出）；灵感大厅（原孤儿页，按功能清单取舍为模板画廊/详情/编辑）；公开欢迎页 `/welcome`（滚动叙事 + look 切换 + showcase + 贡献者） | `pages/create/` 28 + `inspirations/` 4 + `welcome/` 7 | 占位（等 B-03/B-04/B-06） | B2 |

---

## 2. 批次与写域

### 2.1 写域（零重叠）

- 每个子 agent 只写自己那一域：`web/src/features/<域>/**`；auth 场景写 `web/src/app/auth-scene/**`。
- **集成者独占**（子 agent 只提交需求/由集成者改）：`web/src/app/router.tsx`、`web/src/app/routes/**`、`web/src/app/layout/**`、`web/src/app/messages/**`、`web/src/i18n/generated/registry.ts`、`web/src/styles.css`、`web/src/shared/**`、`web/scripts/**`、`web/package.json`、`web/README.md`、`docs/**`。
- 并发保护：当前工作树有 canvas 交互帧批次未提交改动（`features/canvas/**` 等），本计划所有 agent **不碰 `features/canvas/**`**、不碰其它 agent 写域、不 `git commit`/`checkout`/`stash`。
- 路由接入约定：子 agent 在自己 `index.ts` 导出页面组件（仅供 `app/routes/*` 懒加载）；集成者在 `app/routes/` 建路由文件（只 `import('@/features/<域>')`），并维护 `app/router.tsx`。页面数据/端口由 `app/` 注入（如需要）。

### 2.2 批次

| 批次 | 内容 | 说明 |
| --- | --- | --- |
| **B0 装配底座**（集成者） | `AppShell` 导航（含功能开关槽位 + 主题/语言控件）、路由表挂 `/`→creation、`/login|/register|/forgot-password`、`/assets`、`/tasks`、`/toolbox/image|video`、`/skills`、`/skills/:id/edit`、`/plugins`、`/settings`、`/referral`、`/projects*`、`/shortplays*`、`/ecommerce`、`/admin/*`（用 lazy + 每域导出的页面组件；域未交付前由集成者用最小占位路由过渡，不写进 feature） | 与 B1 并行；导航文案进 `app/messages/` |
| **B1 横切底座**（并行 4 agent） | ① `auth-scene` ② `account` ③ `assets` ④ `agent`（UI 外壳 + 适配器注册表/端口） | 可真接的后端优先：identity / policysettings / billing / assets |
| **B2 纯前端外壳**（并行 4 agent） | ① `creation` ② `workbench` ③ `skills` ④ `tasks` | 全部外壳 + disabled 占位；不造本地假提交链路 |
| **B3 业务域**（并行 4 agent） | ① `drama` ② `shortplay` ③ `ecommerce` ④ `admin`（按配置对象分内部子模块，建议再按 A–H 组拆写域） | 读模型缺合同前一律外壳 + 占位 |

每批收尾（集成者）：`bun run i18n:gen` → `bun run verify`（i18n:check / typecheck / test / build / guard / size）。体积基线若因新增页面上升，需在批次报告里给出新旧对比与理由，不静默改基线。

### 2.3 每个子 agent 的交付口径

1. 先读：`AGENTS.md` §7、`web/README.md`、`web/scripts/guard.mjs`、`web/src/styles.css`（token/工具类）、`web/src/shared/ui/*`、`web/src/features/canvas/`（仅作分层范式参考，不改）、对应侦察报告（`docs/build/recon/2026-12-16-page-recon/0X-*.md`）。
2. 建 `features/<域>/{ui,hooks,model,api,messages}/index.ts` + `messages/zh-CN.ts`、`messages/en-US.ts`（key 全部 `<域>.` 前缀，行格式 `'k': 'v',`）。
3. 页面外观映射到现有 `shared/ui` + token；不引新依赖；不写色值/调色板类/默认字号类；不写 `dark:` 分支；不写中文字面量在非 messages 文件。
4. 生成/任务/对话/技能执行等后端未建功能：外壳 + disabled + 明确缺口文案（i18n key），预留端口接口声明于 `model/ports.ts` 或 `api/`，不调用不存在的端点、不在 feature 内 `fetch`。
5. 窄测：`model/` 纯函数、关键 hooks/交互的 `*.test.ts(x)`（`bun:test` + happy-dom 现有范式）；不写 E2E。
6. 自检：`cd web && bun test src/features/<域>`（或 `src/app/auth-scene`）+ `node scripts/guard.mjs`（应无新增违规；若因其它域消息文件未写齐导致 registry 未含新 key，先报集成者统一 `i18n:gen`）。
7. 回报：写域文件清单、路由/门面导出、未接线占位清单（标注对应 B-0x）、窄测与守卫结果、风险。

---

## 3. 占位删减登记

每接一个后端合同后，删对应占位并在 `docs/build/frontend-migration-backlog-2026-12-16.md` 更新（B-01~B-08）。本计划内占位与缺口对应：
- 生成/结果：creation / workbench / ecommerce / drama / shortplay → B-03（generation/model/provider）、B-04（task）、B-07/B-08（提交视图/回写）
- 任务中心/进度订阅：tasks → B-04、B-02
- Agent 对话/工具/审批：agent → B-03、B-05、B-06
- 技能/插件：skills 与 admin D/E 组 → B-05
- 后台渠道/模型/技能策展/公告/诊断：admin B/D/E/F/G 组 → B-05、B-06