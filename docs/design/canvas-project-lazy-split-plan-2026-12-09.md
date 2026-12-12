# canvas 项目页巨块 `project-*.js` 懒加载拆分专项施工方案（2026-12-09）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中 `project.tsx` 的 import 清单与体积为当日快照，拆分已部分落地。
> 拆分纪律（页面编排层不直接拼装后端协议）仍有效。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 范围：只做 `web/src/pages/canvas/project.tsx` 的静态 import 懒加载化与必要的同模块解耦。本文不修改生产/测试代码。
> 下文 `project.tsx` 默认指 `web/src/pages/canvas/project.tsx`；其他文件均写全路径。
> 开工前复核：`git status` 存在其他同事的未提交改动（`web/src/i18n/locales.ts`、`web/src/lib/canvas/canvas-generation-task-sync.ts`、`web/src/stores/use-locale-store.ts`、`web/test/i18n-catalogs.test.ts` 等）；目标 md 不存在。施工时不要带上这些文件。

## 1. 目标与收益

### 1.1 为什么要拆

- `/canvas/:id` 路由已经懒加载：`web/src/routes/workspace-route-modules.ts:8` 用 `preloadableLazy` 声明 `canvasProject`；`web/src/router.tsx:60,85-99` 用 `WorkspaceRouteLoader` / `CanvasRefreshShell` 兜底；画布列表 hover 与最近画布点击会预取该页（`web/src/pages/canvas/index.tsx:92-101`、`web/src/pages/create/creation-recent-canvases.tsx:45-47`）。因此这不是应用首屏优化，而是**进入画布核心页后的可交互时间、解析耗时与内存占用优化**。
- 现存反差：路由层已经很细，但路由 chunk 内部把约 30 个只在点击后打开的 modal / dialog / secondary panel 全静态塞进 `project.tsx`；`project.tsx` 4003 行 / 227,894 B，生产 `project-*.js` 约 1.8 MB / gzip 560 KB。
- 已有成功范式：仅 2 处组件 lazy（`project.tsx:240-241`：`CanvasPrevisWorkbench`、`CanvasDrawingEditorModal`），证明本页可安全承载动态 chunk。

### 1.2 预期收益

候选源码体量（按当前文件字节数统计，非构建产物）：叶子 modal 约 425.5 KB；重模块/聚合弹窗约 256.2 KB；合计约 **681.7 KB 源码**。考虑压缩、重复依赖与 Rolldown 分块策略，估算：

| 阶段 | 预计从 `project` 主块移出 | 说明 |
| --- | --- | --- |
| 波次 1 叶子 modal | 300-450 KB 原始 / 100-150 KB gzip | 最稳，先拿大头 |
| 波次 2 重模块与聚合弹窗 | 150-250 KB 原始 / 50-80 KB gzip | 时间线、风格中心、媒体弹窗组、AI 点评 |
| 波次 3 次级面板 | 50-120 KB 原始 / 15-40 KB gzip | 可裁剪， ROI 最低 |

合计目标：**首屏主块减少约 500-700 KB 原始 / 160-230 KB gzip**。当前工作区没有 `web/dist/assets/project-*.js`，必须以施工前重新 build 的基线为准，不能把这里的估算当最终数据。

### 1.3 会分离出的 chunk 类型

`web/vite.config.ts:47-87` 使用 Rolldown：`includeDependenciesRecursively=false`、`minSize=40*1024`，并显式拆 vendor。因此：

- 会新增异步 chunk：`canvas-modal-leaf`、`canvas-timeline`、`canvas-style-picker`、`canvas-media-dialogs`、`canvas-status-dialogs`、`canvas-asset-views` 等（名称勿写死，Rolldown 可能合并）。
- 小于 40 KB 的 modal 可能被合并进同一 async chunk，不应按“一个 modal 一个请求”验收。
- `vendor-react` / `vendor-antd` / `vendor-icons` 仍由构建配置统一拆出，不在本方案内调整。

## 2. 现状证据链

### 2.1 `project.tsx` 体量与静态 import 全清单

- 体量：`project.tsx` 4003 行 / 227,894 B（`wc -l -c` 复核）。
- 静态组件/面板/上下文类运行时 import 全清单（逐行来自 `project.tsx:1-190`；类型 import、纯 lib、hook 不参与组件 lazy）：

