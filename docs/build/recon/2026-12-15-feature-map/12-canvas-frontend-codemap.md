# 12 canvas 前端代码地图（只读侦察，2026-12-15）

> 侦察对象：老仓库 `F:\Trae projects\open-ai-canvas-pr3\web\src` 下 canvas 前端。本文件只做**功能触发、数据流、结构落点**测绘；外观（颜色/尺寸/动画时长）已由 `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` 覆盖，不重复。
> 证据格式 `file:line`；查不到的结论标注 **未验证**。新仓库落点以 `docs/build/recon/2026-12-15-feature-map/02-new-repo-current-state.md` 与实际文件存在性为准。

## 1. 范围与边界

**已读**

- 页面：`web/src/pages/canvas/`（`index.tsx` 列表、`project.tsx` 主画布、`shared.tsx` 分享只读页、`canvas-project-top-bar.tsx`、`canvas-sync-status.tsx`、各 `use-canvas-*.ts` 控制器与弹窗装配文件）。
- 组件：`web/src/components/canvas/` 下表点名的视口、节点、连线、工具栏、面板、浮层文件。
- 注册表/规则：`web/src/lib/canvas/node-registry/**`、`tool-registry/**`、`canvas-node-spec.generated.json`、`canvas-theme`、各 `canvas-*.ts` 纯规则模块。
- 状态/接口：`web/src/stores/canvas/**`、`use-asset-store`、`use-sync-progress-store`、canvas 相关 `services/api/*`、`services/canvas-*`、`services/user-data-sync.ts`、`types/canvas.ts`。

**未读 / 未测绘**

- `components/canvas/previs/**`、`lib/canvas/previs/**`、`pages/canvas/use-canvas-previs.ts`：确认为 previs 系，不在本轮范围（仅在 §3.6、§7 作为耦合证据提及）。
- drama / shortplay / ecommerce / workbench / admin / agent 内核；只记录 canvas 侧调用点。
- 后端实现、openapi 契约细节（见 `11-canvas-backend-codemap.md` 与 `01-api-route-inventory.md`）。
- 未跑构建/测试/安装；未修改老仓库与新仓库任何文件。

**外部域交界口径**：只记 canvas 前端侧调了哪个端点、传什么形状、听什么事件；对方域实现不展开。

## 2. 入口清单

| ID | 路由 | 页面文件 | 守卫 / 壳 | 关键行为与数据 | 老代码落点 | 成熟度 |
| --- | --- | --- | --- | --- | --- | --- |
| R-1 | `/canvas` | `pages/canvas/index.tsx`（580 行） | `RequireAuth` 包在 `UserLayout` 内；懒加载 | 画布卡片列表：远端分页查询 + 本地缓存兜底；新建/进入/导入 zip/导出/批量删除/加入项目 | router.tsx:254；routes/workspace-route-modules.ts:7；index.tsx:62-76, 95-110 | 完整可用 |
| R-2 | `/canvas/:id` | `pages/canvas/project.tsx`（3971 行） | `RequireAuth`；`AuthenticatedWorkspaceLayout` 套 `UserLayout` + `Suspense`；懒加载 | 主画布：装配 Provider、壳分区、全部控制器、取数与同步 | router.tsx:256-262；workspace-route-modules.ts:8；router.tsx:93-106 | 完整可用 |
| R-3 | `/share/canvas/:token` | `pages/canvas/shared.tsx`（620 行） | 无 `RequireAuth`，`fullScreenDeferred` 全屏加载 | 分享只读：按 token 拉公开快照；节点/连线/视口可看，编辑操作被拦截提示 | router.tsx:135；shared.tsx:25, 32-56；services/api/canvas-share.ts:30 | 完整可用（只读） |

> `/canvas` 列表页与 `/canvas/:id` 都在工作区布局内；分享页独立于 `UserLayout`（router.tsx:135 vs 254-262）。

## 3. 代码地图

### 3.1 路由与页面装配

**路由注册**

- `/canvas`：`RequireAuth → deferred(<CanvasPage/>)`，`CanvasPage = workspaceRoutePages.canvas`，lazy `@/pages/canvas`（router.tsx:59, 254；workspace-route-modules.ts:7）。
- `/canvas/:id`：`RequireAuth → <CanvasProjectPage/>`，lazy `@/pages/canvas/project`（router.tsx:60, 256-262；workspace-route-modules.ts:8）。
- `/share/canvas/:token`：`fullScreenDeferred(<SharedCanvasPage/>)`，lazy `@/pages/canvas/shared`（router.tsx:61, 135）。
- 路由级懒加载预取：深链 `/canvas/:id` 命中时 warm `canvasProject` chunk（workspace-route-modules.ts:77-80）。

**R-2 主画布装配链（project.tsx）**

- 外层 `CanvasPage` 做 mounted 守卫，未挂载返回 `CanvasRefreshShell`，挂载后渲染 `CanvasViewportPage`（project.tsx:349-360）。
- `CanvasViewportPage` 内消费 antd `App.useApp()` 的 message/modal（364）；读取用户 scope、容器 ref、一组 `useState` 页级状态（367-457）。
- Provider 嵌套（JSX 落点）：
  - `CanvasNodeResizeMotionProvider`（key=projectId）— project.tsx:3040
  - `CanvasOverlayLayerProvider` — project.tsx:3094
  - `CanvasNodeActionContext.Provider` + `CanvasNodeGraphContext.Provider` — project.tsx:3244-3245
  - 全局主题 scope：`useCanvasThemeScope()` — project.tsx:350
- 壳分区（自上而下 / 从左到右）：

| 分区 | 组件 | 落点 |
| --- | --- | --- |
| 左侧停靠面板（资产/节点列表/任务/历史） | `CanvasWorkspacePanel` | project.tsx:3054-3079 |
| 短剧侧栏 | `CanvasDramaSidebar` | project.tsx:3082-3092 |
| 顶栏（标题、撤销重做、保存、上传、分享、版本历史、搜索、专注模式） | `CanvasTopBar` | project.tsx:3099-3136；组件 `pages/canvas/canvas-project-top-bar.tsx:20-49` |
| 视口（背景/网格/平移缩放/手势） | `CanvasViewport` | project.tsx:3208-3243；组件 `components/canvas/canvas-viewport.tsx:52-73` |
| 世界层（节点 + 连线 + 拖拽预览 + 框选框 + 对齐引导） | `CanvasProjectWorldLayers` | project.tsx:3246-3316；文件 `pages/canvas/canvas-project-world-layers.tsx:27-90` |
| 协作 / 在线状态 | `CanvasCollaborationLayer`、`CanvasAgentPresence` | project.tsx:3319, 3322 |
| 右上角进行中任务浮层 | `CanvasActiveTaskPanel` | project.tsx:3324 |
| 落文件拖拽遮罩 | `CanvasFileDropOverlay` | project.tsx:3341 |
| 底部主工具条 | `CanvasToolbar` | project.tsx:3347-3349 |
| 节点浮层 / 连线创建菜单 / 框选工具条 / 节点悬停工具条 | `CanvasNodePanelOverlay`(×2)、`CanvasConnectionCreateMenu`、`CanvasProjectSelectionToolbar`、`CanvasNodeToolbar` | project.tsx:3393, 3454, 3466, 3494, 3525 |
| 缩放控件 | `CanvasZoomControls` | project.tsx:3606 |
| 画布右键菜单 | `CanvasProjectContextMenu` | project.tsx:3622 |

