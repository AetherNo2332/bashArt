import type { PointerEvent as ReactPointerEvent } from 'react'
import type { NodeResizeApi } from '../hooks/use-node-resize'
import type { ConnectionChrome } from './connection-port'
import { isContainerType } from '../model/field-declarations'
import type { CanvasNode as CanvasNodeModel, FieldValue } from '../model/types'
import { CanvasNode } from './canvas-node'

/**
 * 节点层：把 store 里的节点列表映射成带交互回调的节点壳。
 * 只做装配：容器稳定排在普通节点之前，同组保持 `selectNodeList` 既有相对次序，不持有状态。
 */
export function NodeLayer(props: {
  nodes: readonly CanvasNodeModel[]
  selection: readonly string[]
  scale: number
  drag: {
    offsetFor(nodeId: string): { dx: number; dy: number } | undefined
    onPointerDown(event: ReactPointerEvent<HTMLElement>, node: CanvasNodeModel): void
    onPointerMove(event: ReactPointerEvent<HTMLElement>): void
    onPointerUp(event: ReactPointerEvent<HTMLElement>): void
  }
  resize: NodeResizeApi
  connection: ConnectionChrome
  onSelect(nodeId: string, mode: 'single' | 'toggle' | 'subtract'): void
  onOpenPanel(nodeId: string): void
  onContextMenu(nodeId: string, clientX: number, clientY: number): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  /** 工具条命令（装配层提供；缺省时对应按钮不渲染）。 */
  onDeleteNode?(nodeId: string): void
  onDuplicateNode?(nodeId: string): void
  onViewNode?(nodeId: string): void
}) {
  const selected = new Set(props.selection)
  // 容器先渲染（背板 / 子画布压在普通节点之下）；同组保持 selectNodeList 既有相对次序。
  const ordered = [...props.nodes].sort((a, b) => {
    const aIsContainer = isContainerType(a.type)
    const bIsContainer = isContainerType(b.type)
    if (aIsContainer === bIsContainer) return 0
    return aIsContainer ? -1 : 1
  })
  return (
    <div className="absolute inset-0" data-node-layer>
      {ordered.map((node) => (
        <CanvasNode
          key={node.id}
          node={node}
          selected={selected.has(node.id)}
          scale={props.scale}
          drag={props.drag}
          resize={props.resize}
          connection={props.connection}
          onSelect={props.onSelect}
          onOpenPanel={props.onOpenPanel}
          onContextMenu={props.onContextMenu}
          onCommitField={props.onCommitField}
          onDeleteNode={props.onDeleteNode}
          onDuplicateNode={props.onDuplicateNode}
          onViewNode={props.onViewNode}
        />
      ))}
    </div>
  )
}