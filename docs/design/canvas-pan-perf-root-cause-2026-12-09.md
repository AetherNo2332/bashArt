# Canvas 节点变多后拖动 / 平移视窗卡顿：根因侦察

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中 `file:line` 均为 2026-12-09 工作区快照，节点渲染与 LOD 代码之后有调整。
> 根因结论（节点数量下的重渲染与布局计算）方向不变。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 日期：2026-12-09。范围：只读侦察 `web/src` 生产/测试代码；未改代码、未提交、未清理其他 session 改动。
> 文中 `file:line` 均相对工作区 `F:/Trae projects/open-ai-canvas-pr3`。

## 结论先行

| 判定 | 结论 |
| --- | --- |
| 总判断 | 现有实现已经把「拖动过程中的视口变换」做成 DOM/CSS 合成层更新，**拖动中不做 React setState**；卡顿主要不是每帧 React 重渲染节点，而是每帧同步派发的 preview 事件、提交时刻的一次性重活，以及与节点数线性相关的小地图/Leafer/SVG 连接重绘。 |
| 代码可确认的最大放大项 | ① 每次 pan 提交（pointerup / wheel 静默 120ms）都会 `forceSceneRender` 强制 Leafer 全量重绘连接层；② 视口预览约 31Hz 全量清空重画小地图，成本 O(N)；③ 每帧 `graphics-viewport-preview` 同步扇出到 7+ 订阅者，多个浮层做样式写、同值判断和事件回环。 |
| 不是主因 | 没有发现 pan 路径的 O(N²)；节点侧已有空间索引、裁剪、预算与分帧挂载；DOM 世界层 pan 只写一次 transform。 |
| 需要 Profiler 验证 | 大 transform 层的合成/栅格成本、`getBoundingClientRect` 引发的强制同步布局、GC 压力、Leafer `forceRender` 的真实耗时占比。 |

## 必答问题逐条

### 1. pointermove / wheel 如何触发视口更新？是否每帧 setState？一次 pan 多少组件重渲染？

| 环节 | 代码证据 | 行为 |
| --- | --- | --- |
| 拖动事件入口 | `web/src/components/canvas/canvas-viewport.tsx:384-463`：`window.addEventListener("pointermove", handlePointerMove)`（`:455`），handler 在 `:409-421` 计算 `initialX+dx` 并调用 `scheduleViewportChange`。 | 每个 pointermove 都进入，但先走 DOM 预览路径。 |
| 调度核心 | `web/src/components/canvas/canvas-viewport.tsx:153-181`：`:155-157` 更新 ref 并调用 `onViewportPreviewChange`；`:160` 写 `data-canvas-viewport-interacting`；`:161` 存 pending；`:162-170` 用 `requestAnimationFrame` 合并；`:167` 只有距上次 ≥32ms 才通知慢事件；`:171-178` 仅在 `commitAfterIdle` 时 120ms 后提交。 | **rAF 合并存在**；节流只作用于 `CANVAS_VIEWPORT_PREVIEW_EVENT`，`CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT` 每帧都发。 |
| 预览 DOM 写入 | `web/src/lib/canvas/canvas-live-viewport.ts:63-105`：`:75-87` 写世界层/网格 transform，`:88-97` 交互期不写继承 CSS 变量，`:99` 每帧 dispatch graphics 事件，`:100-104` 节流 dispatch viewport 事件 + 合成 `scroll`。 | 避免整棵节点样式失效，但同步派发多个订阅者。 |
| wheel | `web/src/components/canvas/canvas-viewport.tsx:465-491`（`:484` 注册 wheel）；`:218-293`：trackpad pan 在 `:260-269`，zoom 在 `:283-290`，均调用 `scheduleViewportChange(..., true)`。 | 连续 wheel 每次推进 preview，120ms 静默后才 commit；间隔 >120ms 的 wheel 会多次 commit。 |
| React state | `web/src/pages/canvas/project.tsx:424` viewport 是页面本地 `useState`；`web/src/pages/canvas/use-canvas-viewport-controller.ts:69-80` 的 `commitViewport` 才 `setViewport`。`handleViewportPreviewChange`（`:314-321`）只写 ref。 | **拖动每帧 setState 数 = 0**；pointerdown/up 的 `setIsPanning` 各一次（`canvas-viewport.tsx:360,379,451`）；pointerup 时 `syncViewport()` 触发 1 次 `setViewport`。 |
| 提交后额外重渲染 | `web/src/pages/canvas/use-canvas-project-lifecycle.ts:444-454` 在 `viewport` 变化后 500ms 调用 `updateProject`；`web/src/stores/canvas/use-canvas-store.ts:788-801` 仅 viewport patch 也会 `projects.map` 生成新数组；`web/src/pages/canvas/use-canvas-project-lifecycle.ts:113` 订阅整个 `currentProject` 对象。 | 一次拖动通常产生「提交帧重渲染」+「500ms 后持久化导致的潜在第二次重渲染」。 |