| 行 | 导入 | 行 | 导入 |
| --- | --- | --- | --- |
| 1 | `CanvasWorkspacePanel` | 2 | `CanvasNodeResizeMotionProvider` |
| 45 | `App`, `Button` | 47 | `AppModal` |
| 49 | `CanvasConfigComposer` | 50 | `CanvasConfigNodePanel` |
| 51 | `CanvasActiveTaskPanel` | 52 | `CanvasDramaSidebar` |
| 53 | `CanvasDramaAdoptModal` | 54 | `CanvasShortplayAdoptModal` |
| 56 | `CanvasProjectAssetModal` | 57 | `CanvasCharacterLibraryModal` |
| 58 | `CanvasPoseLibraryModal` | 59 | `CanvasCharacterReferenceNodeContent` |
| 60 | `ShortplayAssetNodeContent` | 62 | `CanvasCharacterReferenceModal` |
| 63 | `WorkspaceState` | 64 | `resolveProjectCanvasStyle`（来自 style-picker 模块的运行时函数） |
| 66 | `CanvasNodeToolbar`, `CanvasNodeInfoModal` | 67 | `CanvasMediaVersionModal` |
| 68 | `CanvasVersionHistoryDrawer` | 69 | `CanvasSubmapSavePresetModal` |
| 70 | `CanvasSubtitleDialog` | 71 | `CanvasVideoFrameDialog` |
| 72 | `CanvasVideoSegmentDialog` | 73 | `CanvasVideoEnhanceDialog` |
| 75 | `CanvasTimelineDialog` | 77 | `CanvasNodeAnglePanel` |
| 78 | `CanvasNodeLightingPanel` | 79 | `CanvasPrevisTemplateModal` |
| 80 | `CanvasTextEditorModal` | 81 | `CanvasNodeSearchModal` |
| 82 | `CanvasStylePickerModal` | 83 | `CanvasFileDropOverlay` |
| 84 | `CanvasUploadModal` | 85 | `CanvasPanoramaConfigModal` |
| 86 | `CanvasViewport` | 87 | `CanvasCollaborationLayer` |
| 88 | `CanvasAgentPresence` | 89 | `Minimap` |
| 90 | `CanvasNodePromptPanel` | 92 | `CanvasToolbar` |
| 94 | `AssetPickerModal` | 97 | `CanvasZoomControls` |
| 98 | `CanvasAgentHud` | 100 | `CanvasShareModal` |
| 101 | `CanvasScriptEditor`, `CanvasScriptNodeContent` | 102 | `StoryboardAssetPickerModal` |
| 106 | `CanvasBatchTableNodeContent` | 107 | `BatchGenerationSettingsDialog` |
| 113 | `CanvasPrevisNodePanel` | 131 | `CanvasConnectionCreateMenu`, `CanvasNodePanelOverlay` |
| 132 | `CanvasOverlayLayerContainer`, `CanvasOverlayLayerProvider` | 133 | `CanvasLeaferGraphicsLayer` |
| 135-142 | 7 个 empty state / guide / 节点内容组件 | 154 | 3 个 `Canvas*Toast` |
| 158 | `CanvasTopBar` | 159 | `CanvasAssetView` |
| 162 | `CanvasSyncStatus` | 164 | `CanvasShotMigrationPanel` |
| 165 | `CanvasMigrationNotice` | 167 | `CanvasReferenceMigrationPanel` |
| 168 | `LibTVImportDialog` | 169 | `TapNowImportDialog` |
| 170 | `CanvasFocusModeBar` | 171 | `CanvasProjectContextMenu` |
| 172 | `CanvasProjectMediaDialogs` | 173 | `CanvasProjectSelectionToolbar` |
| 174 | `CanvasProjectStatusDialogs` | 175 | `CanvasProjectWorldLayers` |
| 176 | `CanvasNodeActionContext` | 178 | `AiArtCritiqueModal` |
| 179 | `CanvasNodeGraphContext` | 180 | `CanvasRefreshShell` |
| 183 | `CanvasEmotionWorkspace` | 240-241 | 已 lazy：`CanvasPrevisWorkbench`、`CanvasDrawingEditorModal` |

### 2.2 首屏硬约束（不得 lazy / 不得下沉）

