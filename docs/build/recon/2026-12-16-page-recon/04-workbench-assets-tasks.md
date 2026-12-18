# workbench / assets / tasks 三域页面侦察（老项目只读）

> 负责域：`workbench`（工具型生成）+ `assets`（资源唯一标识与引用归一）+ `tasks`（异步任务生命周期）；侦察日期 2026-12-16。
> 只读声明：全程静态阅读 `F:\Trae projects\open-ai-canvas-pr3`，未写、未 install、未 build、未跑测试、未 git 操作；新仓库只写本文件。证据 `file:line`，行号仅供追溯、符号名优先。
> 三域在同一份报告里按 8 节模板分节；每节内分 `A. workbench` / `B. assets` / `C. tasks` 三小节。跨域交界只记"本域需要什么合同"，一句话带过。

---

## 1. 域概览与路由

### A. workbench（feature `workbench`）
- 路由：`/toolbox/image`（`router.tsx:147-153`，`RequireAuth` + `RequireFeature feature="imageWorkbenchEnabled"`）、`/toolbox/video`（`router.tsx:154-161`，开关 `videoWorkbenchEnabled`）。
- 入口映射：`routes/workspace-route-modules.ts:11-12` → `image-workbench-route.tsx:1-5`（`WorkbenchPage kind="image"`）/ `video-workbench-page.tsx:1-5`（`kind="video"`），二者复用同一 `WorkbenchPage({kind})`（`image-workbench-page.tsx:151`）。
- 开关来源：`useUserStore.features.imageWorkbenchEnabled / videoWorkbenchEnabled`（`image-workbench-page.tsx:157,1360`）；`makeVideo` 动作也受 `videoWorkbenchEnabled` 约束（`:1257,:1312`）。
- 页面族：13 文件（`pages/workbench/`），核心为单页双壳 + 画廊弹层。

### B. assets（feature `assets`，横切）
- 路由：`/assets`（`router.tsx:170`，`RequireAuth`，**无** feature 开关）；外部源页 `/plugins/eagle`（`router.tsx:181-188`，开关 `pluginCenterEnabled`，归 assets 消费，一句话：素材源归 assets）。
- 入口映射：`workspace-route-modules.ts:6`（`@/pages/assets` → `assets/index.tsx:117` `AssetsPage`）、`:22`（`@/pages/plugins/eagle` → `eagle.tsx:19`）。
- 页族：`assets/` 10 文件 + `components/assets/` 4 文件 + `services/file-storage.ts` + `stores/use-asset-store.ts` + `services/user-data.ts`/`user-data-sync`（远端同步）。

### C. tasks（feature `tasks`）
- 路由：`/tasks`（`router.tsx:162-169`，`RequireAuth` + `RequireFeature feature="taskCenterEnabled"`）。
- 入口映射：`workspace-route-modules.ts:23` → `pages/tasks/index.tsx:82` `TasksPage`。
- 页族：`tasks/` 11 文件；依赖 `services/api/task-center.ts`（`GenerationTask`/`TaskLog` 合同，`task-center.ts:24-91`）、`services/task-media-sync.ts`。

---

## 2. 用户可见功能清单

### A. workbench
主路径（图片/视频共用一页，按 `kind` 分支）：
- **场景库**：顶部"出品场景"当前项 + 常用场景 chips（`workbench-composer.tsx:62-125`）；"全部场景"打开 `SceneLibraryModal`——左侧分类 rail（含计数）、电商场景细分 facet chips、搜索、卡片网格、自由创作卡、选中态（`workbench-scene-library.tsx:64-177`）。分类/快捷/色调规则在 `workbench-presets.ts:94-154`（`filterWorkbenchTools`/`workbenchPageCategories`/`workbenchQuickTools`/`workbenchSceneTone`）。
- **参考素材**：多槽位（`inputContract.slots`，必填/可选 + min/max + 媒体类型），拖拽、粘贴截图、点击上传、从素材库选择；上传进度环；视频图片可设"首帧/尾帧/参考"且首/尾唯一（`image-workbench-page.tsx:727-842,116-131`；`workbench-composer.tsx:127-345`）。
- **画面描述**：带 @ 素材引用的 textarea、字数上限（图 32000/视频 8000，`:230`）、场景预设模板 chips（替换/追加确认 Modal，`:720-725,1633-1653`）、灵感词组分类 tabs（背景/光线/构图/风格 或 运镜/节奏/光影/氛围，`workbench-presets.ts:51-64`）。
- **模型与规格**：`ModelPicker` + 图片尺寸/画质/分辨率 `ImageSizePicker`，视频时长/画幅/清晰度 `ChoiceChips` + 生成音频/水印 `SwitchRow`（`image-workbench-page.tsx:1363-1540`）。
- **生成数量**：全站四格 stepper `[1][2][3][4▲▼]`，上限受"单次张数 × 账号并发"约束；图片宫格上限 12、视频 8（`workbench-composer.tsx:497-571`；`workbench-batches.ts:7-36`）。
- **积分预估**：按拆分后的每个任务分别报价再求和，展示"预计/预估 N 积分 / 按实际用量结算 / 报价暂不可用"（`image-workbench-page.tsx:340-398,1334-1342`）。
- **提交**：冻结 `BatchRequest`，按 plan 拆任务；两条路由 `route:"workbench"`（`createWorkbenchTask`）或 `route:"tasks"`（`prepareBackendGenerationTask`+`createGenerationTask`），按 logicalModelId/系统渠道判定（`:915-1008,944-947`）。
- **作品画廊**：按批次分组卡片，状态筛选（全部/进行中/已完成/失败）、搜索、刷新、顶 100 提示；卡片操作 复用参数/复制提示词/下载全部/更多（取消未完成、重试失败、继续提交剩余、移除记录）；tile 含完成图、生成中进度、失败重试、加载骨架、未提交（`workbench-gallery.tsx:241-499`）。
- **查看器**：大图/播放、下载、用作参考图、做成视频（跳 `/toolbox/video?ref=`）、复用参数（`workbench-viewer.tsx` 按钮见 `:206-222`；跳转 `:1235-1238`）。
边缘功能：切号时详情队列清空（`:491-497`）；页面隐藏降频轮询；图片"做成视频"带着 resourceId 交接（`:844-859`）。