**一次 pan 的重渲染面**：pointermove 阶段 0 次 React render，但 preview 订阅者做 DOM 更新；pointerup 提交帧父页面 `project.tsx` 重渲染，`CanvasViewport`、`CanvasLeaferGraphicsLayer`、`Minimap`、`CanvasNodeToolbar` 等未 memo 的组件随 `viewport` prop 重渲染；`CanvasProjectWorldLayers` 虽 `memo`（`web/src/pages/canvas/canvas-project-world-layers.tsx:103`）但 `connectionLayerBounds`、`candidateNodes`、`immediateRenderNodeIds`、`nodeRenderLODById` 在提交帧都是新引用（`web/src/pages/canvas/use-canvas-render-model.ts:148-168,175-200,201-228`），memo 会失效；`CanvasNode` 本身是 `React.memo`（`web/src/components/canvas/canvas-node.tsx:106`），纯平移 `scale` 不变时可大量 bailout，缩放提交时 `scale` prop 变化会命中所有可见节点。

### 2. 节点是否裁剪 / 虚拟化？N 个节点每帧成本？Leafer 与 DOM 层如何分工、是否双份重绘？

| 问题 | 代码证据 | 判断 |
| --- | --- | --- |
| 节点虚拟化 | `web/src/pages/canvas/use-canvas-render-model.ts:175-200`：空间索引 + `selectCanvasVisibleNodes` + `canvasNodeRenderBudget(viewport.k)`；`web/src/lib/canvas/canvas-node-visibility.ts:6-32`：屏内节点强制保留，预算只裁屏外 overscan；`web/src/lib/canvas/canvas-render-budget.ts:1-12`：280/420/720 上限；`web/src/lib/canvas/canvas-spatial-index.ts:28-107`：1024px 网格桶查询。 | **已有视口裁剪 / 虚拟化**，不是全量 N 个 React 节点每帧重渲染。 |
| 分帧挂载 | `web/src/pages/canvas/use-canvas-progressive-node-mount.ts:6-8,31-49`：屏外节点每帧最多 12 个、4ms 预算。 | 缓冲区挂载被摊帧，但发生在候选集变化后的 rAF 队列。 |
| 每帧成本量级 | `web/src/components/canvas/canvas-viewport.tsx:162-170` + `web/src/lib/canvas/canvas-live-viewport.ts:99-104`：每帧 O(1) 世界层 transform + O(订阅者) 同步事件；约 31Hz 的慢事件触发 `web/src/components/canvas/canvas-mini-map.tsx:74-98,152-198` 全量清屏并遍历所有 minimap 节点。 | 拖动帧本体不是 O(N²)，但小地图是 **O(N) × ~31 次/秒**；N=1000 约 3.1 万次矩形绘制/秒。连接层还有 O(Cvisible) 的合成/栅格成本。 |
| Leafer vs DOM | `web/src/components/canvas/canvas-leafer-graphics-layer.tsx:193-198,240-277`：底层/浮层两个 Leafer canvas，连接 Path 全量放入底层；`web/src/pages/canvas/canvas-project-world-layers.tsx:149-173`：同一份 `displayConnections` 又在 DOM SVG 中渲染 `ConnectionPath`；`:167-168` 只在**节点拖动**时 `hideVisual`，pan 不隐藏。 | 连接存在**双份渲染**：Leafer 负责逐帧预览与选中/参考线，DOM SVG 负责命中/悬停。pan 期间两者都靠 CSS transform 跟随，不逐帧重算 path；但提交帧两边都会更新。 |
| 提交帧 Leafer 重活 | `web/src/components/canvas/canvas-leafer-graphics-layer.tsx:171-179`：只要有 preview，`props.viewport` effect 就 `syncViewport` + `forceSceneRender`；`:430-432` 调用 `leafer.forceRender(undefined, true)`；`:154-158` 对 `displayConnections` 变化执行 `rebuildConnections`，`:240-277` 遍历全部可见连接算 signature，`:279-306` 签名含坐标/尺寸。 | 每次 pan 结束强制重绘整张 Leafer 连接层；成本随可见连接数 C 增长。签名未变时跳过 `syncConnectionPath`（`:264-267`），但遍历和签名本身仍执行。 |

