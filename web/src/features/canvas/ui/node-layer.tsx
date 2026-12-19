import { memo, useMemo, type PointerEvent as ReactPointerEvent } from 'react'
import type { NodeResizeApi } from '../hooks/use-node-resize'
import type { ConnectionChrome } from './connection-port'
import { isContainerType } from '../model/field-declarations'
import type { RenderLod } from '../model/render-budget'
import type { CanvasNode as CanvasNodeModel, FieldValue } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { CanvasNode } from './canvas-node'

/**
 * 节点层：把场景窗口（`use-scene-window`）选出的节点集合映射成节点壳。
 * 只做装配：容器稳定排在普通节点之前，同组保持 `selectNodeList` 既有相对次序，不持有状态。
 * 挂载集合 / LOD 由窗口收口，本层不再直接全量 `nodes.map`（D5）。
 *
 * 粒度：本层只传 `nodeId` 与窗口数据；节点对象 / 选中态由 `CanvasNode` 自己按 id 订阅，
 * 因此单节点内容编辑或后端事件只重渲染对应节点，不牵动兄弟节点。
 */
export const NodeLayer = memo(function NodeLayer(props: {
  nodes: readonly CanvasNodeModel[]
  /** 窗口选中的节点 id 集合；不在集合内的节点不建 DOM。 */
  nodeIds: ReadonlySet<string>
  /** 节点 id → LOD 档位（落到节点元素 `data-lod`）。 */
  lodById: ReadonlyMap<string, RenderLod>
  /** 提交位姿是否高于节点标题栏显示阈值。 */
  showHeaders: boolean
  controller: ViewportController
  drag: {
    offsetFor(nodeId: string): { dx: number; dy: number } | undefined
    dragging: boolean
    onPointerDown(event: ReactPointerEvent<HTMLElement>, node: CanvasNodeModel): void
    onPointerMove(event: ReactPointerEvent<HTMLElement>): void
    onPointerUp(event: ReactPointerEvent<HTMLElement>): void
  }
  resize: NodeResizeApi
  connection: ConnectionChrome
  onSelect(nodeId: string, mode: 'single' | 'toggle' | 'subtract'): void
  onOpenPanel(nodeId: string): void
  onOpenTextEditor(nodeId: string): void
  onContextMenu(nodeId: string, clientX: number, clientY: number): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  /** 工具条命令（装配层提供；缺省时对应按钮不渲染）。 */
  onDeleteNode?(nodeId: string): void
  onDuplicateNode?(nodeId: string): void
  onViewNode?(nodeId: string): void
}) {
  // 容器先渲染（背板 / 子画布压在普通节点之下）；同组保持 selectNodeList 既有相对次序，
  // 再按窗口集合过滤——次序与窗口口径一致，不回归全量排序行为。
  const orderedIds = useMemo(
    () =>
      [...props.nodes]
        .sort((a, b) => {
          const aIsContainer = isContainerType(a.type)
          const bIsContainer = isContainerType(b.type)
          if (aIsContainer === bIsContainer) return 0
          return aIsContainer ? -1 : 1
        })
        .filter((node) => props.nodeIds.has(node.id))
        .map((node) => node.id),
    [props.nodes, props.nodeIds],
  )

  return (
    <div className="absolute inset-0" data-node-layer>
      {orderedIds.map((nodeId) => (
        <CanvasNode
          key={nodeId}
          nodeId={nodeId}
          lod={props.lodById.get(nodeId) ?? 'full'}
          showHeader={props.showHeaders}
          controller={props.controller}
          drag={props.drag}
          resize={props.resize}
          connection={props.connection}
          onSelect={props.onSelect}
          onOpenPanel={props.onOpenPanel}
          onOpenTextEditor={props.onOpenTextEditor}
          onContextMenu={props.onContextMenu}
          onCommitField={props.onCommitField}
          onDeleteNode={props.onDeleteNode}
          onDuplicateNode={props.onDuplicateNode}
          onViewNode={props.onViewNode}
        />
      ))}
    </div>
  )
})