### B. assets
主路径：
- **素材库**：`PageHeader` + 存储用量条 + 新建/批量上传/ARK/更多；（顶部）搜索、网格密度、批量选择开关（`assets/index.tsx:662-773`）。
- **左侧筛选**：类型（text/image/video/audio/model/entity）、业务分类、我的文件夹（新建/重命名/删除/移动）、回收站入口（`:776-902`）。
- **素材网格**：卡片（图片/视频/音频/文本/3D/角色 封面、选中态、Shift 连选、卡片菜单：编辑/复制/下载/移动到分类/移入回收站/彻底删除），密度 6/8/10（`asset-library-cards.tsx:39-124`；`asset-grid-density.ts:4-35`；`asset-library-selection.ts:1-6`）。
- **素材档案抽屉**：类型化预览（图片放大缩放、视频/音频播放、3D 占位、角色卡只读）、标签、方舟认证区、规格 facts、所属项目、复制/下载（`asset-library-panels.tsx:249-363,448-505,507-538`）。
- **新建/编辑表单**：类型、分类（ARK 分类锁定）、标题、封面、标签、方舟素材 ID（`^asset-...` 校验）、来源、备注、文本正文或图片上传 + 右侧预览 + 上传进度（`assets/index.tsx:995-1142`）。
- **批量上传弹窗**：分类/文件夹/标签预选 + 拖拽多选 + 每项进度/状态 + 4 并发上传 + 失败重试（`asset-batch-upload-modal.tsx:16-219`）。
- **ARK 认证**：认证类型 real/virtual（Segmented）、素材组选择/虚拟组就地新建、大小/已认证/云端校验、提交审核、管理入口（`ark-certify-modal.tsx:25-181`）；概览轮询 60s，processing 时降为 30s（`assets/index.tsx:135-145`）。
- **存储用量**：用量/总额进度条、状态文案、扩容入口（`asset-storage-usage.tsx:11-63`）。
- **导入导出**：导出全部/导出所选为 zip（`app:"yingce",version:1` manifest + 媒体打包）、导入 zip（去 id/时间戳/方舟认证）、上传 3D 模型、跳转 Eagle（`assets/index.tsx:522-565`；`asset-transfer.ts:14-93`）。
- **回收站**：保留期提示、还原、彻底删除、清空（`assets/index.tsx:674-700,875-901,592-618`）。
边缘功能：远端分页 + 本地 localForage 回退的双数据源切换（`assets/index.tsx:204-235`）；远端/本地元数据冲突时以新版本刷新后再编辑（`:338-375`）。

### C. tasks
主路径：
- **任务中心**：`PageHeader` + 新建任务；第一行 状态筛选（全部/进行中/已完成/失败，带计数）+ 按画布分组 Switch + 列表/网格 Segmented；第二行 搜索 + 画布/类型/模型筛选（`tasks/index.tsx:486-579`；`task-status-filter.tsx:8-36`）。
- **任务列表行**：缩略图、标题、状态胶囊、类型/模型/所属画布、进度条（仅进行中且支持进度）、失败原因、时间、积分、重试/详情（`task-list-row.tsx:18-146`）。
- **任务网格卡**：封面叠状态胶囊、底部进度、失败原因 + 重试、整卡点击详情（`task-grid-card.tsx:14-83`）。
- **按画布分组头**：标题 + 进行中/失败/成功小计 + 组内重试失败（`task-group-header.tsx:9-45`）。
- **任务详情弹窗**：左右两栏 —— 左：失败告警、进度条、结果画廊（大图+缩略切换）、提示词+复制、运行日志；右：任务信息、参数、原始结果折叠；底栏：任务 ID 复制、导出诊断、查询上游、重试/恢复媒体、关闭（`task-detail-modal.tsx:34-313`）。
- **新建任务**：类型 operation 下拉、提示词、画布、模型（`tasks/index.tsx:628-643,420-466`）。
- **媒体同步**：详情内"媒体云同步"——三级规则（项目/画布/单图）开关、本机缓存 vs 云端副本状态、补传、删除副本、开启前容量预估 + 确认（`task-media-sync.tsx:33-310`；`services/task-media-sync.ts:106-243`）。
- **动作**：重试/恢复媒体/查询上游 provider、完成的画布任务回填 store（`tasks/index.tsx:368-418,263-289`）。
边缘功能：轮询 10s（有活动）/60s（无活动），页面隐藏降为 60s，visibilitychange 立即拉取（`:338-366`）；切号清空全部页面私有态（`:223-234`）；会话 scope 竞态丢弃旧回调（`task-session-scope.ts:8-10`）。