### 3. zustand selector 粒度、memo / useMemo / useCallback 缺口

| 项 | 代码证据 | 判断 |
| --- | --- | --- |
| 运行时 viewport | `web/src/pages/canvas/project.tsx:424` 本地 `useState`；`:518` + `:841-846` 同步到 ref。 | **不在 zustand 中逐帧更新**；不存在组件订阅整个 viewport 对象导致每帧全量重渲染。 |
| 运行时 nodes | `web/src/pages/canvas/project.tsx:413-421` 也是本地 state + ref writer。 | 同上，pan 不改 nodes。 |
| zustand 持久化 | `web/src/pages/canvas/use-canvas-project-lifecycle.ts:113` `state.projects.find(...)` 返回整个 project；`:444-454` 500ms 后写 viewport；`web/src/stores/canvas/use-canvas-store.ts:788-801` `projects.map` 替换数组。 | 这是粗粒度 selector：viewport 持久化会改变 `currentProject` 身份，重渲染依赖它的页面/生命周期组件。画布列表页 `web/src/pages/canvas/index.tsx:54` 直接订阅 `state.projects`，但它不是编辑页热路径。 |
| memo 覆盖 | `web/src/components/canvas/canvas-node.tsx:106`、`web/src/components/canvas/canvas-connections.tsx:13-120`、`web/src/pages/canvas/canvas-project-world-layers.tsx:103` 使用 memo；`useCanvasRenderModel` 内大量 `useMemo`（`web/src/pages/canvas/use-canvas-render-model.ts:83-386`）。 | 节点与连接子项已有细粒度比较。 |
| 缺口 | `CanvasViewport`（`web/src/components/canvas/canvas-viewport.tsx:52`）、`CanvasLeaferGraphicsLayer`（`web/src/components/canvas/canvas-leafer-graphics-layer.tsx:66`）、`Minimap`（`web/src/components/canvas/canvas-mini-map.tsx:22`）、`CanvasNodeToolbar`（`web/src/components/canvas/canvas-node-toolbar.tsx:102`）均无 `React.memo`，且直接接收 `viewport` 对象；提交帧引用必变。 | 提交帧这些组件必重渲染；其中 `CanvasNodeToolbar` 还会重建工具栏工具列表（`canvas-node-toolbar.tsx:185-304`），成本不随 N 但与面板复杂度相关。 |

### 4. 连线、overlay、minimap、toolbar 是否在 pan 时重算 / 重绘？有无 O(N²)？

| 模块 | 代码证据 | pan 行为 |
| --- | --- | --- |
| 连线（Leafer） | `web/src/lib/canvas/canvas-live-viewport.ts:99` 每帧通知；`web/src/components/canvas/canvas-leafer-graphics-layer.tsx:105-122,402-415`：preview 时只改 host `transform`；`:108-113` ratio 越界才 `syncViewport + forceSceneRender`。 | 纯平移 ratio=1，不重算 path；提交帧 `forceSceneRender` 全量重绘。 |
| 连线（DOM SVG） | `web/src/pages/canvas/canvas-project-world-layers.tsx:149-173`；`web/src/components/canvas/canvas-connections.tsx:13-120` memo comparator。 | 每帧随世界层 transform 移动；提交帧父层重渲染，子项靠 comparator bailout（节点位置未变时 `from/to` 同引用）。 |
| overlay / 浮层 | `web/src/components/canvas/canvas-workspace-overlays.tsx:35-75,144-188,277-287`；`web/src/components/canvas/use-canvas-node-toolbar-position.ts:43-74,108-114`；`web/src/components/canvas/canvas-connection-drafts.tsx:26-38`；`web/src/components/canvas/canvas-collaboration-layer.tsx:47-53,110-113`。 | 每帧或约 31Hz 更新位置；多处有同值守卫，但仍有同步事件扇出、`canvasNodePanelBounds` 数组分配、`CanvasSelectionToolbar` 的 `getBoundingClientRect` 与 MutationObserver 回环。 |
| minimap | `web/src/components/canvas/canvas-mini-map.tsx:66-104`：同一帧同值才跳过；`:152-198`：clearRect + 遍历 `displayNodes` 全量绘制。 | pan 时约 31Hz 全量重绘，**O(N)**；`displayNodes` 本身按 `nodes` useMemo（`:31`），不逐帧重算。 |
| submap minimap | `web/src/components/canvas/canvas-submap-node-minimap.tsx:8-16`：只依赖 nodes/theme/transform。 | **不订阅视口预览**，不是 pan 重绘源。 |
| O(N²) | 全局相关遍历：`web/src/pages/canvas/use-canvas-render-model.ts:87-146`（依赖 nodes 才跑）、`:294-317`（依赖连接/布局/视口提交）；`:281-293`（依赖选中）。空间查询走 `web/src/lib/canvas/canvas-spatial-index.ts:57-105`。 | **未发现 pan 路径 O(N²)**；最坏是 O(Nretained + Cretained)，缩小时 retained 覆盖全图可接近 O(N+C)。 |

