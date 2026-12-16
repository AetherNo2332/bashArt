# C. 连线视觉投影（W3 调研）

> 调研口径：只读老仓库 `open-ai-canvas-pr3` 复核，不跑 build/test、不改源码与 `docs/gen2/**`。
> 硬裁决（brief §1）：连线只做**前端视觉投影**——端口、曲线、标签、拖拽草稿、选中高亮；`edges` 不落库、不进 Command。
> codemap 是快照，下文每条老项目事实都回老仓库 `文件:行` 复核；对不上的标"codemap 已过期"。

---

## 复用自 codemap

> 来源：`docs/build/recon/2026-12-15-feature-map/12-canvas-frontend-codemap.md` §3.2.3、§3.3.3、§7；
> `docs/build/recon/2026-12-15-feature-map/10b-canvas-node-and-interaction-spec.md` §5.4；
> `docs/build/canvas-frontend-parity-plan-2026-12-14.md` §2、§4。
> 下列结论已逐条用老仓库代码复核通过（证据列即复核后的 `文件:行`）。

### 1. 端口（复用 codemap 10b §5.4；本次补到组件级证据）

- **位置**：只有左右两侧，无上下端口。左轨 `right:100%`、右轨 `left:100%`，垂直居中 `top-1/2 -translate-y-1/2`（`web/src/components/canvas/canvas-node.tsx:945-946`）。
- **显隐规则**：`showConnectionRails = !isConnecting && (hovered || isSelected || isFocusRelated)`（`canvas-node.tsx:172`）。左轨条件 `showChrome && !readOnly && type!==Script && type!==BatchTable`（`canvas-node.tsx:481-482`）；右轨条件 `showChrome && !readOnly && type!==Script && showOutputConnection`（`canvas-node.tsx:484-485`）；`showOutputConnection = getNodeDefinition(type)?.showOutputConnection !== false`（`canvas-node.tsx:176`）。
- **接入 Y**：普通节点永远取边垂直中心 `node.position.y + node.height/2`，不按指针落点比例散开（`web/src/components/canvas/canvas-connections.tsx:188-199`，注释 `:181-187`）。
- **命中区与缩放**：命中区 `railSize = 80`（屏幕像素，固定）；内部加号圆 `handleSize = Math.max(20, 8 * inverseScale)`，`inverseScale = 1/Math.max(scale, 0.05)`（`canvas-node.tsx:908-912`）——视觉加号随缩放反向放大，远看不会缩成亚像素点（注释 `:910-915`）。
- **样式**：按钮 `cursor-crosshair`；SVG 圆 `r=9.35`，填充 `theme.spatial.elevated`、描边 `theme.node.activeStroke` 1.2px、加号 `theme.node.activeStroke` 1.5px round（`canvas-node.tsx:988-990`）。静止位 `sideOffset = ±25px`，rail 内指针跟随限幅 30px、focus 缩放 1.1（`canvas-node.tsx:916, 927, 932`）。

### 2. 曲线（复用 codemap 10b §5.4 "连线形态/命中区域"；公式原样抄自代码）

- **服务端边三次贝塞尔**（`canvas-connections.tsx:154-165`，函数 `canvasConnectionPath`）：

  ```text
  startX = fromCell?.x ?? from.position.x + from.width          // :158
  startY = fromCell?.y ?? connectionHandleY(from, fromHandleId, fromScrollTop)  // :159
  endX   = toCell?.x ?? to.position.x                          // :160
  endY   = toCell?.y ?? connectionHandleY(to, toHandleId, toScrollTop)        // :161
  dx = Math.abs(endX - startX)                                  // :162
  curvature = Math.max(dx * 0.5, 50)                           // :163
  pathD = `M ${startX} ${startY}
           C ${startX + curvature} ${startY}, ${endX - curvature} ${endY}, ${endX} ${endY}`  // :164
  ```