| 约束 | 代码定位 | 说明 |
| --- | --- | --- |
| 主渲染树 | `project.tsx:2996-4001` | 普通画布进入后 `CanvasViewport`、世界层、Toolbar、TopBar 直接渲染 |
| 视口与连线 | `project.tsx:3161-3184` | `CanvasViewport` 的 `graphicsLayer` 就是 `CanvasLeaferGraphicsLayer`（leafer-ui），首屏必需 |
| 世界层 | `project.tsx:3197-3269` | `CanvasNodeActionContext` / `CanvasNodeGraphContext` Provider + `CanvasProjectWorldLayers` 直接渲染 |
| 常驻面板 | `project.tsx:3011`, `3051`, `3055`, `3275`, `3277`, `3292`, `3297`, `3442`, `3541`, `3565` | Workspace、Overlay、TopBar、协作层、任务面板、drop 层、Toolbar、选择工具条、缩放控件、右键菜单 |
| 节点内容渲染 | `project.tsx:2522-2638` | `renderCanvasNodeContent` 决定首屏节点内容；Script/Batch/Previs/Character/Shortplay 节点内容组件必须同步可用 |
| 空画布首屏 | `project.tsx:2800-2846` | `emptyStateKind` 分支直接渲染 empty state / guide |
| 数据加载兜底 | `project.tsx:2994` | `!projectLoaded` 返回 `CanvasRefreshShell` |
| 路由兜底 | `web/src/router.tsx:95-96` | `/canvas/` 路由 Suspense fallback 也是 `CanvasRefreshShell`；它本身不能 lazy |
| Suspense fallback | `project.tsx:3745-3750`, `3891-3896` | `WorkspaceState` 作为全屏 modal fallback，不能一起 lazy |
| hooks / 纯函数 | `project.tsx:192-217` 及 `:1-190` 中的 `use-*`/lib import | 不是 bundle 大头，lazy 化没有收益，保持静态 |
| 同模块运行时复用 | `project.tsx:64` + `web/src/components/canvas/canvas-style-picker-modal.tsx:403` | `resolveProjectCanvasStyle` 与 `CanvasStylePickerModal` 同模块；只 lazy 组件不会拆掉模块 |
| 同模块运行时复用 | `web/src/components/canvas/canvas-node-toolbar.tsx:102,614` | `CanvasNodeToolbar` 与 `CanvasNodeInfoModal` 同模块 |
| 同模块运行时复用 | `project.tsx:101` + `web/src/components/canvas/canvas-script-node.tsx` | `CanvasScriptEditor` 与首屏节点内容 `CanvasScriptNodeContent` 同模块 |
| 二次静态引用 | `web/src/components/canvas/storyboard-asset-picker-modal.tsx:5` | `CanvasProjectAssetModal` 还被该组件静态引用；二者应同批 lazy，否则拆不掉 |

## 3. 分类裁决表

裁决口径：

- **首屏必需**：进入 `/canvas/:id` 且数据就绪后直接渲染，或作为空画布/节点内容变体直接渲染；保持静态。
- **打开才用 modal**：由 `open` / `node` / `request` 状态触发；可 lazy。表中“补 gate”表示原 JSX 无条件挂载 lazy 组件，必须改成 `state && <Lazy... />`，否则首屏就会挂起。
- **可预取的二级面板**：非首屏、触发频率中等；可 lazy 并在 hover/focus/空闲时预取，但优先级低于 modal。

### 3.1 首屏必需（保持静态）

