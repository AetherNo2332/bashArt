# creation 域页面侦察（老项目只读）

> 负责域：`creation`（一次创作会话与灵感：create + inspirations + welcome + conversation）
> 侦察日期：2026-12-16
> 只读声明：老仓库 `F:\Trae projects\open-ai-canvas-pr3` 仅静态阅读，未写/未 install/未 build/未跑测试/未 git 操作；本报告是新仓库唯一写入文件。不迁移代码、不接线未完成后端、证据制（`file:line`，查不到写 `未验证`）。数字仅作观测。

---

## 1. 域概览与路由

| 页面 | 路由 | 守卫/开关 | 入口文件 |
| --- | --- | --- | --- |
| 创作首页（空态着陆 + 会话流两态同页） | `/`、`/create` | 仅 `AuthenticatedWorkspaceLayout`（`RequireAuth`），**无 RequireFeature** | `web/src/router.tsx:143-144`；`CreatePage = workspaceRoutePages.create`（`router.tsx:63`）→ `routes/workspace-route-modules.ts:9` → `pages/create/index.tsx:132` |
| 欢迎页（公开营销/故事页） | `/welcome` | 不在 `router.tsx`；`main.tsx` 按 pathname 分流到独立入口，受 `GET /public/welcome` 的 `welcomeEnabled` 门禁 | `web/src/main.tsx:17,21-27,34-41` → `welcome-application.tsx:11-36` → `pages/welcome/index.tsx:21`；门禁 `services/api/welcome.ts:3` |
| 灵感大厅组件 `InspirationHall` | **无路由挂载（孤儿）** | — | `pages/inspirations/index.tsx:68,638`；全仓 grep 仅定义/导出，未被任何页面挂载（证据：`grep -rn InspirationHall` 只命中本文件） |
| 会话/历史 | 无独立路由；创作首页内抽屉 + 本地持久化 | — | `pages/create/creation-workspace-history.tsx:45`；`services/creation-conversation-store.ts`、`creation-conversation-snapshot.ts` |

- 首页是 `preloadableLazy`，进工作区后空闲预取侧栏页面（含 create），根路径预加载映射为内部模块名 `create`：`routes/workspace-route-modules.ts:31-52,73-105`。
- 着陆态通过 `useHomeLandingChromeStore.landingActive` 收起全局侧栏/顶栏：`pages/create/index.tsx:278-281`、`stores/use-home-landing-chrome-store.ts:8-15`、`components/layout/app-top-nav.tsx:74-80`。
- 主入口装配：`application.tsx:1-27`（`AppProviders` + `RouterProvider`）；welcome 是独立 root（`welcome-application.tsx:19-23`）。
- i18n：create/home/account 各 6 语言（zh/en/fr/de/ja/ko），模块级 `translate()`：`i18n/messages/areas/create/index.ts`、`home/index.ts`、`welcome-application.tsx:6,28`。**新项目只保留 zh-CN/en-US 且无 reload。**

**结论**：路由层只有两个真入口（`/`=`/create`、`/welcome`）；`pages/inspirations/index.tsx` 的灵感大厅是未挂载的旧实现，实际在用的灵感 UI 是首页 `V0HomeLaunchpad` 内嵌的模板画廊 + 复用 `inspiration-detail-modal` / `inspiration-editor-modal`（`v0-home-launchpad.tsx:21-22,403-535`）。

---

## 2. 用户可见功能清单

### 2.1 创作首页 · 空态着陆（`V0HomeLaunchpad`，`pages/create/index.tsx:1460-1483`）
主路径：
- 主输入区（PromptInput 文本域，回车/按钮发送，`v0-home-launchpad.tsx:252-361`）。
- 模式选择下拉：图片/视频/文本 + Agent（`v0-home-launchpad.tsx:291-318`）。
- 模型选择 `ModelPicker`（`v0-home-launchpad.tsx:320-333`）；参考内容/素材库入口（Paperclip，`335-339`）；语音输入（`343`）。
- 快捷提示词胶囊 4 条 + 换一批（`HERO_SUGGESTIONS` 8 条轮换，`v0-home-launchpad.tsx:34-83,365-399`）。
- 模板画廊：视频/图片/电影感/文本筛选 + 展开（6/24 条），卡片可看详情、收藏、点「使用」填词、自建/改写入口（`v0-home-launchpad.tsx:403-489,493-535`）。
- 顶部导航 `StudioNavigation`（首页/历史/语言/账户，`components/layout/studio-navigation.tsx:18,34-47`）、底部 `HomeFooter`（`home-footer.tsx:9,35-71`）。
- Agent 模式：`CreationAgentEntry` 建画布后跳 `/canvas/:id?agent=1`（`creation-agent-entry.tsx:21-51,63-69`（按钮 `disabled={!hydrated}`））。