- **本地草稿路径**（`canvas-connections.tsx:167-178`，函数 `activeConnectionPath`）：自由端跟随指针；`distance = Math.abs(endX - startX)`；`M startX startY C startX+distance*0.5 startY, endX-distance*0.5 endY, endX endY`（`:177`）。
- **无箭头**：全文件无 `<marker>`；端点画实心圆 `r=2.5`（`canvas-connections.tsx:98-99`）。
- **线宽与命中**：可见线宽 `CANVAS_CONNECTION_STROKE_WIDTH = 1.4`（`web/src/lib/canvas-theme.ts:4`），`strokeOpacity 0.8`、round cap/join（`canvas-connections.tsx:89, 91-92`）；拾取线透明 `strokeWidth 16`、`vectorEffect="non-scaling-stroke"`（不随缩放变粗）、`pointerEvents:"stroke"`（`canvas-connections.tsx:67-70`）。
- **颜色语义**：普通 `theme.connection.stroke`；emphasized（选中或 hover）`theme.connection.beam`（`canvas-connections.tsx:86`）。light：stroke `#a3a3a3` / beam `#404040`（`canvas-theme.ts:9-10`）；dark：`#737373` / `#e5e5e5`（`canvas-theme.ts:80-81`）。
- **虚线/实线与草稿差异**：服务端边主线实线；草稿层 `strokeOpacity 0.72`（`web/src/components/canvas/canvas-connection-drafts.tsx:51`）。草稿按状态上色：invalid → `theme.accent.danger`，partial → `theme.node.activeStroke`，idle → `theme.connection.stroke`（`canvas-connection-drafts.tsx:40`）。
- **流光 beam**：仅 hover/选中/单条草稿时挂 `CanvasConnectionBeam`（`canvas-connections.tsx:102`；`canvas-connection-drafts.tsx:52`）；两层 dash（`canvas-connections.tsx:123-126`）；CSS `canvas-connection-comet` 1.5s linear infinite、`pathLength=300`（`canvas-connections.tsx:139`；`web/src/styles/globals.css:14649-14651, 14691-14697`）；视口交互中暂停（`globals.css:14051-14053`）；reduced-motion 降级（`globals.css:361-371`）。

### 3. 标签（复用 codemap 10b §5.4；复核结论：老持久边无边上文字标签）

- 老项目连线形状只带 `relation / storyboardRowId`（`web/src/types/canvas.ts:744-754`），**没有模型名/类型名文字标签**。
- 边上唯一文字：分镜/批表单元格被裁剪时的提示 `<text x=endX+8 y=endY-8 fontSize=12 fill=theme.node.text>`、`pointerEvents:none`（`canvas-connections.tsx:59-61`）；`<title>` 原生 tooltip（`canvas-connections.tsx:57`）。
- 模型/类型名出现在节点本体与参考 chip（`canvas-node-prompt-references.tsx:84-85, 246-248`），不在连线上；无边上标签避让规则；hover 整条线换 beam 色 + 端点圆 + 流光（`canvas-connections.tsx:50-52, 86, 98-102`）。

### 4. 交互（复用 codemap 10b §5.4 全表；本次补控制器与抢占证据）

