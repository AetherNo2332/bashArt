# 画布交互帧通道与场景窗口设计（2026-12-16）

> 状态：设计定稿（待施工）。归属：`web/src/features/canvas/**` 性能架构。
> 上游依据：`docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` §6.10 / §7.8、`AGENTS.md` §7.2 / §7.9 / §7.10、`docs/build/canvas-node-chrome-parity-2026-12-15.md` DEBT-C-03。
> 老项目对照（只读，不迁代码）：`canvas-final-performance-architecture.md`、`canvas-pan-perf-root-cause-2026-12-09.md`、`canvas-perf-opportunities-recon.md`、`frontend-canvas-load-perf-2026-12-09.md`。

## 0. 结论

不引入渲染引擎、虚拟列表或 R-tree 依赖。在现有 `model / hooks / ui` 六层内补：

1. **一条不走 React 的帧通道**：实时视口位姿、拖拽/缩放偏移、框选矩形只写 DOM 或用 CSS 变量消费，由全画布唯一 rAF 调度器合帧；手势结束/静置才提交一次 React。
2. **一个场景窗口模块**：空间索引 + retain（带滞回）+ 渲染上限 + LOD 统一收口节点/边的挂载，UI 不再直接 `nodes.map`。
3. **小地图分层**：静态底图 canvas 只在文档/选中/主题/包围盒变化时重画；视口框是 DOM 元素，帧内只改样式。
4. **观测与档位**：帧耗时 P50/P95、挂载/访问计数、档位降级及可见 `reason`。

所有改动按 B0–B4 五批落地，每批可单独合入/回退。

## 1. 问题现状（证据）

| 链路 | 现状 | 规模后果 |
| --- | --- | --- |
| 平移/缩放 | `hooks/use-canvas-viewport.ts:79-109` 每帧 rAF 后 `setViewport`；hook 挂在 `ui/canvas-page.tsx:71`，`viewport.viewport` 被传给世界层 transform、`edgeViewportRect`、`NodeLayer.scale`、工具栏、缩放条、小地图（`canvas-page.tsx:100,137,292,355,370,383`） | 每帧整页重渲染；`NodeLayer` 全量 `map` 且 `CanvasNode` 未 memo；`EdgeLayer` 全量重算路径；小地图全量重画 |
| 节点拖拽 | `hooks/use-node-drag.ts:107-111` 每次 `pointermove` 都 `setOffset + setGuides`，未走 rAF；吸附对 `others` 全量 O(N) 扫描 | 拖一个节点 = 整页每 move 重渲染 + 全节点对齐计算 |
| 缩放/框选/连线草稿 | `hooks/use-node-resize.ts:64,107`、`hooks/use-canvas-marquee.ts:113` 逐 move `setState`；`hooks/use-connection-drag.ts:107` 有 rAF 仍 `setState` | 同上，React 在帧内 |
| 连线裁剪 | `ui/edge-layer.tsx:173-174` 每次渲染建全量 `Map` 再 `visibleEdges`（`model/connections.ts:139-145`） | 每次提交帧 O(N+E)，无上限、无索引 |
| 小地图 | `ui/canvas-mini-map.tsx:76-91` 的 `mapping` 依赖 viewport，平移即变；`:93-130` 每次依赖变化 `clearRect + getComputedStyle + 遍历全部节点 strokeRect` | O(N) 全量重画 + 每次读计算样式 |
| 档位/观测 | `model/store.ts:24` 定义 `PerformanceMode` 但无消费者；无帧耗时/渲染计数 | 优化无法验收，退化不可见 |

## 2. 目标与非目标

**目标**

- 平移、滚轮缩放、节点拖拽、节点缩放、框选、连线草稿手势期间：React 提交次数为 0（手势结束/静置后 1 次），DOM 样式每帧贴合指针。
- 节点/边挂载数受档位预算约束；视口外节点/边不建 DOM；大画布平移帧耗时在预算内。
- 小地图平移缩放期间静态底图重画次数为 0。
- 关键链路有可读计数：每帧挂载/访问节点边数、帧耗时 P50/P95、小地图重画次数、档位降级原因。

**非目标（本设计不做）**

- 不把视口放回 zustand；不引入第三方引擎/虚拟列表/R-tree 依赖（索引是 ~100 行均匀网格）。
- 不做冷热分区/DOM 壳复用（§6.10 该项在节点内嵌媒体接入后再评估）。
- 不提前实现媒体队列（节点仍是占位、无 `<img>/<video>`；见 §10）。
- 不修“拖拽节点时关联边不跟随”的既有缺口（登记观察项，由 B4 视需要处理）。
- 不引入 E2E；验收用挂载测试 + 纯函数单测 + Performance API 手工取证。

## 3. 架构总览