边缘/条件功能：
- 灵感来源署名可见性受 `features.inspirationSourcesVisible` 控制（`v0-home-launchpad.tsx:138,460,466`）；模板目录按需加载，失败回退内置精选（`157-169`、`services/inspiration-catalog.ts:141-149`）。
- 空态列表空文案 `home.landing.empty`（`v0-home-launchpad.tsx:484-488`）。

### 2.2 创作首页 · 会话流态（`creation-thread-workbench`，`index.tsx:1484-1523`）
- 顶部工具条：镜头时间线轨道（视频消息自动成镜，可跳转）、「画布中继续」、新建、历史（`creation-workspace.tsx:53-148`；工具条经 portal 挂到顶栏 `78,145-147`）。
- 消息流 `CreationMessageView`：用户/助手消息、结果图/视频、思考态、待同步/失败/取消态，操作含重试/重新获取结果/恢复媒体/做变体/转画布/编辑用户消息（`index.tsx:1497-1513`、`creation-workspace-messages.tsx:35,154-184,486-790`）。
- 会话底部 `CreationComposer variant=thread`：模式页签、参考内容轨道（拖拽排序/筛选/替换）、语音、提示词优化、模型、生成设置（比例/分辨率/质量/张数）、时长、流式开关、思考档位、清空、发送带积分报价（`creation-workspace.tsx:208-630,715-962`）。
- 核心价值：**图文/视频/文本三种生成 + 会话历史 + 一键转画布**（`submit` `index.tsx:830-1150`；`continueOnCanvas` `1171-1214`）。

### 2.3 会话历史（`CreationHistoryDrawer`）
- 搜索、按今天/昨天/本周/更早分组、重命名、删除确认、导出 Markdown（`creation-workspace-history.tsx:16-44,45-75,271-331`）；会话存本地 localforage（`creation-conversation-store.ts:58-87`）+ 内存快照（`creation-conversation-snapshot.ts:8-28`）。

### 2.4 灵感大厅（未挂载，功能清单仅供施工参考）
- 模式/来源/分类/浏览范围/排序/关键词筛选 + 分页，收藏/隐藏/恢复、自建/编辑/删除、JSON 导入导出（`pages/inspirations/index.tsx:68-552`）；目录来自静态 JSON + `/public/inspirations/feed`（`services/inspiration-catalog.ts:30-34,100-133`）。

### 2.5 欢迎页（`pages/welcome/index.tsx`）
- 滚动叙事（6 章、视差/视频 reel、静态降级/暂停）、多外观 `look` 切换写 URL query、作品 showcase Tabs、贡献者卡、GitHub/文档链接、`/create` CTA（`index.tsx:35-48,105-270`）。未经 `welcomeEnabled` 则 `location.replace('/')`（`welcome-application.tsx:14-18`）。

### 2.6  disabled 占位识别
- 本次侦察里**未发现「后端未就绪」式的写死 disabled 占位**；现有 `disabled` 都是交互态（生成中/未 hydrate/无内容/超限），例：`creation-workspace.tsx:402,496,527,533,580`、`v0-home-launchpad.tsx:259,348`、`creation-agent-entry.tsx:63`、`inspirations/index.tsx:377`。**新架构的 disabled 占位是新增需求**（见 §6）。

---

## 3. 代码地图（入口 → 组件树 → store → services）