- **起点草稿**：rail `onPointerDown` → `handleConnectStart`（`web/src/pages/canvas/use-canvas-connection-controller.ts:716-748`）：`preventDefault/stopPropagation`（`:718-719`）；记录 `connectingPointerIdRef`（`:740`）、起点坐标（`:741`）、`mouseWorld`（`:742`）、`connectingParams`（`:743`）；清连线选中（`:745`）。
- **跟随与合帧**：window `pointermove` 只留最新事件，rAF 每帧 flush（`use-canvas-connection-controller.ts:822-828`）；`flushPointerMove` 算落点、`connectionApproach` latch、`connectionTargetNodeId`、`mouseWorld`（`:773-821`）。
- **吸附**：`CONNECTION_SNAP_RADIUS = 56`（`use-canvas-connection-controller.ts:60`，注释 `:57-59`：112px 屏幕直径）；世界半径 `56 / Math.max(viewport.k, 0.05)`（`:496, :524`）。`resolveCanvasConnectionTarget` 先吃 DOM 主体命中，不可见主体只测端口圆（`web/src/lib/canvas/canvas-connection-hit.ts:44-59`）；候选排除隐藏批表子级、折叠背板子级、帧节点（`canvas-connection-hit.ts:35`）。
- **无效投递反馈**：`canConnect` 内 `normalizeConnection` + `canvasConnectionError`（`use-canvas-connection-controller.ts:500-503`）；不可连节点回传 `rejectedNodeId`（`canvas-connection-hit.ts:13, 41`）；松手策略错误 `message.warning`（`use-canvas-connection-controller.ts:248-251`）；批量 rejected 走 `batchConnectionRejectReason` + warning（`:596`）。
- **松手建边**：`finishConnection`（`use-canvas-connection-controller.ts:634-714`）：先查参考 chip/参考架替换（`:642-696`）；命中可连 → `connectNodes`（`:699-701`）；近节点但不可连 → 清除（`:703-704`）；空白 → 打开新建菜单 `pendingConnectionCreate`（`:705-710`）。短按位移 ≤5px 松手 → quick 新建菜单（`:849-857`）。
- **断开**：选中连线后 Delete/Backspace（`web/src/pages/canvas/use-canvas-keyboard.ts:188-191`）；右键路径 → 菜单"删除连接"（`web/src/pages/canvas/project.tsx:2732-2740`；`canvas-context-menu.tsx:353-355`）；**不级联删节点**；同 from/to/handle 去重，只更新锚点（`use-canvas-connection-controller.ts:253-255`）；自连禁止（`:229, :760`）。
- **选中高亮**：`active = selectedConnectionId===id || relatedConnectionIds.has(id)`（`canvas-project-world-layers.tsx:164`）；`animateBeam = selectedConnectionId===id`（`:165`）；目标节点 `isConnectionTarget` + tilt（`canvas-node.tsx:240`；`canvas-connection-tilt.ts:12-18`）；`connectionApproach` latch 避免目标在指针帧间抖动（`canvas-connection-tilt.ts:6-9`）。
- **与节点拖拽的冲突**：rail 在卡片外侧（`canvas-node.tsx:946`）；按下即 stopPropagation；批量模式 document 捕获阶段接管节点上主键按下，吞掉后续 mousedown/click（`use-canvas-connection-controller.ts:881-911`）；连接进行中其他 rail 隐藏（`canvas-node.tsx:172`）；节点拖拽预览期间静态 SVG 隐藏避免双影（`canvas-project-world-layers.tsx:167-168`）。

### 5. 性能（复用 codemap §3.2.6 / §3.3.3；本次补裁剪与 memo 证据）

- **空间索引与裁剪**：`buildCanvasConnectionIndex` 按端点包围盒建索引（`web/src/lib/canvas/canvas-connection-index.ts:8-45`）；`displayConnections` 只取 `renderBounds.retain` 内、上限 `CANVAS_MAX_RENDERED_CONNECTIONS = 5000`（`web/src/pages/canvas/use-canvas-render-model.ts:294-296`；`web/src/lib/canvas/canvas-render-budget.ts:2`）；拖拽预览节点的连线强制保留（`use-canvas-render-model.ts:297-302`）。
- **连线层 bounds**：padding `144/k` 的世界坐标矩形（`use-canvas-render-model.ts:147-154`）；SVG viewBox 对齐该 bounds（`canvas-project-world-layers.tsx:149-153`）。
- **memo 与 revision 关系**：`ConnectionPath` React.memo，按 connection/from/to/active/animateBeam/visualMode/hideVisual/scroll 比引用（`canvas-connections.tsx:106-119`）；`displayConnections` useMemo 依赖 `activeNodeId/batchScrollById/displayConnections/hideNodeConnections/hoveredNodeId/selectedConnectionId/selectedNodeIds`（`project.tsx:1684-1697`）。老项目节点/连线是页内 state + store 投影；几何在节点位置/大小变化时经 `useCanvasVisualNode` 与 memo 重算，**不逐帧全量重绘**；Leafer 图形层逐帧同步拖拽预览（`use-canvas-render-model.ts:307-308`），静态 SVG 拖拽时隐藏。
- **合帧**：指针移动 rAF 合帧，避免高频事件触发 React/Leafer 重复工作（`use-canvas-connection-controller.ts:823-827` 注释）。

