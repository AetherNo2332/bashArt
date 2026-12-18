# 老项目画布编辑器前端测绘（只读侦察）

- 老仓库根：`F:\Trae projects\open-ai-canvas-pr3`；前端 `web/`（Vite 8 + React 19 + TS，包名 `yingce`，dev 端口 3000）。
- 证据形式：静态阅读为主，每条给文件路径 + 行号 / 符号名；未改老仓库任何文件，未 install / build / git。
- 行号基于当前磁盘现状；组件内行号可能随编辑漂移，符号名优先于行号。

## 0. 截图受限说明

- 尝试 `bun run dev -- --port 5300 --strictPort`（`web/` 目录，Vite 8.1.5 约 555ms ready），未安装依赖、未 build。
- 无头 Edge 截到 3 张（`C:\Users\YF\AppData\Local\Temp\canvas-shots\`）：
  - `01-root.png`：根路由卡在“正在恢复工作区 / 同步账号、模型和项目数据”加载屏（黑底 + 发丝进度线 + LOADING 标记）。
  - `02-canvas-id.png`：`/canvas/1` 只渲染 fallback 壳：左上“影策”logo、居中 pill“创作正在发生”、右上“中文”+“返回首页”、底部版权；无画布/顶栏/节点。
  - `03-login.png`：双栏 AuthScene：左 “YINGCE STUDIO / 让一个故事，从文字走向银幕。”；右卡片“欢迎来到影策”，警告横幅（读取注册设置失败/重新读取）、用户名或邮箱输入、密码输入（眼睛切换）、忘记密码、白色主按钮“登录”；顶栏居中 pill“播放品牌影片”。
- 为什么截不到画布编辑器：`/canvas/:id` 被 `RequireAuth` 包裹（见 §1），无头环境无凭据且后端不可达；工作区恢复阶段持续加载。故编辑器内部（节点、工具条、视口、面板）证据全部来自静态文件 + 行号。

## 1. 页面入口与路由

- 路由定义：`web/src/router.tsx`，`createBrowserRouter`（`router.tsx:125`）。
  - 未登录组：`element: <AuthScene />`，子路由 `/login`、`/register`、`/forgot-password`（`router.tsx:127–133`）。
  - 共享页：`/share/canvas/:token` → `SharedCanvasPage`（`router.tsx:135`）。
  - DEV 专用：`/dev/folders`、`/dev/previs-repro`，`import.meta.env.DEV` 条件挂载，生产摇树删除（`router.tsx:116–123,138`）。
  - 工作区壳：`AuthenticatedWorkspaceLayout`（`router.tsx:93–106`）：`RequireAuth` → `Suspense fallback` → `UserLayout` → `<Outlet/>`；`/canvas/` 前缀 fallback 为 `CanvasRefreshShell`，其余 `FullScreenLoader`（`router.tsx:95–96`）。
  - 画布列表：`/canvas` → `CanvasPage`（`router.tsx:254`，模块 `pages/canvas/index.tsx`）。
  - 画布编辑器：`/canvas/:id` → `RequireAuth` 包 `CanvasProjectPage`（`router.tsx:256–261`）。
- 模块映射：`web/src/routes/workspace-route-modules.ts:7–8`：`canvas` → `@/pages/canvas`，`canvasProject` → `@/pages/canvas/project`；深链 `/canvas/:id` 进入即预取 `canvasProject`（`workspace-route-modules.ts:79–81`）。
- 编辑器主文件：`web/src/pages/canvas/project.tsx`（约 233KB 巨型文件）；同目录 `index.tsx`(38KB)、`shared.tsx`(34KB)、`use-canvas-*.ts` 控制器。
- 页面骨架 JSX 分层（外→内，`project.tsx`）：
  1. `CanvasNodeResizeMotionProvider`（`project.tsx:3040`，key=projectId，nodes 注入）。
  2. 无障碍跳转链接 `<a href="#canvas-main">`（`project.tsx:3041–3046`）。
  3. `<main id="canvas-main" className="relative flex h-full min-h-0 overflow-clip …">`（`project.tsx:3047–3052`）；非 focusMode 且非 dramaCanvas 时加 `canvas-main-with-workspace` + 展开态类。
  4. 左侧 `CanvasWorkspacePanel`（`project.tsx:3054`，条件：`!focusMode && !dramaCanvas`）。
  5. 短剧侧栏 `CanvasDramaSidebar`（`project.tsx:3082`，条件：`!focusMode && drama.summary`）。
  6. `CanvasOverlayLayerProvider`（`project.tsx:3094`）包 `.canvas-editor-shell`（`project.tsx:3095`）> `<section data-canvas-editor>`（`project.tsx:3096`）。
  7. section 内按出现顺序：`CanvasTopBar`（`3099`，非 focusMode）→ `CanvasNodeSearchModal`（`3142`）→ `CanvasShortDramaGuide`（`3163`）→ `batchReferencePickerModal`（`3166`）→ `CanvasShareModal`（`3169`）→ `CanvasVersionHistoryDrawer`（`3174`）→ `LibTVImportDialog`（`3186`）/ `TapNowImportDialog`（`3191`）→ `CanvasStylePickerModal`（`3197`）→ `CanvasPrevisTemplateModal`（`3202`）→ 视口容器（`3206`）→ 视口外叠加层（见 §3/§4/§9）→ 各节点浮层/弹窗（见 §5/§8）。
- 视口容器：`div.relative.flex.min-h-0.min-w-0.flex-1`（`3206`）> `div.relative.min-w-0.flex-1.overflow-clip`（`3207`）> `CanvasViewport`（`3208`）；视口内挂 `CanvasLeaferGraphicsLayer`（`3216`）、`CanvasProjectWorldLayers`（`3246`）、`CanvasAgentPresence`。

## 2. 外壳（顶栏 / 侧栏 / 停靠面板）

### 2.1 顶栏 `pages/canvas/canvas-project-top-bar.tsx`（312 行）

- 定位：`canvas-topbar` 绝对定位 `inset-x-0 top-0`，`z-[var(--z-toolbar)]`，高 `var(--canvas-topbar-h)`，3 列 grid `[1fr_auto_1fr]`，`px-4 sm:px-5`（`canvas-project-top-bar.tsx:108`）。
- 左簇（`justify-self-start`，`:109`）：
  - 画布菜单 `Dropdown`（`:111–141`）：视图切换（`PanelsLeftBottom`/`Workflow`，`:117`）、主页 `Home` → `/`（`:122`）、画布 `LayoutGrid` → `/canvas`（`:123`）、新建 `Plus`（`:125`）、删除 `Trash2` danger（`:126`）、保存 `Save` 快捷键 ⌘S（`:127`）、版本历史 `History`（`:128`）、导入素材 `Upload`（`:130`）、搜索节点 `Search` ⌘F（`:131`）、撤销 `Undo2`（`:133`）、重做 `Redo2`（`:134`）；触发按钮 `Menu size-5`，`size-9 rounded-full`（`:138–139`）。
  - 标题块（`:144`）：标题文本 + `Pencil size-3.5` 改名（`:168–173`）；点击标题进入编辑 input（`max-w-[min(280px,42vw)]`，`:156`），Enter 完成 / Esc 取消。
  - 项目上下文链接（`:179–197`）：`Clapperboard`（短剧/短剧）或 `FolderKanban`（`:187`）+ 项目名（`max-w-[120px] truncate`）+ 章节/镜头/已选计数；点击定位章节镜头（`:191`）。
  - 同步态：`syncIcon`（注入 `CanvasSyncStatus`，`:199`）。
- 居中：`CanvasViewSwitch` 胶囊轨道（`:202`，`:276–300`）：两项 `画布 Workflow` / `资产 PanelsLeftBottom`（`:277–280`）；当前项反色圆形；`hidden xl:flex`（`:289`）。
- 右簇（`justify-self-end`，`:204`）：搜索 `Button type=text`（`lg` 以上显示，`:207–213`）；第三方导入 `Dropdown`（LibTV `CopyPlus` / TapNow `CloudDownload`，`:216–230`）；积分余额（`WorkspaceCreditGiftMark` + 数字，loading 时 `LoaderCircle` 转圈，`:236–243`）；专注模式 `Focus`（`:247`）；短剧流程 `Clapperboard` + `n/5` 进度（`:251–261`）；分享 `Share2`（`:265`）。
- 顶栏内挂载 `CanvasShortcutsModal`（`:269`）。
- 注意：顶栏**无成员列表、无头像、无设置按钮**；提示走 portal 浮层（`CanvasTopBarTooltip`，`:307–312`，`mouseLeaveDelay=0`，`pointer-events:none`）。

### 2.2 左侧工作区面板 `components/canvas/canvas-workspace-panel.tsx`

- 结构：`canvas-workspace-shell`（`:99`）> 轨道 `canvas-workspace-rail`（`:100`）+ 桌面展开 `aside.w-80`（320px，`:145`）；移动端 `AppDrawer flush placement="left" size={320}`（`:151`）。
- 轨道条目：主页 `Home`（`:101`）；4 个 tab（`:92–95`）：节点 `Layers3`、素材库 `Images`、任务 `ListChecks`、历史 `History`；底部折叠/展开切换 `PanelLeftClose`/`PanelLeftOpen`（`:131–141`）。
- 样式（`components/canvas/canvas-workspace-panel.css`）：
  - shell 绝对定位 `inset-block:0; left:0`，`margin: var(--space-2) 0 var(--space-2) var(--space-2)`，1px `currentColor 8%` 边框，`r-2xl` 圆角，`blur(22px) saturate(140%)`，72% 材质（`:99–118`）。
  - 轨道宽 `calc(var(--space-16) - var(--space-2))` = 56px（`:158–163`）。
  - 展开时主区左移 320px：`--canvas-workspace-inset: calc(var(--space-16) + 320px)`（`:66–69`）。
- 无拖拽改宽：纯展开/折叠，宽度固定。

### 2.3 短剧侧栏 `components/canvas/canvas-drama-sidebar.tsx`

- 折叠：`w-11`（44px），`border-r border-border bg-background/94 backdrop-blur-xl`（`:39`）；展开：`w-[var(--canvas-sidebar-width)]`（232px，`:51`）；header `h-12`（`:52`）。
- 分区：设定（`:69`，cast 计数）、分集（`:110`，episodes 计数）、成片（`:224` 定位/投送）；回短剧制作台链接（`:43`）。

### 2.4 Agent 停靠面板（画布右侧，不在 project.tsx 内）

- 挂载：`layouts/user-layout.tsx:77` `<AgentPanelHost userId={userId} />`；`data-agent-docked` 标在布局根（`:100`）；`UserLayout` 同时挂 `AppWorkspaceShell`（`:102`）与 `CanvasCliTerminalPanel`（`:107`）。
- 停靠规则：`lib/agent/agent-panel-dock.ts`：默认宽 420（`:11`），min 360（`:12`），max 720（`:13`）或视口一半（`:16–18`）；视口窄于 960 自动回浮动（`:10`）；持久化键 `canvas:agent-panel-dock:v1`（`:8`）；旧键 `canvas-agent-panel-width` 一次性迁移（`:42`）。有拖拽 resizer；工作区让出停靠宽度，画布不被遮挡。

## 3. 工具条与浮层

### 3.1 主工具条 `components/canvas/canvas-toolbar.tsx`

- 容器：`canvas-main-toolbar` 绝对定位 `inset-x-[var(--canvas-inset-x)] bottom-[var(--canvas-inset-y)]`，`flex justify-center`（`canvas-toolbar.tsx:253`）；内部 `FloatingDock`（`default`/`compact`，`:261`），主题材质 `canvasDockStyle(theme)`。
- 条目由 `resolveToolbarEntries("main", …)` 解析（`:244`），注册表定义 `lib/canvas/tool-registry/definitions/main-toolbar-tools.tsx`：
  - navigation：工作区 `PanelsTopLeft`（`:12`）；抓手/框选开关组 `MousePointer2`（box-select 区域选择）/ `Hand`（move 抓手），候选项 `:7–8`（`:14–18`）。
  - history：撤销 `Undo2`（`:29`）、重做 `Redo2`（`:40`），`disabled` 态。
  - create：添加节点 `Plus`（`:51`，expands，弹 420px 宽添加菜单，`canvas-toolbar.tsx:321`）。
  - resource：素材库 `FolderOpen`（`:63`）、姿势库 `PersonStanding`（`:74`）。
  - appearance：画布外观 `Palette`（`:85`，弹 296px 外观面板，`canvas-toolbar.tsx:270`）、工具栏设置 `Settings2`（`:97`，弹 ToolbarSettingsModal）。
  - danger：删除选中节点 `Trash2`（`:109`，`applicable: selectedCount>0`）、清空画布 `Eraser`（`:121`）。
- 添加菜单命令（`lib/canvas/tool-registry/definitions/add-node-menu-tools.tsx`）：
  - section project：项目画风 `Palette`（`:14`）。
  - section node：文本 `Text`（`:16`）、绘图 `Drawing`（`:17`）、分镜脚本 `Script` 徽标“核心”（`:18`）、子画布 `Submap`（`:19`）、背板 `Frame`（`:20`）、文件夹 `Folder` 徽标“6 款”（`:21`）、图片 `Image`（`:22`）、角色卡 `UserRound`（`:23`）、视频 `Video`（`:24`）、批量表 `BatchTable`（`:25`）、媒体转换 `MediaConversion` 徽标“本地”（`:26`）、世界引擎 `Layers3` 徽标“3D”（`:28`）、音频 `Audio`（`:29`）。
  - section resource：上传文件 `UploadCloud`（`:31`）、素材库 `FolderOpen`（`:32`）、姿势库 `PersonStanding`（`:33`）。
- 图标来源：画布内工具条/节点工具全部 `lucide-react`；未在 `components/canvas` 内发现 `@ant-design/icons` 直接 import（0 匹配）。

### 3.2 节点悬停工具条 `components/canvas/canvas-node-toolbar.tsx`

- 定位：`canvas-node-toolbar` 绝对定位 `z-[var(--z-node-toolbar)]`，`-translate-x-1/2 -translate-y-full`，锚点坐标 `translate3d` 定位（`:314–315`）；dock `h-11`，`rounded-[var(--dock-radius-tight)]`，1px 边框，`backdrop-blur-2xl`（`:332`）。
- 条目注册表 `lib/canvas/tool-registry/definitions/node-hover-tools.tsx`；分组 `primary / process / utility / more / workspace`；section 含：编辑副本（`:95`）、方向校正（顺/逆 90°，`:115`）、节点管理（`:133`）、危险操作（`:146`）、提取素材（抽帧 `Images` / 提音频 `AudioLines`，`:173,187`）、截片段 `Scissors`（`:201`）、画质 `ImageUpscale`（`:215`）、素材（存素材 `FolderPlus` / 下载 `Download`，`:229`）、生成信息 `MessageSquare`（`:255`）、放大编辑 `Maximize2`、文生图 `ImageIcon`、字号减/增 `Minus/Plus`、上传图片/视频/音频、字幕 `Captions`、采用到短剧 `CircleCheckBig`、同步短剧、版本历史 `History`、时间线 `Clapperboard`、锁定/解锁 `Lock/Unlock`；菜单按钮如“画面调整”`Palette`（`:340`）。

### 3.3 其他浮层（project.tsx 内）

- `CanvasCollaborationLayer`（协作层叠加）；`CanvasActiveTaskPanel`（活跃任务，见 §9）；`CanvasFocusModeBar`（focusMode）；`CanvasFileDropOverlay`（文件拖放）；空画布态 `emptyCanvasState`；`CanvasConnectionCreateMenu`（`:3465`）；连线替换提示浮层；`CanvasProjectSelectionToolbar`（多选条，`project.tsx:3530` 附近）；toast（upload/merge/agent change，`App.useApp()` message）；`Minimap`（`:3593`）；`CanvasZoomControls` + `CanvasAgentHud`（`:3606,3618`，容器 `CanvasOverlayLayerContainer` overlayId `asset-tray`，`:3598`）；`CanvasProjectContextMenu`（`:3622`）。

## 4. 视口（缩放 / 平移 / 网格 / 小地图）

### 4.1 视口组件 `components/canvas/canvas-viewport.tsx`

- 容器 `data-canvas-viewport`：`select-none overflow-clip touch-none`，cursor `grab`/`grabbing`。
- 忽略选择器：滚轮 `input,textarea,select,[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom],[data-canvas-wheel-scroll],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown`（`:35`）；指针 `[data-canvas-no-zoom],[data-connection-create-menu],.ant-modal,…`（`:36`）。
- 滚轮：ctrl/meta 视为 pinch 缩放，触控板平移；缩放因子 `Math.pow(1.1, -deltaY/zoomDelta)`（`:278`），`WHEEL_ZOOM_DELTA=72`（`:38`），`TRACKPAD_PINCH_ZOOM_DELTA=24`（`:39`）；`deltaMode` 换算见 `wheelDeltaToPixels`（`:598–602`）。
- 平移：空格按住 `isSpacePressed`（`:99,187–196`）或指针意图 pan 拖拽；双指触控 pinch（`pinchStateRef`，`:95`）；输入框/按钮/可编辑目标跳过空格（`:188`）。
- 缩放范围：`clampScale` 夹取 `0.05–2`（`:605`）。
- 世界层 transform：`translate3d + scale(k)`，写 CSS 变量 `--canvas-live-inverse-scale = 1/max(k,0.05)`（`:507` 附近）。

### 4.2 视口控制器 `pages/canvas/use-canvas-viewport-controller.ts`

- 1:1：`k=1`；适配内容：padding 88、`maxScale 1`；适配选中：`maxScale 1.25`；缩放步进 `0.1`；缩放提交防抖 120ms（文件内控制器实现）。

### 4.3 网格背景 `CanvasGrid`（`canvas-viewport.tsx:569–596`）

- 三模式 `dots / lines / blank`（类型 `lib/canvas-theme.ts:2`）；默认 `dots`（`lib/canvas/canvas-appearance.ts:47–48`）。
- 间距基准：dots 24px、lines 32px（`:567`）；间距经 `canvasGridMetrics(viewport, base)` 折叠到 `[2/3 base, 4/3 base)` 翻倍（`:576`，`lib/canvas/canvas-live-viewport.ts`）。
- 画法：CSS `background-image`（非 canvas）：dots = `radial-gradient(circle, color 1px, transparent 1.4px)`；lines = 双轴 `linear-gradient` 1px 线（`:574`）；`backgroundSize` = 间距（`:590`）；平移 `translate3d(offsetX, offsetY, 0)`（`:591`）；opacity dots `0.62`、lines `0.4`（`:592`）；blank 不渲染（`:572`）。出血边距 `CANVAS_GRID_BLEED = 64`（声明 `lib/canvas/canvas-live-viewport.ts:38`，使用 `canvas-viewport.tsx:585–586`）。

### 4.4 缩放控件 `components/canvas/canvas-zoom-controls.tsx`

- 停靠底部左（容器类 `canvas-workspace-zoom-controls`，`project.tsx:3601`）。条目：小地图 `Compass` / 适应画布 `Focus` / 自动整理 `LayoutTemplate` / 隐藏连线 `Eye`/`EyeOff` / 分隔 / `Minus` / 精度百分比按钮（wide/quiet，点弹 220px 面板）/ `Plus` / 分隔 / 快捷键 `HelpCircle`。
- 面板：`range` 5–200，step 1；快捷档 25 / 50 / 100 / 200%。

### 4.5 小地图 `components/canvas/canvas-mini-map.tsx`

- 尺寸 `MINIMAP_WIDTH=240`、`MINIMAP_HEIGHT=160`（`:11–12`）；canvas 绘制（`:143`），渲染逻辑 `lib/canvas/canvas-minimap-render.ts`。
- 位置：`absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16)+var(--space-10))] left-6`，`lg` 下 `bottom-[calc(var(--canvas-inset-y)+var(--space-12))]`；`rounded-lg shadow-2xl backdrop-blur-sm`，`cursor-crosshair`（`:119,124`）；视口框可拖拽（`:110` 附近）。

### 4.6 连线 `components/canvas/canvas-connections.tsx`

- 命中层：透明 `path`，`strokeWidth 16`（`:16` 附近）；视觉线 stroke 主题 `connection.stroke`，宽 `CANVAS_CONNECTION_STROKE_WIDTH=1.4`（`lib/canvas-theme.ts:4`），opacity 0.8，round cap/join；端点圆 `r=2.5`；hover/active 切 `connection.beam` 色；Beam 为两层虚线。
- 曲线：三次贝塞尔；源锚点取右边缘中心、目标锚点取左边缘中心；曲率 `max(|dx|*0.5, 50)`；路径 `M sx sy C sx+curv sy, ex-curv ey, ex ey`；**无箭头**；普通节点取边垂直中心，脚本行/批量单元格另有锚点。

## 5. 节点外观

### 5.1 类型枚举 `types/canvas.ts:28–43`

`image / text / drawing / script / video / audio / frame / markdown / svg / html / panorama / media-conversion / batch-table / submap`；插件类型字符串复用 `type` 字段（`:45` 注释）。`character`/`character-reference` 是 Text 节点上的 `workflowKind=character` 子类型，非枚举成员。

### 5.2 默认尺寸 `lib/canvas/canvas-node-spec.generated.json`

audio 340×120；batch-table 1280×560；character 264×352；drawing 440×300；frame 760×520；html 520×380；image 720×405；markdown 420×320；media-conversion 480×460；panorama 520×300；script 920×360；submap 920×360；svg 420×320；text 340×240；video 720×405。

### 5.3 节点注册表（最小尺寸 / 比例锁定）`lib/canvas/node-registry/definitions/builtin-nodes.tsx`

- `DEFAULT_MIN_SIZE = 220×160`（`:12`）；`MEDIA_NODE_MIN_SIZE = 420×236`（`lib/canvas/canvas-node-size.ts:5`）。
- Image（`:71–79`）：min MEDIA；`keepAspectRatio = !metadata.freeResize`。
- Text（`:80–87`）/ Drawing（`:88–95`）/ Frame（`:127–134`）/ Markdown（`:135–143`）/ Svg（`:144–151`）/ Html（`:152–158`）：min DEFAULT。
- Submap（`:96–101`）：min 640×260，`showOutputConnection:false`。
- Script（`:102–109`）：min 800×160；高度由内容动态撑开（`canvas-node.tsx:183` `storyboardMinNodeHeight`）。
- Video（`:110–118`）：min MEDIA；`keepAspectRatio: () => true`（始终锁比例）。
- Audio（`:119–126`）：min DEFAULT。
- Panorama（`:159–165`）：min MEDIA。
- BatchTable（`:166`）：min 1080×420。
- MediaConversion（`:167–170`）：min 400×360。
- 缩放几何：`components/canvas/use-canvas-node-resize.ts:26` 取 minSize；`:34` 有比例锁时用 natural 宽高比；`lib/canvas/node-resize-geometry.ts:18–26` 按角点轴计算，比例锁时按主轴同步另一轴。

### 5.4 节点外壳 `components/canvas/canvas-node.tsx`

- root `data-node-id`（`:248`）；z 序：`z-node` / 选中或关联或连接目标 `z-node-active` / Video 选中 `z-node-toolbar`（`:252`）。
- 外壳 `canvas-node-shell` `rounded-[var(--node-radius)]`（12px，`:297`）；图/视频背景透明，其余 `theme.node.fill`；固定 1px 透明边框避免宽度跳动。
- 选中/相关 `hoverShadow`；active 描边 1px `activeStroke`。
- 标题栏在节点**上方** 24px（`h-6`，`NodeExternalHeader`，`:747–830`）：图标 `size-3`（`:800`）+ 标题 `text-xs`；`scale < 0.35` 隐藏（`NODE_EXTERNAL_HEADER_MIN_SCALE`，`:738`）；逆缩放屏显尺寸（`:776,792`）。
- Resize 手柄：仅 **4 角**（无边缘手柄、无旋转手柄）；命中区 `size-7`（28px），外偏 14px，光标 `nwse/nesw`（`ResizeHandle`，`:727–735`）。
- 标题可编辑条件：`!readOnly && !metadata.locked && onTitleChange`（`:279`）。

### 5.5 内容渲染映射 `components/canvas/canvas-node-content.tsx:184–196`

Text→TextContent；Script→UnknownNodeContent；Image→ImageNodeContent；Video→VideoNodeContent；Audio→AudioNodeContent；Drawing→DrawingContent；Frame→UnknownNodeContent；Markdown→MarkdownNodeContent；Svg→SvgNodeContent；Html→HtmlNodeContent；Panorama→PanoramaNodeContent；插件→PluginCanvasNodeContent。
专用组件：script `canvas-script-node.tsx` + `canvas-script-node-parts.tsx`；frame `canvas-frame-node.tsx`；batch `canvas-batch-table-node.tsx`；submap `canvas-submap-node.tsx` / `-collapsed` / `-header` / `-minimap` / `-resize` / `-types`；character `canvas-character-reference-node.tsx`。markdown/svg/html 无独立节点组件文件，走通用 content 渲染。

### 5.6 媒体内容 `components/canvas/canvas-node-media-content.tsx`

- 图片：`<img>`（`CachedResourceImage` + IntersectionObserver 240px 边距）；`freeResize` 时 `object-fill`，否则 `object-contain`（`:86` 附近）。
- 视频：未激活=预览图/静态图 + 播放按钮；激活= `VideoPlayer`（`components/video-player.tsx`，Vidstack `MediaPlayer / MediaProvider / DefaultVideoLayout`，`zhCNTranslations`，`base/default theme/video.css`）。
- 音频：`CanvasAudioPlayer`（`canvas-audio-player.tsx`）+ 波形 `canvas-audio-waveform.ts`，`AUDIO_WAVEFORM_BARS=64`。

### 5.7 加载 / 失败 / 占位态 `components/canvas/canvas-node-status-content.tsx`

- `LoadingContent`：阶段 + 耗时 + 三步进度；`ErrorContent`：重试/重新保存/重新生成；moderation `ShieldAlert` / 断网 `CloudOff`；`UnknownNodeContent` 兜底。
- 空态图标：image `ImageIcon`、video `Film`、audio `AudioLines`、text `Type`。
- CSS 变量：`--canvas-gen-ink/muted/track/surface/primary/on-primary/danger`。

### 5.8 背板语义色 `pages/canvas/canvas-agent-focus.css:60–100`

`[data-frame-color]` 七套 tint：blue `oklch(0.62 0.15 252)`、green `0.64 0.13 152`、violet `0.6 0.16 295`、amber `0.72 0.14 75`、rose `0.63 0.16 12`、teal `0.64 0.11 195`、slate `0.6 0.02 260`；`::before` 1.5px tint 60% 边框 + tint 8% 底。

## 6. 选择与手势

- 控制器：`pages/canvas/use-canvas-selection-controller.ts`。
- 点击选择：`altKey` 减选（`:178`）；`shiftKey/metaKey/ctrlKey` 多选（`:179`）；单击单选。
- 锁定节点：`metadata.locked` 排除在拖移外（`:200,216`）；父-子节点随父拖动（`:206`）；batch 子节点随根拖动（`:209,214`）。
- 对齐辅助线：阈值 7px 世界坐标（`7/k` 屏距，`:251,304`）；框选拖动阈值 `4/k`（`:332`）。锚点 X 左/中/右、Y 上/中/下（`lib/canvas/canvas-project-domain.ts:460–461,471–472`）。
- 快捷键 `pages/canvas/use-canvas-keyboard.ts`：
  - 缩放：`Mod+=/NumpadAdd` 放大、`Mod-=/NumpadSubtract` 缩小、`Mod+0` 1:1、`Mod+1` 1:1、`Mod+2` 适配内容、`Mod+3` 适配选中。
  - 编辑：`Mod+S` 保存、`Mod+F` 搜索、`Shift+Mod+F` 专注模式、`Alt+L` 批量连线、`?` 快捷键面板。
  - 历史/复制：`Mod+Z` 撤销、`Shift+Mod+Z` / `Mod+Y` 重做、`Mod+A` 全选、`Mod+C` 复制、`Mod+V` 粘贴。
  - 删除：`Delete/Backspace` 删节点（否则删选中连线）；`Esc` 取消选择/关弹窗。
  - 工具栏内 `.canvas-node-toolbar,.canvas-node-toolbar-menu` 不触发快捷键；输入框类目标跳过多数快捷键。
- 右键菜单 `components/canvas/canvas-context-menu.tsx`：224px 宽浮层；复制/创建副本/删除/复制文本/复制媒体地址等；**未见层级上移/下移菜单项或快捷键，未见 Alt 拖拽复制**。

## 7. 属性面板 / 右侧抽屉

- 老项目节点**无独立右侧属性抽屉**：节点设置走浮动 `CanvasNodePanelOverlay` / popover / Modal。
- 提示词面板 `components/canvas/canvas-node-prompt-panel.tsx`：
  - 控件：antd `Button` / `InputNumber` / `TextArea`；正文 `CanvasResourceMentionTextarea`（`canvas-resource-mention-textarea.tsx`）；参考素材架 `ConnectedReferenceShelf`；数量 `InputNumber`；生成按钮。
  - 头部工具：mention（风格/九宫格/特效/运镜）、`CanvasPresetPicker` 预设选择器（`canvas-preset-picker.tsx`）、润色按钮、展开/关闭。
  - 类型设置 popover：`CanvasImageSettingsPopover`（`canvas-image-settings-popover.tsx`）、`CanvasVideoSettingsPopover`、`CanvasAudioSettingsPopover`、`CanvasCameraControlPopover`（摄像机）、`CanvasPortraitTexturePopover`（人物质感）；另有 `CanvasNineGridPicker`、`CanvasChooseImageStylePicker`、`CanvasChooseEffectPicker`、`CanvasChooseMotionPicker`、`CanvasVideoPromptTools`、`CanvasPromptFontSizeControl`。
- 展开编辑器：antd `Modal`，最小 560×320、最大视口−24（`lib/canvas/canvas-prompt-editor-size.ts`，`PROMPT_EDITOR_VIEWPORT_MARGIN=24`）。
- 润色浮动面板 `components/canvas/canvas-prompt-optimizer-drawer.tsx`：自绘可拖拽/可缩尺寸面板；`@ant-design/x` `Bubble/Sender`；边距 12（`:50`），min 300×360（`:51–52`），max 760×780（`:53–54`），默认 420×620（`:76–77`）。
- 右侧抽屉：
  - 历史抽屉 `components/canvas/canvas-history-drawer.tsx:80`：裸 antd `Drawer`，`placement="right"`，`width=460`（`:96–97`），含搜索/过滤/清空确认 `Popconfirm`。
  - 版本历史 `components/canvas/canvas-version-history-drawer.tsx:92`：`AppDrawer` 壳。

## 8. 弹窗

### 8.1 弹窗壳

- `components/ui/product/app-modal/app-modal.tsx`：包 antd `Modal`，`rootClassName=studio-modal`，`flush` 去 container/body padding，`destroyOnHidden`，无重复内边距。
- `components/ui/product/app-drawer/app-drawer.tsx`：包 antd `Drawer`，`rootClassName=studio-drawer`。
- toast：antd `App.useApp()` `message`。
- 确认框：清空画布为裸 antd `Modal`（`pages/canvas/canvas-project-status-dialogs.tsx`，标题“清空画布？”，取消 + danger 主按钮“清空”）。

### 8.2 project.tsx 内弹窗/面板清单（按挂载顺序）

- 顶栏/通用：`CanvasNodeSearchModal`（`3142`）、`CanvasShareModal`（`3169`）、`CanvasVersionHistoryDrawer`（`3174`，AppDrawer）、`LibTVImportDialog`（`3186`）、`TapNowImportDialog`（`3191`）、`CanvasStylePickerModal`（`3197`）、`CanvasPrevisTemplateModal`（`3202`）、`CanvasShortcutsModal`（`canvas-project-top-bar.tsx:269`，AppModal，宽 `min(860px, 100vw−24px)`）。
- 节点浮层：`CanvasNodePanelOverlay` 角度面板（`3393`，640×540，`allowOverflow`，内 `CanvasNodeAnglePanel`）；`AppModal` 灯光面板（`3416`，flush centered，宽 720，无 title/footer，内 `CanvasNodeLightingPanel`）；`CanvasEmotionWorkspace`（`3429`，自有浮动工作区）；`CanvasNodePanelOverlay` 提示词面板（`3454`，`renderCanvasNodePanel(dialogNode)`）；`CanvasConnectionCreateMenu`（`3465`）。
- 媒体/任务弹窗（多数 Suspense 内 AppModal/AppDrawer）：`CanvasNodeInfoModal`（`3700`）、`CanvasDramaAdoptModal`（`3704`）、`CanvasMediaVersionModal`（`3710`）、`CanvasSubtitleDialog`（`3724`）、`CanvasVideoFrameDialog`（`3744`）、`CanvasVideoSegmentDialog`（`3750`）、`CanvasVideoEnhanceDialog`（`3766`）、`CanvasTimelineDialog`（`3772`）、`CanvasCharacterReferenceModal`（`3808`）、`CanvasTextEditorModal`（`3820`）、`CanvasDrawingEditorModal`（`3843`）、`AiArtCritiqueModal`（`3874`）、`CanvasPanoramaConfigModal`（`3891`）、`StoryboardAssetPickerModal`（`3911`）、`CanvasScriptEditor`（`3964`，非 Modal，脚本编辑器）、`CanvasPrevisWorkbench`（`3999`，3D 预演台）。
- 聚合对话框：`CanvasProjectMediaDialogs`（`4018`，裁剪/标注/区域编辑/图层分解/文字识别/放大/超分，内部走 AppModal，如 `canvas-node-crop-dialog.tsx` 宽 780）；`CanvasProjectStatusDialogs`（`4058`）：裸 antd `Modal` 任务详情 `min(920px,100vw−32px)`（`:35`）、AI 超分（`:76`）、清空画布确认（`:104`，danger primary 按钮）；`AppModal` 视频预览 `min(1200px,100vw−32px)` flush（`:80–93`）；`BatchGenerationSettingsDialog`（`4078`）；`AssetPickerModal`（`4084`）；`CanvasPoseLibraryModal`（`4089`）；`CanvasCharacterLibraryModal`（`4094`）；`CanvasProjectAssetModal`（`4109`）；`CanvasAssetView` 资产视图层（`4124`，非弹窗）。

## 9. 底部 / 顶部状态

- 同步状态 `pages/canvas/canvas-sync-status.tsx`（注入顶栏 `syncIcon`）：六态 `synced / pending_local / submitting / catching_up / resetting / conflict`（`:21–28`）+ 会话降级 caveat；图标 `CloudCheck / CloudUpload / LoaderCircle / CloudOff`；色调 `done / pending / error / attention`。触发点圆形，图标 `size-4`；文案 key `canvasPage.syncStatus.*`。
- 样式 `pages/canvas/canvas-sync-status.css`：`--done` success 绿、`--pending`/`--attention` warning 琥珀、`--error` error 红（`:8,11,14,17`）。
- 活跃任务面板 `components/canvas/canvas-active-task-panel.tsx`：绝对定位 `z-panel-floating`，宽 `var(--canvas-panel-width)`，`left-3/right-3`（`align` 决定左右），`rounded var(--panel-radius)`，1px 边框，`backdrop-blur-2xl`（`:41,47`）；header `min-h-12`，`size-8` primarySoft 瓷砖内 `ListTodo size-4`（`:60–61`），标题 + 进行中计数 + `LoaderCircle size-4` 转圈 + `ChevronUp/Down` 折叠箭头（`:64–72`）；列表 `max-h min(70vh,520px)`（`:85`）；卡片阶段/进度/积分 `Coins`/取消 `XCircle`/阶段 `Clock3`（`:189,194,229`）。
- Agent HUD `components/canvas/canvas-agent-hud.tsx`：跟随开关 `LocateFixed/LocateOff`（`:12`），节点数 + 连线数（`:16,18`）；紧贴 zoom 条右侧；`canvas-agent-hud` 高 32px，`backdrop-filter: blur(16px)`（`canvas-agent-focus.css:103–116`）。
- 版本号/保存状态：版本历史抽屉内列 revision；保存态由同步状态表达；缩放百分比在 `CanvasZoomControls` 精度按钮（§4.4）。

## 10. 设计系统

### 10.1 入口与主题机制

- 样式入口：`application.tsx:4` `import "./styles/globals.css"`；另引 `shared/model-picker.css`、`shared/overlays.css`、`shared/scrollbars.css`（`application.tsx:5–7`）；布局样式 `workspace-product.css`、`studio-theme.css`（`layouts/user-layout.tsx:17,19`）。
- `globals.css:1–3`：`@import "tailwindcss"`、`tw-animate-css`、`shadcn/tailwind.css`；`:8` `@custom-variant dark (&:is(.dark *))`。
- 强制深色：`index.html:2` `<html lang="zh-CN" class="font-sans dark" style="color-scheme: dark">`，body 黑底。
- 全局主题 store `stores/use-theme-store.ts`：`theme:"dark"`，`setTheme` 空操作，merge 强制 dark；持久化名 `yingce:theme_store`（`:14–20`）。
- 画布主题 store `stores/canvas/use-canvas-theme-store.ts`：默认 `dark`，`setTheme` 空操作，merge 强制 dark；持久化名 `yingce:canvas-theme`（`:12–16`）；`useCanvasThemeScope` 标 active（`:20–27`）；`useActiveTheme()` active 时返回画布主题（`:29–34`）。
- 画布主题对象 `lib/canvas-theme.ts`：`canvasThemes {light,dark}`（`:6`）、`DEFAULT_CANVAS_COLOR_THEME="dark"`（`:3`）、`CANVAS_CONNECTION_STROKE_WIDTH=1.4`（`:4`）。

### 10.2 字体（`globals.css:21–23`）

- `--font-sans`: `"Inter Variable","Inter","Inter Fallback","PingFang SC","Hiragino Sans GB","Microsoft YaHei",ui-sans-serif,system-ui,sans-serif`。
- `--font-mono`: `"JetBrains Mono Variable","JetBrains Mono",ui-monospace,SFMono-Regular,Menlo,Consolas,monospace`；`--font-heading` 同 sans。

### 10.3 间距（4px 栅格，`globals.css:70–84`）

`--space-0:0`、`--space-half:2`、`--space-1:4`、`--space-2:8`、`--space-3:12`、`--space-4:16`、`--space-5:20`、`--space-6:24`、`--space-7:28`、`--space-8:32`、`--space-10:40`、`--space-12:48`、`--space-16:64`、`--space-20:80`、`--space-24:96`（px）。

### 10.4 字号阶梯（`globals.css:89–107`）

`--fs-nano:7`（缩略图示意）、`--fs-label:11`（标签/徽章/角标）、`--fs-caption:12`（说明/元信息）、`--fs-ui:13`（控件/导航/紧凑正文）、`--fs-body:14`（正文）、`--fs-heading:16`（区块/弹窗标题）、`--fs-title:22`（页面标题）、`--fs-display:32`（hero 数字/营销标题）；行高 `--lh-body:1.65`、`--lh-heading:1.3`；字距 `--ls-title:-0.015em`、`--ls-caps:0.04em`。字重只用 400/500/600。

### 10.5 圆角（`globals.css:128–140`）

`--r-xs:4`、`--r-md:8`、`--r-lg:12`、`--r-2xl:16`、`--r-full:9999`；`--r-sm/--r-xl` 为别名；徽章/勾选/细条=4，按钮/输入/菜单=8，卡片/浮层/面板=12，大容器/弹窗=16。

### 10.6 阴影 / 抬升（`globals.css:144–162`）

- 阴影：`--shadow-xs` 1px 2px；`--shadow-sm` + 2px 8px；`--shadow-md` + 4px 16px；`--shadow-lg` + 8px 24px；`--shadow-xl` + 16px 40px；`--shadow-2xl` + 24px 56px；glow `--shadow-glow-sm/md/lg`（蓝白 12/24/40px）。
- 抬升（两主题均黑影，靠 hairline 分层）：`--elevation-hairline`、`--elevation-card`、`--elevation-card-hover`、`--elevation-overlay`、`--elevation-panel`。

### 10.7 画布 / 面板 / 弹窗 token（`globals.css`）

- z 序（`:240–245`）：`--z-node:10`、`--z-node-active:20`、`--z-toolbar:30`、`--z-node-toolbar:50`、`--z-panel:60`、`--z-panel-floating:80`。
- 浮层安全区（`:267–271`）：`--canvas-inset-x/y:16px`、`--canvas-topbar-h:64px`、`--canvas-topbar-offset:calc(64px+8px)`、`--canvas-dock-popover-offset:50px`。
- Dock（`:1240–1256`）：图标 32px、带标签 36px；`--dock-blur:24px`；item 圆角 `--r-md`，带标签 `--r-lg`；popover z 30。
- 节点（`:1269–1277`）：`--node-radius:var(--r-lg)`=12；`--node-header-height:24`；`--node-title-fs:11`；`--node-badge-fs:10`；`--node-type-strip-width:3`；`--node-type-badge-size:20`；z content 30 / overlay 40 / handle 50。
- 面板/弹窗（`:1301–1315,1335–1336`）：`--modal-radius:var(--r-lg)`；`--modal-width-compact:480`、`standard:640`、`wide:920`；`--modal-overlay-opacity:0.5`；`--panel-radius:var(--r-2xl)`=16；`--canvas-sidebar-width:232`；`--canvas-panel-width:min(332px, 100vw−24px)`。
- 移动端覆写（`:2053–2056`）：topbar-h 56、inset 12、popover offset 46（另一处 48，`:2359–2362`）。

### 10.8 动效时长 / 缓动（`globals.css:276–288`）

- 时长：`--motion-dur-instant/fast:150ms`、`--motion-dur-base/enter:200ms`、`--motion-dur-slow/emphasize:250ms`、`--motion-dur-exit:150ms`。
- 缓动：`--motion-ease-out: cubic-bezier(0.22,1,0.36,1)`；`--motion-ease-in: cubic-bezier(0.64,0,0.78,0)`；`--motion-ease-in-out: cubic-bezier(0.64,0,0.36,1)`；`--motion-ease-overshoot: cubic-bezier(0.34,1.56,0.64,1)`；`--motion-ease-linear: linear`。
- `--motion-scale:1`（`:296`）；`--motion-dur-*-calc = dur × --motion-scale`（`:686–689`）；reduced motion 下用 `useReducedMotion` / `motion-reduce:animate-none`。

### 10.9 画布主题具体色值（`lib/canvas-theme.ts`）

- 暗色（`:78–147`）：连线 `stroke #737373`、`beam #e5e5e5`；画布 `background #000000`、dot/line `rgba(255,255,255,.32)`、`selectionFill rgba(255,255,255,.12)`；节点 `fill #181818`、`panel #141414`、`stroke rgba(255,255,255,.12)`、`edge rgba(255,255,255,.18)`、`shadow 0 8px 24px rgba(0,0,0,.34)`、`hoverShadow 0 12px 30px rgba(0,0,0,.46)`、`activeStroke #f1f1f1`、`placeholder #737373`、`text #ededed`、`muted #a3a3a3`、`faint #666666`、`agentUserMessage #182b40`；工具栏 `panel rgba(20,20,20,.97)`、`border rgba(255,255,255,.1)`、`item #d4d4d4`、`itemHover rgba(255,255,255,.07)`、`activeBg rgba(255,255,255,.10)`、`activeText #f5f6f8`；accent `primary #f5f5f5`、`primarySoft rgba(255,255,255,.11)`、`onPrimary #131313`、`danger #fb7185`。
- 亮色（`:7–77`）：连线 `stroke #a3a3a3`、`beam #404040`；画布 `background #f0f0f0`、dot/line `rgba(0,0,0,.80)`、`selectionFill rgba(17,17,17,.10)`；节点 `fill #ffffff`、`panel #ffffff`、`stroke #e2e4e8`、`edge rgba(15,23,42,.16)`、`shadow 0 6px 18px rgba(15,23,42,.08)`、`hoverShadow 0 10px 24px rgba(15,23,42,.12)`、`activeStroke #111827`、`placeholder #9ca3af`、`text #111827`、`muted #6b7280`、`faint #9ca3af`；accent `primary #171717`、`primarySoft rgba(17,17,17,.10)`、`onPrimary #ffffff`、`danger #f87171`。
- 节点类型色板（`globals.css:41–50`，oklch）：image 琥珀 `0.75 0.15 75`、video 品红 `0.65 0.22 350`、text `0.45 0.02 250`、audio `0.7 0.13 220`、config `0.55 0.04 250`、script 紫 `0.6 0.18 300`、drawing 赭石 `0.65 0.12 55`、frame 翠绿 `0.7 0.15 155`、character 桃红 `0.78 0.13 20`、skill 橙 `0.7 0.17 55`。
- 状态色（`globals.css:53–56`）：success `#16a34a`、error `#dc2626`、loading `#2563eb`、warning `#d97706`。