| 组件 | import | 渲染/触发点 | 依据 |
| --- | --- | --- | --- |
| `CanvasWorkspacePanel` | `project.tsx:1` | `project.tsx:3011` | 非 focus / 非 drama 默认渲染的左工作区 |
| `CanvasNodeResizeMotionProvider` | `project.tsx:2` | `project.tsx:2997,4001` | 整页 wrapper |
| `CanvasConfigNodePanel` | `project.tsx:50` | `project.tsx:2626` | `renderCanvasNodeContent` 默认分支 |
| `CanvasActiveTaskPanel` | `project.tsx:51` | `project.tsx:3277` | 常驻任务面板 |
| `CanvasDramaSidebar` | `project.tsx:52` | `project.tsx:3039` | drama 画布首屏变体 |
| `CanvasCharacterReferenceNodeContent` | `project.tsx:59` | `project.tsx:2529` | 角色节点内容 |
| `ShortplayAssetNodeContent` | `project.tsx:60` | `project.tsx:2526` | 短剧资产节点内容 |
| `CanvasNodeToolbar` | `project.tsx:66` | `project.tsx:3472` | 常驻节点工具条 |
| `CanvasFileDropOverlay` | `project.tsx:83` | `project.tsx:3292` | 常驻 drop 层 |
| `CanvasViewport` | `project.tsx:86` | `project.tsx:3161,3273` | 主视口容器 |
| `CanvasCollaborationLayer` | `project.tsx:87` | `project.tsx:3275` | 常驻协作层 |
| `CanvasAgentPresence` | `project.tsx:88` | `project.tsx:3272` | 常驻 Agent presence |
| `CanvasZoomControls` | `project.tsx:97` | `project.tsx:3549` | 非 focus 常驻 |
| `CanvasAgentHud` | `project.tsx:98` | `project.tsx:3561` | 非 drama 常驻 |
| `CanvasScriptNodeContent` | `project.tsx:101` | `project.tsx:2573` | Script 节点首屏内容 |
| `CanvasBatchTableNodeContent` | `project.tsx:106` | `project.tsx:2539` | Batch 节点首屏内容 |
| `CanvasPrevisNodePanel` | `project.tsx:113` | `project.tsx:2613` | previs 节点首屏内容 |
| `CanvasConnectionCreateMenu` | `project.tsx:131` | `project.tsx:3414` | 连线即点即用，避免首次交互等待 |
| `CanvasNodePanelOverlay` | `project.tsx:131` | `project.tsx:3344,3401` | 节点面板浮层壳 |
| `CanvasOverlayLayerContainer` / `Provider` | `project.tsx:132` | `project.tsx:3051,3541,3999` | 层级容器，Provider 必须在首屏 |
| `CanvasLeaferGraphicsLayer` | `project.tsx:133` | `project.tsx:3169` | leafer-ui 连线绘制，首屏硬约束 |
| `CanvasDramaEmptyState` | `project.tsx:135` | `project.tsx:2814` | 空画布首屏变体 |
| `CanvasFreeformEmptyState` | `project.tsx:136` | `project.tsx:2812` | 空画布首屏变体 |
| `CanvasLinkedProjectEmptyState` | `project.tsx:137` | `project.tsx:2822` | 空画布首屏变体 |
| `CanvasShortDramaEmptyState` | `project.tsx:138` | `project.tsx:2833` | 引导画布首屏 |
| `CanvasShortDramaGuide` | `project.tsx:139` | `project.tsx:3140` | 短剧引导首屏 |
| `CanvasStoryInputNodeContent` | `project.tsx:140` | `project.tsx:2535` | `story_input` 节点内容 |
| `CanvasStylePlaceholderNodeContent` | `project.tsx:141` | `project.tsx:2532` | `styleboard` 节点内容 |
| `CanvasOperationChangeToast` | `project.tsx:154` | `project.tsx:3461` | 操作变更提示，小且高频 |
| `CanvasMergeStatusToast` | `project.tsx:154` | `project.tsx:3459` | 合并进度提示 |
| `CanvasUploadStatusToast` | `project.tsx:154` | `project.tsx:3458` | 上传状态提示 |
| `CanvasTopBar` | `project.tsx:158` | `project.tsx:3055` | 顶栏，非 focus 常驻 |
| `CanvasSyncStatus` | `project.tsx:162` | `project.tsx:3080,3281` | 同步状态 |
| `CanvasMigrationNotice` | `project.tsx:165` | `project.tsx:3096` | 迁移提示条，小且条件渲染 |
| `CanvasProjectContextMenu` | `project.tsx:171` | `project.tsx:3565` | 常驻右键菜单壳 |
| `CanvasProjectSelectionToolbar` | `project.tsx:173` | `project.tsx:3442` | 选中即出现，高频 |
| `CanvasProjectWorldLayers` | `project.tsx:175` | `project.tsx:3199` | 节点/连线世界层 |
| `CanvasNodeActionContext` | `project.tsx:176` | `project.tsx:3197,3271` | Context Provider |
| `CanvasNodeGraphContext` | `project.tsx:179` | `project.tsx:3198,3270` | Context Provider |
| `CanvasRefreshShell` | `project.tsx:180` | `project.tsx:2994`; `web/src/router.tsx:96` | fallback 本身不能 lazy，否则路由加载再挂起 |
| `WorkspaceState` | `project.tsx:63` | `project.tsx:3748,3894` | 作为其他 lazy 的 fallback，不能一起 lazy |

### 3.2 打开才用 modal / drawer（lazy 主战场）