```text
指针/滚轮输入
   │
   ▼
手势控制器（model 纯 TS：viewport-controller / drag / resize / marquee 状态）
   │  setPose / setOffset ...（同步改 live 值，不通知 React）
   │  onDirty ──▶ hooks/use-frame-scheduler（全画布唯一 rAF，合帧）
   │                  │ 每帧执行注册的 surface job
   │                  ├─ use-viewport-surface：世界层 transform / 网格 / CSS 变量
   │                  ├─ 手势 surface：拖拽节点 transform / 框选矩形 / 草稿线 / 对齐线
   │                  ├─ 小地图视口框样式
   │                  └─ use-scene-window：用 live pose 查索引/预算，只在集合或档位变化时发布
   │
   └─ 手势结束/静置 commit ──▶ subscribeCommitted ──▶ React（useSyncExternalStore）
                                                        │
                                     CanvasPage / Toolbar / ZoomControls / NodeLayer / EdgeLayer / MiniMap
                                                        │
                                     文档真源仍在 model/store（zustand），仅由 commands 在提交帧写入
```

三条不变量：

1. **单帧单写者**：一个 DOM 表面每帧最多被一个 job 写一次；所有 rAF 归调度器。
2. **帧内不读布局**：手势期不调用 `getBoundingClientRect` / `getComputedStyle`（容器原点与主题色在帧外缓存）。
3. **提交才通知 React**：实时值只有“语义变化”（可见集合、LOD 档、档位）才允许触发 React。

### 3.1 双通道硬边界：视口/交互通道 ⊥ 画布数据通道

两者不是“同一份状态的两个视图”，而是**两条真源、两种频率、两种写权限、两种通知语义**的通道，必须严格分离；合并只允许发生在下面两个只读接缝。

| 维度 | 视口/交互通道（ephemeral） | 画布数据通道（durable） |
| --- | --- | --- |
| 内容 | 视口位姿 `x/y/scale`、拖拽偏移、缩放预览、框选矩形、草稿线自由端、对齐线 | `document`（节点与字段）、`viewEdges`/`visualEdges`、drafts、conflicts、revision/cursor |
| 真源 owner | `model/viewport-controller.ts` + 各手势控制器（hooks 内 ref / 纯状态函数） | `model/store*.ts`（zustand 切片），写入只经 `commands` / 会话事件 |
| 频率 | 每帧（60Hz） | 提交帧（手势结束 / 批次收尾） |
| 持久化 | 永不落库、不进导出、不进 history | 是业务真源；经 `Write.Apply` 落库 |
| 通知 | 只通知 DOM 帧任务；提交时最多一次通知 React 展示订阅者 | 通知 React 订阅者（selector） |
| 允许写者 | 事件处理器与手势控制器写 live；surface 只写 DOM | 仅 `store-session`（快照/事件/回执）与 commands |
| 依赖方向 | 不得 import store / selectors / commands / 节点类型（只依赖 `model/viewport.ts`、`model/geometry.ts` 的纯几何类型） | 不得感知 controller、scheduler、DOM 表面、live pose |

两个唯一接缝（都只读、都不回写）：

1. **提交接缝（交互 → 数据）**：手势结束时，交互通道把结果算成**世界坐标的纯值**（`moves[]`、`ResizeRect`、最终选区 id 集、草稿边）交给页面装配层调 command；数据通道不接收 pose、不接收 DOM 节点，也不在写入时反查视口（缩放系数已在交互侧换算掉）。
2. **派生接缝（数据 × 视口 → 挂载窗口）**：`use-scene-window` 是唯一同时读取“文档快照引用 + live pose”的模块，输出只用于决定挂载集合/LOD；它不写数据通道、不写视口通道、不进 store。

补充约束：

- **帧调度器是共享时钟，不是共享状态**：一个 rAF 循环只负责合帧与计时，各 job 自己读所属通道；不能因为共用一个 scheduler 就让 job 之间传状态。
- **事件换算只在交互侧**：框选、连线、右键、新建居中、定位节点、面板锚点全部用 live pose 在交互侧换算成世界/屏幕值；数据侧与展示侧只拿结果。
- **数据变化不得重置视口**：`nodes/edges` 引用变化、提交落库、订阅事件都不改 controller 的 live/committed pose；主题切换也不得重置视口（§7.5）。
- **展示订阅只订阅 committed**：React 中不允许出现对 live pose 的 `useState/useSyncExternalStore` 订阅（`use-scene-window` 的成员/档位发布除外）。
- **节点几何的归属**：节点的 `x/y/width/height` 是**画布数据通道**的文档字段（结构域，`document.nodes[id].fields`），不是视口数据。手势期的拖拽偏移/缩放预览只是交互通道的临时预览；`pointerup` 在提交接缝把它换算成世界坐标纯值，经 `commands.moveNodes` / `commands.commitFields` 一次落库（现状即如此，见 `hooks/use-node-drag.ts:126-136`、`hooks/use-node-resize.ts` 的 onCommit），因此别的设备重开由 `Read.Canvas` 自然恢复排布，不需要“隔一段时间再持久化”。
- **相机位姿不落库**：`viewport-controller` 的 `x/y/scale` 是本地会话态，不进文档、不进历史、不进导出；重开新设备以 `fit` / `centeredViewport` 起步（判据同 §7.4：丢了它画布业务内容不变）。若产品要“记住上次视野”，只能作为本机 UI 偏好按 `(账号 scope, canvasId)` 存 `localStorage`，由装配层注入初始 pose，且读写都不得进入 store/commands。**已落地**：纯编解码 `model/viewport-preference.ts`、端口 `CanvasSessionPorts.viewportPreference`（`model/ports.ts`）、装配层适配器 `services/storage/viewport-preference-local.ts`、接线 `hooks/use-viewport-preference.ts`；`CanvasPage` 挂载时注入初始 pose、提交帧写回，`canvas-route` 以 `key={canvasId}` 重挂载保证按画布隔离。