## 11. i18n

- 初始化：`web/src/i18n/index.ts`，单实例 `i18next.createInstance()`（`:12`）；`initAsync:false`、`fallbackLng:false`、`returnNull:false`、`interpolation.escapeValue:false`（`:20–27`）；单 namespace `translation`；启动 `i18nReady` gate，渲染前 await（`:17`）。
- 语言：`i18n/locales.ts:3–10` 六种 `zh-CN / en-US / fr-FR / de-DE / ja-JP / ko-KR`；默认 `zh-CN`（`:14`）。
- 资源组织：按 area 分目录 `messages/areas/<area>/<locale>.ts`；area 清单见 `i18n/areas.ts`：`account、canvasA、canvasB、canvasC、canvasPage、create、drama、ecommerce、home、library`；按语言 chunk `resources.<locale>.ts`（`i18n/resources.ts`）。`areas.ts` 注释：测试专用，生产勿 import。
- 语言状态：`stores/use-locale-store.ts`，持久化名 `yingce:locale`；切换走 `switchLocale`：保存偏好后**整页 reload**（`i18n/index.ts:59–63`）；未加载语言不切换（`:30`）。
- 高频 key 示例（zh-CN）：
  - `canvasPage.common.image/video/unknownError/layer`（`i18n/messages/areas/canvasPage/zh-CN.ts:3–30`）。
  - `canvasPage.syncStatus.synced/pendingLocal/submitting/catchingUp/resetting/conflict/sessionOnly`（`canvasPage/zh-CN.ts:202–211`）。
  - `canvasPage.taskStatus.queued/running/succeeded/failed/canceled`；`canvasPage.shortcuts.*`；`canvasPage.mediaTools.*`。
  - `canvasA.media.image/video/audio/text`（`i18n/messages/areas/canvasA/zh-CN.ts:3–8`）；`canvasA.mediaNoun.*`（`:9–14`）；`canvasA.replyOptions.label`（`:15`）；`canvasA.drawing.excalidrawNotReady/tldrawNotReady/tldrawBoundsFailed`（`:18`）；`canvasA.assetTree.label/primaryVersion`（`:23`）；`canvasA.audioSettings.noVoice/label`（`:27`）；`canvasA.connections.clippedHint/scrollToView`（`:31`）；`canvasA.camera.label/labelEnabled/short`（`:35`）；`canvasA.activeTasks.title/inProgress/label`（`:106`）。
  - `canvasC.toolbar.appearance/appearanceSubtitle/mediaInfo`（`i18n/messages/areas/canvasC/zh-CN.ts`）。