**R-1 列表页装配**：`WorkspacePage` 壳 + `CollectionToolbar`（排序/筛选/关键词）+ `CollectionGrid` 卡片网格 + 无限滚动哨兵；隐藏 file input 做 zip 导入（index.tsx:470-575）。

**R-3 分享页装配**：独立 `CanvasViewport` + 节点/连线/工具条/缩放控件渲染；无工作区面板、无提交写路径；`unauthorized` 回调统一拦截编辑动作（shared.tsx:8-15, 56）。

### 3.2 画布内核地图

#### 3.2.1 视口控制器与视口组件

| 职责 | 文件 / 符号 | 证据 |
| --- | --- | --- |
| 页级视口状态 | `useState<ViewportTransform>` + `viewportRef` 镜像 | project.tsx:399, 492 |
| 视口手势状态（平移/捏合/初始点） | 组件内 `panState` / `PinchState` / `scaleRef` | canvas-viewport.tsx:77-89, 41-50 |
| 平移/缩放/居中/聚焦/Agent 镜头跟随编排 | `useCanvasViewportController` | pages/canvas/use-canvas-viewport-controller.ts:26-57；project.tsx:861 接线 |
| 预览帧直接写 DOM（不进 React 状态） | `applyCanvasLiveViewport` / `subscribeCanvasViewportPreview` | use-canvas-viewport-controller.ts:60-67；canvas-viewport.tsx:8 |
| 视口变换提交 | `commitViewport` 写回 `setViewport` | use-canvas-viewport-controller.ts:69-79 |
| 滚轮意图（离散滚动 vs 缩放、触控板捏合） | `resolveCanvasPointerIntent`、`createCanvasWheelIntent`、`isDiscreteCanvasWheel` | canvas-viewport.tsx:4-6, 35-39 |
| 容器尺寸观察 | `ResizeObserver`（页内 effect） | project.tsx:840-843 |
| 网格度量 /  bleed | `canvasGridMetrics`、`CANVAS_GRID_BLEED` | canvas-viewport.tsx:8；背景色由 `resolveCanvasGridColor` 派生（canvas-viewport.tsx:3） |

#### 3.2.2 节点渲染

| 职责 | 文件 / 符号 | 证据 |
| --- | --- | --- |
| 世界层遍历、堆叠序、背板/子画布children 归集、渐进挂载 | `CanvasProjectWorldLayers` | canvas-project-world-layers.tsx:8-21, 27-90 |
| 单节点外框（选中/悬停/标题/句柄/调整手柄） | `CanvasNode` | components/canvas/canvas-node.tsx（950 行） |
| 节点内容总分派：自定义渲染 → 插件渲染 → 壳内容 | `CanvasNodeContent` | canvas-node-content.tsx:86-107 |
| 特殊类型内容分派（角色卡/风格占位/故事输入/批量表/脚本/previs） | 页面内 `renderCanvasNodeContent` | project.tsx:2582-2682 |
| 媒体内容（图/视频/音频体、加载、失败、预览） | `CanvasNodeMediaContent` | components/canvas/canvas-node-media-content.tsx（905 行） |
| 运行状态内容（阶段/耗时/进度/失败重试/合规拦截） | `CanvasNodeStatusContent` | canvas-node-status-content.tsx:1-30 |
| 脚本行表节点 | `CanvasScriptNodeContent` | components/canvas/canvas-script-node.tsx（1042 行）；行表子件 `canvas-script-node-parts.tsx` |
| 批量表节点 | `CanvasBatchTableNodeContent` | components/canvas/canvas-batch-table-node.tsx |
| 背板 / 子画布 | `CanvasFrameNode`、`CanvasSubmapNode` | world-layers.tsx:8,10 |
| 渲染预算 / LOD / 空间索引 / 可见性裁剪 | `useCanvasRenderModel`；`canvas-node-lod.ts`、`canvas-spatial-index.ts`、`canvas-node-visibility.ts` | use-canvas-render-model.ts:1-19；project.tsx 传入 `candidateNodes / nodeRenderLODById / renderViewBounds`（3259-3262） |
| 分帧渐进挂载 | `useCanvasProgressiveNodeMount` | canvas-project-world-layers.tsx:21 |

#### 3.2.3 连线渲染与连线控制器

| 职责 | 文件 / 符号 | 证据 |
| --- | --- | --- |
| 连线路径计算与 SVG 渲染（含批量表锚点、裁剪提示、悬停光束） | `ConnectionPath` / `canvasConnectionPath` | canvas-connections.tsx:13-53 |
| 连线创建拖拽、落点命中、策略校验、批量连线规划、落库引用字段 | `useCanvasConnectionController`（957 行） | pages/canvas/use-canvas-connection-controller.ts:27-40；project.tsx 接线在 3292-3293 一类回调 |
| 连线可见性过滤 / 隐藏连线偏好 | `filterCanvasDisplayConnections`、`readCanvasHideNodeConnections`/`persistCanvasHideNodeConnections` | project.tsx:38, 411, 469-470 |
| 连线提案草稿 | `canvas-connection-drafts.tsx` | components/canvas/（目录清单） |

#### 3.2.4 选择、框选、拖拽、缩放、对齐

| 职责 | 文件 / 符号 | 证据 |
| --- | --- | --- |
| 节点/连线/框选手势编排、拖拽预览、背板落点 | `useCanvasSelectionController` | pages/canvas/use-canvas-selection-controller.ts:20-39, 41-53；project.tsx:1409 接线 |
| 选择策略（replace/add/toggle/subtract）、命中模式（contain/intersect）、边界索引 | `lib/canvas/canvas-selection.ts` | use-canvas-selection-controller.ts:8-16；types/canvas.ts:813-816 |
| 节点拖拽 / 调整大小 | `use-canvas-node-drag`（新框架对应）；老项目内 `useCanvasSelectionController` DragState；`use-canvas-node-resize.ts`、`canvas-node-resize-motion.tsx` | use-canvas-selection-controller.ts:41-51；components/canvas/use-canvas-node-resize.ts |
| 对齐引导上下文与吸附阈值 | `createNodeAlignmentContext` / `calculateNodeAlignment` | lib/canvas/canvas-project-domain.ts:442, 468；引导结果经 `alignmentGuides` 传入世界层（project.tsx:3229） |
| 快捷键（撤销/重做/复制/粘贴/删除/缩放/框选/聚焦/搜索） | `useCanvasKeyboard`；window `keydown`/`paste` 捕获 | pages/canvas/use-canvas-keyboard.ts:5-40, 222-226 |

#### 3.2.5 小地图、缩放控件、网格

| 职责 | 文件 / 符号 | 证据 |
| --- | --- | --- |
| 小地图（节点边界、视口矩形、拖拽定位） | `Minimap` | components/canvas/canvas-mini-map.tsx:23-45；渲染基元 `lib/canvas/canvas-minimap-render.ts` |
| 缩放控件（+/-/适应/实际大小/百分比） | `CanvasZoomControls` | components/canvas/canvas-zoom-controls.tsx（218 行）；project.tsx:3606 |
| 网格 | 背景模式 `dots/lines/blank`；度量在 `canvas-live-viewport` / `canvas-appearance` | canvas-viewport.tsx:3, 8；types/canvas.ts:57 |

#### 3.2.6 内核状态读写关系（谁读谁的状态）