## 4. 模块规格（接口冻结）

所有新模块位于 `web/src/features/canvas/` 既有分层内，不新增目录。`model/` 不得 import React/DOM/rAF（守卫 G3）。

### 4.1 `model/viewport-controller.ts`（纯 TS）

```ts
import type { ViewportState } from './viewport'

export type ViewportListener = (pose: ViewportState) => void
export type GestureKind = 'pan' | 'wheel' | 'minimap' | 'program'

export interface ViewportController {
  getPose(): ViewportState                 // 实时位姿（事件换算 / 帧任务读）
  getCommittedPose(): ViewportState        // 最近一次提交位姿
  isInteracting(): boolean
  setPose(next: ViewportState): boolean    // 写 live；变化时调 onDirty；不通知 committed 订阅者
  panBy(dx: number, dy: number): void       // 相对平移（小地图/键盘），走 live 通道
  beginGesture(kind: GestureKind): void
  endGesture(): void                        // 结束手势：写 committed 并通知订阅者
  applyCommitted(next: ViewportState): void // 离散操作（按钮缩放/适配/居中/重置）：写 live + committed 并通知
  subscribeCommitted(listener: ViewportListener): () => void
  destroy(): void
}

export function createViewportController(options: {
  initial: ViewportState
  onDirty: () => void      // 注入，hook 里接 scheduler.invalidate()
}): ViewportController
```

- 变换规则全部复用 `model/viewport.ts` 现有纯函数（`zoomAtPoint` / `fitToBounds` / `stepScale` / `clampScale` / `centeredViewport`）。
- 滚轮缩放：hook 里 `beginGesture('wheel')`，尾随 120ms 定时 `endGesture()`；每次 wheel 事件同步 `setPose(zoomAtPoint(...))`。
- 提交态订阅者用 `useSyncExternalStore` 读（见 4.3），`getSnapshot` 返回稳定引用（仅 commit 时换新对象）。

### 4.2 `hooks/use-frame-scheduler.ts`

```ts
export interface FrameInfo { now: number; delta: number }
export interface FrameScheduler {
  invalidate(): void                                              // 请求下一帧；同帧多次调用只排一次 rAF
  register(key: string, task: (frame: FrameInfo) => void): () => void
  destroy(): void
}
export function createFrameScheduler(options?: { raf?: (cb: (t: number) => void) => number; caf?: (h: number) => void }): FrameScheduler
```

- 测试可注入假 raf；卸载时取消挂起帧。
- 每帧顺序执行所有已注册 task，记录本轮耗时并上报 `model/perf-metrics.ts`（仅 dev / 探针开启时保留计数，生产路径 O(1) 计数）。
- `use-frame-scheduler()` hook 内部 `useRef` 单例并在卸载时 destroy。
- 约定：`requestAnimationFrame/cancelAnimationFrame` 只允许出现在本文件（守卫 G17）。

### 4.3 `hooks/use-viewport-surface.ts` 与 `use-canvas-viewport.ts`

`use-canvas-viewport(containerRef)` 返回 `CanvasViewportApi`：

```ts
export interface CanvasViewportApi {
  controller: ViewportController
  /** 提交位姿：只做显示/条件渲染的 React 消费者使用（每手势最多更新一次） */
  committed: ViewportState
  origin: { left: number; top: number }
  panning: boolean
  spaceHeld: boolean
  containerRef: RefObject<HTMLElement | null>
  zoomIn(): void; zoomOut(): void; setScale(scale: number): void
  reset(): void; fit(bounds: WorldRect | null): void; fitSelection(bounds: WorldRect | null): void
  centerOn(point: { x: number; y: number }): void
  panBy(dx: number, dy: number): void
  onWheel(event: React.WheelEvent<HTMLElement>): void
  onPointerDownPan(event: React.PointerEvent<HTMLElement>, allowBareLeft?: boolean): void
  onPointerMovePan(event: React.PointerEvent<HTMLElement>): void
  onPointerUpPan(event: React.PointerEvent<HTMLElement>): void
}
```

