# ecommerce 域页面侦察（老项目只读）

> 负责域：老项目 `web/src/pages/ecommerce/`（73 文件）+ ecommerce 相关 services/store ｜ 侦察日期 2026-12-16 ｜ 只读声明：老仓库仅静态阅读，未写/未 build/未跑测试/未 git；本报告只落本文件。
> 路由入口参考 `web/src/router.tsx:145`，Feature 开关 `RequireAuth`（`router.tsx:145`）+ 用户态 `features.ecommerceEnabled`（`stores/use-user-store.ts:48`）。
> 跨域交界：后台配置页 `/admin/ecommerce/*`（`router.tsx:276-286`：`ecommerce-management-page`/`ecommerce-agent-config-page` 等）**归 admin 域**，本报告仅记本域对它的合同依赖，不展开；服务 `ecommerce-categories.ts`/`ecommerce-skills.ts` 命中 `/admin/ecommerce/*`（`services/api/ecommerce-categories.ts:14`、`ecommerce-skills.ts:26`）属后台配置，一句带过。

## 1. 域概览与路由

| 项 | 事实 | 证据 |
| --- | --- | --- |
| 路由 | `/ecommerce`，`<RequireAuth>{deferred(<EcommercePage/>)}</RequireAuth>`，无子路由、无 `RequireFeature` 路由守卫 | `router.tsx:145` |
| 页面组件 | `EcommercePage = workspaceRoutePages.ecommerce`，预加载懒加载指向 `@/pages/ecommerce` | `router.tsx:64`、`routes/workspace-route-modules.ts:10,65` |
| 入口 | `EcommercePage` guest 直接返回 null，按 `scope`（登录用户 id）key 渲染 `EcommerceWorkspace` | `pages/ecommerce/index.tsx:158-161` |
| 页面规模 | `index.tsx` 单文件 2703 行，承载几乎全部编排/状态/JSX；其余 72 文件为组件或纯函数模块 | `index.tsx`（wc -l）；目录 73 文件 |
| 功能开关 | 三档用户 feature flag：`ecommerceEnabled`（主流程）、`ecommerceVideoEnabled`+`videoWorkbenchEnabled`（商品视频入口） | `index.tsx:167-169`；`use-user-store.ts:46-49,67-69` |
| URL 入参 | `?project`/`?focus`/`?canvas`/`?agentNode`/`?imageModel`/`?new`/`?reference[]`——支持从画布 Agent 节点带参考图跳入 | `index.tsx:173-178,203-208`；`738,775` |

页面清单：**只有一个用户主页面** `/ecommerce`（不存在列表页/详情页路由，项目历史全部以页内弹窗呈现）。后台配置页 `/admin/ecommerce/{agent,library,library/skills,library/categories}` 归 admin 域（`router.tsx:276-286`）。

## 2. 用户可见功能清单