| 组件 | import | 触发点 | 裁决与备注 |
| --- | --- | --- | --- |
| `CanvasDramaAdoptModal` | `project.tsx:53` | `project.tsx:3637` | lazy；已由 `drama.summary && dramaAdoptNode` gate |
| `CanvasShortplayAdoptModal` | `project.tsx:54` | `project.tsx:3639` | lazy；**补 gate**（`open` prop 不代表组件不挂载） |
| `CanvasProjectAssetModal` | `project.tsx:56` | `project.tsx:3982` | lazy；**补 gate**；与 `StoryboardAssetPickerModal` 同批（后者静态引用它） |
| `CanvasCharacterLibraryModal` | `project.tsx:57` | `project.tsx:3971` | lazy；**补 gate** |
| `CanvasPoseLibraryModal` | `project.tsx:58` | `project.tsx:3970` | lazy；**补 gate** |
| `CanvasCharacterReferenceModal` | `project.tsx:62` | `project.tsx:3723` | lazy；**补 gate** |
| `CanvasMediaVersionModal` | `project.tsx:67` | `project.tsx:3641` | lazy；**补 gate** |
| `CanvasVersionHistoryDrawer` | `project.tsx:68` | `project.tsx:3145` | lazy；**补 gate** |
| `CanvasSubmapSavePresetModal` | `project.tsx:69` | `project.tsx:3622` | lazy；**补 gate** |
| `CanvasSubtitleDialog` | `project.tsx:70` | `project.tsx:3652` | lazy；已有 `subtitleNode` gate |
| `CanvasVideoFrameDialog` | `project.tsx:71` | `project.tsx:3669` | lazy；已有 `frameNode` gate |
| `CanvasVideoSegmentDialog` | `project.tsx:72` | `project.tsx:3672` | lazy；已有 `segmentNode && segmentDialogMode` gate |
| `CanvasVideoEnhanceDialog` | `project.tsx:73` | `project.tsx:3686` | lazy；已有 `enhanceNode` gate |
| `CanvasTimelineDialog` | `project.tsx:75` | `project.tsx:3690` | lazy（波次 2）；有 ref 通道，见 §4.3 |
| `CanvasNodeInfoModal` | `project.tsx:66` | `project.tsx:3635` | **暂缓**：与首屏 `CanvasNodeToolbar` 同模块 `web/src/components/canvas/canvas-node-toolbar.tsx:102,614`，lazy 组件不会拆模块 |
| `CanvasPrevisTemplateModal` | `project.tsx:79` | `project.tsx:3157` | lazy；**补 gate** |
| `CanvasTextEditorModal` | `project.tsx:80` | `project.tsx:3731` | lazy；**补 gate** |
| `CanvasNodeSearchModal` | `project.tsx:81` | `project.tsx:3121` | lazy；**补 gate**；顶栏搜索入口高频，建议 hover 预取 |
| `CanvasStylePickerModal` | `project.tsx:82` | `project.tsx:3156` | lazy（波次 2）；必须先处理 `project.tsx:64` 的纯函数依赖 |
| `CanvasUploadModal` | `project.tsx:84` | `project.tsx:3631` | lazy；**补 gate** |
| `CanvasPanoramaConfigModal` | `project.tsx:85` | `project.tsx:3794` | lazy；**补 gate** |
| `AssetPickerModal` | `project.tsx:94` | `project.tsx:3969` | lazy；**补 gate**；`InsertAssetPayload` 用 `import type` 不产生运行时依赖 |
| `CanvasShareModal` | `project.tsx:100` | `project.tsx:3144` | lazy；**补 gate** |
| `CanvasScriptEditor` | `project.tsx:101` | `project.tsx:3863` | **暂缓**：与首屏 `CanvasScriptNodeContent` 同模块 |
| `StoryboardAssetPickerModal` | `project.tsx:102` | `project.tsx:3811` | lazy；已有 `storyboardAssetNode && storyboardAssetRow` gate；与 `CanvasProjectAssetModal` 同批 |
| `BatchGenerationSettingsDialog` | `project.tsx:107` | `project.tsx:3967` | lazy；**补 gate** |
| `LibTVImportDialog` | `project.tsx:168` | `project.tsx:3153` | lazy；**补 gate** |
| `TapNowImportDialog` | `project.tsx:169` | `project.tsx:3154` | lazy；**补 gate** |
| `AiArtCritiqueModal` | `project.tsx:178` | `project.tsx:3781` | lazy；**补 gate**；重模块，波次 2 |
| `CanvasPrevisWorkbench` | `project.tsx:240` | `project.tsx:3898` | 已 lazy，保持现状 |
| `CanvasDrawingEditorModal` | `project.tsx:241` | `project.tsx:3752` | 已 lazy，保持现状 |

### 3.3 可预取的二级面板（lazy + 预取，波次 2/3）

| 组件 | import | 触发点 | 裁决与备注 |
| --- | --- | --- | --- |
| `CanvasConfigComposer` | `project.tsx:49` | `project.tsx:2428` | 节点配置弹层；lazy 低优先，可跟随 `CanvasNodePromptPanel` 一并处理 |
| `CanvasNodePromptPanel` | `project.tsx:90` | `project.tsx:2442` | 节点 prompt 面板，点击节点后打开；hover/焦点预取 |
| `Minimap` | `project.tsx:89` | `project.tsx:3538` | `isMiniMapOpen` 触发；小组件，波次 3 可选 |
| `CanvasAssetView` | `project.tsx:159` | `project.tsx:3994` | `canvasView === "assets"` 整块覆盖视图；适合独立 chunk |
| `CanvasFocusModeBar` | `project.tsx:170` | `project.tsx:3280` | 仅 focusMode；小组件，波次 3 可选 |
| `CanvasNodeAnglePanel` | `project.tsx:77` | `project.tsx:3354` | `angleNode?.metadata.content` gate；波次 3 |
| `CanvasNodeLightingPanel` | `project.tsx:78` | `project.tsx:3366` | `lightingNode?.metadata.content` gate；37.5 KB 源码，值得拆 |
| `CanvasEmotionWorkspace` | `project.tsx:183` | `project.tsx:3377` | `emotionNode` gate；波次 3 |
| `CanvasShotMigrationPanel` | `project.tsx:164` | `project.tsx:3111` | `shotMigration.open` gate；波次 3 |
| `CanvasReferenceMigrationPanel` | `project.tsx:167` | `project.tsx:3097` | `referenceMigration.open` gate；波次 3 |
| `CanvasProjectMediaDialogs` | `project.tsx:172` | `project.tsx:3915` | 聚合 7 个媒体弹窗；**补 gate**：任一 crop/annotation/region/imageEdit/layer/textEdit/upscale 节点存在才挂载 |
| `CanvasProjectStatusDialogs` | `project.tsx:174` | `project.tsx:3951` | 聚合任务详情/预览/清空确认；**补 gate**：`task || superResolveNode || previewNode || clearConfirmOpen` |