---

## 本次新增或纠正

### codemap 漂移（复核后标注）

- **codemap 已过期（行数）**：cm §3.2.3 写控制器"957 行"；实测 `use-canvas-connection-controller.ts` 为 **996 行**（文件计数）。职责描述（连线创建拖拽、落点命中、策略校验、批量规划、落库引用字段）仍成立，行数漂移不影响结论。
- cm §3.2.3 把草稿层只记为"目录清单"；本次补到 `canvas-connection-drafts.tsx:21-61` 的具体行为：草稿层 `pointer-events-none absolute inset-0 z-[var(--z-canvas-overlay)]`（`:43`）、覆盖卡片、复用实时视口变换（`:30-37`）、批量多源时不挂单条 beam（`:52`）。

### 本次新查（codemap 未覆盖）

- **新项目现状逐项核对**（证据均在 `web/src/features/canvas/`）：
  - `ui/edge-layer.tsx`：当前只画**中心点直线**（`centerOf` `:6-12`）；派生边实线 `--canvas-edge`，视觉边虚线 `4 4`（`:42-44`）；标签中点 `(a+b)/2, y-4`，`fontSize={11}` 硬编码（`:49-53`，brief §5 点名要改）；整层 `pointer-events-none`（`:20`）。
  - `model/selectors.ts:108-144`：`DisplayEdge { id, from, to, labels, source:'derived'|'visual' }`；派生来自 `viewEdges`，视觉来自 `visualEdges`；已知端点去重（`:130-132`）。
  - `model/types.ts:73-85`：`DerivedEdge { from, to, labels }`；`Command` 不接受 edges（`:119-122`）。
  - `model/ports.ts:35-39`：`VisualEdge { id, from, to }`；`CanvasProjectionStore` 本地投影，接口 `load(scope, canvasId)` / `save(scope, canvasId, edges)` 已带两段键（`:41-44`）；设计口径见 `gen2/canvas2/04` §5（落盘实现须用 `(账号 scope, canvasId)` 复合键、随会话关闭清空）。
  - `model/projection.ts:9-22`：id 派生 `${from}->${to}`；`withVisualEdge/withoutVisualEdge`；`loadVisualEdges/persistVisualEdges`（`:24-39`）；session 加载（`hooks/use-canvas-session.ts:56-68`）；**持久化函数当前无业务调用方**（仅测试引用）。
  - `model/store-ui.ts:12-13`：`viewEdges/visualEdges` UI 切片；`model/store-session.ts:123-124, 141, 175-179`：快照安装与变更后按存活节点裁剪派生边。
  - `model/theme.ts:33-40`：`EDGE_GEOMETRY { strokeWidth:1.4, hitStrokeWidth:16, endpointRadius:2.5, opacity:0.8, minCurvature:50 }` 已照抄老规则。
  - 尚无 `model/connections.ts`、`hooks/use-connection-drag.ts`；节点上无端口渲染。
  - 可用 token：`--canvas-edge / --canvas-edge-beam / --canvas-node-muted`（`web/src/styles.css:164-165, 173, 230-231, 239`）；字号 `--fs-label 11px`（`styles.css:45`），禁写字面量字号。
  - 节点拖拽排除选择器已含 `button`（`ui/canvas-node.tsx:67`）：端口按钮天然不会触发节点拖拽，无需额外改拖拽 hook。

### 纠正项（相对 codemap/老项目口径）