- 页级 `nodes / connections / chatSessions / selectedNodeIds / viewport / hoveredNodeId` 由 `CanvasViewportPage` 持有（project.tsx:387-404），refs 做命令式读取（489-492）。
- `useCanvasRenderModel` 读 nodes/connections/assets/viewport/选中集 → 产出可见候选节点、LOD、空间索引、引用地图（use-canvas-render-model.ts:23-35）。
- 世界层读候选节点 + 引用地图 + 拖拽预览 → 渲染 `CanvasNode` / `ConnectionPath`（canvas-project-world-layers.tsx:39-67）。
- 视口控制器只通过注入的 `setViewport / setSelected*` 回调回写（use-canvas-viewport-controller.ts:35-40）；节点操作/连线控制器同理，不直接读 store。
- 持久化真源 `useCanvasStore` 由投影 effect 回写（见 §3.4）。

### 3.3 节点注册表与类型系统

#### 3.3.1 类型枚举与数据形状

- 内置枚举 `CanvasNodeType`：image / text / drawing / script / video / audio / frame / markdown / svg / html / panorama / media-conversion / batch-table / submap（types/canvas.ts:28-43）；插件类型走 `PluginCanvasNodeType` 字符串 brand（types/canvas.ts:46-47）。
- 节点数据形状 `CanvasNodeData`：`id/type/title/createdAt/updatedAt/position/width/height/parentId/scopeId/metadata`（types/canvas.ts:729-742）。
- 连线形状 `CanvasConnection`：`fromNodeId/toNodeId/handleId/anchorRatio/relation/storyboardRowId`（types/canvas.ts:744-754）。
- 运行状态 `CanvasNodeStatus = idle | success | loading | error`（types/canvas.ts:53）。

#### 3.3.2 注册表与默认尺寸 / 最小尺寸 / 锁比例

- 定义形状 `CanvasNodeDefinition`：label/icon/defaultTitle/defaultSize/minSize/keepAspectRatio/resourceKind/generationMode/showOutputConnection/acceptsInputKind/maxInputCount/inputKind/plugin（node-registry/node-definition.ts:16-60）。
- 模块级 Map 注册表；重复类型/归属冲突抛错；提供 owner、label、minSize、锁比例、素材类别、生成模式、输入类别等读取器（node-registry/node-registry.ts:7-26, 45-127）。
- 内置特征表 `BUILTIN_NODE_TRAITS`：图标、最小尺寸、锁比例、素材类别、输入类别、接受上游类别、最大输入数（builtin-nodes.tsx:70-179）。
- 装配：manifest 能力（label/尺寸/输入类别/连接限制）与 trait 合并为定义并注册（builtin-nodes.tsx:181-204）。
- 默认尺寸小表：`NODE_DEFAULT_SIZE` / `NODE_SPECS` 从 manifest 投影读取，缺条目直接抛错（constant/canvas.ts:22-27, 29-121）。
- 生成物：`canvas-node-spec.generated.json`（schemaVersion `canvas-capabilities/v7`，16 类型默认尺寸与连接约束）；全量字段表 `canvas-capability.generated.json`（450KB，不静态引入首屏，constant/canvas.ts:16-20 注释）。
- 图片节点特判最小尺寸：自由缩放 80×80，否则按长边 160 系数（node-registry.ts:84-89）。

#### 3.3.3 内容渲染分派与状态

- 渲染分派三级：`renderCanvasNodeContent`（页面内特殊类型，project.tsx:2582-2682）→ `CanvasNodeContent` 自定义/插件/壳分派（canvas-node-content.tsx:86-107）→ `CanvasNodeMediaContent` 媒体体。
- 状态内容：生成中（阶段、耗时、三段进度）、失败（重新获取/重新保存/重新生成）、合规拦截、空兜底（canvas-node-status-content.tsx:1, 25-30）。

#### 3.3.4 工具注册表（分组与顺序）

- 工具槽位 `ToolbarId = "main" | "selection" | "node-hover" | "add-node-menu"`（tool-registry/tool-definition.ts:9）。
- 类别 `ToolCategory`：navigation/history/create/appearance/selection/layout/arrange/danger/node-state/resource（tool-definition.ts:14）。
- 节点工具分组 `NodeToolbarGroup`：primary/adjust/camera/sheet/process/workspace/utility/more（tool-definition.ts:11）。
- 注册表按 toolbar 存数组；`getToolbarTools` 按 `defaultOrder` 升序；解析时先过 `applicable`，再套用户排序/隐藏，最后按类别边界插 separator（tool-registry/tool-registry.ts:15-23, 35-43, 81-103, 123-136）。
- 定义文件：`definitions/main-toolbar-tools.tsx`、`selection-toolbar-tools.tsx`、`node-hover-tools.tsx`、`add-node-menu-tools.tsx`；`definitions/index.ts` 导入即注册（tool-registry/definitions/index.ts:5-8）。
- 插件节点菜单命令按需从 `listCreatableNodeDefinitions()` 派生（tool-registry.ts:49-65, 115-117）。

### 3.4 状态与取数

#### 3.4.1 真源摆放（老项目现状）

- **页内 React 状态**：节点数组、连线数组、会话、选中集、视口、悬停、右键菜单等全在 `CanvasViewportPage` 的 `useState`（project.tsx:387-404）；配套 `useRef` 镜像供命令式回调读取（489-492）。
- **持久化真源**：Zustand `useCanvasStore`，形状 `CanvasProject[]`，每项目含 `revision/remoteContentHash/referenceFieldsVersion/edgePresentation/idCounters/projectId/title/createdAt/updatedAt/nodes/connections/chatSessions/activeChatId/starterMode/appearance/backgroundMode/showImageInfo/viewport/previsScenes/timeline`（stores/canvas/use-canvas-store.ts:21-46）。
- **资产真源**：`useAssetStore`（图片资产与 hydrated 标志，project.tsx:377-379）。
- **UI 真源**：`useCanvasUiStore`（列表页选中/删除/编辑标题，use-canvas-ui-store.ts:7-21）；`useCanvasThemeStore`、`useSyncProgressStore`、`useUserStore`、`useConfigStore`。
- **双写路径**：页内 effect 把当前 nodes/connections/会话/外观等投影回 store（lifecycle 436-446）；视口单独 500ms 防抖投影（lifecycle 448-458）。store 变更再经持久化中间件落本地。
- **服务端快照与本地草稿共存**：加载时先以本地缓存秒开，再拉远端做 rebase；未确认的本地编辑挂在 pending mutation journal 上重放（详见 §3.4.2、§3.4.4）。

#### 3.4.2 拉取画布

| 步骤 | 实现 | 证据 |
| --- | --- | --- |
| 进入画布生命周期 effect | `useCanvasProjectLifecycle`；hydrated 后触发 load | use-canvas-project-lifecycle.ts:127-128, 180-207 |
| 本地缓存秒开 | `useCanvasStore.getState().openProject(id)` 先 `applyRestoredProject` | lifecycle.ts:181-185 |
| 远端拉取 | `loadCanvasProjectForEditing` → `getRemoteCanvasProject`（GET `/canvas-projects/:id`，带 `If-None-Match` ETag） | user-data-sync.ts:366-407；api/user-data.ts:186-199 |
| 媒体引用装载 | `loadReferencedAssets(collectCanvasLoadAssetIds(remote))` | user-data-sync.ts:408 |
| 本地脏数据合并 | 以基线 rebase 本地编辑 `rebaseCanvasLocalEdits`；无基线时写 unverified-recovery 快照到 localForage | user-data-sync.ts:415-456 |
| 404 兜底 | 远端 404 且本地 `revision===0` 时保留本地草稿 | user-data-sync.ts:401-404 |
| 会话/资产兜底 | 聊天图片 hydrate 失败只 warning，不阻断编辑 | lifecycle.ts:195-206 |

