# W3 连线视觉投影与交互 — 交付报告

范围：`web/` 下 canvas 连线的前端视觉投影 + 拖拽交互。连线**不落库、不进 Command、不作真源**；松手命中只写本地视觉投影（`visualEdges`），槽位 / 引用物化待 W3.5 / 集成者接通。

老仓库 `F:\Trae projects\open-ai-canvas-pr3` 全程只读，未改。

---

## 1. 文件级改动

### 新建（4）

| 文件 | 职责 |
| --- | --- |
| `web/src/features/canvas/model/connections.ts` | 连线几何纯函数 + 常量表：`portAnchor / edgePath / draftPath / labelAnchor / portHandleSize / snapRadiusWorld / visibleWorldRect / visibleEdges / findSnapTarget`。无 React、无 DOM、无 IO。 |
| `web/src/features/canvas/model/connections.test.ts` | 15 个窄测试：端口锚点、贝塞尔 path、草稿路径方向、标签锚点、加号圆尺寸、吸附世界半径、视口 retain 裁剪、吸附命中（主体 / 对侧锚点 / 自连排除 / 半径外）。 |
| `web/src/features/canvas/hooks/use-connection-drag.ts` | 拖拽状态机：`pointerdown` 起拖 → window `pointermove` rAF 合帧 → `pointerup/pointercancel` 落本地投影；边选中态与本地视觉边删除入口。全局监听成对挂载卸载。 |
| `web/src/features/canvas/ui/connection-port.tsx` | 节点左右端口按钮（呈现 + 事件转发）；导出 `ConnectionChrome` 交互类型。 |

### 修改（7）

| 文件 | 改动 |
| --- | --- |
| `web/src/features/canvas/ui/edge-layer.tsx` | 重写：16px 透明拾取线 + 1.4px 主线 + 两端 r=2.5 圆点 + 草稿层；贝塞尔几何全部来自 `model/connections.ts`，JSX 不碰路径计算；移除边上文字标签与待删的 `fontSize={11}`；拆出 `ConnectionDraftLayer` 叠在节点层之上。 |
| `web/src/features/canvas/ui/canvas-node.tsx` | 通用外壳加左右 `ConnectionPort`；本地 hover 态；显隐条件 `!isConnecting && (hovered || selected || focusRelated)`。**未动 W2a 的 `NodeToolbar`**。 |
| `web/src/features/canvas/ui/nodes/container-shell.tsx` | 容器（frame / submap）外壳加端口透传与同款显隐条件。 |
| `web/src/features/canvas/ui/node-layer.tsx` | 向 `CanvasNode` 透传 `connection` 交互对象。 |
| `web/src/features/canvas/ui/canvas-page.tsx` | 装配 `useConnectionDrag`、视口裁剪矩形、边选中 / 删除入口。改动行号见 §7。 |
| `web/src/features/canvas/model/store-ui.ts` | 本地 UI 切片新增 `selectedEdgeId: string | null` + `setSelectedEdgeId`（不落库、不进投影持久化）。 |
| `web/src/features/canvas/model/store-session.ts` | 会话重置时一并清空 `selectedEdgeId`。 |

### 未碰（禁改清单核对）

`ui/node-panel-overlay.tsx`、`ui/node-prompt-panel.tsx`、`ui/node-field-form.tsx`、`ui/node-panel-*.tsx`、`ui/node-toolbar.tsx`、`messages/**`、`model/panel-fields.ts`、`model/panel-geometry.ts`、`model/field-declarations.ts`、`model/generated/**`、`model/registry.ts`、`lib/**`、`docs/**`、`web/scripts/**`、后端 `modules/**`。

`model/projection.ts` 未改（复用既有 `withVisualEdge / withoutVisualEdge / persistVisualEdges`）。

---

## 2. 几何常量表（值 + 老项目来源）