- 硬编码中文（部分用户可见文案未走 `t()`，坐标）：
  - `canvas-node-media-content.tsx:86` “多视角参考 · 待生成”、`:89` “空图片节点”、`:165` “空视频节点”、`:188` “正在加载视频”/“视频资源不可用”、`:224` “空音频节点”。
  - `canvas-node-status-content.tsx:67` “查看详情”。
  - `canvas-video-frame-dialog.tsx:120`、`canvas-video-segment-dialog.tsx:244` “视频预览加载失败，请检查素材是否仍然可用”/“正在加载视频…”；`canvas-video-segment-dialog.tsx:351` 片段提示。
  - `canvas-batch-table-node.tsx:664` “待生成”；previs 工具栏（`previs-world-toolbar.tsx`）机位/镜头/动画/出片/白膜/深度图等亦硬编码；其余中文多为注释。

## 12. 图标与资产

- 图标库：画布内主要 `lucide-react`（常用名见 §3 条目清单）；`@ant-design/icons` 仅用于 payment-brand-icons / admin plugins（`AlipayCircleFilled/WechatFilled/QqCircleFilled`），`components/canvas` 内 0 直接引用。
- 模型 logo：`components/model-logo.tsx`，`@lobehub/icons` `Mono/Color` glob（`:16`）；`toc` 导入（`:5`）。
- 头像：`pages/create/inspiration-author-avatar.tsx`，`@dicebear/core/lite` + `styles/shapes.json`（`:1–2`）。
- 品牌 Logo：`web/public/logo.svg`；`BrandLogo` 组件 `components/brand/brand-logo`，fallback `<img src="/logo.svg">`（`agent-welcome.tsx:24`）；`welcome.css`/`globals.css` 另有 `mask: url("/logo.svg")` 用法。
- 空状态/素材插图：`public/images/canvas/`：`folder-default-cover.png` + `folder-theme-ember/obsidian/pearl.png`。
- 其他 public 资产（记录位置，不复刻结论）：`public/icons/` claude/deepseek/gemini/glm/grok/linuxdo/openai.svg + zhifufm-logo.png；`public/camera-controls/cameras/` 9 款 png、`/lenses/` 10 款 png；`public/canvas/models/` tflite + facecap.glb + previs-repro-triangle.gltf；`public/doll/` avatar.json + 14 个 mascot mp4；`public/ecommerce-models/` 14 张 png；`public/inspiration-thumbs/`（haohaoxue/seedance/youmind 子目录 webp）+ `/inspirations/` gallery-pool.json；`public/lighting-presets/` 8 张 png；`public/short-drama-styles/` 39 张 jpg；`public/live2d/` live2dcubismcore.min.js + NOTICE；`public/mediapipe` wasm；`public/three` basis wasm；`public/welcome/` workbench-canvas/create/project.webp + credits.html；`public/commerce/` 平台/flag svg；`public/previs/` mannequin.glb。