---

## 3. 代码地图（入口 → 组件树 → store → services）

### A. workbench
```
routes/workspace-route-modules.ts:11-12
 → pages/workbench/image-workbench-route.tsx / video-workbench-page.tsx
 → image-workbench-page.tsx:151 WorkbenchPage  [单文件 ~1664 行，多职能反例]
   ├─ workbench-composer.tsx  SceneSection/ReferenceSection/PromptSection/ChoiceChips/CountStepper/ComposerFooter/SceneGlyph
   ├─ workbench-gallery.tsx   WorkbenchGallery/BatchCard/OutputTile/ProgressTile/FailedTile
   ├─ workbench-scene-library.tsx  SceneLibraryModal
   ├─ workbench-viewer.tsx  WorkbenchViewer
   ├─ workbench-asset-picker.tsx  WorkbenchAssetPicker → components/assets/asset-library-picker-modal.tsx（门面边消费 assets）
   └─ workbench-presets.ts / workbench-catalog.ts / workbench-batches.ts / workbench-input.ts（纯函数层）
store: use-creation-preferences-store（记忆参数）、use-config-store（模型配置）、use-user-store（features/limits）——均本域外，需经门面/端口
services: api/workbench.ts（/workbench/tools、/workbench/tasks、createWorkbenchTask）、api/task-center.ts（create/query/cancel/retry）、api/generation-task.ts + api/logical-models.ts（报价/路由）、api/resources.ts（上传/访问）
```
关键：核心页 `WorkbenchPage` 一个文件同时含 IO（轮询/详情并发/上传）、状态仓、业务逻辑、JSX、文案——新架构必须拆（`image-workbench-page.tsx:151-1656`）。

### B. assets
```
routes/workspace-route-modules.ts:6 → pages/assets/index.tsx:117 AssetsPage [~1262 行多职能]
 ├─ asset-library-panels.tsx  AssetFilterGroup/AssetsBatchBar/AssetsEmptyState/AssetDrawer/ArkArchiveSection/AssetImageZoom
 ├─ asset-library-cards.tsx  AssetCard/AssetCover/ArkCoverBadge/TextCover/ModelCover/AudioWaveCover
 ├─ asset-batch-upload-modal.tsx / ark-certify-modal.tsx / asset-storage-usage.tsx
 ├─ asset-library-format.ts（format/summary/count/icons）、asset-grid-density.ts、asset-library-selection.ts、asset-transfer.ts
 └─ components/assets/{asset-library-card,asset-rich-cover,asset-library-picker-modal,asset-rich-cover}（可复用展示件）
store: stores/use-asset-store.ts（zustand+persist(localForage)，AssetKind 6 类、ARK 认证、生成资产去重/跨 realm 锁、引用清理）
services: services/file-storage.ts（uploadMediaFile/本地降级/缓存/清理）+ services/image-storage.ts + services/api/user-data.ts + services/user-data-sync.ts（远端分页/同步）+ services/api/ark-portraits.ts + services/ark-asset-upload.ts
跨域一句：Eagle 页 `plugins/eagle.tsx:19-355` 经 `lib/plugins/builtin/eagle` + `usePluginStore` 提供 ExternalAssetFolder/Item，本域以"外部源"消费，不展开 plugin 域。
```

### C. tasks
```
routes/workspace-route-modules.ts:23 → pages/tasks/index.tsx:82 TasksPage [~760 行多职能]
 ├─ task-status-filter.tsx / task-list-row.tsx / task-grid-card.tsx / task-group-header.tsx
 ├─ task-detail-modal.tsx（TaskDetailContent/TaskResultGallery）
 ├─ task-media-sync.tsx → services/task-media-sync.ts（createTaskMediaSyncClient）
 └─ task-shared.tsx（tone/状态胶囊/billing/模型名/isTaskFailed）、task-session-scope.ts、task-video-thumbnail.tsx
store: stores/canvas/use-canvas-store.ts（projects，用于分组/回填）、use-config-store/use-user-store（features）
services: api/task-center.ts（list/query/create/retry/recover/logs/queryProvider；GenerationTask 合同 :24-91）、services/generation-completion-tracker.ts（状态观察）、lib/canvas/canvas-generation-task-sync.ts（回填）
跨域一句：完成态需 `Surface=program` 回填到 canvas 节点（B-08），本域只产出回填事件/数据，不展开 canvas 域。
```