```
router.tsx:143-144 (/、/create) → workspaceRoutePages.create (workspace-route-modules.ts:9)
  → pages/create/index.tsx:132 CreatePage（1559 行，巨型编排）
     ├ 空态 → V0HomeLaunchpad (v0-home-launchpad.tsx:115)
     │    ├ StudioNavigation / HomeGreeting / HomeFooter (components/layout/*, home-*)
     │    ├ PromptInput + ModelPicker + VoiceRecordingButton (shared/third-party + components/)
     │    ├ InspirationDetailModal / InspirationEditorModal (pages/inspirations/*)
     │    └ CreationAgentEntry (creation-agent-entry.tsx:12)
     ├ 会话态 → CreationWorkspaceToolbar / CreationMessageView / CreationComposer
     │         (creation-workspace.tsx:53/208；creation-workspace-messages.tsx:35)
     ├ CreationHistoryDrawer (creation-workspace-history.tsx:45)
     └ AssetLibraryPickerModal (懒加载，index.tsx:86,1535-1556)
```

- 关键纯函数模块：`creation-types.ts`（类型/常量）、`creation-conversations.ts`（会话/任务协调 `newConversation/reconcileCreationTaskMessages/creationShotRail`）、`creation-assets.ts`（附件/上传归一）、`creation-references.ts`（@引用/提示词展开）、`creation-generation-config.ts`、`creation-submit-gate.ts:7`（提交令牌闸门）、`v0-home-launchpad.tsx` 外的灵感：`lib/inspirations/{catalog,daily-order,resolve,source-revisions}.ts`。
- store：`stores/use-creation-preferences-store.ts:80`（模式/图片/视频偏好，localStorage scoped）、`stores/use-inspiration-store.ts:114`（自建/改写/隐藏/收藏，localforage scoped）、`stores/use-home-landing-chrome-store.ts:12`（外壳显隐）。
- services/api 调用：`creation-runtime.ts:1-10` 是 IO 门面（见 §6）；灵感 `services/api/inspiration-feed.ts:51`（`/public/inspirations/feed`）、`services/inspiration-catalog.ts`；欢迎 `services/api/welcome.ts:3`；模型/报价 `services/api/logical-models.ts`（`quoteModel`）。
- 跨域一句带过：转画布依赖 `services/creation-canvas-conversation.ts:16` + canvas store；Agent 卡 `components/creation/creative-agent-cards.tsx` 实为 canvas 侧消费（`components/canvas/canvas-creative-interaction.tsx:15`），不属本域页面 UI。

---

## 4. 外观与交互规格（可测断言）

布局骨架：
- 空态：全屏深色着陆（`v0-home-launchpad.tsx:224` 硬编码 `dark ... bg-black text-zinc-50`），居中 Hero 最大宽 720px、上边距 `mt-16 sm:mt-24`（`:237`），模板区最大宽 1264px 三列网格（`403,442`）。
- 会话态：三段式 `flex flex-col`——toolbar / 可滚动消息区 `creation-thread-scroll` / 底部 composer（`index.tsx:1444,1484-1523`）；`CreationHistoryDrawer` 为侧滑抽屉（`:1525-1534`）。
- 着陆态隐藏全局顶栏/侧栏，会话态恢复（`app-top-nav.tsx:74-80`）。

控件与 token：
- 老项目自有一套 token：`--user-ink`/`--user-ink-muted`/`--user-surface`/`--workspace-accent`/`--creation-text`/`--space-*` 等（`creation-product.css`、`inspirations.css`、`styles/globals.css:829-1094`），且着陆页混用 Tailwind `zinc-*` 硬色（`v0-home-launchpad.tsx:224,251,286`）。
- **新项目映射**：一律用 `web/src/styles.css` 的 `--bc-fg`/`--bc-fg-muted`/`--bc-bg`/`--bc-elevated-bg`/`--bc-control-*`/`--bc-accent*`/`--bc-line*`/`--bc-focus` + 深浅双主题（`theme-provider`），禁用 `--user-*` 第二套主题与 Tailwind 硬编码色；控件映射 `shared/ui`：`button/input/textarea/select/segmented/dialog/dropdown/popover/tooltip/switch/tag/input-number`。