#### 3.4.3 订阅与事件追赶

| 通道 | 实现 | 证据 |
| --- | --- | --- |
| 实时长连接 | `subscribeCanvasRealtime(canvasId, listener)`，按 scope+canvasId 复用 client，引用计数关闭 | services/canvas-realtime.ts:5-33 |
| 事件处理 | `canvas_changed` 推进目标水位并排程；`invalidate`/断线/ welcome 触发保守核对 | lifecycle.ts:410-425 |
| 事件追赶 | `runCanvasEventCatchUp` / `notifyCanvasEventChange` / `disposeCanvasEventCatchUps`；确认检查点持久化 | lifecycle.ts:31-32, 407, 427, 432；services/canvas-event-consumer.ts |
| 权威探测轮询 | 在线且无 Agent 活动 30s，否则 2s；`getCanvasSyncStatus` GET `/canvas-projects/:id/sync-status` | lifecycle.ts:395-409；api/user-data.ts:91-93 |
| 编辑租约 | `canvasEditLeases.tick` 2s 心跳；POST `/canvas-projects/:id/edit-lease` | lifecycle.ts:381-393；api/user-data.ts:107-109 |
| Agent 侧刷新订阅 | `subscribeAgentCanvasRefresh(project, previous, source, changes)` | lifecycle.ts:244-255；user-data-sync.ts:488 |

#### 3.4.4 保存触发与写路径

- **写形状**：本地编辑汇总成 operations 批次，PATCH `/canvas-projects/:id/operations`，单批上限 500 操作；返回 `mutationId` 与回执事件（services/canvas-mutation-batches.ts:4-10；api/user-data.ts:201-207）。
- **操作构造**：`buildCanvasOperations(base, next)` 做字段差分（user-data-sync.ts:1286；`canvas-field-patch.ts`）。
- **自动同步**：`scheduleRemoteUserDataSync()` 排程；`syncRemoteUserData(userId)` 批量落远端（user-data-sync.ts:764, 996）。
- **手动保存**：顶栏保存按钮 → `onSave={() => void saveCanvasProject()}`（project.tsx:3113）；`saveRemoteUserDataNow(projectId)` 立即 flush（project.tsx:667, 3787；user-data-sync.ts:1220）。
- **本地持久化**：zustand persist 中间件，存储为 localForage（按用户 scope 分键）；setItem 先写 localStorage journal（快速恢复），400ms 防抖后写 IndexedDB；队列/journal 失败保留待写（use-canvas-store.ts:641-704, 687-697）。
- **是否整份保存**：本地持久化是**整份项目快照**进 store（partialize 只留 `projects`，use-canvas-store.ts:806-809）；远端写路径是 operations 差分，但 store 投影仍把整份 nodes/connections/会话/视口/ previsScenes/timeline 一起承载（use-canvas-store.ts:35-45）。不存在"只写单字段 op"的前端契约。

#### 3.4.5 失败、离线与冲突提示

- **同步状态六态**：synced / pending_local / submitting / catching_up / resetting / conflict，由 sync-progress、目标水位、reset 标记、降级标志派生；`CanvasSyncStatus` 顶栏圆形图标展示（canvas-sync-status.tsx:21-28, 98-113）。
- **冲突判定**：`errorKind === "conflict"` 对应后端明确拒绝/缺基线/云端已删（canvas-sync-status.tsx:30-37）。
- **离线**：`navigator.onLine === false` 时跳过租约心跳（lifecycle.ts:382）；journal 与队列在本地保留待重试（use-canvas-store.ts:686-697）。
- **恢复**：rehydrate 后置 `hydrated=true`（use-canvas-store.ts:810-812）；journal 三路合并恢复，恢复失败保留未确认分支并标 pending（use-canvas-store.ts:603-639）。
- **冲突动作 UI**：未验证到老项目有"采用服务端版本 / 保留本地草稿重试 / 导出未保存草稿"三项动作的显式组件；现状是 rebase 后保留 pending 重放，冲突以 sync-status 错误态 + sync-progress message 呈现。**未验证**存在独立冲突横幅组件。

### 3.5 面板与浮层清单

| 面板 / 浮层 | 文件 | 管什么数据 | 证据 |
| --- | --- | --- | --- |
| 节点属性 / 提示词面板 | `canvas-node-prompt-panel.tsx`（742 行）、`canvas-node-prompt-config.ts`、`canvas-node-prompt-references.ts`、`canvas-node-prompt-resize.ts` | 节点生成配置（模型/比例/数量/提示词/参考引用） | components/canvas/ 目录清单；组件在 `CanvasNodePanelOverlay` 内挂载（project.tsx:3393, 3454） |
| 任务浮层（进行中生成任务） | `canvas-active-task-panel.tsx`（249 行） | 任务进度/额度/取消；数据来自 `useCanvasActiveTasks` | canvas-active-task-panel.tsx:16-30；use-canvas-active-tasks.ts:6-54 |
| 工作台任务面板 | `canvas-workspace-task-panel.tsx`、`canvas-workspace-task-list-item.tsx` | 侧栏任务列表 | components/canvas/ 目录；接线于 `CanvasWorkspacePanel`（canvas-workspace-panel.tsx:18） |
| 历史抽屉（本地操作历史） | `canvas-history-drawer.tsx`；hooks `useCanvasHistory` / `useCanvasOperationHistory` | 本地 undo/redo 操作记录、重试回溯 | canvas-history-drawer.tsx:11-12；project.tsx:525, 1842 |
| 远端版本历史抽屉 | `canvas-version-history-drawer.tsx` | 远端快照列表、恢复前备份；GET history / POST restore | canvas-version-history-drawer.tsx:8；api/user-data.ts:95-105；project.tsx:3172-3182 |
| 时间线弹窗（二期多轨） | `canvas-timeline-dialog.tsx`（1065 行） | 项目级 `TimelineProject`：视频/音频入轨、字幕片段、拖拽裁剪播放 | canvas-timeline-dialog.tsx:1-3；类型 `TimelineProject`（types/timeline.ts:113） |
| 快捷键面板 | `canvas-shortcuts-modal.tsx`；规则表 `lib/canvas/canvas-shortcuts.ts` | 快捷键清单展示 | canvas-shortcuts-modal.tsx:16；project.tsx 经 `shortcutRequestNonce` 打开 |
| 画布右键菜单 | `canvas-context-menu.tsx`（566 行）、`pages/canvas/canvas-project-context-menu.tsx` | 节点/画布级动作分组 | components/canvas/canvas-context-menu.tsx:34-35；project.tsx:3622 |
| 上传 / 媒体工具 | `use-canvas-upload.ts`（1061 行）、`use-canvas-media-tools.ts`（2181 行）、`canvas-upload-modal.tsx`、`canvas-file-upload-content.tsx`、`asset-picker-modal.tsx` | 文件/图片上传、转存、素材选取 | use-canvas-upload.ts:19-21, 279-284；project.tsx:958, 1122 接线 |
| 资产架 / 资产面板 | `canvas-asset-tray.tsx`、`canvas-asset-view.tsx`、`canvas-workspace-asset-panel.tsx`、`canvas-project-asset-modal.tsx` | 已上传素材浏览与插入 | components/canvas/ 目录 |
| 顶栏 | `canvas-project-top-bar.tsx`（272 行） | 标题编辑、新建/删除、保存、导入、撤销重做、分享、版本、搜索、专注模式 | canvas-project-top-bar.tsx:20-49 |
| 主工具条 | `canvas-toolbar.tsx`（346 行） | 主工具槽工具（选择/创建/外观/排列等） | components/canvas/canvas-toolbar.tsx；project.tsx:3347 |
| 节点悬停工具条 | `canvas-node-toolbar.tsx`（817 行） | 节点级工具分组（primary/adjust/camera/…） | components/canvas/canvas-node-toolbar.tsx |
| 冲突 / 合并 / 上传反馈 toast | `pages/canvas/canvas-project-feedback.tsx` | 操作回执、合并状态、上传状态提示 | project.tsx:123 |
| 同步状态徽标 | `canvas-sync-status.tsx` | 顶栏同步六态图标 | project.tsx:3122, 3329 |
| 导入弹窗 | `components/libtv-import-dialog.tsx`、`components/tapnow-import-dialog.tsx` | 第三方素材导入 | project.tsx:3184-3192 |