---

## 4. 外观与交互规格（可测断言）

### A. workbench
- 骨架：`.wb-shell` 两栏 `grid-template-columns: minmax(360px,400px) minmax(0,1fr)`（`workbench.css:49-51`）；左 `.wb-composer`（创作）、右 `.wb-gallery`（作品）。
- 移动端：`data-mobile-tab=compose|gallery` 的 `SegmentedControl` 两页签切换（`image-workbench-page.tsx:1430-1442`）；窄屏只显示一栏。
- 场景：常用 chips `aria-pressed` 标记当前（`workbench-composer.tsx:114-121`）；场景库 modal 宽 `min(1120px, calc(100vw - 32px))`、closable=false（`workbench-scene-library.tsx:65`）。
- 参考素材：每项媒体类型渲染 `<img>/<video>/音频图标`，上传中 `Progress type=circle size=30`（`workbench-composer.tsx:136-186`）；整行拖入高亮 `is-dragging`，满额禁入（`:216-235`）。
- 生成中 tile：`aria-busy=true`，进度 `clamp(4%,99%)`，`wb-tile-progress` 缩放 translateX(`progress-100`%)（`workbench-gallery.tsx:196-218`）。
- 状态文案映射：queued「排队中」/running stage「生成中」/succeeded「已完成」/cancelled「已取消」/else error（`workbench-batches.ts:42-48`）。
- 顶 100 时画廊末尾显示"更早的记录可在任务中心查看"（`workbench-gallery.tsx:493`）。

### B. assets
- 骨架：`WorkspacePage grid` → `studio-band`（PageHeader/CollectionToolbar）→ `collection-content` 左 `aside.assets-collection-filters` + 右网格 + `PaginationBar`（`assets/index.tsx:662-991`）。
- 卡片网格：CSS 变量最小列宽 = 密度 6→272px / 8→208px / 10→160px（`asset-grid-density.ts:27-31`；`assets/index.tsx:244` style `--wb` 类比）。密度偏好写 localStorage `yingce:asset-grid-density`（`asset-library-format.ts:14,87-90`）。
- 状态胶囊/角标：`StatusBadge tone=success|error|neutral`（`asset-batch-upload-modal.tsx:186-191`）；方舟认证 `StatusBadge`（`asset-library-panels.tsx:380-386`）。
- 存储进度条：`role=progressbar`，`aria-valuemin/max/now/text` 齐全，超限 `.is-full`（`asset-storage-usage.tsx:35-46`）。
- 选择：点击多选、Shift 连选（`selectAssetIds` 按 visibleIds 锚点区间，`asset-library-selection.ts:1-6`）；批量条显示"点击卡片多选，Shift 连选"（`asset-library-panels.tsx:50-57`）。
- 回收站条目高亮 `!bg-amber-500/15 !text-amber-600`（`assets/index.tsx:879-883`）；保留期提示含天数（`asset-library-cards.tsx:19-37`）。
- 方舟分类锁定：编辑时 `category` Select disabled + 专用选项（`assets/index.tsx:1021-1023`）。

### C. tasks
- 骨架：`WorkspacePage grid` → `studio-band`（PageHeader + 两行工具条）→ `collection-content`（列表/网格/分组 + 分页）（`tasks/index.tsx:486-626`）。
- 状态胶囊：`data-tone = running|queued|success|failed|cancelled`，圆点呼吸，颜色随 tone（`task-shared.tsx:51-69`）。
- 进度条：`role=progressbar aria-valuemin=0/max=100/now=progress`，仅 `isTaskActive && generationTaskShowsProgress` 显示（`task-list-row.tsx:67-77`；`task-grid-card.tsx:39-49`）；网格进度叠在封面底部。
- 筛选 Segmented：4 档带计数徽标，failed/active 非 0 时着色（`task-status-filter.tsx:10-34`）。
- 筛选口径：非终态一律计入"进行中"（枚举外中间态也归入，保证各 tab 之和=总数，`tasks/index.tsx:139-147,168-174`）。
- 视图/分组偏好写 localStorage `task-center-view.<userId>` / `task-center-group.<userId>`（`tasks/index.tsx:56-76`）。
- 详情画廊：主图 + 缩略图切换，`aria-pressed` 标记当前（`task-detail-modal.tsx:319-355`）。
- 切号：页面不卸载但清空全部私有态、丢弃旧 scope 回调（`tasks/index.tsx:223-234`；`task-session-scope.ts:8-10`）。

---

## 5. 新架构落位建议