- 删除原 `viewport` 字段（实时 state）；调用方分三类迁移：
  - **事件换算**（框选、连线、右键、新建居中、定位节点、面板锚点）：读 `viewport.controller.getPose()`；
  - **展示**（缩放百分比、以后 LOD 标签）：读 `committed`；
  - **几何随动**（世界层、网格、小地图框）：surface 在帧内写 DOM。
- `use-viewport-surface` 在 `CanvasViewport` 挂载时注册任务，写：
  - 世界层元素：`style.transform = translate3d(x px, y px, 0) scale(s)`；
  - 网格元素：`style.backgroundSize` / `style.backgroundPosition`（`gridMetrics` 计算）；
  - 宿主元素：`style.setProperty('--canvas-vp-scale', String(scale))`、`--canvas-inv-scale`。
- `ui/canvas-grid.tsx` 不再依赖 React 重渲染更新网格：改成始终渲染、由 surface 写样式（模式切换仍走 props）。
- 节点外壳里保持屏显尺寸不变的子件（`node-header.tsx`、`node-toolbar.tsx`、`resize-handles.tsx`、`connection-port.tsx`）把 `1/scale` 计算从 `scale` prop 迁到 `var(--canvas-inv-scale)`；React 只保留阈值/档位切换（如标题栏 0.35 阈值可由 `committed.scale` 判定）。`CanvasNode` 去掉 `scale` prop 中纯尺寸用途的部分。
- 小地图 props 在 B1 即冻结为：`{ nodes, selection, controller, containerSize, themeSignature, onDragViewport, onCenterAt }`；B1 内小地图可暂用 committed 订阅保持现状，B3 再重写内部。

### 4.4 `model/spatial-grid.ts`（纯 TS）

```ts
export interface SpatialGrid {
  queryRect(rect: WorldRect): string[]   // 候选节点 id（调用方做精确相交）
  readonly size: number
}
export function buildSpatialGrid(nodes: readonly CanvasNode[], cellSize?: number): SpatialGrid
```

- 均匀网格，默认格宽 `512` 世界单位；节点按 `nodeRect` 插入其覆盖的所有格；节点数低于阈值（如 64）时 `queryRect` 直接线性返回全部 id。
- 按 `nodes` 数组引用 memo（selector 侧做缓存，或调用方用 `memoByRefs`）；重建 O(N)。不感知 React/DOM。
- 单测：与暴力遍历随机对拍（随机节点、随机查询矩形，集合相等）。

### 4.5 `model/render-budget.ts`（纯 TS）

```ts
export type RenderLod = 'full' | 'compact' | 'proxy'
export interface RenderBudget {
  maxNodes: number
  maxEdges: number
  lodCompactBelowPx: number   // min(屏幕宽, 屏幕高) 小于此值 → compact
  lodProxyBelowPx: number     // 小于此值 → proxy
}
export const RENDER_BUDGETS: Record<'auto' | 'balanced' | 'performance', RenderBudget>
export function lodFor(screenRect: Size, budget: RenderBudget): RenderLod
export function selectSceneWindow(input: {
  nodes: readonly CanvasNode[]
  edges: readonly DisplayEdge[]
  viewportRect: WorldRect      // 已含 retain 出血
  visibleRect: WorldRect       // 真实可见屏对应世界矩形
  grid: SpatialGrid
  budget: RenderBudget
  pinnedIds: ReadonlySet<string>   // 选中/面板/拖拽中的节点
}): {
  nodeIds: ReadonlySet<string>
  edgeIds: ReadonlySet<string>
  lodById: ReadonlyMap<string, RenderLod>
  truncated: boolean
}
```

- 初值（观测阈值，非结构判据）：`auto = { maxNodes: 1000, maxEdges: 5000, lodCompactBelowPx: 120, lodProxyBelowPx: 48 }`，`balanced` 取 `auto` 的 50%，`performance` 取 25%；实施时可调整但必须保留在唯一常量表。
- 选择优先级：`pinnedIds` → 与 `visibleRect` 相交 → retain 内；同优先级按节点 id 稳定排序；超上限截断并置 `truncated`。
- 边保留：两端节点都在 `nodeIds` 内且两端节点矩形与 `viewportRect` 相交；上限超出时按同规则截断。
- 纯函数，无随机、无时间依赖，可单测。

### 4.6 `hooks/use-scene-window.ts`

```ts
export interface SceneWindow {
  nodeIds: ReadonlySet<string>
  edgeIds: ReadonlySet<string>
  lodById: ReadonlyMap<string, RenderLod>
  lodTier: RenderLod          // 汇总档（= 大多数节点所在档，或按 scale 计算）
  truncated: boolean
  /** 供 perf 探针读取：最近一次重算的访问/挂载计数 */
  stats: { visitedNodes: number; visitedEdges: number; mountedNodes: number; mountedEdges: number }
}
export function useSceneWindow(args: {
  nodes: readonly CanvasNode[]
  edges: readonly DisplayEdge[]
  controller: ViewportController
  containerSize: Size
  budgetKey: 'auto' | 'balanced' | 'performance'
  pinnedIds: ReadonlySet<string>
  scheduler: FrameScheduler
}): SceneWindow
```