### 3.6 与外部域交界（仅 canvas 前端侧）

| 交界 | 前端调用点 | 端点 / 事件 | 证据 |
| --- | --- | --- | --- |
| 提交生成任务 | 执行器经 `submitBackendGenerationTask` → `createGenerationTask` | `POST /tasks`（含 projectId/type/prompt/provider/model/logicalModelId/idempotencyKey/input） | services/api/generation-task.ts:124, 189, 308；services/api/task-center.ts:163-172 |
| 拉任务状态 | `observeGenerationTaskStatus(es)`；列表 `listGenerationTasks` 10s 轮询 + `subscribeGenerationTasks`；文本流 `/tasks/:id/text-events` SSE | GET `/tasks`、GET `/tasks/:id`、POST `/tasks/:id/cancel`、POST `/tasks/:id/retry` | generation-completion-tracker.ts:24-45；use-canvas-active-tasks.ts:8-33；task-center.ts:193, 201, 426, 620 |
| 任务完成回投 | 完成追踪器通知；canvas 侧 `notifyCanvasTaskCreated`、window 事件 `canvas:task-created/cancelled` 触发列表刷新 | window CustomEvent | task-center.ts:167；use-canvas-active-tasks.ts:35-47 |
| 选素材 / 上传 | `uploadImage`（image-storage）、`uploadResourceFile`（api/resources）、`loadAssetsForUse` | 媒体 blob 缓存 + 资源服务 | use-canvas-upload.ts:21, 279-284；project.tsx:1011 |
| 画布变更写 | operations 批次 | `PATCH /canvas-projects/:id/operations` | api/user-data.ts:201-207 |
| 画布快照 / 历史 / 租约 / 状态 | 见 §3.4.2、§3.4.3 | GET `/canvas-projects/:id[/history...]`、POST edit-lease、GET sync-status | api/user-data.ts:91-109, 186-199 |
| 分享 | 创建/撤销/读取公开分享 | POST/DELETE/GET `/canvas-projects/:id/share`；GET `/public/canvas-shares/:token` | services/api/canvas-share.ts:18-30 |

> 生成链路上游（provider、模型目录、计费、额度）不在本轮展开；canvas 前端只见到任务合同与回执。

## 4. 不变量与可测断言

以下是老实现中**实际成立**、且可作为窄测试断言的规则（不含外观）：

1. **未注册节点类型兜底尺寸**：`getNodeMinSize` 未命中时返回 220×160；图片节点另有长边 160 系数特判（node-registry.ts:12, 79-89）。
2. **注册表唯一**：重复 type 或跨 owner 重复注册必须抛错（node-registry.ts:17-21）。
3. **manifest 缺内置类型即抛错**：装配内置定义时 `getManifestType` 缺失直接 throw（builtin-nodes.tsx:185）。
4. **视口隔离**：输入控件 / 富文本 / 弹窗 / 下拉内的滚轮不触发画布缩放（`CANVAS_WHEEL_IGNORE_SELECTOR`，canvas-viewport.tsx:35）。
5. **视口只经回调回写**：视口控制器不直接触碰 store，只调用注入的 `setViewport/setSelected*`（use-canvas-viewport-controller.ts:35-40）。
6. **本地视口不阻塞远端采纳**：远端快照合并时视口保留本地值（user-data-sync.ts:446, 461）；视口投影单独防抖、不算文档编辑（lifecycle.ts:448-458）。
7. **任务浮层过滤内部 Agent 任务**：`operation` 以 `cloud_agent` 开头的任务不上画布浮层（use-canvas-active-tasks.ts:57-59）。
8. **分享页只读**：编辑入口被 `unauthorized` 回调拦截，不产生写请求（shared.tsx:56）。
9. **素材引用按内容判定**：空内容节点不构成可引用素材（resourceKind 回调内判空，builtin-nodes.tsx:76, 84 一类）。
10. **失败语义**：画布加载失败且无本地缓存 → 导航回 `/canvas`；有本地缓存则保留编辑器、不被冷启动错误屏覆盖（lifecycle.ts:188-189, 220-222）。
11. **租约离线跳过**：`navigator.onLine === false` 时心跳 tick 直接返回（lifecycle.ts:382）。
12. **未验证**：老前端没有以 `OpID` 幂等键、`BaseRevision` 版本拒绝、LWW 冲突三分类为前提的写路径断言；其并发模型是基线 rebase + pending 重放。

## 5. 与 canvas2 / 新框架的对应关系

### 5.1 老文件 → 六层归属总表

> 新框架六层：`ui / hooks / model / api / messages / 装配(index)`。老仓库没有同构分层；下表按**职责最接近的一层**归类。"杂糅"表示单文件跨多层（详见 §5.3）。

