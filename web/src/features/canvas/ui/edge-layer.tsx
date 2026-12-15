import { memo, useState, type JSX } from 'react'
import type { ConnectionDraft } from '../hooks/use-connection-drag'
import { draftPath, edgePath, portAnchor, visibleEdges } from '../model/connections'
import { nodeRect, type WorldRect } from '../model/geometry'
import type { DisplayEdge } from '../model/selectors'
import { EDGE_GEOMETRY } from '../model/theme'
import type { CanvasNode } from '../model/types'

/**
 * 连线层：派生边（读面快照）与本地视觉边的 SVG 呈现。
 *
 * 几何全部来自 `model/connections.ts` 纯函数，本层只负责画：
 * - 16px 透明拾取线（`non-scaling-stroke`，不随缩放变粗）；
 * - 可见主线 1.4px、圆角端点；两端实心圆 r=2.5；无箭头；
 * - 选中 / 悬停 / 草稿相关换 beam 色；草稿线叠在世界层、`pointer-events-none`；
 * - 持久边不渲染文字标签（老项目边上文字是分镜 / 批表裁剪提示，不是边标签）。
 *
 * 裁剪：端点节点都在视口 retain 矩形内才建 DOM；空间索引与渲染上限见 DEBT-C-03。
 *
 * 未做：目标节点 tilt / 高光 / comet 流光（DEBT-C-04，本轮只换色）；
 * 协作 presence / 多人光标 / 多人连线不做（DEBT-C-05，用户裁决）。
 * 持久边来自派生快照，前端不可删——断开必须走后端写路径（DEBT-C-07）。
 */

interface EdgeLayerProps {
  edges: DisplayEdge[]
  nodes: CanvasNode[]
  viewportRect: WorldRect
  draft: ConnectionDraft | null
  selectedEdgeId: string | null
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
    </g>
  )
})

export function ConnectionDraftLayer(props: { draft: ConnectionDraft | null; nodes: CanvasNode[] }): JSX.Element {
  const { draft, nodes } = props
  if (draft === null) return <svg aria-hidden className="pointer-events-none absolute left-0 top-0 overflow-visible" width={1} height={1} />
  const source = nodes.find((node) => node.id === draft.sourceNodeId)
  if (source === undefined) return <svg aria-hidden className="pointer-events-none absolute left-0 top-0 overflow-visible" width={1} height={1} />
  const origin = portAnchor(nodeRect(source), draft.side)
  const d = draftPath(origin, draft.free, draft.side)
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width={1}
      height={1}
      aria-hidden
    >
      <g>
        <path
          d={d}
          fill="none"
          stroke="var(--canvas-edge)"
          strokeWidth={EDGE_GEOMETRY.strokeWidth}
          strokeOpacity={0.72}
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
          style={{ pointerEvents: 'none' }}
        />
        <circle
          cx={origin.x}
          cy={origin.y}
          r={EDGE_GEOMETRY.endpointRadius}
          fill="var(--canvas-edge)"
          fillOpacity={0.72}
          style={{ pointerEvents: 'none' }}
        />
      </g>
    </svg>
  )
}

export function EdgeLayer(props: EdgeLayerProps): JSX.Element {
  const { edges, nodes, viewportRect, draft, selectedEdgeId, onSelectEdge } = props
  const byId = new Map(nodes.map((node) => [node.id, node]))
  const visible = visibleEdges(edges, nodes, viewportRect)

  const relatedIds = draft === null ? null : new Set([draft.sourceNodeId, draft.targetNodeId])

  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width={1}
      height={1}
      aria-hidden
    >
      {visible.map((edge) => {
        const from = byId.get(edge.from)
        const to = byId.get(edge.to)
        if (!from || !to) return null
        const geometry = edgePath(portAnchor(nodeRect(from), 'source'), portAnchor(nodeRect(to), 'target'))
        const emphasized =
          selectedEdgeId === edge.id ||
          (relatedIds !== null && (relatedIds.has(edge.from) || relatedIds.has(edge.to)))
        // 派生边来自读面快照，前端没有删除路径；只有本地视觉边可选中。
        const selectable = edge.source === 'visual'
        return (
          <EdgePath
            key={edge.id}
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
      })}
    </svg>
  )
}
