import { memo, useMemo, useState, type JSX } from 'react'
import type { ConnectionDraftSurface } from '../hooks/use-connection-drag'
import { useNodeRect } from '../hooks/use-node-rect'
import { edgePath, portAnchor } from '../model/connections'
import type { DisplayEdge } from '../model/selectors'
import { EDGE_BEAM_DURATION, EDGE_BEAM_LAYERS, EDGE_BEAM_PATH_LENGTH, EDGE_GEOMETRY } from '../model/theme'
import { useCanvasStore } from '../model/store'

/**
 * 连线层：派生边（读面快照）与本地视觉边的 SVG 呈现。
 *
 * 几何全部来自 `model/connections.ts` 纯函数，本层只负责画：
 * - 16px 透明拾取线（`non-scaling-stroke`，不随缩放变粗）；
 * - 可见主线 1.4px、圆角端点；两端实心圆 r=2.5；无箭头；
 * - 选中 / 悬停 / 草稿相关换 beam 色；草稿线叠在世界层、`pointer-events-none`；
 * - 持久边不渲染文字标签（老项目边上文字是分镜 / 批表裁剪提示，不是边标签）。
 *
 * 草稿层为常驻 SVG：path / 端点圆坐标由连线手势帧任务经 ref 直写，手势期不触发 React 提交。
 *
 * 裁剪：挂载集合 / 端点相交判定由场景窗口（`use-scene-window` → `selectSceneWindow`）收口，
 * 本层只按窗口给出的 `edgeIds` 建 DOM；空间索引与渲染上限见 render-budget。
 *
 * 未做：目标节点 tilt / 高光 / comet 流光（DEBT-C-04，本轮只换色）；
 * 协作 presence / 多人光标 / 多人连线不做（DEBT-C-05，用户裁决）。
 * 持久边来自派生快照，前端不可删——断开必须走后端写路径（DEBT-C-07）。
 */

interface EdgeLayerProps {
  edges: DisplayEdge[]
  /** 场景窗口选出的边 id 集合；不在集合内的边不建 DOM。 */
  edgeIds: ReadonlySet<string>
  draftSourceNodeId: string | null
  draftTargetNodeId: string | null
  onSelectEdge(edgeId: string | null): void
}

interface EdgePathProps {
  edge: DisplayEdge
  pathD: string
  startX: number
  startY: number
  endX: number
  endY: number
  emphasized: boolean
  selectable: boolean
  onSelectEdge(edgeId: string): void
}

/**
 * 聚焦 / 拖线相关的水滴流光：照抄老 `CanvasConnectionBeam`（connections.tsx:122-152）。
 * 两层 dash 36/20、opacity .35/.7、offset 0/-16，归一到 pathLength=300 的 100 周期；
 * 1.5s 内推进一个周期，首尾无缝。位移用内联 SVG `<animate>` 而非全局 CSS keyframe，
 * 这样动效随组件自包含，不需要改 styles.css（该由 token agent 独占）。
 */
function ConnectionBeam({ pathD }: { pathD: string }): JSX.Element {
  const color = 'var(--canvas-edge-beam)'
  return (
    <g data-connection-beam aria-hidden="true" style={{ pointerEvents: 'none' }}>
      {EDGE_BEAM_LAYERS.map(({ length, offset, width, opacity }) => (
        <path
          key={length}
          d={pathD}
          pathLength={EDGE_BEAM_PATH_LENGTH}
          stroke={color}
          strokeWidth={width}
          strokeOpacity={opacity}
          strokeDasharray={`${length} ${100 - length}`}
          strokeDashoffset={offset}
          strokeLinecap="round"
          fill="none"
          vectorEffect="non-scaling-stroke"
          style={{ pointerEvents: 'none' }}
        >
          <animate attributeName="stroke-dashoffset" from={String(offset)} to={String(offset - 100)} dur={EDGE_BEAM_DURATION} repeatCount="indefinite" />
        </path>
      ))}
    </g>
  )
}