> 三域均映射为独立 feature，内部按 `ui/ → hooks/ → model/ → api/ → messages/ + index.ts` 六层切；页面装配文件（app/routes）只做编排。复用 `shared/ui/*`（button/input/textarea/dialog/dropdown/tooltip/popover/switch/segmented/select/tag/input-number）与 `styles.css` token（`--bc-*`、`--space-*`、`--fs-*`、`--r-*`、`--motion-*`），深浅双主题走 `theme-provider`；**禁** AntD、禁第二套主题、禁 feature 自建主题 store。i18n 只保留 zh-CN/en-US，文案共置 `messages/`，禁模块级 `translate()`。

### A. `features/workbench`（六层）
- `ui/`：`workbench-page.tsx`（两栏骨架 + 移动端 tabs）、`scene-section/preset-row`、`reference-section`、`prompt-section`、`spec-controls`、`count-stepper`、`composer-footer`、`workbench-gallery`（batch-card + tiles）、`scene-library-modal`、`workbench-viewer`；全部用 `shared/ui` 的 `segmented/select/switch/input-number/tooltip/dialog/button/input/textarea/tag`，禁用 antd。
- `hooks/`：`use-workbench-directory`（场景目录 + abort）、`use-workbench-polling`（列表 4s/30s + visibility）、`use-workbench-batch`（plan + 提交 + resume）、`use-workbench-details`（详情并发队列）、`use-workbench-quote`（报价）。
- `model/`：迁入 `workbench-batches` / `workbench-input` / `workbench-presets` / `workbench-catalog` 为纯函数（无 React/IO），类型定义在 model。
- `api/`：**端口边** `WorkbenchCatalogPort`/`WorkbenchTaskPort`/`QuotePort`，声明 `listTools/createTask/listTasks/queryTask/quote` interface，由 `app/` 注入；消费 assets 门面仅取 `AssetRef` 纯类型。
- `messages/`：把内联中文（如"出品场景""画面描述」「更多操作"）抽成 `zh-CN.ts/en-US.ts`。
- `index.ts`：门面导出 `WorkbenchPage` + 窄类型（`WorkbenchKind`/`WorkbenchTool`/`WorkbenchTaskRef`）。

### B. features `assets`（横切，被其它域经门面边消费）
- `ui/`：`assets-page`、filter rail、grid、card、drawer、create-form、batch-upload、ark-certify、storage-usage、picker（复用）+ Eagle 外部源视图。
- `hooks/`：`use-asset-library`（TanStack Query，key 带 scope `['asset-library',userId,...]`）、`use-ark-overview`、`use-asset-selection`、`use-batch-upload`。
- `model/`：AssetKind/Category/Status + `Asset`/`AssetRef` 类型、format/summary/selection/grid-density 纯函数（从 `use-asset-store`/`asset-library-format` 迁入，去 React）；**资源唯一标识规则**：`resourceId` 为唯一标识，`storageKey`→`resourceId` 归一（`file-storage.ts:124-137`），跨资源引用必须 `Pin`（见后端 catalog.Pin）。
- `api/`：**端口边**消费 `capability/assets` 已存在的合同（见第 6 节）——ingest/quota/catalog/resolve/delete/probe；ARK 认证端口（无后端）、user-data 同步端口、Eagle 外部源端口（由 app 注入实现）。wire 适配照 `services/api/canvas.ts` 范式（zod 只认传输形状）。
- `messages/`：`library.assets.*` / `library.ark.*` 抽为 zh-CN/en-US 两份（老项目 6 语言 + `translate()` 模块级调用，新项目 2 语言 + 无 reload）。
- `index.ts` 门面（横切关键）：导出 `AssetsPage` + `AssetKind/AssetCategory/AssetRef` 纯类型 + `referenceUrl()` 常量；其他域（workbench 选素材、tasks 媒体镜像、canvas slot）**只 import `@/features/assets`**，不得深层 import `use-asset-store`。门面边只过 DTO，IO 走端口由 app 注入。
- 复用现有 `shared/ui`：button/input/textarea/dialog/dropdown/tooltip/popover/switch/segmented/select/tag/input-number 全可覆盖；token 用 `--bc-*` 语义色 + `--fs-*`/`--r-*`；禁引入 AntD（老项目 Form/Modal/Drawer/Tree/Progress 全部替换）。

### D. tasks
- `ui/`：`TasksPage` 装配件（只编排） + ui/{status-filter,list-row,grid-card,group-header,detail-modal,media-sync,video-thumbnail}；用 shared/ui segmented/switch/select/input/button/dialog + `--bc-*`。
- `hooks/`：useTaskPolling（10/60s + visibility + sessionScope）、useTaskFilters（status/kind/project/model/keyword）、useTaskActions（retry/recover/queryProvider）、useTaskDetail（query + logs）。
- `model/` 纯：task-shared 的 tone/状态机/isTaskFailed/isTaskRetryBlocked/formatModelName、TaskStatusFilter、SessionScope 判定；GenerationTask 类型进 lib。
- `api/` 端口：task-center 的 list/query/create/retry/cancel/recover/logs/queryProvider + media-sync 端点 → 声明 interface，由 app 注入；wire 适配照 canvas.ts。
- `messages/`：library.tasks.* 两份。
- `index.ts`：门面导出 TasksPage + GenerationTask/状态类型 + 回填事件常量（B-08 合同）。