关键交互断言（可测）：
1. 模式切换 video/image/text/agent 时，输入占位与下拉候选随模式变化：`v0-home-launchpad.tsx:268-269,294-317`。
2. 发送按钮 `disabled = busy || !prompt.trim()`；生成中显示 spinner，输入新词后箭头恢复：`creation-workspace.tsx:223,261-267,577-602`。
3. 参考内容上限由模型能力决定，达到上限时「添加更多参考内容」按钮 disabled 且文案给出上限数：`creation-workspace.tsx:270-273,496-501`。
4. 图片张数 = 拆单数，上限按账号并发任务数 clamp：`creation-workspace.tsx:221-227,822-847`。
5. 历史记录按 `updatedAt` 倒序，空会话不进历史：`index.tsx:213-216`。
6. 生成中不可重复提交（令牌闸门只覆盖提交阶段，不覆盖整个生成）：`creation-submit-gate.ts:7-22`、`index.tsx:834-845,941-944`。
7. 着陆/会话切换由是否有消息决定（`isEmpty`），并联动 chrome 显隐：`index.tsx:276-281`。
8. 灵感每日轮换按 `localDayKey()` + `Date.now()`，隔夜回前台重排：`v0-home-launchpad.tsx:171-175`、`inspirations/index.tsx:41-52`。

---

## 5. 新架构落位建议（features/creation 六层）

```
features/creation/
  index.ts       门面：只再导出窄接口（CreatePage 装配所需 props/DTO/常量）
  ui/            LandingHero、PromptComposer、ModeTabs、ReferenceTrack、
                 HistoryDrawer、MessageView、ShotRail、InspirationGallery、
                 InspirationDetail/Editor、WelcomeExperience（仅纯渲染 + hooks）
  hooks/         useCreationSession、useComposerState、useSubmitGate、
                 useTaskRecovery、useInspirationCatalog、useHistoryDrawer
  model/         Conversation/Message/Attachment/Reference/Settings/Inspiration 类型 +
                 纯化简：reconcile 任务消息、reference 展开/裁剪、daily-order、resolve、
                 normalizeDraft、submit-gate（保持纯，不 import React/IO）
  api/           端口（interface + 由 app 注入）：GenerationApi(submit/query/subscribe/cancel/recover)、
                 CatalogApi(inspirations)、WelcomeGate、CanvasHandoff、AssetUpload、ModelCatalog
  messages/      zh-CN.ts / en-US.ts（仅 2 语言，无模块级 translate）
```

- 页面装配（`app/routes/creation-route.tsx` 类）只做编排：路由 + Provider + 布局槽位，禁塞业务规则；`useHomeLandingChromeStore` 这类跨 feature UI 态改用新项目跨 feature UI 态机制（Zustand），不放业务。
- 复用：`shared/ui/*`（见 §4）+ `styles.css` 的 `--bc-*` token + 现有深浅主题；不引入 AntD、不引第二套主题、不迁老 CSS（`creation-product.css`/`v0-home-launchpad.css`/`inspirations.css` 仅作外观参考）。
- 服务端态用 TanStack Query（key 带 scope）：灵感目录、任务订阅；小配置（模式/比例/思考档位）localStorage；会话草稿/灵感叠加层 localforage——三者不互换（对齐 brief §2.4）。
- i18n 文案随 feature 共置，老 `create`/`home`/`account.welcome` 三个 area 合并到 `messages/`，key 语义保留、砍掉 4 语言与 reload。

---

## 6. 后端依赖标注（本次不接线）

生成提交/查询/订阅链路全部走 `creation-runtime.ts:1-10` 门面，底层是 `services/api/generation-task.ts`（`submitBackendGenerationTask:124`、`runBackendGenerationTaskBatch:200`）与 `services/api/task-center.ts`（`createGenerationTask:163`、`subscribeGenerationTasks:393`、`queryGenerationTask:276`、`recoverGenerationTaskMedia:418`），依赖 generation/task/logicalmodel/provider/skills——按 brief §1.4 一律「先 disabled 占位」，对齐 backlog：