| 常量 | 新项目值 | 老项目来源 |
| --- | --- | --- |
| 端口命中区 | 80 屏幕像素，与缩放无关（`PORT_RAIL_SIZE`） | `open-ai-canvas-pr3/web/src/components/canvas/canvas-node.tsx:909`（`railSize = 80`） |
| 加号圆尺寸 | `Math.max(20, 8 / k)`，k 下限 0.05（`portHandleSize`） | `canvas-node.tsx:908-912`（`inverseScale = 1/Math.max(scale,0.05)`；`handleSize = Math.max(20, 8*inverseScale)`） |
| 贝塞尔曲率 | `dx = |endX-startX|`；`curvature = max(dx*0.5, 50)`；控制点 `start+curvature` / `end-curvature` | `web/src/components/canvas/canvas-connections.tsx:162-164`（`canvasConnectionPath`） |
| 草稿线公式 | 源端 / 自由端取 `free`；`distance = |endX-startX|`；控制点 `distance*0.5` | `canvas-connections.tsx:171-177`（`activeConnectionPath`） |
| 可见线宽 | 1.4px，`non-scaling-stroke` | `web/src/lib/canvas-theme.ts:4`（`CANVAS_CONNECTION_STROKE_WIDTH = 1.4`） |
| 拾取线宽 | 16px，`non-scaling-stroke`，透明 `stroke` | `canvas-connections.tsx:67`（`strokeWidth="16"`） |
| 端点圆点 | r = 2.5，实心，无箭头 | `canvas-connections.tsx:98-99`（`r={2.5}`） |
| 吸附半径 | 56 屏幕像素；世界半径 `56 / max(k, 0.05)` | `web/src/pages/canvas/use-canvas-connection-controller.ts:60`（`CONNECTION_SNAP_RADIUS = 56`）；`:496`、`:524`（`/Math.max(k, 0.05)`） |
| 视口 retain 出血 | 144/k 世界坐标（`EDGE_RETAIN_PADDING_PX`） | `web/src/pages/canvas/use-canvas-render-model.ts:147-154` |
| 标签锚点 | 贝塞尔 t=0.5 处，再上移 4（`labelAnchor`；v1 不渲染标签） | `canvas-connections.tsx:48-53`（中点 `y - 4`） |
| 主线 / 端点不透明度 | 0.8（沿用新 `theme.ts` 既有 `EDGE_GEOMETRY.opacity`） | `canvas-connections.tsx:89, 98-99`（`strokeOpacity / fillOpacity = 0.8`） |
| 草稿线不透明度 | 0.72（临时草稿视觉略暗；老项目未单独压暗草稿） | 新项目取舍，见 §4 风险 |

### 端口锚点语义

- source = 右中，target = 左中；Y 恒为节点边垂直中心（普通节点不按指针落点散开端口，对齐老 `canvas-connections.tsx:188-199` 的锚点规则）。
- 显隐：`!isConnecting && (hovered || selected || focusRelated)`；拖拽中其余节点端口全部隐藏。

---

## 3. 新项目落法与理由

### 3.1 几何纯函数进 `model/`，SVG 只负责画

- 所有路径字符串、锚点、吸附命中、可见性派生都在 `model/connections.ts`，可单测、不依赖 React 渲染。
- `ui/edge-layer.tsx` 不出现路径公式；组件只把纯函数结果喂给 `<path>/<circle>`。理由：几何是可伪造、可复用的纯值，符合"单测里不需要伪造它 → 门面边 / 纯函数"的判据；呈现层与算法解耦后，选区、吸附、裁剪可以各自窄测。

### 3.2 拖拽状态机进 `hooks/`，全局监听不进 UI

- `use-connection-drag.ts` 持有 draft / pointerId / rAF 帧 / 最新待处理事件四个 ref；`pointermove` 只留最新事件，`requestAnimationFrame` 每帧 flush（对齐老 controller `:822-828` 合帧）。
- window 监听在 hook 的 `useEffect` 内成对挂载 / 卸载；`ui/` 内没有 `addEventListener`。理由：守卫禁 JSX + 全局监听共现；手势生命周期属于状态机职责。

### 3.3 本地投影，不发明写入路径

- 松手命中可连且非自连：`withVisualEdge(store.visualEdges, from, to)` → `setVisualEdges` → `persistVisualEdges(projection, scope, canvasId, next)`。
- 空白 / 不可连投递：只取消草稿，不建边、不发 Command、不往任何边表落库。
- 派生边（`source: 'derived'`）来自读面快照，前端无删除路径：拾取线不响应选中；只有本地视觉边可点选 / Delete。