> 页面装配层（新 `app/routes/*-route.tsx`）只做：路由守卫（RequireAuth/RequireFeature）、懒加载、Provider 注入、布局槽位；业务规则一律不进装配层。新项目 `app/router.tsx:6-18` 已是"路由集中在 app、页面不自建守卫"的范式，照此扩展。

### 三域六层落位一览

| 域 | ui/ | hooks/ | model/（纯） | api/（端口+wire） | messages/ | index.ts 门面 |
| --- | --- | --- | --- | --- | --- | --- |
| workbench | composer/gallery/scene-library/viewer/asset-picker | useWorkbenchDirectory/Polling/Batch/Details/Estimate | workbench-batches/input/presets/catalog（纯函数+类型） | listTools/listTasks/createTask + assets 门面 + quote 端口 | zh-CN/en-US | WorkbenchPage + WorkbenchKind 类型 |
| assets | library-grid/card/drawer/form/batch-upload/ark-certify/storage-usage/eagle | useAssetLibrary/Folders/ArkOverview/Selection/BatchUpload | format/grid-density/selection/transfer + Asset 类型（lib） | capability/assets wire(已存在) + ARK/user-data/Eagle 端口 | zh-CN/en-US | AssetsPage + AssetRef/AssetKind + referenceUrl |
| tasks | status-filter/list-row/grid-card/group-header/detail-modal/media-sync | useTaskPolling/Filters/Actions/Detail | task-shared/session-scope/status-filter + GenerationTask(lib) | task-center + media-sync 端口 + wire | zh-CN/en-US | TasksPage + 状态类型 + 回填事件常量 |

**共同**：服务端态用 TanStack Query（key 带 scope，老项目已用 `useQuery`，`assets/index.tsx:204`、`ark-certify-modal.tsx:39`），跨 feature UI 态用 Zustand（老项目 use-asset-store/use-sync-progress-store），大对象/草稿 localforage（asset store 已用），小配置 localStorage（密度/视图偏好）。三者不互换。HTTP 走单一 `http` 门面按机器可读 reason 分支（老项目 `ApiError.code/reason`，`task-media-sync.ts:238`）。

**assets 横切门面边要点**：`workbench-asset-picker.tsx:24-37` 的 `pickedResource()`（把 asset 归一成服务端 `resourceId`，本地未同步则先上传、失败则拒绝）是"引用归一"的核心规则——建议下沉为 `features/assets` 门面后的纯函数 + app 注入的上传端口，避免 workbench 直接 import asset store 与 image-storage。

---

## 6. 后端依赖标注（本次不接线）

> 有利事实：**`backend/capability/assets` 已存在且完整**——`catalog`（Asset/Folder/version/representation + `Pin`，`api/contract.go:107-119`）、`ingest`（reserve/chunk/complete/register）、`access`/`quota`/`deletion`/`offload`/`probe`，且有 HTTP surface（`surface/http/handler.go:114-160`：`/assets/quota`、`/assets/resolve`、`/assets/uploads/*`、`/assets/register`、`/assets/catalog/*`）。assets 的**读、上传、配额、删除、访问解析可接此合同**。但注意：老项目资产经过 `services/user-data.ts`/`user-data-sync` 的"用户数据同步 + 6 种 kind + ARK 认证"模型，与新 catalog 的"Asset+version+representation"形状不同，需 wire 适配与字段语义裁决（见风险）。

### A. workbench
| 功能点 | 判定 | 依赖 |
| --- | --- | --- |
| 场景库/预设/灵感词/规格表单/数量 stepper/积分预估文案/画廊骨架/交互 | 纯前端可独立实现（表单与展示态），但工具目录数据需后端 | 目录 `/workbench/tools`（老 `api/workbench.ts:104`）无对应新后端 |
| 参考素材上传/选取 | 需后端合同——但可接 **capability/assets**（ingest + resolve）；门面边消费 assets | 已存在 assets 合同；上传端口由 app 注入 |
| 提交生成（两条路由）/任务轮询/详情/取消/重试/批量继续提交 | **先 disabled 占位** | `generation`+`logicalmodel`/`provider`（**B-03**）、`task`（**B-04**）、域 module（**B-06**）；workbench 专用 `/workbench/tasks` + tool 目录无后端（**B-06**）；产物回填 Surface=program（**B-08**） |
| 积分报价 | 先占位（展示"报价暂不可用"） | pricing/billing 已有 capability，但模型能力目录缺（B-03）；老报价经 `logical-models.ts` |

**结论**：workbench 先做"外壳 + disabled 生成按钮 + 缺口文案"，接 assets 门面做素材选择，等 B-03/B-04/B-06/B-08 到位再接提交与轮询。