| 功能点 | 依赖 | 标注 | 缺口 ID |
| --- | --- | --- | --- |
| 文本/图片/视频生成提交 + 结果 | generation + task + provider + logicalmodel | 先 disabled 占位 + 缺口文案，后端合同到位再接 | **B-03**（generation/logicalmodel/provider 能力包 + `Capabilities`/模型目录）、**B-04**（`POST /tasks` 提交/查询/fingerprint/进度/取消） |
| 生成进度/断线续读/任务订阅 | task + eventbus（SSE changes） | 先 disabled 占位（只读模型也缺） | **B-04**、**B-02**（eventbus/ChangeSource 订阅合同） |
| 模型选择、比例/时长/张数候选、积分报价 | logicalmodel/provider 能力探测（`services/api/logical-models.ts` quoteModel） | 前端先做静态候选外壳并 disabled；候选由后端能力矩阵放开 | **B-03** |
| @技能引用/提示词优化执行 | skills + tools（`services/skill-runtime.ts`、`services/api/skills.ts:listAddedSkills`） | 先 disabled 占位 | **B-05**（skills/tools 能力包）、**B-06** |
| 会话/历史读模型 | 老项目仅本地 localforage（`creation-conversation-store.ts:58-87`），**无服务端会话合同** | 本次纯前端可独立实现本地草稿；若需跨端历史，标注「会话读模型后端合同未定义」，待 B-06 | **B-06**（creation module 缺） |
| 灵感目录/上新（静态 JSON + `/public/inspirations/feed`） | 老项目上新接口存在；新后端 creation module 与 feed 合同未定义 | 静态精选前端可独立实现；feed/收藏同步标注缺口合同 | **B-06**（+ B-03 若上新涉及模型能力，暂无证据） |
| 欢迎页开关 `/public/welcome` | 新后端无该公开接口合同（`services/api/welcome.ts:3`） | 先 disabled/直接进 `/create` 外壳，门禁合同到位再接 | **B-06** |
| 转画布交接（asset handoff） | canvas 三端口 + `Surface=program` 回写 | 本次不接线；画布侧恢复后再开 | **B-01/B-08**（canvas 域缺口，本域仅记依赖，不展开） |
| 素材上传/引用归一 | assets capability（已建） | 端口可复用 assets；新项目需接 wire（`services/file-storage`/`image-storage` 对应能力） | 不新增 ID（assets 已建，见 backlog §2） |

**本项目标注的后端缺口 ID 列表（主）**：B-03、B-04、B-06；**关联（订阅/技能/画布交接）**：B-02、B-05、B-01、B-08。

---

## 7. 风险与避坑

1. **单文件多职能（最高）**：`pages/create/index.tsx` 1559 行把状态机（会话/任务恢复/重试/报价）、IO（localStorage/localforage/fetch/路由）、Zustand 读取、JSX、全局监听揉在一起（`index.tsx:95-130,302-420,830-1150,1442-1559`）。新架构必须按 §5 拆 hooks/model/ui/api，**禁止整文件搬运**。`creation-workspace.tsx`（970 行）同样混了 6 个组件，需逐组件拆。
2. **第二份真源**：灵感数据同时存在 4 处——静态 JSON（manifest/gallery-pool/seedance/haohaoxue/youmind：`services/inspiration-catalog.ts:30-34,152-170`）、`lib/inspirations/catalog.ts` 内置 `curatedInspirations`、`/public/inspirations/feed`、`useInspirationStore` 的 localforage 叠加层（`use-inspiration-store.ts:114-224`）。新架构必须收敛为「后端目录为唯一真源 + 本地只存用户叠加层」的端口语义，否则改一处不生效。
3. **跨域深层 import / 门面破坏**：`creation-runtime.ts:1-10` 直接再导出 canvas/generation/task/skills/services 内部符号；`creation-agent-entry.tsx:7-9` 直接 import `useCanvasStore` 与 user-data-sync；消息视图 direct `services/api/resources`（`creation-workspace-messages.tsx:23`）；`creative-agent-cards.tsx` 被 canvas 组件引用（`canvas-creative-interaction.tsx:15`）。新架构一律走门面边（类型/DTO）或端口边（IO 由 `app/` 注入），禁止 capability 域之间互 import。
4. **孤儿/重复实现**：`CreationInspirationTunnel`（283 行）、`CreationRecentCanvases`（`creation-recent-canvases.tsx`）、`CreationEmptyBanner/Suggest/FeaturedWorks`（`creation-workspace-empty.tsx`）、`InspirationHall`（`pages/inspirations/index.tsx:68`）均无实际挂载点（grep 仅定义/导出/re-export）。**不要迁移这些死代码**，只抄其在用等价物的功能。
5. **第二套主题**：着陆页硬编码 `dark ... bg-black text-zinc-*` + 老 token（`v0-home-launchpad.tsx:224`、`creation-product.css`），与新项目 `styles.css` 双主题 token 冲突；必须重映射到 `--bc-*`，否则深浅切换失效。
6. **i18n 分裂**：老项目 create/home/account 三个 area × 6 语言 + 模块级 `translate()`（`welcome-application.tsx:6,28`）。新项目 2 语言无 reload，文案需共置 feature `messages/`，杜绝 module-level translate。
7. **本地键散落**：思考档位 `localStorage`（`index.tsx:95-114`）、偏好 store（scoped localStorage，`use-creation-preferences-store.ts:37,90`）、会话（localforage，`creation-conversation-store.ts:4`）、灵感（localforage，`use-inspiration-store.ts:16`）、画廊 recent（`creation-inspiration-tunnel.tsx:42`）。施工时明确各自归属层（小配置/大草稿），不要互换。
8. **老项目 inspirations 无路由**：`router.tsx` 中无 `/inspirations`，灵感入口实际内嵌首页画廊；新feature 若要独立灵感页，是**新增编排**而非复刻，需产品确认（标注 `未验证` 是否有隐藏挂载）。