### 主路径（Agent 策划流，默认 `creationMode="ai"`）
1. **选创作场景**：网格按钮 6 档场景——白底图/单图/主副图/产品套图/详情图/营销物料，各带张数与素材要求提示（`index.tsx:2484-2493`；`scenes.ts:24-86`）。套图 8 张、详情图 9 张为"需 Agent 策划整套"（`scenes.ts:57,67`）。
2. **上传商品素材**：`ReferenceUploader` 拖拽/粘贴/文件导入，8 类参考角色（主图/细节/SKU/风格/Logo/包装/竞品/模特），上限 `24 - 模特数`（`index.tsx:120-129,2502-2513`）；输入框支持图片粘贴与整框拖拽（`index.tsx:2083-2118`）。"参考方式"面板 product/style/detail 三选（`index.tsx:2520-2523`）。
3. **填需求**：商品名 Input + 快捷短语分组（背景/光线/构图/风格/叙事等，场景相关）+ 自由 prompt（`index.tsx:2516-2546`；`scenes.ts:18-22`）。
4. **选投放平台/语言/地区**：点开弹出层市场选择器 `CommerceMarketPicker`，38 个平台（淘宝→TikTok Shop→Amazon…）+ 12 种语言（`index.tsx:2547-2557,2628-2638`；`catalog.ts:1-38,104-117`）。
5. **选模型与生成参数**：`CommerceModelSettings` 生图模型、比例（自动/常用比）、清晰度、张数（1-30）、有/无文字、模特开关（`index.tsx:2558-2568`；`catalog.ts:159-216`）。
6. **文案与视觉创意项**：`CreativeOptionsPanel`（文案调性/字体/色彩节奏/信息密度/版式，`services/api/ecommerce.ts:18-33`）。
7. **确认生成配置**：`AppModal` 汇总 9 项配置 + 预估积分 + "下次不再弹出"勾选（`index.tsx:2651-2687`）。
8. **四套视觉方向推荐**：提交后创建生成任务做商品识别+方向推荐，完成后弹 `CommerceStylePicker` / 内联 `CommerceDirectionCards` 选 1 套（`index.tsx:2190-2201,2642-2650`）。可"跳过选方向"直接策划（`2595-2600`）。
9. **审阅图片方案**：`<details>` 折叠区展示商品分析摘要、参考图分析、事实待确认项（`CommerceFactReview`  revised/exclude）、"生成后请核对"清单、逐张可编辑 prompt/copy/类型/模型/排序/取消/重试/删除/添加（`index.tsx:2264-2368`）。
10. **生成图片**：`startGeneration` 逐张提交（带配额与幂等键），作品区显示进行中/完成/失败筛选与进度（`index.tsx:2370-2379`；`output-gallery.tsx:19-25`）。
11. **交付/导出**：本轮全部完成后集中出现——ZIP 导出、拼长图、做成商品视频（跳 `/toolbox/video?ref=`）、推荐下一组、去资产库（`index.tsx:2204-2230`）。导出实现单图 Blob/服务器流式 ZIP/长图 canvas 拼合（`export.ts:22-68,119-166`）。

### 边缘/辅助功能（主路径外）
- **保存草稿** / **新建项目** / **历史项目弹窗** `EcommerceProjectHistory`（分页加载、删除）/ 紧凑历史 `CompactEcommerceHistory`（`index.tsx:2451-2470,2615-2627`）。
- **商品视频入口**：仅 `ecommerceVideoEnabled && videoWorkbenchEnabled` 双开才出现（`index.tsx:2141-2143,2442-2449`）。
- **失败可重试**：缓存/下载/保存失败各有 `role="alert"` + 重试按钮（`index.tsx:2167-2177,2241-2252`）。
- **营销物料配置** `MarketingMaterialPicker`（比例槽位，营销场景才出现，`index.tsx:2494-2499,2639-2641`）。
- **跨画布带入参考图与模型**：`?canvas`/`?agentNode`/`?reference`/`?imageModel` 用于画布 Agent 节点跳入（`index.tsx:173-176,203-235`）——端口边，见 §5。

## 3. 代码地图

```
router.tsx:145 ──▶ routes/workspace-route-modules.ts:10 ──▶ pages/ecommerce/index.tsx
                                                              │ EcommercePage:158 → EcommerceWorkspace:163
   ┌──────────────────────────┬───────────────────────────┬──────────────────────────────┐
   ▼ 组件（ui）               ▼ 纯函数/模型（model）      ▼ 状态/会话                    ▼ services/api
 output-gallery.tsx:27        flow.ts:63 resolveCommerceFlow   services/ecommerce-session.ts  services/api/ecommerce.ts
  ├ result-gallery.tsx        planner.ts:1（602 行策划提示词）  :30/:44/:89/:185 checkpoint  :241-316 CRUD+方向+rounds
  ├ result-image.tsx          workflow.ts:1（496 行生成参数）  createEcommerceSession:185    ecommerce-knowledge.ts:45-60
 commerce-prompt-composer     catalog.ts:1 平台/语言/比例          localforage + localStorage    ecommerce-categories.ts:14(admin)
 commerce-model-settings      scenes.ts:24 / type-config.ts:3  useConfigStore / useUserStore  generation-task.ts:1
 market-picker/style-picker   export.ts:22/119/143             （feature 外部，端口边）       task-center.ts:163/221/276/393/409
 direction-cards/reference-   direct-plan.ts / continuation.ts   workspace-route-modules         logical-models.ts quoteModel
 uploader/fact-review/...     image-transfer / reference-plan                                  workbench.ts / resources.ts
 project-history/compact-      canvas-arrange/snap/layout（画布残留，见 §7）
 history/flow-steps/agent-feed
```