const EdgePath = memo(function EdgePath(props: EdgePathProps): JSX.Element {
  const { edge, pathD, startX, startY, endX, endY, emphasized, selectable, onSelectEdge } = props
  const [hovered, setHovered] = useState(false)
  const active = emphasized || hovered
  const color = active ? 'var(--canvas-edge-beam)' : 'var(--canvas-edge)'
  return (
    <g>
      <path
        data-connection-id={edge.id}
        d={pathD}
        stroke="transparent"
        strokeWidth={EDGE_GEOMETRY.hitStrokeWidth}
        vectorEffect="non-scaling-stroke"
        fill="none"
        style={{ pointerEvents: 'stroke', cursor: selectable ? 'pointer' : 'default' }}
        onMouseEnter={() => setHovered(true)}
        onMouseLeave={() => setHovered(false)}
        onClick={(event) => {
          if (!selectable) return
          event.stopPropagation()
          onSelectEdge(edge.id)
        }}
      />
      <path
        d={pathD}
        stroke={color}
        strokeWidth={EDGE_GEOMETRY.strokeWidth}
        strokeOpacity={EDGE_GEOMETRY.opacity}
        fill="none"
        strokeLinecap="round"
        strokeLinejoin="round"
        vectorEffect="non-scaling-stroke"
        style={{ pointerEvents: 'none' }}
      />
      <circle
        cx={startX}
        cy={startY}
        r={EDGE_GEOMETRY.endpointRadius}
        fill={color}
        fillOpacity={EDGE_GEOMETRY.opacity}
        style={{ pointerEvents: 'none' }}
      />
      <circle
        cx={endX}
        cy={endY}
        r={EDGE_GEOMETRY.endpointRadius}
        fill={color}
        fillOpacity={EDGE_GEOMETRY.opacity}
        style={{ pointerEvents: 'none' }}
      />
      {active ? <ConnectionBeam pathD={pathD} /> : null}
    </g>
  )
})

/**
 * 草稿连线层：常驻 SVG，路径与端点圆由连线手势帧任务经 ref 直写；
 * 无草稿时三条元素 `display: none`，不参与命中与命中判定。
 */
export function ConnectionDraftLayer(props: { surface: ConnectionDraftSurface }): JSX.Element {
  const { pathRef, startCircleRef, endCircleRef } = props.surface
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width={1}
      height={1}
      aria-hidden
    >
      <path
        ref={pathRef}
        fill="none"
        stroke="var(--canvas-edge)"
        strokeWidth={EDGE_GEOMETRY.strokeWidth}
        strokeOpacity={0.72}
        strokeLinecap="round"
        vectorEffect="non-scaling-stroke"
        style={{ display: 'none', pointerEvents: 'none' }}
      />
      <circle
        ref={startCircleRef}
        r={EDGE_GEOMETRY.endpointRadius}
        fill="var(--canvas-edge)"
        fillOpacity={0.72}
        style={{ display: 'none', pointerEvents: 'none' }}
      />
      <circle
        ref={endCircleRef}
        r={EDGE_GEOMETRY.endpointRadius}
        fill="var(--canvas-edge)"
        fillOpacity={0.72}
        style={{ display: 'none', pointerEvents: 'none' }}
      />
    </svg>
  )
}

/**
 * 单条边：只订阅两个端点的几何矩形（`useNodeRect`，按 4 个数值浅比较），
 * 端点 node 的内容/状态字段变化不重渲染；只有端点位置/尺寸变化才重算路径。
 */
const EdgeItem = memo(function EdgeItem(props: {
  edge: DisplayEdge
  emphasized: boolean
  selectable: boolean
  onSelectEdge(edgeId: string | null): void
}): JSX.Element | null {
  const { edge, emphasized, selectable, onSelectEdge } = props
  const fromRect = useNodeRect(edge.from)
  const toRect = useNodeRect(edge.to)
  if (!fromRect || !toRect) return null
  const geometry = edgePath(portAnchor(fromRect, 'source'), portAnchor(toRect, 'target'))
  return (
    <EdgePath
      edge={edge}
      pathD={geometry.pathD}
      startX={geometry.start.x}
      startY={geometry.start.y}
      endX={geometry.end.x}
      endY={geometry.end.y}
      emphasized={emphasized}
      selectable={selectable}
      onSelectEdge={onSelectEdge}
    />
  )
})

export const EdgeLayer = memo(function EdgeLayer(props: EdgeLayerProps): JSX.Element {
  const { edges, edgeIds, draftSourceNodeId, draftTargetNodeId, onSelectEdge } = props
  const selectedEdgeId = useCanvasStore((state) => state.selectedEdgeId)
  const visible = useMemo(() => edges.filter((edge) => edgeIds.has(edge.id)), [edges, edgeIds])

  const relatedIds =
    draftSourceNodeId === null
      ? null
      : new Set([draftSourceNodeId, ...(draftTargetNodeId === null ? [] : [draftTargetNodeId])])

  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width={1}
      height={1}
      aria-hidden
    >
      {visible.map((edge) => {
        const emphasized =
          selectedEdgeId === edge.id ||
          (relatedIds !== null && (relatedIds.has(edge.from) || relatedIds.has(edge.to)))
        // 派生边来自读面快照，前端没有删除路径；只有本地视觉边可选中。
        const selectable = edge.source === 'visual'
        return (
          <EdgeItem
            key={edge.id}
            edge={edge}
            emphasized={emphasized}
            selectable={selectable}
            onSelectEdge={onSelectEdge}
          />
        )
      })}
    </svg>
  )
})