### 3.4 选中态落在 UI 切片，不落库

- `selectedEdgeId` 在 `store-ui.ts`（本地 UI 投影），会话重置清空；不进 `visualEdges` 持久化、不进 Command、不进事件。
- 节点选中 / 框选时清空边选中；边 Delete 优先于节点 Delete。

### 3.5 性能：只做可见性派生，不引空间索引

- `visibleEdges(edges, nodes, viewportRect)`：两端节点矩形都与视口 retain 矩形（含 144/k 出血）相交才建 DOM；端点缺失的边丢弃。
- 未引入 R 树 / 四叉树 / 节点索引；未做 5000 渲染上限；`EdgePath` 用 `memo` 浅比较路径串与端点数值，避免父级每帧全量重算。空间索引与渲染上限登记 **DEBT-C-03**。

### 3.6 token 化

- 颜色只用 `--canvas-edge`、`--canvas-edge-beam`、`--canvas-node-fill`、`--canvas-node-active-stroke`；无 Tailwind 调色板、无硬编码色值、无 `fontSize` 字面量。
- 字号 / 行高 / 字体本轮未新增字面量；老项目缺对应 token 的排版项进 W4 补齐清单（见 §4）。

---

## 4. 差距清单（本轮不做项 ↔ DEBT-C-*）

| 编号 | 本轮状态 | 说明 |
| --- | --- | --- |
| **DEBT-C-01** | 未做 | 空白投递 / 短按打开"沿连线新建节点"菜单。当前拖出草稿松手只能取消；新建节点链路（G-01）接通后再按老菜单结构补回（老 `controller.ts:705-710, 848-857`）。 |
| **DEBT-C-02** | 未做 | 派生边策略校验 / 容量提示（类型不收、maxInputCount、模型参考容量、权限判读）。本轮只做自连排除与主体 / 锚点命中；前端不判权限、不拒绝类型。待 refs 槽位后端声明落地后补分类化提示（老 `controller.ts:248-251`；`canvas-connection-policy.ts:17-57`）。 |
| **DEBT-C-03** | 部分（仅矩形裁剪） | 空间索引、视口 retain 裁剪、渲染上限。本轮只做端点矩形相交裁剪；边数压测超基线后再上索引与预算（老 `render-model.ts:293-302`；`render-budget.ts:2` 5000 上限）。 |
| **DEBT-C-04** | 未做 | 目标节点 tilt / 高光与 comet 流光动画。连线 hover / 选中只换色；无 3D 倾斜、无水光（老 `canvas-connection-tilt.ts:12-18`；`connections.tsx:123-152`）。保留与否待 W3 视觉对齐评审；若保留需补 reduced-motion 降级。 |
| **DEBT-C-05** | 不做（裁决） | 协作 presence / 多人光标 / 多人连线。brief §7 明确不做；老项目亦未做。 |
| **DEBT-C-06** | 未做 | 连线标签避让、拥挤折叠、边上去重标注。v1 持久边**不渲染文字标签**；标签锚点纯函数已备，避让 / 折叠待标签可读性问题进压测后补。 |

### 其他本轮取舍

- **端口微跟随动画**：老 rail 内指针移动时加号圆 ±25px 偏移 + 轻微放大（`canvas-node.tsx:916-938`）未复刻；端口静止在轨道中心。
- **类型级端口隐藏**：老 Script / BatchTable 类型不挂入轨、部分类型不挂出轨；新项目 `convert`（脚本类）等类型的端口限制规则随 DEBT-C-02 策略校验一并落地，本轮所有通用 / 容器类型两侧端口一致。
- **右键菜单删除连线**：未接；当前本地视觉边走点选 + Delete。右键菜单重排 / 批表提示随面板与 W4 补。
- **a11y 标签**：端口按钮未挂 `aria-label`（`messages/**` 禁改，无可用 key）。待 i18n 补 `canvas.connection.port.input / output` 类 key 后回填。
- **草稿线 0.72 不透明度**：新项目取舍；老项目草稿未单独压暗。如评审要求与老一致，改回 `EDGE_GEOMETRY.opacity` 即可。

---

## 5. 风险