## 4. 推荐懒加载方案

### 4.1 native `lazy` vs `preloadableLazy`

**裁决：新增边界统一用 `preloadableLazy`（`web/src/lib/preloadable-lazy.ts:9-30`），不再新增原生 `lazy` 组件。**

| 维度 | 原生 `lazy` | `preloadableLazy` |
| --- | --- | --- |
| 首次渲染 | 未加载必挂起 | 未加载仍挂起（`preloadable-lazy.ts:26-29`） |
| 已预取后再打开 | 仍可能挂起一次（注释 `:3-5` 说明路由关闭 startTransition 时的闪白） | `loaded ?? LazyComponent`，同步渲染已解析组件 |
| 预取入口 | 无 | 自带 `.preload()`（`:30`） |
| 失败重试 | 由 React 重试 | `pending` 失败后清空（`:18-21`），下次打开重拉 |

落地约定：

- 命名导出必须 `.then((m) => ({ default: m.X }))`，与 `project.tsx:240-241` 一致。
- Props 类型继续用 `import type`，不会把模块拉回主块。
- fallback 仍必须提供；`preloadableLazy` 不是“无 Suspense”方案。
- 只对重/高频 modal 做 `.preload()`：顶栏搜索、风格中心、时间线、素材/项目资产、媒体弹窗组。在按钮 `onPointerEnter` / `onFocus` 调用即可；不要在 `preloadWhenIdle` 里全量预取，否则抵消拆包收益。

### 4.2 fallback 体验：绝不让画布闪白

- 路由层已有 `CanvasRefreshShell`（`web/src/router.tsx:95-96`）负责**主 chunk**加载；`project.tsx:2994` 负责**数据**加载。两者保持静态。
- 新增 modal 的 `<Suspense>` 必须在 `main` 内部、只包住 modal JSX，不能包住 `CanvasViewport` / `CanvasProjectWorldLayers`。
- 全屏 modal（绘图、预演、风格中心、时间线）沿用 `project.tsx:3745-3750` / `3891-3896` 的 `WorkspaceState` 全屏 fallback，并带 `theme.canvas.background`。
- 普通 modal/drawer 用 `fallback={null}` 或小号居中 spinner；不要复用 `CanvasRefreshShell`，那会看起来像整页刷新。
- 所有 lazy 组件必须放在 `state && ...` 之后；禁止无条件挂载后再靠组件内部 `open=false` 隐藏，否则首屏就下载并挂起所有 modal chunk。

### 4.3 lazy 边界放在哪里

**裁决：在 `project.tsx` 顶层定义 lazy 组件（紧邻 `project.tsx:240-241`），保留原 JSX 调用点；不做触发处 `import()` 状态机。**

理由与影响：

- state 不变：`shareModalOpen`、`nodeSearchOpen`、`timelineNodeId` 等继续驱动 `open` / 渲染条件，不需要新增 `loading` state。
- props 不变：现有大量回调、节点对象、`theme`、`viewport` 原样传入，避免重写 ref/imperative 接线。
- 触发处只加 `.preload()`，不改业务语义；网络失败也不阻塞点击（失败后仍会走 lazy 加载与 fallback）。
- 对 `CanvasTimelineDialog` 的 ref 通道：`project.tsx:885-886` 从 `useCanvasTimelineAssetInsert` 取得 `timelineAddNodeRef` / `timelineMediaAddRef`，`project.tsx:3717-3718` 传入； dialog 在 `web/src/components/canvas/canvas-timeline-dialog.tsx:446-500` 的 effect 中写入/清空。lazy 后 ref 仍是页面层持有的普通对象，**不需要改签名**；但要保证 dialog 已挂载后用户才能从 dialog 内打开素材库，消费侧已用可选链（`web/src/pages/canvas/use-canvas-timeline-asset-insert.ts:58,62,74,82`），不要改成非空断言。
- `destroyOnHidden`（`canvas-timeline-dialog.tsx:813`）会在关闭时清空 ref；这是既有行为，lazy 不引入新问题，但不要在关闭状态下尝试“预填时间线”。

### 4.4 是否把 `project.tsx` 本体拆成多文件

**裁决：本轮不做大搬家。只做两类必要解耦，不做 hooks / dialogs 聚合重构。**