## 13. 动画与手势库

- 动效库：`motion/react` v12（`motion ^12.42.2`，`package.json:71`）；`web/src` 下 43 个 `.tsx/.ts` 从 `motion/react` 引入；覆盖 active-task-panel、asset-tray、context-menu、cloud-agent-composer/chat-ui、emotion-workspace、file-drop-overlay、focus-mode-bar、node-camera/emotion/angle/lighting dialog、toolbar、workspace-overlays、zoom-controls、previs-canvas-dock、toolbar-settings-modal、project-feedback 等；creation-workspace 用 `motion` Reorder。
- **未使用**：framer-motion、dnd-kit、react-dnd、react-spring（0 匹配）；拖拽为自写 pointer 捕获（见 §4/§6）。
- CSS keyframes（组件内）：
  - `components/canvas/canvas-agent-presence.css:55` `canvas-agent-presence-pulse`。
  - `canvas-cloud-agent.css`：`agent-context-spin` 1.4s linear（`:295`）、`agent-media-batch-running` 1.4s in-out（`:687`）、`agent-operation-sheen` 3.6s linear（`:1130`）、`agent-reasoning-pulse` 1.5s in-out（`:1476`）、`agent-working-pulse`（`:1784`）、`agent-chat-rise/slide-in/pop/fold-in/caret`（`:2694–2738`）、`agent-activity-breathe`（`:2983`）。
  - `canvas-file-upload.css:109–112`：`canvas-file-upload-drift/sheen/preview-in/pulse`。
  - `canvas-grid-split-picker.css:101` `canvas-grid-split-picker-in`；`canvas-image-state.css:97` `canvas-image-state-in`；`canvas-pose-library-modal.css:496` `pose-image-shimmer`；`canvas-short-drama-entry.css:50/76` `canvas-entry-ripple/click-ripple`；`previs/canvas-previs-workbench.css:120/2787/3483/3855` `pd-appear/pv-pulse/pv-record-pulse/previs-thumb-shimmer`。