1. **落库路径未接通**：当前连线只写本地 `visualEdges` 投影；槽位 / 引用物化、后端存储、冲突语义都未接。换设备 / 重放后草稿与本地边不还原属预期，不是缺陷。集成者需在 W3.5 把"松手命中 → 物化成槽位 / 建立引用"接进既有写路径（不得自造 Command）。
2. **派生边不可删**：服务端快照边在前端只能看；若后续需要断开，必须走后端写路径，不能在前端过滤 `viewEdges`。
3. **裁剪边界**：retain 矩形按节点矩形相交判断，端口圆 / 拾取线在节点矩形外探出时可能被裁掉一瞬；144/k 出血沿用老值，密集团层下的边缘闪烁待压测观察。
4. **并行改动**：面板三件套由另一代理并行修改；本轮未读未改其文件。若面板侧后续改 `canvas-node.tsx` 挂载点，需注意端口已在通用外壳与容器外壳各挂一份，不要重复。
5. **体积增量**：见 §6，gzip 总量较基线 +4.7 KB 左右；增量来自端口 SVG、hook 状态机与边层重写。未执行 `--update` 基线。

---

## 6. 验收输出摘要（真跑）

环境：Windows 本地机，PowerShell，`web/` 目录下执行。

| 命令 | 结果 |
| --- | --- |
| `bun run typecheck` | 退出 0，无错误。 |
| `bun test` | **163 pass / 0 fail / 27 文件**（基线 140 / 0 fail / 24 文件；新增 `connections.test.ts` 15 用例；其余增量为并行面板代理新增测试，无回归）。 |
| `bun run guard` | **通过（144 文件）**；仅 3 条既有常量表警告（`model/conflicts.ts`、`model/registry.ts`、`model/theme.ts`），无新增警告。 |
| `bun run build` | 成功；`canvas` chunk 337.78 kB / gzip 101.14 kB。 |
| `bun run size` | total **267123 B gzip**（基线 262388 B），脚本判定"与基线一致"。增量约 +4735 B gzip（+1.8%），原因见 §5；**未**自行 `--update` 基线。 |

未跑 `go test ./...`（按指令）。

---

## 7. 需集成者处理

### 7.1 `canvas-page.tsx` 改动点（行号）

- `L14`：`import { useConnectionDrag } from '../hooks/use-connection-drag'`
- `L21`：`import { visibleWorldRect } from '../model/connections'`
- `L38`：`import { ConnectionDraftLayer, EdgeLayer } from './edge-layer'`
- `L107-114`：`useConnectionDrag({ nodes, viewport: viewport.viewport, origin: viewport.origin, projection: ports.projection, accountScope: ports.accountScope, canvasId })`
- `L116-118`：`edgeViewportRect = visibleWorldRect(viewport.viewport, containerSize)` memo
- `L124-130`：键盘 `onDelete` 优先删除选中边（`connection.deleteSelectedEdge()`），否则走既有节点删除
- `L169-179`：顶栏 / 菜单 `deleteSelection` 同款优先删边
- `L238-245`：`EdgeLayer` 传入 `viewportRect / draft / selectedEdgeId / onSelectEdge`
- `L247-269`：`NodeLayer` 透传 `connection`；节点选中回调里 `connection.selectEdge(null)`（`L254`）
- `L269`：`ConnectionDraftLayer` 叠在节点层与 `SelectionLayer` 之间

除上述连线挂载 / 传参外，页面未做其他改动。

### 7.2 待接通 / 待裁定

1. **落库与物化（W3.5）**：松手命中 → 槽位 / 引用建立的既有写路径；当前仅本地投影，见 §5.1。
2. **策略校验（DEBT-C-02）**：类型不收、容量、权限、自连 / 重复边的分类化拒绝语义；前端不判权限。
3. **右键菜单删除连线**：接面板 / 上下文菜单通道；当前仅点选 + Delete。
4. **流光 / tilt 动画（DEBT-C-04）**：W3 视觉对齐评审决定保留或降级；保留需补 reduced-motion。
5. **i18n key**：补端口 `aria-label` 文案 key 后回填 `connection-port.tsx`。
6. **体积基线**：压测后由集成者决定是否 `--update` size 基线。