- “拆包不是搬家”：把 4003 行按职责挪到 `hooks.ts` / `dialogs.tsx` 只要 import 图不变，bundle 仍在同一 chunk；反而增加写集冲突与 review 成本。
- 必要解耦 1（波次 2）：`resolveProjectCanvasStyle` 目前从 modal 模块静态引入（`project.tsx:64`，实现 `web/src/components/canvas/canvas-style-picker-modal.tsx:403-418`，依赖 `:397-401` 的 preset 数据）。把它和依赖的 preset 解析逻辑提取到 `web/src/lib/canvas/canvas-style-presets.ts`（或并入已有 `web/src/lib/canvas/style-profile.ts`），`project.tsx` 与 modal 都从新模块 import。否则 `CanvasStylePickerModal` lazy 不掉。
- 必要解耦 2（可选，波次 3）：只有确认收益时才把 `CanvasNodeInfoModal` 从 `canvas-node-toolbar.tsx:614` 抽成独立文件、把 `CanvasScriptEditor` 从 `canvas-script-node.tsx` 抽成独立文件。两者都不是本轮必做项。
- hooks 保持在 `project.tsx:192-217` 的静态引用；不做“hook 聚合文件”。

### 4.5 与 `CanvasRefreshShell` 的配合

- 保持 `web/src/pages/canvas/canvas-refresh-shell.tsx` 与 `project.tsx:180` 静态导入不变。
- 路由 fallback（`web/src/router.tsx:95-96`）和页内数据 fallback（`project.tsx:2994`）继续用它，保证“主 chunk 未到 / 画布数据未到”时体验一致。
- modal chunk 只应在数据已加载（`projectLoaded=true`）且用户触发后出现；如发现 `projectLoaded=false` 阶段就下载 modal chunk，说明 gate 没加对，立即止损。

## 5. 分批施工计划

命令均在 `web/` 下执行；bun 不在 PATH，用 `/g/dev/bun/bun`（`package.json:6-17`：`build` 含 `tsc --noEmit && vite build`）。

### 波次 0：基线与护栏（无生产改动）

| 项 | 内容 |
| --- | --- |
| 写域 | 无；只记录 |
| 动作 | `/g/dev/bun/bun run typecheck`；`/g/dev/bun/bun run build`；记录 `web/dist/assets/project-*.js` 的字节数与 gzip；`/g/dev/bun/bun run test:canvas` |
| 退出条件 | 基线大小、gzip、git 状态已记录；目标文件无并发改动 |

### 波次 1：叶子 modal（只改 `project.tsx`）

| 项 | 内容 |
| --- | --- |
| 写域 | `web/src/pages/canvas/project.tsx` |
| 动作 | 用 `preloadableLazy` 定义并 gate：`CanvasDramaAdoptModal`、`CanvasShortplayAdoptModal`、`CanvasSubmapSavePresetModal`、`CanvasUploadModal`、`CanvasNodeSearchModal`、`CanvasPrevisTemplateModal`、`CanvasShareModal`、`CanvasVersionHistoryDrawer`、`LibTVImportDialog`、`TapNowImportDialog`、`CanvasTextEditorModal`、`CanvasCharacterReferenceModal`、`CanvasMediaVersionModal`、`CanvasPanoramaConfigModal`、`CanvasSubtitleDialog`、`CanvasVideoFrameDialog`、`CanvasVideoSegmentDialog`、`CanvasVideoEnhanceDialog`、`BatchGenerationSettingsDialog`、`AssetPickerModal`、`CanvasPoseLibraryModal`、`CanvasCharacterLibraryModal`、`CanvasProjectAssetModal` + `StoryboardAssetPickerModal`（同批） |
| 不改 | `CanvasNodeInfoModal`、`CanvasScriptEditor`、`CanvasStylePickerModal`、`CanvasTimelineDialog`、`CanvasProjectMediaDialogs`、`CanvasProjectStatusDialogs`、所有首屏组件 |
| 退出条件 | typecheck 通过；`test:canvas` 通过；build 后 `project` 主块比基线至少少 250 KB 原始或 80 KB gzip；手工打开上述每个 modal 无空白/无画布闪白 |
| 验证 | `/g/dev/bun/bun run typecheck`；`/g/dev/bun/bun run test:canvas`；`/g/dev/bun/bun run build`；对比 `web/dist/assets/project-*.js` 与 gzip |

### 波次 2：重模块与同模块解耦