- 帧任务里用 `controller.getPose()` 算 `visibleRect` / `viewportRect`（retain 出血沿用 `EDGE_RETAIN_PADDING_PX / k` 口径，见 `model/connections.ts:116-128`）。
- 仅当：视口移出当前 retain 矩形、`nodes`/`edges` 引用变化、`budgetKey` 变化、`pinnedIds` 变化时才重算；否则本帧不做事。
- 重算后与上次结果比较（集合成员相等 & lod 相同）才把新对象推给 React（`useState`）；否则保持旧引用。
- `visibleEdges` 不再每次调用建全量 `Map`：`EdgeLayer` 接收窗口结果（或按 `nodes` 引用 memo 的 `byId`），`model/connections.ts` 的 `visibleEdges` 保留纯函数但改为接收候选集合或退化为由 `selectSceneWindow` 调用。

### 4.7 `model/minimap.ts`（纯 TS）

```ts
export interface MinimapMapping {
  toMap(wx: number, wy: number): { x: number; y: number }
  toWorld(mx: number, my: number): { x: number; y: number }
  scale: number
}
export function viewportWorldRect(viewport: ViewportState, size: Size): WorldRect | null
export function minimapBounds(nodeBounds: WorldRect | null, currentBounds: WorldRect | null): WorldRect
export function minimapMapping(bounds: WorldRect, width: number, height: number): MinimapMapping
export function isViewportInside(bounds: WorldRect, vpRect: WorldRect): boolean
```

- 抽取自 `ui/canvas-mini-map.tsx:25-91` 的现有算法与常量（240×160、10% padding）；行为保持与现状一致，便于单测。

### 4.8 `model/perf-metrics.ts` + `hooks/use-perf-probe.ts`

```ts
export interface PerfSnapshot {
  frameCount: number
  frameP50: number
  frameP95: number
  longestFrame: number
  minimapDraws: number
  minimapLastMs: number
  scene: { visitedNodes: number; visitedEdges: number; mountedNodes: number; mountedEdges: number }
}
export function createPerfMetrics(capacity?: number): {
  recordFrame(ms: number): void
  recordMinimap(ms: number): void
  setScene(s: PerfSnapshot['scene']): void
  snapshot(): PerfSnapshot
  reset(): void
}
```

- 稀疏开启：`?canvasPerf=1` 或 `localStorage` 标志存在时才实例化并采集；否则所有记录函数为 no-op 单例。HUD 组件（B4 收尾添加）只在开启时挂载。
- 不接 RUM、不上报后端。

## 5. 手势帧通道（B2）

| 手势 | 写 live 的位置 | 帧内 DOM 表面 | 提交点 |
| --- | --- | --- | --- |
| 节点拖动 | `use-node-drag.ts` 内部拖拽控制器（dragRef + live offset/draggedIds） | job 读取 offset：对被拖节点元素写 `--canvas-drag-dx/--canvas-drag-dy`（React 侧节点壳 `transform: translate3d(var(--canvas-drag-dx,0px), var(--canvas-drag-dy,0px), 0)`，静态样式不随每帧变）；浮动面板锚点元素同帧写 `style.left/top`；对齐线元素写位置/显隐 | `pointerup` 一次 `onCommit(moves)`（现状不变）+ 清变量、清 DOM |
| 节点缩放 | `use-node-resize.ts` 内部 live preview + 目标节点 id | job 写目标节点元素 `style.left/top/width/height`（或等价的静态 CSS 变量方案）；面板锚点同步 | `pointerup` 一次 `commitFields` |
| 框选 | `use-canvas-marquee.ts` 内部 live rect（世界坐标） | job 写 `[data-canvas-marquee]` 元素样式（屏幕坐标）；`SelectionLayer` 常驻该元素 | `pointerup` 算最终选区，走现有 `onSelect` |
| 连线草稿 | `use-connection-drag.ts` 已有 rAF 合并，改为写控制器 live free 点 | job 更新草稿 `<path d>` 与端点圆坐标（直接操作 ref） | `pointerup` 现有建边/取消逻辑 |
| 对齐吸附 | `use-canvas-alignment.ts` + `model/alignment.ts` | 吸附计算改在帧内按需执行（同帧最多一次），候选集用空间索引查询（索引未就绪时保持线性，规模阈值触发） | 松手时把当前吸附偏移并入提交 |

约定：

- 手势控制器状态放 `hooks/` 内的 ref（或 `model/` 纯状态函数 + ref 持有），不 new React state；`dragging` / `panning` / `resizing` 这类**开始/结束**翻转的布尔可保留 state（每手势各 1 次）。
- 提交清理必须同步：`pointerup / pointercancel / Escape` 三条路径都清 live 值 + DOM 覆盖 + 提交或中止。
- 编辑框内输入不触发拖拽的既有判断（`[data-no-drag]`、`isEditableTarget`）保持不变。
- 既有行为判据以现有窄测试为准（`use-node-drag.test.ts`、`canvas-page.mount.test.tsx` 等），修改实现不改断言语义；需要新增断言补在对应测试文件。