- 老项目"连线落库"是 **codemap §7 反模式 A5**，不得作为目标态搬过来；新项目视觉边只进本地投影，派生边来自读面快照，写面 Command 永不出现 edges。
- 老项目批量连线规划、参考 chip 替换、新建菜单属于 G-01 未接能力，本轮只对齐"单条草稿 + 吸附 + 高亮"的视觉与交互骨架，不搬批量逻辑。

---

## 新项目落法

### 1. 类型与调用面："不落库"如何体现

- **形状不变**：`DisplayEdge`（`selectors.ts:108-114`）继续只装 `id/from/to/labels/source`；`VisualEdge`（`ports.ts:35-39`）只装端点；不新增 `x/y/handleId/anchorRatio` 等几何或状态字段进持久形状。
- **写面隔离**：`Command` 保持无 edges 字段（`types.ts:119-122`）；连线交互只调投影 store（`setVisualEdges` + `persistVisualEdges`），不调 `transport.apply`；导出/快照/草稿序列化不得带 `visualEdges`（`projection.ts:4-8` 注释口径）。
- **端口边界**：几何纯函数在 `model/`（无 React/DOM/IO）；交互在 `hooks/`；渲染在 `ui/`；层间单向，不反向 import。

### 2. 新增 `model/connections.ts`（纯几何，可单测）

签名草案（世界坐标输入；常量复用 `EDGE_GEOMETRY`）：

```ts
// 世界坐标点 / 端口锚点
export interface Point { x: number; y: number }
export type PortSide = 'source' | 'target'

/** 节点包围盒（复用 model/geometry.ts 的 nodeRect） */
export interface Rect { x: number; y: number; width: number; height: number }

/** 端口锚点：source=右中，target=左中；Y 恒取边垂直中心（照老 connections.tsx:188-199） */
export function portAnchor(rect: Rect, side: PortSide): Point

export interface EdgeGeometry {
  pathD: string
  start: Point
  end: Point
  /** 控制点水平偏移量（诊断/测试用） */
  curvature: number
}

/**
 * 服务端边 / 已建边贝塞尔。公式照抄老 canvas-connections.tsx:162-164：
 *   dx = |end.x - start.x|
 *   curvature = max(dx * 0.5, EDGE_GEOMETRY.minCurvature)  // 下限 50
 *   M start start C start+curvature start, end-curvature end, end end
 */
export function edgePath(from: Point, to: Point): EdgeGeometry

/**
 * 本地草稿路径。照抄 activeConnectionPath（connections.tsx:171-177）：
 * origin 为端口锚点，free 为指针世界坐标；distance = |free.x - origin.x|；
 * 源端自由端 = free，目标端自由端 = free（双向草稿统一）。
 */
export function draftPath(origin: Point, free: Point, side: PortSide): string

/**
 * 标签锚点：贝塞尔 t=0.5 处（与老中点 y-4 对齐）。
 * v1 不做节点遮挡避让；长标签由 CSS 截断。
 */
export function labelAnchor(geometry: EdgeGeometry): Point

/**
 * 视口裁剪/筛选：端点节点包围盒与视口 retain 矩形相交才保留。
 * 派生边 / 视觉边统一过；不建空间索引（P0 规模档），预算常量进 EDGE_GEOMETRY。
 */
export function visibleEdges(
  edges: readonly DisplayEdge[],
  nodes: readonly CanvasNode[],
  viewport: Rect,
): DisplayEdge[]
```

### 3. 新增 `hooks/use-connection-drag.ts`（交互骨架）

- **入参**：节点列表、视口换算（`screenToWorld`，复用 `geometry.ts:25-34`）、投影端口（load/save visual edges）、当前选中态。
- **动作**：
  1. `onPortPointerDown(event, nodeId, side)`：`preventDefault/stopPropagation`，记录 `pointerId` / 起点 client 坐标 / 锚点；进入草稿态；选中连线清空。
  2. window `pointermove`：rAF 合帧（同老控制器 `:822-828`）→ 自由端世界坐标、落点候选（吸附半径 `56/k`，k 下限 0.05 保护）、目标高亮状态。
  3. `pointerup`：命中可连且非自连 → `withVisualEdge` + `persistVisualEdges`；无效投递/空白 → 本轮不建边（新建菜单见 DEBT-C-01）；`pointercancel` 退出草稿。