### 5. canvas-render-budget.ts 是否真正接入 pan 路径？

| 项 | 代码证据 | 判断 |
| --- | --- | --- |
| 唯一接入点 | grep 结果仅 `web/src/pages/canvas/use-canvas-render-model.ts:7,157-158,195`。 | 预算只在 React 提交帧的候选集计算中生效。 |
| pan 预览路径 | `web/src/components/canvas/canvas-viewport.tsx:153-181` → `web/src/lib/canvas/canvas-live-viewport.ts:63-105`，全程没有读取 budget。 | **pan 的每帧合成路径没有预算/降级机制**。 |
| 已有有效守卫 | `web/src/lib/canvas/canvas-node-lod.ts:4-12`（overview LOD 带滞回）；`web/src/lib/canvas/canvas-leafer-viewport.ts:17-20`（ratio 0.85~1.25 才允许预览，否则 rebase）；`web/src/lib/canvas/canvas-live-viewport.ts:58-60,81-85`（同值跳过样式写）；`web/src/components/canvas/canvas-mini-map.tsx:78-89`（同帧同值跳过重绘）。 | 对 style 抖动有效；对「节点多时每帧仍要画小地图/合成大层」无效。 |
| 结论 | — | 降级机制在「挂载/提交」层生效，在「交互帧」层缺位。 |

## 根因表（按影响面排序）