## 6. 小地图分层（B3）

`ui/canvas-mini-map.tsx` 重构为：

1. **静态底图 canvas**（240×160×dpr）：节点缩略方块 + 选中态。仅在 `nodes / selection / themeSignature` 变化或视口走出缓存包围盒（`minimapBounds` 重新适配）时重画；经调度器合帧，每帧最多一次；颜色从 `getComputedStyle` 结果按主题签名缓存，不在每次绘制里读。
2. **视口框 DOM 元素**：`absolute` 叠在 canvas 上；帧任务用 `controller.getPose()` + 当前 mapping 写 `style.left/top/width/height`（或 transform）。平移/缩放期间静态 canvas 零重画。
3. 指针交互：`pointerdown` 用 `mapping.toWorld` 判断点击空白（居中）或命中视口框（拖动 → `controller.panBy` 走手势通道 `beginGesture('minimap')/setPose/endGesture`）；映射在静态包围盒重适配前保持稳定。
4. 依赖：`model/minimap.ts` 纯函数；`ui/canvas-mini-map.tsx` 不再直接接收 `ViewportState` props（读 controller）。

## 7. 档位、降级与 HUD（B4 收尾）

- `model/store-ui.ts`：`PerformanceMode` 配套 `performanceReason: string | null`（或等价结构），切换档位时写入机器可读 reason 码并在 UI 用 `messages/` 文案展示，允许用户手动改回 `auto`。
- 降级触发：`perf-metrics` 滑动窗口内帧 P95 连续超过阈值（如 20ms × 30 帧）→ 自动降一档（`auto → balanced → performance`），只降不自动升；手动切换后本会话不再自动改回。
- HUD：`ui/perf-hud.tsx`，仅 `?canvasPerf=1` 时挂载，显示帧 P50/P95、挂载/访问节点边数、小地图重画次数与最近耗时、当前档位与原因。文案走 `messages/zh-CN.ts` / `messages/en-US.ts`，改完跑 `bun run i18n:gen` 与 `bun run i18n:check`。

## 8. 通用纪律（D1–D7）

| # | 纪律 | 检查 |
| --- | --- | --- |
| D1 | 手势期每帧值（视口位姿、拖拽偏移、缩放预览、框选矩形、草稿点）只进帧通道/控制器，禁止 React state | 挂载测试：派发 N 次 `pointermove` 平移/拖拽/框选，断言 `pointerup` 前 `CanvasPage` 渲染提交次数为 0，松手后为 1 |
| D2 | 一个画布只有一个 rAF 循环 | `guard.mjs` G17：`requestAnimationFrame/cancelAnimationFrame` 只允许出现在 `hooks/use-frame-scheduler.ts`（测试夹具除外） |
| D3 | 帧内只写合成属性和 CSS 变量，不读布局、不读 `getComputedStyle`、不新建大量对象 | 评审 + 小地图重画计数测试（平移 30 帧静态重画 0 次） |
| D4 | 文档真源只在提交帧经 commands 落库；视口永不进 zustand | 现有 store 写入口约束不变 |
| D5 | 节点/边列表挂载必须消费 `use-scene-window` 结果，不直接 `nodes.map` / 全量 `visibleEdges` | 纯函数测试：1000 节点/3000 边下挂载数 ≤ 档位上限；评审 |
| D6 | 新增交互能力必须带计数与档位归因；档位切换必须带可见 reason | 评审 + 降级单测 |
| D7 | 不提前上重库；索引/预算阈值集中在 `model/render-budget.ts`，低于规模阈值走线性快路径 | 依赖台账 + 评审 |
| D8 | 视口/交互通道与画布数据通道严格分离（§3.1）：controller 不依赖 store/commands/节点类型；数据写入不反查视口；唯一双读点是 `use-scene-window` | `guard.mjs` G18：`model/viewport-controller.ts` 只允许 import `model/viewport.ts`、`model/geometry.ts`；禁止 `ui/`/`hooks/` 把 live pose 放进 zustand 或 React state（评审 + 挂载测试） |

守卫脚本 `web/scripts/guard.mjs` 与 `docs/**` 为集成者写域，子 agent 不得修改（AGENTS.md §2）；施工结束后由集成者统一追加 G17（rAF 单点）、G18（双通道依赖方向）及相应夹具。

## 9. 施工批次与写域

> 每批完成后：窄测试（只跑改动相关文件/用例）+ `bun run typecheck` + `bun run guard`（在 `web/` 下执行）；不跑全量、不做 E2E、不提交 git。发现共享文件需改动时在报告中列出，由集成者处理。