| 老文件 / 文件组 | 职责 | 六层归属 | 备注 |
| --- | --- | --- | --- |
| `pages/canvas/index.tsx` | 画布列表页装配 + 取数 + 卡片网格 | 装配（杂糅：内嵌查询/排序/导入逻辑） | 580 行 |
| `pages/canvas/project.tsx` | 主画布装配 + 控制器接线 + 取数 + IO + JSX | 装配（重度杂糅，重灾区） | 3971 行 |
| `pages/canvas/shared.tsx` | 分享只读页装配 + 渲染 | 装配 / ui（杂糅） | 620 行 |
| `pages/canvas/canvas-project-top-bar.tsx` | 顶栏展示与回调 | ui | 272 行 |
| `pages/canvas/canvas-sync-status.tsx` | 同步状态徽标展示 | ui | — |
| `pages/canvas/canvas-shortcuts-modal.tsx` | 快捷键清单弹窗 | ui | — |
| `pages/canvas/canvas-project-context-menu.tsx` | 画布右键菜单编排 | ui | — |
| `pages/canvas/canvas-project-*dialogs.tsx`（media/status/world-layers/selection-toolbar/feedback） | 弹窗与浮层装配 | ui / 装配 | — |
| `pages/canvas/use-canvas-*.ts`（viewport/selection/connection/keyboard/upload/media-tools/node-operations/node-editor/generation*/history/drama/storyboard/batch-table 等） | 页级控制器与编排 | hooks（部分内含业务规则/IO，越界） | 见 §5.3 |
| `pages/canvas/install-canvas-projection-event.ts` | 快照变更投影与安装 | model | — |
| `components/canvas/canvas-viewport.tsx` | 视口容器 + 手势 + 背景网格渲染 | ui（内含 wheel/pinch 手势规则） | 562 行 |
| `components/canvas/canvas-node.tsx` | 节点外框 | ui | 950 行 |
| `components/canvas/canvas-node-content.tsx` | 节点内容分派 | ui / model（分派规则） | — |
| `components/canvas/canvas-node-media-content.tsx` | 媒体内容体 | ui | 905 行 |
| `components/canvas/canvas-node-status-content.tsx` | 状态内容体 | ui | — |
| `components/canvas/canvas-node-toolbar.tsx` | 节点悬停工具条 | ui | 817 行 |
| `components/canvas/canvas-toolbar.tsx` | 主工具条 | ui | 346 行 |
| `components/canvas/canvas-connections.tsx` | 连线 SVG 渲染 | ui | 191 行 |
| `components/canvas/canvas-mini-map.tsx` | 小地图渲染与定位 | ui | 152 行 |
| `components/canvas/canvas-zoom-controls.tsx` | 缩放控件 | ui | 218 行 |
| `components/canvas/canvas-workspace-panel.tsx` 及 `workspace-*` | 侧栏各面板 | ui | — |
| `components/canvas/canvas-active-task-panel.tsx` | 任务浮层 | ui | 249 行 |
| `components/canvas/canvas-timeline-dialog.tsx` | 时间线弹窗 | ui（内嵌数据编排） | 1065 行 |
| `components/canvas/canvas-script-node.tsx` | 脚本行表节点 | ui（内嵌行表规则） | 1042 行 |
| `components/canvas/canvas-context-menu.tsx` | 右键菜单 | ui | 566 行 |
| 其余 `components/canvas/canvas-*-dialog/popover/modal.tsx` | 各节点设置/媒体弹窗 | ui | 见目录清单 |
| `lib/canvas/node-registry/**` | 节点定义注册表与读取器 | model | — |
| `lib/canvas/tool-registry/**` | 工具注册表与解析 | model | — |
| `lib/canvas/canvas-node-spec.generated.json` / `canvas-capability.generated.json` | 生成物数据 | model（声明数据） | — |
| `lib/canvas/canvas-*.ts`（selection/frame/submap/connection-*/layout/spatial-index/reference-*/project-domain 等） | 纯规则、派生、归一化 | model | 多数无 React/IO |
| `lib/canvas-theme.ts`（注意：在 `web/src/lib/`，不在 `lib/canvas/`） | 主题 token 与类型 | model | — |
| `services/api/task-center.ts`、`services/api/user-data.ts`、`services/api/resources.ts`、`services/api/canvas-share.ts` | HTTP 合同封装 | api | — |
| `services/user-data-sync.ts`（119KB） | 画布会话/拉取/rebase/写批/事件消费编排 | api（杂糅：含合并状态机） | — |
| `services/canvas-realtime.ts`、`canvas-realtime-client.ts`、`canvas-event-consumer.ts`、`canvas-edit-leases.ts`、`canvas-event-authority-probe.ts` | 订阅/租约/探测适配 | api | — |
| `services/generation-completion-tracker.ts`、`task-media-sync.ts`、`project-asset-sync.ts` | 任务观察与媒体落地适配 | api | — |
| `stores/canvas/use-canvas-store.ts` | 画布持久化真源 | model（状态仓；新框架归 `model/store-*`） | 40KB |
| `stores/canvas/use-canvas-ui-store.ts`、`use-canvas-theme-store.ts`、`use-canvas-history-store.ts`、`use-canvas-prompt-preferences-store.ts` | 画布相关 UI/偏好仓 | model | — |
| `types/canvas.ts` | 前端领域类型 | model | 32KB |
| i18n：`web/src/i18n/resources.*.ts` 集中资源；无 feature 共置 messages | 文案 | messages（形态不符新框架：集中大表 + 模块级 `translate()`） | — |

### 5.2 老能力 / 老结构 → 新框架落点对照表

| 老能力 / 老结构 | 新仓库落点（已存在） | 缺口 |
| --- | --- | --- |
| 路由 `/canvas/:id` 懒加载装配 | `app/routes/canvas-route.tsx`（懒加载 `@/features/canvas`，注入 ports）；`features/canvas/index.ts` 门面 | `/canvas` 列表页、`/share/canvas/:token` 分享页**未建**（G-07 已裁决不做分享） |
| 视口平移/缩放/居中/聚焦 | `hooks/use-canvas-viewport.ts`、`model/viewport.ts`、`ui/canvas-viewport.tsx`、`ui/zoom-controls.tsx` | 捏合/触控板意图细节待对齐 |
| 选择 / 框选 / 节点拖拽 / 调整大小 | `hooks/use-canvas-selection.ts`、`use-canvas-marquee.ts`、`use-node-drag.ts`、`use-node-resize.ts`、`ui/selection-layer.tsx`、`ui/resize-handles.tsx` | 背板落点、批量拖拽预览未在已建清单 |
| 对齐吸附 | `hooks/use-canvas-alignment.ts`、`model/alignment.ts` | — |
| 快捷键 / 剪贴板 | `hooks/use-canvas-keyboard.ts`、`use-canvas-clipboard.ts` | 剪贴板跨端粘贴兜底未验证 |
| 右键菜单 | `hooks/use-canvas-context-menu.ts`、`ui/context-menu.tsx` | — |
| 节点注册表 / 类型声明 | `model/registry.ts`、`model/field-declarations.ts` | 仅 `text` 一种节点落地；image/video/audio/convert/frame/submap 等字段声明与渲染未建（G-12） |
| 工具注册表（分组/顺序/显隐） | `features/canvas` 内**未建**对应注册表 | 缺口：工具槽位声明、applicable 过滤、用户排序/隐藏持久化 |
| 节点外框 / 头部 / 状态内容 | `ui/canvas-node.tsx`、`ui/node-header.tsx`、`ui/node-status-content.tsx` | 媒体内容体、脚本/批量表/背板/子画布节点未建 |
| 连线层 | `ui/edge-layer.tsx` | 连线只是投影；落点与 refs 槽位规则未在后端落地（G-02 关联） |
| 小地图 / 网格 | `ui/canvas-mini-map.tsx`、`ui/canvas-grid.tsx` | — |
| 提示词 / 属性面板 | `ui/node-prompt-panel.tsx`、`ui/node-field-form.tsx`、`ui/node-panel-overlay.tsx` | 模型/比例/数量候选来自 logicalmodel/generation，未接（G-02） |
| 任务浮层 | `ui/canvas-task-panel.tsx` | 提交任务与冻结/fingerprint 未接（G-01）；进度/额度/取消未接（G-03） |
| 本地 undo/redo | `hooks/use-canvas-commands.ts`、`model/commands.ts` | — |
| 远端版本历史抽屉 | 后端 History 端点未接（G-04） | 前端历史 UI 缺口 |
| 状态仓（节点/连线/会话/外观/视口） | `model/store.ts`、`store-session.ts`、`store-ui.ts`、`store-drafts.ts`、`store-conflicts.ts` | 老 store 的整份项目快照形状不保留；新框架按原子真源 + 投影拆分 |
| 本地草稿 / 离线 journal | `model/store-drafts.ts`、`model/draft-export.ts` | 离线 journal 三路合并机制不复制；新框架按 localforage 大对象草稿分工 |
| 冲突提示与动作 | `ui/conflict-bar.tsx`、`hooks/use-conflict-actions.ts`、`model/conflicts.ts`、`store-conflicts.ts` | 三项冲突动作（采用服务端 / 保留本地重试 / 导出草稿）待补（对齐 AGENTS §7.8） |
| 取数（快照/历史/操作/订阅） | `api/http-transport.ts`、`services/api/canvas.ts`（zod wire schema） | Store 端口、Subscribe 实现、HTTP 面未接（见 02 文档 §2） |
| 文案 | `messages/zh-CN.ts`、`messages/en-US.ts` | 仅 2 语言；模块级 `translate()` 禁用 |
| 上传 / 素材选择 | **未建**（G-05） | 资产库、上传、Blob 读取依赖 assets 合同 |
| previs 工作台 / 预演节点 | **不建**（已裁决不做 previs/director 系节点） | — |
| 短剧侧栏 / 分镜脚本行表 / 批量表 | **不建**（drama/shortplay 批次；行表节点不做） | — |