- 入口→组件树：`index.tsx:2383-2688` 为唯一 JSX 根：`WorkspacePage > .ecs-shell > [EcommerceOutputGallery | aside.ecs-composer]`，外加 4 个弹窗/抽屉（历史 ×2、市场、物料、风格、确认窗）。
- 关键 store：`useUserStore`（feature flags/昵称）、`useConfigStore`（模型能力与选择）、`useAssetStore`（导出取图），其余为会话层自建 Map（`ecommerce-session.ts:19-24,182-183`）。
- services 读模型：`services/api/ecommerce.ts` 定义全部 DTO（`EcommerceDraft`/`EcommercePlan`/`EcommerceProject`/`EcommerceRound` 等，`3-177`）与 `/ecommerce/*` 端点；知识/编排/分析模型来自 `ecommerce-knowledge.ts`、`admin-models.ts:42`。
- 边缘页一句话：能力声明/提示词构造集中在 `planner.ts`、`workflow.ts`、`platform-style.ts`、`type-config.ts`、`reference-*.ts`；画布态残留 `result-canvas.tsx`、`canvas-arrange*.ts`、`canvas-snap.ts`、`use-result-node-drag.ts`（无主路径引用，见 §7）。

## 4. 外观与交互规格（可测断言）

**布局骨架**
- A1：`WorkspacePage fluid scroll={false}` 铺满；根 `.ecs-shell` 为作品区（左/主）+ 创作面板（右 `aside.ecs-composer`，aria-label"电商创作面板"）两栏（`index.tsx:2384,2434`）。
- A2：窄屏 `data-mobile-view`，`SegmentedControl` 切"创作 / 作品"，`activeImages` 时 tab 显示"作品 · N"（`index.tsx:2385-2397`）。
- A3：面板内用 `ComposerBlock`（标题 h3 + 可选 hint，细分隔线、不套卡片）分区：做什么 → 商品素材 → prompt → 投放平台 → 模型 → 文案视觉（`index.tsx:2692-2700,2484-2571`）。
- A4：作品区顶为 `CommerceFlowSteps` 五步圆点/进度（准备素材→选视觉方向→确认方案→生成图片→导出交付），直出模式只有三步（material/generate/deliver）；`status ∈ done|current|todo`，运行中步 `running=true` 显示 spinner（`flow.tsx:7,63-76`；`index.tsx:2234-2237`）。
- A5：作品为空显示 `.commerce-output-empty`：图标 + "这一轮的方案和作品会出现在这里" + nextStep 文案；有 stage 时让位给状态区（`output-gallery.tsx:169-178`）。

**卡片/素材区**
- A6：作品卡含缩略图（可预览，`AppModal width=min(1120px,100vw-32px)`）、状态筛选（全部/进行中/已完成/失败）、勾选框、单张下载/移除（`output-gallery.tsx:145-160,311-348`）；当前批次与"之前的作品"分组 + "加载更早的作品"（`191-205`）。
- A7：场景按钮 `aria-pressed` 标记选中；物料配置行 `aria-haspopup="dialog"`（`index.tsx:2487,2495`）。

**表单/弹窗**
- A8：所有输入控件用 AntD `Input`/`Input.TextArea autoSize`/`Select size="small"`/`Button`/`AppModal`/`AntTooltip`（`index.tsx:2,2307,2347,2651`）——新项目统一映射 `shared/ui` + token（见 §5）。
- A9：顶部图标按钮（保存/历史/新建）带 `AntTooltip` + `sr-only` 文案；disabled 规则：保存禁用当 busy/uploading/restoring/未 hydrate，新建还需 `ecommerceEnabled` 且无在生成图（`index.tsx:2451-2470`）。
- A10：确认窗 9 项配置 key-value 网格 + "下次不再弹出" + 预估积分，主按钮文案随动作变（确认并出图/策划/开始）（`index.tsx:2651-2687`）。