| # | 根因 | 影响面 | 证据链 | 影响量级估算 | 修复方向 | 风险与回归点 | 可验证指标 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| R1 | pan 提交帧强制 Leafer 全量重绘 + 连接签名遍历 | 高（随连接数 C 增长，直接造成松手/滚轮结束掉帧） | `web/src/components/canvas/canvas-leafer-graphics-layer.tsx:171-179` → `:430-432`；`:154-158` → `:240-306` | 每次 commit 重绘最多 Cvisible（预算 5000，`web/src/lib/canvas/canvas-render-budget.ts:2`）条 Path；C=1000 时每次松手一次 O(C) 矢量重绘 | 提交时只在视口真正变化且非 preview 恢复场景；用脏标记只重绘变化连接；pan 恢复时避免 `forceRender(undefined,true)` 全量标志 | 画面残影、Leafer 缓存与 DOM 世界层坐标错位；拖拽/缩放交叉路径需回归 | commit 帧耗时 p95；`forceRender` 调用次数；Long Task 数 |
| R2 | 视口预览约 31Hz 全量清空重画小地图 | 高（随节点数 N 线性增长） | `web/src/lib/canvas/canvas-live-viewport.ts:99-104` → `web/src/components/canvas/canvas-mini-map.tsx:74-98,152-198` | N=1000：约 31k 次 fill/stroke·秒；N=3000：约 93k 次/秒，Canvas2D 主线程绘制 | 小地图只更新视口矩形覆盖层；节点底图降频（如 150~250ms）或仅在 nodes 变化时重画；脏矩形重绘 | 小地图视口框滞后；拖拽小地图自身时需保持即时反馈 | 拖动期间 `drawMinimap` 调用次数；Canvas2D 绘制耗时；帧间隔 p95 |
| R3 | graphics preview 每帧同步扇出到 7+ 订阅者，浮层样式写与事件回环 | 高（与面板/浮层数量相关，节点多时叠加） | `web/src/lib/canvas/canvas-live-viewport.ts:99`；订阅点：`canvas-viewport.tsx:133-136`、`canvas-leafer-graphics-layer.tsx:105-122`、`canvas-connection-drafts.tsx:30-38`、`use-canvas-node-toolbar-position.ts:109`、`canvas-workspace-overlays.tsx:174`、`canvas-collaboration-layer.tsx:110-113`；慢事件点：`canvas-mini-map.tsx:103`、`canvas-workspace-overlays.tsx:67,286`、`canvas-zoom-controls.tsx:91`、`canvas-emotion-workspace.tsx:432` | 每帧 7+ 同步回调 + 约 31Hz 4+ 回调；多个 `getBoundingClientRect`/`offsetWidth` 与 `MutationObserver` 回环（`canvas-workspace-overlays.tsx:35-67,278-283`） | 合并为单一 rAF 批处理；把「图形层必须每帧」与「浮层可低频」彻底分层；位置计算缓存 container rect，避免读样式后写样式交错 | 浮层跟手性下降；工具栏避让/弹出层定位偏移需回归 | Listener 回调总耗时；Recalculate Style / Layout 时间；同值守卫命中率 |
| R4 | 提交帧 React 派生数据重算 + 500ms 后 zustand 粗粒度持久化二次渲染 | 中高（松手瞬间卡顿；连续 wheel 可重复） | `web/src/pages/canvas/use-canvas-viewport-controller.ts:69-80` → `web/src/pages/canvas/project.tsx:1689-1717` → `use-canvas-render-model.ts:148-168,175-200,201-228,294-317`；`use-canvas-project-lifecycle.ts:113,444-454`；`use-canvas-store.ts:788-801` | 提交帧最坏 O(Nretain + Cretain)，缩小时接近 O(N+C)；之后 500ms 再触发一次可能重渲染 | 交互期冻结候选集，commit 后再异步重算；viewport 持久化用独立原子 store 或把 `currentProject` selector 拆成 id/title 等原子；给重组件补 memo | 视口提交后节点挂载延迟；保存失败/多标签同步回归；撤销/重做快照依赖 viewport | React commit 次数与时长；`setViewport` 调用次数；`useCanvasRenderModel` 耗时 |
| R5 | Leafer 与 DOM SVG 双份连接渲染，pan 不隐藏 SVG 描边 | 中（GPU/栅格与内存成本随 C 和层面积增长） | `web/src/components/canvas/canvas-leafer-graphics-layer.tsx:240-277,402-415`；`web/src/pages/canvas/canvas-project-world-layers.tsx:149-173`；`:167-168` 只在节点拖动时隐藏 SVG | 最多两份 Cvisible 绘制；大画布下 compositor 需搬运两个大 transform 层 | 明确互斥：pan/zoom 期间只显示 Leafer 缓存，静态期只显示 SVG 命中层；或让 Leafer 仅画交互态连接 | 命中测试丢失、hover 高亮消失、松手瞬间闪烁 | Layers 面板层数量与 GPU 内存；Paint/Composite 时间；连接点击命中率 |
| R6 | 预算 / LOD / 降级只在提交帧生效，预览帧无降级 | 中（连续 wheel / 大画布时放大 R1~R3） | `web/src/lib/canvas/canvas-render-budget.ts:1-12` 仅被 `use-canvas-render-model.ts:7,157-158,195` 引用；pan 路径 `canvas-viewport.tsx:153-181` 无预算判断 | 交互帧仍全量小地图 + 大层合成；预算无法在卡顿时主动减负 | 交互态标记 `data-canvas-viewport-interacting` 作为降级开关：暂停小地图节点绘制、暂停 progressive mount、降低 Leafer forceRender 频率 | 交互结束后补偿挂载造成二次抖动；视觉降级需可接受 | 交互态下每帧绘制调用数；挂载队列长度；帧时长方差 |

## 需要 Profiler 实测验证的假设

| 假设 | 为什么代码不足以定性 | 实验设计 |
| --- | --- | --- |
| 大世界层 transform 使 compositor 每帧重新栅格化大量节点，而不只是移动一个纹理 | `web/src/lib/canvas/canvas-live-viewport.ts:75-85` 写了 `willChange=transform`，但浏览器是否成功提升为合成层取决于层数/显存。 | Performance 录制 pan，查看 Compositor / Paint 比例；对比隐藏世界层子内容但保留 transform 的 A/B。 |
| `CanvasSelectionToolbar` 的 rect 读取 + 世界层 style 写入交错造成 forced synchronous layout | `web/src/components/canvas/canvas-workspace-overlays.tsx:35-67` 同时有 `getBoundingClientRect` 和 `MutationObserver` 监听父层 style；同值守卫只减少写，不消除读。 | Performance 面板看 Recalculate Style / Layout 峰值；A/B 禁用该浮层订阅，比较 Layout 时间。 |
| 每帧 `new Set` / 数组 / 模板字符串产生 GC 抖动 | `web/src/lib/canvas/canvas-node-visibility.ts:21`、`web/src/components/canvas/canvas-overlay-layout.ts:23`、`canvas-live-viewport.ts:82` 等每帧/提交帧分配；无法从代码判断实际 GC 压力。 | 录制 Heap/Allocation；比较 100 / 1000 节点拖动 5 秒的 minor GC 次数与 p95 帧时。 |
| Leafer `forceRender(undefined, true)` 的真实耗时是否随 C 近线性 | 代码确认调用（`canvas-leafer-graphics-layer.tsx:430-432`），但 Leafer 内部是否做全量重绘需运行时确认。 | 在 commit 前后打点；A/B 改为增量 `forceRender(局部区域)` 或跳过；比较 commit 长任务时长。 |