### 5.3 一文件多职能重灾区清单（证据行号）

> 判据取自 AGENTS §7.10：JSX 与 IO / 全局事件监听 / 状态仓创建 / zod 校验 / 文案表共现；页面文件混入业务规则。老项目无 zod，故该项不命中（全仓 grep `z.object` 0 命中）。

| 文件 | 规模 | 命中的混装对 / 问题 | 证据 |
| --- | --- | --- | --- |
| `pages/canvas/project.tsx` | 3971 行 | ① 页面装配 + Provider 编排 + 取数（`useQuery` 三处）+ 直调 IO；② 页内 46+ `useState` 与 refs 镜像；③ 内嵌节点内容分派大段 JSX；④ 直连 service 层；⑤ ResizeObserver 监听 | IO 调用点：761 `cancelGenerationTask`、2033/2075 `getResourceAccess`、2101 `uploadImage`、2107 `ensureCanvasNodeAsset`、2109 `syncResourceToArkPrivateAsset`、3936 `getResource`；取数：675 `getProject`、677 短剧绑定、720 `listCharacters`；全局观察：841-843；service 直引：16, 21, 22, 41, 43, 70, 126；分派 JSX：2582-2682；Provider：3040, 3094, 3244-3245 |
| `pages/canvas/use-canvas-media-tools.ts` | 2181 行 | 媒体工具编排 + 业务规则 + 多个 IO 回调混杂（单 hook 多职责） | 文件规模（目录清单 129599 字节）；接线 project.tsx:1122 |
| `pages/canvas/use-canvas-upload.ts` | 1061 行 | 上传 IO（image/resource）+ 节点落库编排混杂 | use-canvas-upload.ts:19-21, 279-284, 997 |
| `pages/canvas/use-canvas-connection-controller.ts` | 957 行 | 连线手势 + 落点策略 + 批量连线规划 + 引用字段写入混杂 | use-canvas-connection-controller.ts:5-25, 27-40 |
| `components/canvas/canvas-cloud-agent-chat-ui.tsx` | 1249 行 | 消息列表/输入/状态一体（Agent 面板域，本轮不展开） | 目录清单 69683 字节 |
| `components/canvas/canvas-timeline-dialog.tsx` | 1065 行 | 时间线数据编排 + 渲染 + 播放/裁剪交互一体 | 文件头注释 1-3 |
| `components/canvas/canvas-script-node.tsx` | 1042 行 | 行表节点渲染 + 行数据规则 + 生成回调一体 | 目录清单 59433 字节 |
| `components/canvas/canvas-node.tsx` | 950 行 | 节点外框 + 选中/悬停/句柄/拖拽回调 + 内容编排混杂 | 目录清单 54567 字节 |
| `components/canvas/canvas-node-media-content.tsx` | 905 行 | 媒体加载/失败/预览/交互一体 | 目录清单 50366 字节 |
| `components/canvas/canvas-node-toolbar.tsx` | 817 行 | 节点工具条 + 各工具动作回调一体 | 目录清单 41293 字节 |
| `components/canvas/canvas-node-prompt-panel.tsx` | 742 行 | 配置表单 + 参考引用 + 状态展示一体 | 目录清单 49772 字节 |
| `services/user-data-sync.ts` | 119KB | 会话、拉取、rebase、写批、事件消费、修复、回执状态机全部堆在一个服务模块 | 导出清单：366-479, 488, 501, 764, 996, 1062, 1220, 1286 |
| `pages/canvas/index.tsx` | 580 行 | 列表装配 + 查询/排序/过滤/导入导出批量逻辑共现 | index.tsx:62-86, 111-118, 470-575 |

> 其余 400 行以上文件的规模只作体检观测，不作结构判据（AGENTS §7.10）。

## 6. 反推待办（按正确形态，不写迁移）

1. **页面装配收敛**：`app/` 只做路由、Provider、槽位装配；画布业务组件不回 import 装配层。
2. **控制器拆 hooks**：视口、选择、拖拽、缩放、框选、对齐、剪贴板、快捷键各自独立 hook，经窄接口与 model 通信；IO 能力走端口注入。
3. **model 层纯函数化**：选择命中、空间索引、对齐、引用归一、尺寸/比例规则留在 `model/`，不触碰 React 与网络。
4. **api 层收口 wire 知识**：端点、信封、SSE 帧、游标编码集中在 `services/api/canvas.ts` + `features/canvas/api/http-transport.ts`；model 不 import wire 类型。
5. **真源原子化**：服务端实体进 TanStack Query；跨 feature UI 态进 Zustand；大对象草稿进 localforage；不存整份文档快照。
6. **写路径按 Command/op**：`set/unset` 字段动作、OpID 幂等、Surface 同级；前端不接受 edges，连线由槽位投影。
7. **声明驱动**：节点字段表、工具清单、操作面从声明派生，消除 enum/trait/manifest/常量四处副本。
8. **消息共置**：文案随 feature 放 `messages/`，运行期单一内核；禁模块级 `translate()`。
9. **缺口批次**：G-01 任务提交冻结、G-02 模型能力候选、G-03 任务进度/取消、G-04 历史版本、G-05 资产/上传、G-12 其余节点类型（详见 02 文档 §4 与 parity plan）。

## 7. 老实现反模式（会出事的做法 + 证据 + 正确形态）