| 批次 | 内容 | 写域（owner） | 依赖 | 验收 |
| --- | --- | --- | --- | --- |
| **B0+B1** | 帧调度器、视口控制器、性能度量、视口表面；`use-canvas-viewport` API 切换与全部调用方迁移；网格/世界层/节点逆缩放子件迁 CSS 变量；小地图 props 冻结（内部暂用 committed） | 子 agent A：`model/viewport-controller.ts`、`model/perf-metrics.ts`、`hooks/use-frame-scheduler.ts`、`hooks/use-viewport-surface.ts`、`hooks/use-perf-probe.ts`、`hooks/use-canvas-viewport.ts`、`ui/canvas-viewport.tsx`、`ui/canvas-grid.tsx`、`ui/canvas-page.tsx`、`ui/canvas-toolbar.tsx`、`ui/canvas-zoom-controls.tsx`、`ui/canvas-mini-map.tsx`（仅 props 签名与临时订阅）、`ui/canvas-node.tsx`、`ui/node-header.tsx`、`ui/node-toolbar.tsx`、`ui/resize-handles.tsx`、`ui/connection-port.tsx`、`hooks/use-canvas-marquee.ts`/`hooks/use-connection-drag.ts`（仅类型适配 `controller.getPose()`，性能改造留给 C）及对应测试 | — | 平移/滚轮 60 帧 React 提交 0 次、静置后 1 次；世界层 transform/网格每帧正确；既有窄测试全绿；typecheck/guard 绿 |
| **B-model 纯函数** | 空间索引、渲染预算、小地图几何、对拍测试 | 子 agent B：仅新建 `model/spatial-grid.ts`、`model/render-budget.ts`、`model/minimap.ts` 及各自 `*.test.ts`；不改任何既有文件 | 无（与 B0+B1 并行） | 纯函数单测全绿；typecheck/guard 绿 |
| **B2 手势分流** | 拖拽/缩放/框选/连线草稿/对齐线改帧通道；面板锚点随动 | 子 agent C：`hooks/use-node-drag.ts`、`hooks/use-node-resize.ts`、`hooks/use-canvas-marquee.ts`、`hooks/use-connection-drag.ts`、`hooks/use-canvas-alignment.ts`、`ui/selection-layer.tsx`、`ui/canvas-node.tsx`、`ui/node-layer.tsx`、`ui/edge-layer.tsx`（草稿层）、`ui/canvas-page.tsx` 及对应测试；如契约需改 `model/alignment.ts` 同属 C | A（需要 controller/scheduler；`use-canvas-marquee.ts`/`use-connection-drag.ts` 从 A 交接） | 拖动/缩放/框选 60 帧 React 提交 0 次；既有挂载测试与 `use-node-drag.test.ts` 绿；提交落库次数与现状一致 |
| **B3 小地图** | 静态底图 + DOM 视口框 + 主题色缓存 + 包围盒重适配 | 子 agent D：`ui/canvas-mini-map.tsx`、`model/minimap.ts`（可在 B 的版本上扩展）及测试；不改 `canvas-page.tsx` | A（controller/scheduler/props 契约）、B（`model/minimap.ts`） | 平移 30 帧静态重画 0 次；拖动/点击定位正确；小地图单测绿 |
| **B4 场景窗口 + 档位/观测** | `use-scene-window` 接入 `NodeLayer`/`EdgeLayer`、LOD `data-lod`、渲染上限；档位降级与可见 reason；HUD 与 i18n | 子 agent E：新建 `hooks/use-scene-window.ts`；改 `ui/edge-layer.tsx`、`ui/node-layer.tsx`、`ui/canvas-node.tsx`（消费窗口结果与 lod）、`ui/canvas-page.tsx`、`model/connections.ts`、`model/store-ui.ts`、新建 `ui/perf-hud.tsx`、`messages/zh-CN.ts`/`messages/en-US.ts`（同步运行 `i18n:gen`）及测试 | A、B、C（`edge-layer.tsx`/`canvas-node.tsx` 从 C 交接） | 1000 节点/3000 边下挂载数不超上限；窗口只在越界/引用变化时重算；降级带可见 reason；typecheck/test/guard/i18n:check 绿 |

**集成者（MainAgent）保留写域**：`web/scripts/guard.mjs`、`docs/**`、`AGENTS.md`、`package.json`、根配置。各批结束后追加守卫 G17、更新文档索引与 DEBT-C-03 状态、做最终验收。

## 10. 延后项：媒体队列

节点图片/视频/音频仍是占位（D-CANVAS-02），当前无 `<img>/<video>` 消费方。不提前写无调用方的队列实现。解除条件与接入要求：