**交互规则**
- A11：Enter 发送、Shift+Enter 换行、输入法组字期间回车不上屏；输入框内粘贴文字按文字、纯图片按商品图上传；整框可拖拽图片（`index.tsx:2068-2118`）。
- A12：发送后立即清空输入框，只有未被受理（校验失败/提交失败）且用户未再改动才恢复（`index.tsx:2016-2017,244-245`）。
- A13：feature 关闭时常驻提示"电商创作暂未开放。历史方案和作品仍可查看与下载。"，而非隐藏整页（`index.tsx:2478-2482`）。
- A14：后台模型配置问题常驻在按钮上方 `role="alert"`，不逐次弹 toast（`index.tsx:2573-2577`）。
- A15：事实待确认项可"修正"（reviseFacts）或"排除"（excludeCommerceFacts），排除只作用于受影响页面而不阻断整套（`index.tsx:2283-2290,1422`）。

## 5. 新架构落位建议

映射到新 feature `ecommerce`（域不变量：**一个商品/营销活动的资产流**），六层切分：

- **ui/**：`index.tsx` 拆为瘦页面装配（只编排 `WorkspacePage` 槽位 + Provider）+ `ui/composer/*`（场景网格、素材区、prompt、市场、模型、创意项、`ComposerBlock`）+ `ui/gallery/*`（`EcommerceOutputGallery`、卡片、筛选、预览、空态）+ `ui/dialogs/*`（历史、物料、风格、确认窗）+ `ui/flow-steps`。**一文件一职能**，禁把 IO/状态仓/z.object/文案表塞进 JSX。
- **model/**：从 `services/api/ecommerce.ts` 抽纯 DTO/类型（`EcommerceDraft`/`EcommercePlan`/`EcommerceProject`/`EcommerceRound`/`EcommerceReferenceRole`/`EcommerceCreativeOptions`）+ `flow.ts`/`scenes.ts`/`catalog.ts`/`type-config.ts` 的纯函数（枚举、比例解析、`resolveCommerceFlow`、校验），保持不 import React/ui/hooks/api。
- **api/（端口边）**：声明 ecommerce 读模型端口——`projects` CRUD/rounds、`creative-directions` 推荐与选择、`skills/prompt`、知识读；wire 适配 `services/api`（参照 canvas.ts 合同范式），`http` 单门面解信封、按 `reason` 分支。生成/任务相关**不进 ecommerce/api**，走端口注入（见 §6）。
- **hooks/**：会话恢复、提交锁、上传队列、报价等待等交互态（从 index.tsx 的 `useRef/useState` 群抽出）。服务端态用 TanStack Query（key 带 scope），跨 feature UI 态用 Zustand，草稿大对象用 localforage——三者不互换。
- **messages/**：全部中文文案共置 `messages/{zh-CN,en-US}.ts`（场景名、平台/语言标签、进度文案、错误/空态），禁模块级 `translate()`；新项目 2 语言无 reload，**不迁移老项目 12 语言 + 平台/语言选择是业务数据非 i18n**（`catalog.ts:68-81,104-117` 作为"投放目标市场"字段保留在 model）。
- **index.ts**：门面只再导出窄接口（页面组件 + 少量类型/DTO），禁跨域 ui 直接 import。

**复用 shared/ui + token**：AntD `Input/TextArea/Select/Button/Tooltip/Modal` → `shared/ui` 的 input/textarea/select/button/tooltip/dialog；`SegmentedControl`→segmented；`AppModal`→dialog；`AntTooltip`→tooltip；`Checkbox`→checkbox；`RollingCreditAmount`/`CreditStar` 保留为 ecommerce ui 展示件但用 token 配色。深浅双主题走 `styles.css` token，**禁引入 AntD 与 `ecommerce/*.css`（studio/workspace/agent-theme/composer 共 5 份样式，见 §7）**。

**与 agent 面板是端口边（app 注入适配器）**：老页用自建 `agent-feed.tsx`/无共享 Agent UI，只经 URL `?agentNode`/`?reference` 与画布互通（`index.tsx:176,203-208`）；新架构 ecommerce 不复制消息列表/输入器/历史/队列，而在模块声明"创意方向推荐/策划/生图"的调用端口，`app/` 注入 agent 域适配器（M1 前置，backlog §2）。`useCommerceAdminModels` 读的 `getCommerceAgentSetting`（`admin-models.ts:3,42`）是后台配置合同，归 admin 域提供，ecommerce 经端口只读消费。

**页面装配只做编排**：`router` 加 `/ecommerce` 路由（RequireAuth）+ `<EcommerceProvider scope>`；布局槽位放作品区/面板；业务规则全在 hooks/model/api。

## 6. 后端依赖标注（本次不接线）

对齐 backlog `docs/build/frontend-migration-backlog-2026-12-16.md` §3 的 B-01~B-08；ecommerce 迁移阶段 M4，主依赖 **B-03/B-04/B-05**，并受 **B-06**（无 `modules/ecommerce`）总闸约束（`backlog:46,72`）。

| 功能点 | 依赖判定 | 对应缺口 |
| --- | --- | --- |
| 平台/场景/语言/比例/文案视觉等静态枚举、表单、校验、空态、进度条、导出（前端 canvas 拼图/Blob） | 纯前端可独立实现（数据来自 model/messages，不需后端） | — |
| 商品项目 CRUD / 草稿保存 / 历史轮次（rounds 分页、图片 patch） | **需后端合同**：`/ecommerce/projects[/:id][/rounds...]` 读模型缺（新后端无此 module） | **B-06**（前端先 disabled 占位 + 缺口文案） |
| 四套视觉方向推荐 / 选择（含阶段模型由后台指定） | **先 disabled 占位**：走 generation/task 分析任务（`createGenerationTask` `index.tsx:1182`；`/ecommerce/creative-directions` `ecommerce.ts:289,314`） | **B-03 + B-04 + B-06**（模型目录/能力探测、task 提交查询、无 module） |
| 隐藏策划→逐张生图/重试/取消/进度订阅/媒体恢复 | **先 disabled 占位**：`prepareBackendGenerationTask`+`task-center`/`generation-task`（`index.tsx:24-26,1169,1182`） | **B-04 + B-05 + B-06 + B-08**（task 能力、generation 读出口、结果回填形状） |
| 尺码候选/比例/时长/数量、提交前能力约束（模型 profile） | **先 disabled 占位**：`modelCapabilityConfigFor`/`quoteModel`（`index.tsx:221-233,26`） | **B-03** |
| 技能 prompt 注入（skillIds） | **先 disabled 占位**：`/ecommerce/skills/prompt`（`ecommerce.ts:283`） | **B-05 + B-06** |
| 知识库/品类/编排读模型（方向的知识约束） | **先占位**：`/ecommerce/knowledge/*`、`/admin/ecommerce/categories`（`ecommerce-knowledge.ts:45-60`、`ecommerce-categories.ts:14`）；后台配置归 admin 域 | **B-06**（合同缺，后端无 module） |
| 导出 ZIP 服务器流式下载 `/ecommerce/download` | 单图/长图纯前端可做；服务器 ZIP 流式需合同 | **B-06**（先保留前端 ZIP 路径，服务端流待合同） |
| 商品视频跳 `/toolbox/video?ref=` | 跨域跳 workbench，端口边（路由跳转 app 注入），依赖视频生成 | **B-04 + B-06**（先 disabled 入口） |

**总策略**：M4 前 ecommerce 前端先做外壳 + disabled 占位 + 缺口文案；不设计本地假数据提交链路（canvas dev mock 不推广）。后端合同到位（B-03/B-04/B-05/B-06/B-08）再逐项放开。

## 7. 风险与避坑

1. **一文件多职能（最高危）**：`index.tsx` 2703 行同时含 IO（fetch/导航/localStorage）、全局监听（`commerce-download-error` `index.tsx:343-352`）、状态仓创建（`createEcommerceSession` `179`）、校验（`1120-1148`）、文案表（散落中文字符串）——新架构按 §2.2 拆，禁止照搬。
2. **第二份真源（会话层）**：`services/ecommerce-session.ts` 用多个模块级 `Map`（workspaces/versions/writes/listeners/smallValues/sessions/projectSessions，`19-24,182-183`）+ localforage `ecommerce-workspace` + localStorage 方向预览/任务回执（`index.tsx:268-269,1184-1185`）镜像服务端项目；与服务端 `draftJson`/`planJson`/rounds（`ecommerce.ts:152-176,257-266`）并存，"本地缓存 vs 服务端合同"双权威。新架构用 TanStack Query 服务端态 + localforage 仅草稿大对象 + localStorage 仅小配置，明确单向真源。
3. **第二份真源（孤立组件）**：`result-canvas.tsx`(875 行)、`agent-feed.tsx`(165)、`task-queue.tsx`(146) 全项目无外部引用（`grep EcommerceResultCanvas/EcommerceAgentFeed/EcommerceTaskQueue` 无命中），`generation-confirmation.tsx` 的 `GenerationConfirmation` 亦未被 import（确认窗内联在 `index.tsx:2651`）——老项目存在"未接线的第二套结果/面板/确认 UI"，复刻时只认主路径，勿把这些当规格。
4. **5 份自建 CSS**：`workspace.css`/`studio.css`/`interaction.css`/`agent-theme.css`/`composer.css`（`index.tsx:113-117`，合计数千行）+ `output-gallery.css`/`market-picker.css` 等——新项目一律映射 `shared/ui` + token + 深浅双主题，禁搬样式、禁第二套主题 store。
5. **AntD + 自建 UI 混用**：同页 AntD `App/Button/Input/Select` 与 `AntTooltip`/`SegmentedControl`/`AppModal` 自建封装并存（`index.tsx:2,5-8`）→ 统一 shared/ui 原语。
6. **深层跨域 import**：`result-canvas.tsx:6-9` 直 import `@/components/canvas/*`、`@/lib/canvas/*`，`index.tsx` 直 import `@/services/api/*`/`@/stores/*`/`@/services/project-asset-sync`——新架构 ui 禁跨域 ui、禁直接 services/api，统一门面边/端口边。
7. **12 语言 + reload**：`catalog.ts:68-81,104-117` 平台市场语言 12 项与 UI i18n 混淆；新项目 UI 文案 2 语言无 reload，目标市场语言作为业务字段保留在 model，勿当 i18n locale 迁移。
8. **scope/会话失效保护复杂**：`isTrackedSessionScopeCurrent`/`EcommerceSessionDependencies`（`index.tsx:153-156`、`ecommerce-session.ts:166-203`）大量账号切换/重登录防护——新架构用统一 identity 端口 + Query key scope 表达，勿复制 Map 锁。

## 8. 证据索引

- `router.tsx:145` — `/ecommerce` 路由 + RequireAuth；`router.tsx:64`、`routes/workspace-route-modules.ts:10` — 入口映射。
- `pages/ecommerce/index.tsx:158-163`（入口/Workspace）、`163-118`（imports）、`2119-2139`（flowSteps/nextStep）、`2160-2381`（stagePanel 审阅/交付）、`2383-2688`（主 JSX）、`2692-2700`（ComposerBlock）。
- `index.tsx:1120-1148,1156-1209,1225-1319`（校验/方向推荐/选方向/策划提交）、`2031-2118`（确认/输入交互）、`343-352`（全局监听）。
- `flow.ts:5-77`（五步/三步流程）、`scenes.ts:24-92`（6 场景）、`catalog.ts:1-117`（平台/语言/比例）、`type-config.ts:3-26`（图片类型校验）、`export.ts:22-166`（导出）。
- `services/api/ecommerce.ts:3-177`（DTO）、`241-316`（CRUD/方向/rounds）；`services/ecommerce-session.ts:19-24,89-107,182-252`（会话/缓存真源）；`services/api/ecommerce-knowledge.ts:45-60`、`ecommerce-categories.ts:14`、`ecommerce-skills.ts:26`（知识/后台合同）；`services/api/task-center.ts:163/276/393/409`、`generation-task.ts`、`logical-models.ts`（生成/任务/报价，缺口依赖）。
- `admin-models.ts:42-73`（后台分析模型读取，admin 域交界）；`output-gallery.tsx:19-25,134-208,311-348`（作品区/空态/卡片）。
- 孤立组件证据：`result-canvas.tsx`、`agent-feed.tsx`、`task-queue.tsx`、`generation-confirmation.tsx` 无外部 import（grep 符号名验证）。