| # | 反模式 | 证据 | 会出什么事 | 正确形态（gen2 已定） |
| --- | --- | --- | --- | --- |
| A1 | 单页巨型组件混装装配、状态、取数、IO、分派 JSX | project.tsx 全文件；混装点见 §5.3 | 改一条规则牵动整文件重渲染风险；无法单测；命中面不可控 | 一页一文件一职能；ui/hooks/model/api 单向；页面只装配 |
| A2 | 页面组件直接 import 并调用 service 实现 | project.tsx:16, 21, 22, 41, 43, 70, 126；直调 761, 2033, 2075, 2101, 2107, 2109, 3936 | 业务模块绑死 IO 合同；单测必须伪造网络；合同改动穿透视图 | 端口边：模块声明窄接口，装配层适配注入；视图不直连 service |
| A3 | 真源三副本（useState + ref 镜像 + store 投影） | project.tsx:387-396, 489-492；投影 lifecycle.ts:436-446 | 三副本漂移；时间戳/选中态与持久化不一致难排查 | 原子真源 + 不可变 selector；派生视图不写回 |
| A4 | 整份文档快照进本地持久化（nodes/connections/会话/视口/previs/timeline 全量） | use-canvas-store.ts:35-45, 806-809 | 体积膨胀；整份 diff/差分成本高；恢复要三路合并 | 字段为唯一真源；草稿 localforage；服务端事实由查询缓存持有 |
| A5 | 连线作为持久化实体积在项目里 | use-canvas-store.ts:36；types/canvas.ts:744-754 | 连线与引用字段双写；落库口径漂移 | 连线只是前端投影；引用归一到 refs 槽位 |
| A6 | 节点类型/尺寸/能力多处声明并存（enum、trait、manifest json、NODE_SPECS） | types/canvas.ts:28-43；builtin-nodes.tsx:70-179；canvas-node-spec.generated.json；constant/canvas.ts:46-121 | 同一知识四处漂移；新增类型要改多份 | 字段/类型声明单一真源，其余派生 |
| A7 | 非 React 模块调用模块级 `translate()` | canvas-clipboard.ts:6,10；use-canvas-connection-controller.ts:1；use-canvas-node-operations.ts:1 等（pages/canvas 下广泛命中） | 入口 gate 无法取消；语言切换行为不确定 | 渲染期求值；feature 共置 messages；唯一 i18n 内核出口 |
| A8 | 全局 window 事件散落在各 hook | use-canvas-keyboard.ts:222-226；use-canvas-active-tasks.ts:41-46 | 监听泄漏与重复注册风险；生命周期难追踪 | 事件经端口/订阅收口；挂载卸载成对管理 |
| A9 | antd 组件直接进入画布业务 | project.tsx:46 `App, Button`；多处 antd Modal/Dropdown | 技术栈与已裁决 Radix/shadcn 冲突；样式双轨 | 统一 Radix + shadcn；不引 AntD |
| A10 | 多套历史并存（本地操作历史、远端版本历史、会话消息历史） | useCanvasHistory/useCanvasOperationHistory；canvas-version-history-drawer.tsx:8；chatSessions 存 store | 撤销/恢复/回溯语义交叉，用户难判断落点 | 历史归读门面 `Read.History`；面板只消费快照 |
| A11 | 画布页耦合 previs 大块能力 | useCanvasPrevis；project.tsx:1877；lazy CanvasPrevisWorkbench（196） | 画布包体与职责被 previs 拖住；previs 不保留后留下悬空接线 | 画布不含 previs/director 系节点与工作台 |
| A12 | wire 形状手写、无类型化校验 | 全仓无 zod；请求体形状散在 service 与 hook | 上游字段漂移运行期才暴露 | api 层 zod schema 收口 wire 合同；拒绝未知字段 |
| A13 | 本地编辑靠基线 rebase + pending 重放，无 OpID 幂等/版本拒绝语义 | user-data-sync.ts:415-456；mutation journal（use-canvas-store.ts:82-117） | 并发覆盖语义不透明；回执只作水位 | Command/op + OpID 幂等；LWW；conflicts 只报 superseded 与结构冲突 |
| A14 | 离线/冲突状态只有徽标 + message，无显式三项动作 | §3.4.5；未验证到冲突动作组件 | 用户无法主动取舍未保存草稿 | 冲突 UI 三动作 + 二次确认 + flight ref 防重提 |

## 8. 证据索引

**路由与装配**
- router.tsx:59-61（lazy 页面映射）、router.tsx:93-106（工作区布局守卫）、router.tsx:135（分享路由）、router.tsx:254-262（画布路由）
- routes/workspace-route-modules.ts:7-8（chunk 映射）、:77-80（深链预取）
- project.tsx:349-360（mounted 守卫与双组件）、3040（ResizeMotionProvider）、3054（工作台面板）、3082（短剧侧栏）、3094（OverlayLayerProvider）、3099（TopBar）、3208（Viewport）、3246（WorldLayers）、3319/3322（presence/collab）、3324（任务浮层）、3341（拖拽遮罩）、3347（Toolbar）、3393/3454（面板浮层）、3466（连线菜单）、3494（选择工具条）、3525（节点工具条）、3606（缩放控件）、3622（右键菜单）

**内核**
- use-canvas-viewport-controller.ts:26-57, 60-79；canvas-viewport.tsx:12-33, 35-50, 77-89
- use-canvas-selection-controller.ts:20-39, 41-53；canvas-selection 规则引用 :8-16
- use-canvas-keyboard.ts:5-40, 222-226
- canvas-connections.tsx:13-53
- canvas-mini-map.tsx:23-45；canvas-zoom-controls.tsx（218 行）
- canvas-project-domain.ts:442, 468（对齐）
- use-canvas-render-model.ts:1-19（LOD/空间索引/可见性）

**注册表与类型**
- types/canvas.ts:28-43（枚举）、:53（状态）、:729-754（节点/连线形状）、:813-816（选择策略）
- node-registry/node-definition.ts:16-60；node-registry.ts:7-26, 45-127
- builtin-nodes.tsx:70-179, 181-204
- constant/canvas.ts:22-27, 29-121；canvas-node-spec.generated.json:2-4
- tool-registry/tool-definition.ts:9, 11, 14；tool-registry.ts:15-23, 35-43, 81-103, 123-136；definitions/index.ts:5-8

**状态、取数与同步**
- use-canvas-store.ts:21-46（CanvasProject 形状）、:64（存储键）、:641-704（持久化存储）、:706-713（flush）、:715-813（persist 装配）
- use-canvas-project-lifecycle.ts:127-227（加载）、:244-255（Agent 刷新订阅）、:374-434（租约/探测/实时订阅）、:436-458（store 与视口投影）
- user-data-sync.ts:366-479（加载合并）、:1286（操作构造）、:764/996（同步排程）、:1220（立即保存）
- api/user-data.ts:91-109（状态/历史/租约）、:111-116（列表）、:186-199（快照）、:201-207（operations 写）
- canvas-realtime.ts:5-33；canvas-event-consumer.ts（事件消费）；canvas-edit-leases.ts（租约）
- canvas-sync-status.tsx:21-28, 30-37, 98-113（六态与冲突判定）

**面板与交界**
- canvas-active-task-panel.tsx:16-30；use-canvas-active-tasks.ts:8-33, 35-47
- canvas-version-history-drawer.tsx:8；api/user-data.ts:95-105
- task-center.ts:163-172（创建任务）、:193/201/426（列表/查询/取消）、:620（文本流）
- generation-completion-tracker.ts:24-45
- api/canvas-share.ts:18-30
- use-canvas-upload.ts:19-21, 279-284；project.tsx:1011（素材装载）

**反模式证据**
- project.tsx:16, 21, 22, 41, 43, 70, 126（service 直引）；:675, 677, 720（页内查询）；:761, 2033, 2075, 2101, 2107, 2109, 3936（IO 直调）；:841-843（ResizeObserver）；:2582-2682（分派 JSX）
- 模块级 translate：canvas-clipboard.ts:6,10；use-canvas-connection-controller.ts:1；use-canvas-node-operations.ts:1