---

## 8. 证据索引（关键 file:line）

| 结论 | 证据 |
| --- | --- |
| `/`、`/create` 路由同页、仅 Auth 守卫 | `web/src/router.tsx:143-144,140`；`routes/workspace-route-modules.ts:9` |
| welcome 独立入口 + `/public/welcome` 门禁 | `main.tsx:17,21-27,34-41`；`welcome-application.tsx:14-18`；`services/api/welcome.ts:3` |
| 创作页默认导出与巨型编排 | `pages/create/index.tsx:132,830-1150,1442-1559` |
| 空/会话两态切换 + chrome 联动 | `index.tsx:276-281,1460-1523`；`stores/use-home-landing-chrome-store.ts:8-15`；`app-top-nav.tsx:74-80` |
| 主输入/模式/模型/灵感画廊 | `v0-home-launchpad.tsx:252-361,291-318,403-489` |
| Composer 控件/发送禁用规则/积分 | `creation-workspace.tsx:208-267,522-602,715-962` |
| 会话历史抽屉 | `creation-workspace-history.tsx:16-44,45-75,271-331` |
| 会话本地持久化 | `services/creation-conversation-store.ts:58-87`；`creation-conversation-snapshot.ts:8-28` |
| 灵感目录/上新数据链 | `services/inspiration-catalog.ts:30-34,100-133,152-170`；`services/api/inspiration-feed.ts:4-26,51-53` |
| 灵感叠加层 store | `stores/use-inspiration-store.ts:114-224` |
| 生成/任务 IO 门面（后端依赖根） | `pages/create/creation-runtime.ts:1-10`；`services/api/generation-task.ts:87,124,200`；`services/api/task-center.ts:163,276,393,418` |
| 提交闸门语义 | `pages/create/creation-submit-gate.ts:7-22` |
| 灵感大厅未挂载 | `pages/inspirations/index.tsx:68,638`（grep 无外部引用） |
| 老 i18n 6 语言 | `i18n/messages/areas/create/index.ts`、`home/index.ts` |
| 老 token/硬编码主题 | `styles/globals.css:829-1094`；`pages/create/creation-product.css`；`v0-home-launchpad.tsx:224` |

> 说明：行号仅作追溯，符号名优先；`未验证` 项：是否存在隐藏的 `/inspirations` 挂载或后端 `/public/welcome`、`/public/inspirations/feed` 在新项目的对应合同（本次只读老项目 + 新项目现状，未验证后端路由实现）。