- CSS keyframes（globals.css）：`canvas-node-done-chip`（`:14465`）、`canvas-node-status-pulse`（`:14480`）、`canvas-media-reveal/-cover/-sweep`（`:14524–14542`）、`canvas-image-skeleton`（`:14573`）、`canvas-media-fade`（`:14626`）、`canvas-task-progress-shimmer` 1.4s linear infinite（`:14636`）、`canvas-panel-in`（`:14657`）、`canvas-node-panel-placement-blur`（`:14669`）、`canvas-connection-flow`（`:14684`）、`canvas-connection-comet` 1.5s ease-linear infinite（`:14691`）、`canvas-batch-child-in/out`（`:14917/14934`）、`workspace-state-enter`（`:14947`）。
- CSS keyframes（pages/canvas）：`canvas-agent-focus.css:14` `canvas-agent-focus-pulse` 1.3s ease-out forwards（inset -6px，2px 描边扩散）；`:44` `canvas-agent-node-enter` 200ms ease-out；reduced motion 关闭动画（`:31–36,53–57`）。
- `index.html:46,54` `appearance-bootstrap-sweep` 1.6s `cubic-bezier(0.4,0,0.2,1)` infinite（首屏空 root 进度线）。
- 常见 transition：`background/opacity` 用 `var(--motion-dur-fast)` ease-out；`transform` 160ms ease-out；`width` 240ms ease。