- **互斥**：端口为 `<button>`，卡片拖拽选择器已排除（`canvas-node.tsx:67`）；草稿态下其他端口不显；不持有兄弟节点实例。
- **不做**：批量连线、参考 chip 替换、策略容量校验、3D tilt、comet 流光（见债务清单）。

### 4. 改 `ui/edge-layer.tsx`（重写）

- 消费 `edgePath / labelAnchor`；每条边渲染：16px 透明拾取线（`non-scaling-stroke`）+ 可见主线（`EDGE_GEOMETRY.strokeWidth`、opacity）+ 两端圆点 `endpointRadius`。
- 样式：派生边实线 `--canvas-edge`；视觉边虚线 `4 4`（现状保留，待 W3 视觉评审定语义）；emphasized（选中/悬停）用 `--canvas-edge-beam`。
- 标签：`labelAnchor` 定位；字号走 `text-label`（`--fs-label`），**删除 `fontSize={11}` 硬编码**（`edge-layer.tsx:53`）；颜色 `--canvas-node-muted`。
- 草稿叠在 overlay 层、`pointer-events-none`；节点拖拽预览期间不重复渲染草稿（对齐老 `world-layers:167-168`）。

### 5. 端口 UI 落点

- 在 `ui/canvas-node.tsx`（通用外壳）与容器外壳 `ui/nodes/container-shell.tsx` 挂左右端口按钮；显隐规则照老 `canvas-node.tsx:172, 481-486`；样式：80px 命中区、加号圆随缩放反向（`Math.max(20, 8/k)`）、静止 ±25px。W3 范围内只做显示与拖出草稿，不接新建节点。

---

## 差距清单

| # | 能力 | 老项目（证据） | 新项目现状（证据） | 本轮处置 |
| --- | --- | --- | --- | --- |
| G1 | 端口 | 左右 rail，显隐/尺寸/命中区/样式齐全（`canvas-node.tsx:905-995`） | 无端口渲染 | W3 按 §5 落 |
| G2 | 曲线 | 三次贝塞尔 + 两端圆点 + 16px 拾取线 + beam 流光（`connections.tsx:83-102, 154-165`） | 中心点直线，无拾取区、无圆点、无流光（`edge-layer.tsx:6-12, 37-47`） | W3 落贝塞尔/拾取线/圆点；流光入 DEBT-C-04 |
| G3 | 标签 | 持久边无边上标签；仅裁剪提示（`connections.tsx:57-61`） | 中点拼 `labels`，无避让；`fontSize={11}` 硬编码（`edge-layer.tsx:49-53`） | W3 换 token 字号；避让折叠入 DEBT-C-06 |
| G4 | 建边交互 | 拖出草稿、56/k 吸附、目标高亮、短按菜单、自连/重复校验（`controller:716-748, 822-828, 229-255`） | 无拖拽、无选中连线、无断开 | W3 落草稿/吸附/高亮/Delete；菜单入 DEBT-C-01 |
| G5 | 断开 | 右键"删除连接" + Delete/Backspace，不级联（`project.tsx:2732-2740`；`use-canvas-keyboard.ts:188-191`） | 无连线选中态、无删除入口 | W3 接选中通道 + 删除；右键菜单随 W2 面板 |
| G6 | 性能 | 空间索引 + retain 裁剪 + 5000 上限 + memo + rAF 合帧（`render-model.ts:293-302`；`render-budget.ts:2`） | 全量 map 所有边，无裁剪、无索引 | P0 矩形相交裁剪；索引入 DEBT-C-03 |
| G7 | 选中通道 | 连线 id 可选中、related 高亮、beam 动画（`world-layers:164-165`） | `DisplayEdge` 无选中 id 通道 | W3 在 UI 切片补本地选中态（不落库） |
| G8 | 持久化边界 | 老连线落库（cm §7 A5，反模式） | 视觉边本地投影、派生边读面（`projection.ts:4-8`；`types.ts:119-122`） | **有意偏离**，非差距；守卫拦 Command 出现 edges |