- 第一个媒体节点渲染 PR 必须同批落 `model/media-queue.ts`（按 §6.10：图片并发 4、视频 1、音频 1；每槽 30s 超时释放；`pointerdown`/`focus` 抢占；视频离屏暂停但保留播放意图）与最小单测，并在 `use-scene-window` 判定离屏时通知队列。
- 队列实现采用注入时钟/定时器，保持 `model/` 纯 TS。
- **生成用相机（镜头 / 机位 / 运镜，老 `CanvasCameraControlPopover`）**：与视口相机是两回事，不共用本机偏好模块。旧项目挂在节点 composer 底部（图片/视频模式切换）；新项目目前只在节点面板底栏 `ui/node-panel-footer.tsx` 留了 disabled 占位 `data-footer-camera`（D-B02/D-B03），node 声明里还没有相机字段与候选目录，不画假控件。等后端声明字段与目录合同接入后独立成相机模块（候选目录/预设/注入纯 model + 面板浮层 UI），选择结果经 `onCommitField`/commands 写节点字段，由生成请求装配，**不得进入视口通道**。

## 11. 风险与回退

- **API 切换面大（B1）**：`CanvasViewportApi` 去掉实时 `viewport` 会触动所有消费方；按“事件换算 / 展示 / 几何随动”三类逐一迁移，类型检查兜底；单批可整体 revert。
- **DOM 直写与 React 重渲染竞争（B2）**：节点拖动位移走静态 `transform` + CSS 变量、缩放/框选走独立 overlay 元素，React 重渲染不会冲掉直写样式；提交时同步清理。
- **窗口集合抖动（B4）**：retain 带滞回 + 仅成员相等才发布；极端快速平移时允许一帧内沿用旧集合，下一帧收敛。
- **降级误触（B4）**：仅滑动窗口 P95 连续超阈值才降档；提供手动回退且不自动升档。

## 12. 更新记录（2026-12-17）：编辑粒度收口与视口提交位姿脱离页面树

**问题**：离散缩放（按钮/快捷键/适配/居中/小地图点击）经 `applyCommitted` 触发 `CanvasPage` 提交时，未 memo 的 `NodeLayer` / `CanvasNode` / `EdgeLayer` 会随页面整树重渲染；页面还直接订阅 `nodes` / `edges` / `selection` / `panelNode`，任何前端编辑或后端变更事件都会重渲染页面内容层。

**重构原则**：无论是前端编辑还是后端变更事件，对 React 树的影响必须止于其数据粒度；视口位姿任何变化（含提交）不进入页面 React 树。

- **视口提交位姿叶子级订阅**：`useCanvasViewport` 不再返回 `committed`；需要提交位姿的组件用 `useViewportCommitted(controller, selector)`，选择器结果相等不重渲染（如节点标题栏阈值只订阅布尔标量、节点工具栏只订阅档位标量）；缩放百分比由 `useViewportSurface` 帧任务直写 `[data-viewport-zoom-label]`（在 `[data-canvas-root]` 内查找）；`CanvasMiniMap` 不再 React 订阅 committed，只用命令式提交回调做越界重适配。
- **文档 / 节点级粒度**：`CanvasPage` 不再订阅 `nodes` / `edges` / `selection` / `panelNode` / `performanceMode`；新增 `CanvasScene`（memo）自持场景订阅与 `useSceneWindow`。`NodeLayer` 只传 `nodeId`，`CanvasNode`（memo）按 id 订阅节点对象、选中布尔与子节点数；`EdgeLayer` 每条边用 `useNodeRect(from/to)` 只跟端点几何变化；`SelectionLayer` 每个选中框用 `useNodeRect`；工作区面板用 `selectNodeOutline`、小地图/右键菜单/工具栏/空画布提示/浮动节点面板各自按需订阅。
- **手势 / 命令 hook 去 props 文档化**：框选、拖拽、连线、键盘等 hook 在触发时通过 `store.getState()` 同步读取状态，不再因文档变化重渲染页面；返回对象稳定化，保证 `CanvasScene` / 层 memo 生效。
- **存储安装结构共享**：`applyChangeOps` 无节点变化、`withReceiptRevision` revision 未推进时返回原 document；`installChanges` 无 affected 时保留 `selection` / `viewEdges` / `drafts` 等引用；`installSnapshot` / `applyReceipt` 避免无谓新数组。
- **命名对齐与清理**：运行期 CSS 变量改为 `--canvas-vp-scale` / `--canvas-inv-scale`（已登记 `RUNTIME_STYLE_VARS`，G15 将运行时变量并入已声明集合、G15b 同步识别新前缀）；移除恒空 marquee 预览分支与 `MarqueeApi.rect`；小地图底图 signature 改按节点几何拼接，内容编辑不触发重画；顶栏“适配视图”接 `fitAll`（修 R6）。
- **验收**：`bun run typecheck`、`bun test src/features/canvas`（289 pass）、`node scripts/guard.mjs`、`node scripts/gen-i18n.mjs --check`、守卫/设计 token/i18n 脚本单测（34 pass）全绿。新增 `model/update-granularity.test.ts`（后端事件/字段编辑的结构共享）与 `hooks/use-viewport-committed.test.tsx`（选择器订阅粒度）。R4（LOD 按容器短边而非 zoom）未改动，属策略口径待确认。