## 可执行验证实验

| 实验 | 复现步骤 | 观察指标 | 预期差异 |
| --- | --- | --- | --- |
| E1 规模梯度 | 造 100 / 500 / 1000 / 3000 节点、约 1:1 连线；同一视口、统一缩放；用 CDP 合成 3 秒水平拖动。 | 帧间隔 p50/p95、Scripting/Painting/Compositing 占比、Long Task、DOM 节点数。 | 若 R2 成立，30Hz 附近的周期性绘制峰随 N 近线性增长。 |
| E2 小地图消融 | 关闭 Minimap（或不渲染 `<Minimap>`），重复 E1。 | 帧时 p95、Canvas2D 调用数。 | 应显著下降，且下降幅度随 N 增大；否则小地图不是主因。 |
| E3 连接层消融 | 分别隐藏 Leafer underlay、DOM SVG connection 层，重复 E1。 | Paint/Composite 时间、commit 帧耗时。 | 隐藏 Leafer 后松手瞬间长任务下降支持 R1/R5；隐藏 SVG 后拖动中合成下降支持 R5。 |
| E4 提交点打点 | 在 `scheduleViewportChange` rAF、`applyCanvasLiveViewport`、graphics/viewport 事件 listener、`commitViewport`、`forceSceneRender`、`drawMinimap` 打 `performance.mark`。 | 每次回调耗时分布、调用频率。 | 可区分「每帧成本」与「松手/静默提交成本」，直接定位 R1~R4 占比。 |
| E5 订阅扇出消融 | 临时禁用 `subscribeCanvasGraphicsViewportPreview` 的非图形层订阅（toolbar/panel/collab），保留世界层和 Leafer。 | Style/Layout 时间、事件回调总耗时。 | 下降支持 R3；浮层跟手性变化评估风险。 |
| E6 wheel 节奏 | 连续 wheel 间隔 16ms / 80ms / 160ms 各 20 次。 | `setViewport` 次数、`useCanvasRenderModel` 重算次数、Leafer forceRender 次数。 | 160ms 组应出现多次 commit，验证 120ms idle 门限导致的重复重活（R4）。 |
| E7 缩放阈值 | 缓慢 pinch，记录 ratio 穿越 0.85 / 1.25 的帧。 | `shouldRebaseCanvasRaster` 触发次数与 forceRender 耗时。 | 阈值附近出现尖峰支持 zoom 路径的 Leafer 重绘假设。 |

## 排除项与边界

- 节点虚拟化、空间索引、预算、LOD、分帧挂载均已实现；「N 个节点每帧 React 全量重渲染」不是代码事实（`web/src/pages/canvas/use-canvas-render-model.ts:175-228`、`web/src/pages/canvas/use-canvas-progressive-node-mount.ts:6-49`）。
- 拖动期间没有每帧 `setViewport`；`setIsPanning` 只在起止发生（`web/src/components/canvas/canvas-viewport.tsx:360,379,451`）。
- pan 路径未发现 O(N²)；`relatedHighlight` 的全连接遍历只在选中变化时跑（`web/src/pages/canvas/use-canvas-render-model.ts:281-293`），`nodeDerivedData` 的全节点遍历只在 nodes 变化时跑（`:87-146`）。
- `canvas-submap-node-minimap.tsx` 不订阅视口预览，不参与 pan 重绘；pan 小地图开销来自 `canvas-mini-map.tsx`。
- 共享页面 `web/src/pages/canvas/shared.tsx:331-410` 直接按 `visibleNodes` / `visibleConnections` 渲染且无 Leafer 预览层，但不属于当前项目页 `project.tsx` 的 pan 主路径。