### B. assets
| 功能点 | 判定 | 依赖 |
| --- | --- | --- |
| 素材库读（分页/筛选/计数）、上传（直传/分片）、配额、访问解析、删除、MediaProbe | **可接 capability/assets**（catalog/ingest/quota/access/deletion/probe + surface/http） | 已有；需 wire 适配（asset.kind=6 类、category、tags、folder、ARK 字段 → catalog 形状待裁决） |
| 角色卡/entity、6 种 kind 的展示语义、用户数据同步（远端分页 + localForage 回退） | 需合同裁决——catalog 现为通用 Asset+version，未覆盖 entity 定义/同步语义 | 形状裁决 + module（**B-06**） |
| ARK 认证（overview/认证提交/素材组/审核状态） | **先 disabled 占位** | 依赖外部火山方舟服务 + account/admin 配置，新后端无对应 capability（**B-06**） |
| 存储用量进度条 | **可接** capability/assets `/assets/quota` | 已有 `QuotaChecker.Status`（api/contract.go:82-97）；进度条为纯 UI |
| 外部源 Eagle | 端口边——第三方本地服务，由 app 注入外部源端口 | plugin 域/外部 API，非本域后端 |
| 导入导出 zip | 纯前端（localStorage/文件） | 无后端 |

**结论**：assets 是三域中唯一可先行真接后端的域（capability/assets 已就位），优先做 catalog/ingest/quota 的 wire 适配；ARK 与 entity/同步语义先占位待裁决（B-06）。

### C. tasks
| 功能点 | 判定 | 依赖 |
| --- | --- | --- |
| 列表骨架/状态筛选/列表行/网格卡/分组/详情视图/媒体同步面板外观 | 纯前端可独立实现（展示态与数据形状定义） | — |
| 任务列表/详情/日志/新建/重试/取消/恢复媒体/查询上游 | **先 disabled 占位** | `task` 能力包不存在（**B-04**）、eventbus 实时进度（**B-02**，老项目用轮询可先降级）、域 module（**B-06**） |
| 媒体云同步（规则/mirror/补传/backfill） | **先 disabled 占位** | `/tasks/{id}/media-sync*` 端点依赖 task capability + access（TASK 侧未建，**B-04**）；assets.access 已存在可承接 mirror 落库 |
| 完成态回填画布 | **先占位** | Surface=program 回写 + outputs[] 形状（**B-08**） |
| 积分/计费显示 | 部分可接——billing capability 已存在，但需 task 提供 billing 快照 | billing 已有；挂载点随 B-04 |

**结论**：tasks 全部真数据链路 **先 disabled 占位 + 缺口文案**，等 B-04（含 B-02/B-06/B-08）到位再接。

**后端缺口 ID 汇总**：`B-02`（tasks 实时进度，可选/先降级轮询）、`B-03`（workbench 模型能力目录与报价）、`B-04`（workbench 提交 + tasks 中心核心 + 媒体同步）、`B-06`（workbench/tasks 域 module、ARK、asset entity/同步语义）、`B-08`（workbench/tasks 产物回填画布）。**有利事实**：assets 读/上传/配额/访问可接已存在的 `capability/assets`，不依赖上述缺口。

---

## 7. 风险与避坑

1. **巨型单文件多职能**（反例最高优先）：`image-workbench-page.tsx`（~1664 行）、`assets/index.tsx`（~1262 行）、`pages/tasks/index.tsx`（~760 行）都把 IO、状态仓、业务逻辑、JSX、本地文案混在一处，且内联中文硬编码。新架构必须按第 5 节六层拆，一文件一职能。
2. **第二份真源**：老 assets 以 `use-asset-store`（localForage persist）为本地真源 + `user-data-sync` 远端真源双写，`flushAssetStorePersistence`/`rebaseAssetSnapshot` 大量锁与冲突处理（`use-asset-store.ts:141-269,336-497`）；新项目 assets 有 capability/assets 作服务端真源，前端不得再建"本地素材真源"，localForage 仅作草稿/离线缓存，且需明确单一真源裁决。
3. **引用归一缺失会串号**：老项目靠 `resourceIdFromStorageKey` 从 storageKey 反解 resourceId（`file-storage.ts:124-137`），多域共享；新项目必须以 `AssetRef.resourceId + Pin(version)` 为唯一引用，禁止跨域传 storageKey 或裸 URL（否则跨账号可见/悬空引用）。
4. **网络/状态竞态**：三域都有切号竞态——workbench 详情队列清空、tasks 会话 scope 丢弃旧回调、assets 账号切换清空选择；新项目必须保留这些守卫（session scope + abort controller），否则脏数据写进新账号。
5. **双数据源分叉**：assets 远端分页 vs 本地筛选回退的三分支判定（`assets/index.tsx:226-234`）复杂且易错；新架构统一由 TanStack Query 服务端态驱动，本地回退仅离线特例。
6. **i18n 退化**：老项目 6 语言 + 模块级 `translate()`（`assets/index.tsx:23,57-100`）；新项目 2 语言 + 共置 messages + 无 reload，不能照搬调用方式。
7. **ARK 与业务术语外泄**：方舟 `asset-*` ID、分类锁定、认证过期逻辑（`asset-library-panels.tsx:365-446`）依赖外部服务与服务端改写；未接后端前若放开 UI 会造成"提交即成功"的假象，必须 disabled。
8. **AntD 视觉债**：老项目大量 `Form/Modal/Drawer/Tree/Progress/Progress circle/Segmented`（`workbench-composer.tsx:1`、`assets/index.tsx:20`），新项目无 AntD；所有外观按 `shared/ui` + token 对齐，进度环/树等需自绘或用现有原语组合。
9. **capability/assets 与老 user-data 形状不一致**：直接照搬老字段（6 kind、category、tags、source、note、folder、primaryVersionId、arkAssetId）到新 catalog 会失配；先做字段语义裁决再写 wire，勿造兼容层。