## 附：关键依赖与视觉/交互归属（`web/package.json`，不等于新项目会引入）

- UI/弹窗：`antd ^6.5.1`、`@ant-design/x ^2.9.0`、`@ant-design/icons ^6.3.2`、`radix-ui ^1.8.1`、`react-aria-components ^1.21.1`、`shadcn ^4.13.1`、`tailwindcss ^4.3.3` + `@tailwindcss/postcss`。
- 富文本/代码：`@tiptap/* 3.28.0`、`@uiw/react-codemirror` + `@codemirror/lang-json`。
- 媒体：`@vidstack/react 1.15.6`、`@excalidraw/excalidraw 0.18.1`、`tldraw 5.2.5`、`leafer-ui ^2.2.7`、`three ^0.185.1` + `@react-three/fiber/drei`、`pixi.js 6.5.10` + `pixi-live2d-display 0.4.0`、`@mediapipe/tasks-vision`、`@ffmpeg/*`、`recharts ^3.9.2`。
- 状态/数据：`@tanstack/react-query ^5.101.2`、`zustand ^5.0.14`、`localforage ^1.10.0`、`idb 8.0.3`、`axios`、`dayjs`、`nanoid`、`json-canonicalize`。
- 文案：`i18next ^26.7.1`、`react-i18next ^17.1.12`；路由 `react-router ^8.2.0`；图标 `lucide-react ^1.25.0`；动效 `motion ^12.42.2`。
- 内容/导入：`react-markdown`、`remark-gfm`、`streamdown`、`mammoth`、`file-saver`、`copy-to-clipboard`、`fflate`、`clsx`、`tailwind-merge`、`cva`。
- 图标/头像：`@lobehub/icons 5.16.0`、`@dicebear/core + styles 11.2.0`。