---

## 风险

1. **端口与卡片拖拽抢占**：端口若落在卡片拖拽面内且未排除，会误拖节点。老项目靠 rail 外置 + 捕获阶段吞事件；新项目已排除 `button`（`canvas-node.tsx:67`），端口必须用 `<button>` 并在 `onPointerDown` 停冒泡，草稿态其他端口隐藏。
2. **投影漂移**：视觉边只进 localforage，换设备/清缓存即丢；导出、快照、草稿序列化不得携带 `visualEdges`；`Command` 不得出现 edges 字段（写面隔离）。
3. **性能劣化**：边数增长后全量直线渲染会压垮帧预算；P0 先用端点包围盒 × 视口 retain 矩形相交裁剪，空间索引与 5000 上限留债，压测超基线再实现。
4. **标签避让**：中点标签可能压节点/压线；v1 不做遮挡检测，长标签 CSS 截断；拥挤画布可读性列入观察项（DEBT-C-06）。
5. **设计系统红线**：不得抄老 `fontSize={12}` 提示文字；字号只走 `--fs-label/caption` 等 token；颜色走 `--canvas-edge* / --canvas-node-muted`；新增 token 必须同进 `:root`、`.dark`、`@theme`（brief §5）。
6. **反模式禁区**（cm §7，只解释风险，不得当方案）：连线不写成持久实体（A5）；页面组件不直连 IO（A2）；不搞真源三副本（A3）；事件经 hook 成对挂载卸载（A8）；不引 antd（A9）；非 React 模块不调 `translate()`（A7）。
7. **老项目批量/参考替换逻辑不搬**：批量连线规划、reference chip 替换、新建节点菜单依赖未接的创建与模型目录链路，本轮只对齐单条视觉骨架，避免把 G-01 缺口伪装成已完成。

---

## 附：本轮不做 → 债务登记

| ID | 事项 | 老项目证据 | 影响路径 | 退出条件 |
| --- | --- | --- | --- | --- |
| DEBT-C-01 | 空白投递/短按打开新建节点菜单（老：rail 短按 ≤5px 或空白落点出类型菜单） | `use-canvas-connection-controller.ts:705-710, 848-857` | 拖出草稿松手只能取消，不能沿线创建节点 | 创建节点链路（G-01）接通后，按老菜单结构补回 |
| DEBT-C-02 | 派生边的策略校验/容量提示（类型不收、maxInputCount、模型参考容量） | `use-canvas-connection-controller.ts:248-251`；`canvas-connection-policy.ts:17-57` | 新派生边只展示 labels，无拒绝/超容量语义；前端也不判权限 | refs 槽位后端声明落地后，前端补分类化提示 |
| DEBT-C-03 | 连线空间索引 + 视口 retain 裁剪 + 渲染上限 | `use-canvas-render-model.ts:293-302`；`canvas-render-budget.ts:2`（5000） | 边数大时全量渲染压帧 | 节点/边规模压测超基线后实现索引与预算 |
| DEBT-C-04 | 目标节点 tilt/高光与 comet 流光动画 | `canvas-connection-tilt.ts:12-18`；`connections.tsx:123-152`；`globals.css:14649-14697` | 连线 hover/选中只有换色，无 3D 倾斜与光束 | W3 视觉对齐评审决定保留/降级；保留则补 reduced-motion 降级 |
| DEBT-C-05 | 协作 presence / 多人光标与多人连线 | 老项目亦未做（brief §7 明确不做） | 不支持同屏协作 | 协作能力立项后再评估 |
| DEBT-C-06 | 连线标签避让、拥挤折叠与边上去重标注 | 新 `edge-layer.tsx:49-57`；老 `connections.tsx:57-61` 仅裁剪提示 | 标签在密集中段可能互相遮挡 | 标签可读性问题进压测后补避让/折叠策略 |