---

## 8. 证据索引（关键 file:line）

**路由/入口**
- `router.tsx:147-170`（image/video/tasks/assets 路由与开关）；`router.tsx:181-188`（eagle）；`routes/workspace-route-modules.ts:5-26`（页面映射）。
- `pages/workbench/image-workbench-route.tsx:1-5`、`video-workbench-page.tsx:1-5`、`pages/assets/index.tsx:117`、`pages/tasks/index.tsx:82`、`pages/plugins/eagle.tsx:19`。

**workbench**
- 主壳与交互：`image-workbench-page.tsx:151`（组件）、`:915-1008`（提交/路由）、`:944-947`（route 判定）、`:727-842`（参考素材）、`:1363-1540`（规格表单）、`:1428-1655`（JSX）。
- 纯函数：`workbench-batches.ts:7-36,42-48,66-86,214-346`；`workbench-input.ts:3-16`；`workbench-presets.ts:39-154`；`workbench-catalog.ts:3-36`。
- 组件：`workbench-composer.tsx:62-345,497-619`；`workbench-gallery.tsx:196-499`；`workbench-scene-library.tsx:64-177`；`workbench-asset-picker.tsx:24-37`；`workbench-viewer.tsx:81-222`。
- 服务：`services/api/workbench.ts:6-241`（类型 + `/workbench/tools`、`/workbench/tasks`、`createWorkbenchTask`）。

**assets**
- 主壳：`assets/index.tsx:117-1262`（状态 :121-179、查询 :204-235、选择 :264-270、表单 :382-446、导入导出 :522-565、JSX :662-1261）。
- 组件：`asset-library-panels.tsx:24-538`；`asset-library-cards.tsx:39-297`；`asset-batch-upload-modal.tsx:16-219`；`ark-certify-modal.tsx:25-181`；`asset-storage-usage.tsx:11-63`；`asset-transfer.ts:14-93`；`asset-library-format.ts:12-124`；`asset-grid-density.ts:4-35`；`asset-library-selection.ts:1-6`。
- store/service：`stores/use-asset-store.ts:18-92,141-269,336-497`；`services/file-storage.ts:32-196`（`uploadMediaFile`、`resolveMediaUrl`、`resourceIdFromStorageKey` 归一）；`components/assets/*`（4 文件）。

**tasks**
- 主壳：`tasks/index.tsx:82-760`（筛选 :136-178、轮询 :338-366、动作 :368-418、新建 :420-466、JSX :486-680）；`task-shared.tsx:11-114`；`task-status-filter.tsx:4-36`；`task-list-row.tsx:18-146`；`task-grid-card.tsx:14-83`；`task-group-header.tsx:7-45`；`task-detail-modal.tsx:34-489`；`task-media-sync.tsx:33-310`；`task-session-scope.ts:8-10`。
- 服务：`services/api/task-center.ts:15-104`（`GenerationTask`/`TaskLog` 合同）；`services/task-media-sync.ts:106-277`（`createTaskMediaSyncClient` 与端点 `/tasks/{id}/media-sync*`）。

**新项目落点/有利事实**
- `backend/capability/assets/`：`api/contract.go:30-119`（ResourceManager/QuotaChecker/AssetCatalog/MediaProber 端口）、`facade.go:12-121`（合同别名 + 常量）、`surface/http/handler.go:114-160`（HTTP 路由）。
- `backend/capability/` 仅 assets/audit/billing/identity/policysettings（**无 generation/task/eventbus/skills/tools**）。
- 前端基建：`web/src/features/canvas/index.ts:1-46`（门面范式）、`web/src/services/api/canvas.ts:1-...`（wire 合同范式：zod 只认传输形状）、`web/src/shared/ui/*`（14 件原语）、`web/src/styles.css:144-183`（`--bc-*` 语义 token）、`web/src/app/router.tsx:6-18`（路由集中在 app）。
- 后端缺口 ID 依据：`docs/build/frontend-migration-backlog-2026-12-16.md` §3（B-02/B-03/B-04/B-06/B-08）。