| 项 | 内容 |
| --- | --- |
| 写域 | `web/src/pages/canvas/project.tsx`、`web/src/lib/canvas/canvas-style-presets.ts`（新建或并入 `style-profile.ts`）、`web/src/components/canvas/canvas-style-picker-modal.tsx` |
| 动作 | 抽出 `resolveProjectCanvasStyle` 依赖的 preset 解析；lazy `CanvasStylePickerModal`、`CanvasTimelineDialog`、`AiArtCritiqueModal`、`CanvasAssetView`、`CanvasProjectMediaDialogs`、`CanvasProjectStatusDialogs`；为两个聚合弹窗补 gate；对时间线/风格/素材入口加 `.preload()` |
| 退出条件 | typecheck 通过；定向测试通过；主块在波次 1 基础上再降 150 KB 原始或 50 KB gzip；手工验证：①风格选择后节点 prompt 正确；②时间线打开 → 素材库插入 → 回调入轨成功；③媒体裁剪/标注与任务详情弹窗正常 |
| 验证 | `/g/dev/bun/bun test test/canvas-timeline-save.test.ts test/canvas-asset-picker.test.ts test/canvas-angle-dialog.test.ts test/canvas-media-performance.test.ts`；再 build 对比 |

### 波次 3：次级面板（可选，按 ROI 收敛）

| 项 | 内容 |
| --- | --- |
| 写域 | `web/src/pages/canvas/project.tsx`；仅在确认 ROI 时加 `web/src/components/canvas/canvas-node-info-modal.tsx`、`web/src/components/canvas/canvas-script-editor.tsx` |
| 动作 | lazy `CanvasNodePromptPanel`、`CanvasConfigComposer`、`Minimap`、`CanvasAssetView`（若未在波次 2）、`CanvasFocusModeBar`、`CanvasNodeAnglePanel`、`CanvasNodeLightingPanel`、`CanvasEmotionWorkspace`、`CanvasShotMigrationPanel`、`CanvasReferenceMigrationPanel`；可选拆 `CanvasNodeInfoModal` / `CanvasScriptEditor` |
| 退出条件 | 首屏 Network 不请求这些 chunk（主动 hover 除外）；交互无延迟感；主块不再下降时立即停止，不为了拆而拆 |
| 验证 | 同波次 2，加 `/g/dev/bun/bun test test/canvas-emotion-edit-plan.test.ts test/canvas-video-timeline-segments.test.ts` |

## 6. 风险与止损

| 风险 | 证据/表现 | 止损 |
| --- | --- | --- |
| 首屏挂起 / 画布闪白 | lazy 组件无条件出现在 `project.tsx:2996-4001` 的 JSX 树中 | 所有 lazy 必须 `state && <Lazy/>`；验证首屏不请求 modal chunk；回退该组件的 lazy 定义 |
| Fallback 盖住画布 | 全屏 fallback 用到 `CanvasViewport` 所在区域 | fallback 只包 modal，不包画布；普通 modal 用 `fallback={null}` |
| 预取反而拖慢 | 空闲或 hover 一次预取过多 chunk | 只预取 3-5 个高频重模块；沿用 `web/src/lib/preloadable-lazy.ts:33-49` 的逐个 idle 思路，不并发全量 |
| ref / imperative 时序 | `canvas-timeline-dialog.tsx:446-500` 在 effect 中写 ref；`:813` `destroyOnHidden` 清空 | 保持页面层 ref 对象与可选链调用；不要改成非空断言；确认 dialog 挂载后再打开素材库 |
| 同模块静态依赖导致拆不动 | `project.tsx:64`、`canvas-node-toolbar.tsx:102,614`、`storyboard-asset-picker-modal.tsx:5` | 按 §4.4 解耦；不改则把这些项从本波移除，避免“看似 lazy、体积不变” |
| 小 chunk 被合并 | `web/vite.config.ts:51-56` `minSize=40KB` | 按总体主块体积验收，不按 chunk 数量/名称验收 |
| 动态 chunk 加载失败 | 网络失败时 modal 打不开 | `preloadable-lazy.ts:18-21` 已允许下次重拉；给聚合弹窗加局部 ErrorBoundary + 重试按钮（可选）；必要时回退该 modal |
| 测试覆盖不足 | 单元测不到 React Suspense 时序 | 每波必须手工走一遍“首次打开 + 二次打开 + 关闭再打开”三条路径 |

### 不可收敛时的 A/B 方案

- **A（保守）**：只保留波次 1 叶子 modal；波次 2/3 全部回退。适合首屏体积已达标但交互反馈变差时。
- **B（定向）**：只拆 `CanvasTimelineDialog` + `CanvasStylePickerModal` + `CanvasProjectMediaDialogs` 三个最大头，其余保持静态；优先保交互稳定性。
- **C（预取替代）**：对首次打开延迟敏感的 modal 不改 lazy 边界，只加 `.preload()` 到按钮 `onPointerEnter`；此时拆包收益下降但闪白风险最低。
- 任一方案都必须以同一构建命令下的 `project-*.js` 原始/gzip 对比作最终裁决，不用源码行数替代。
