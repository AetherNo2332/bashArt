import { useState, type JSX } from 'react'
import { cn } from '@/shared/ui/cn'
import type { NodeResizeApi } from '../hooks/use-node-resize'
import { ConnectionPort, type ConnectionChrome } from './connection-port'
import { isContainerType } from '../model/field-declarations'
import { defaultSizeFor } from '../model/registry'
import type { RenderLod } from '../model/render-budget'
import { selectScopeChildCount } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { CanvasNode, FieldValue } from '../model/types'
import { NODE_HEADER_MIN_SCALE } from '../model/viewport'
import { renderedRect } from '../model/geometry'
import { FrameNode } from './nodes/frame-node'
import { NodeBody } from './nodes/node-body'
import { SubmapNode } from './nodes/submap-node'
import { NodeHeader } from './node-header'
import { NodeStatusBadge, NodeStatusContent, inferNodeStatusKind } from './node-status-content'
import { NodeToolbar } from './node-toolbar'
import { ResizeHandles } from './resize-handles'

interface NodeDragApi {
  offsetFor(nodeId: string): { dx: number; dy: number } | undefined
  dragging: boolean
  onPointerDown(event: React.PointerEvent<HTMLElement>, node: CanvasNode): void
  onPointerMove(event: React.PointerEvent<HTMLElement>): void
  onPointerUp(event: React.PointerEvent<HTMLElement>): void
}

export function CanvasNode(props: {
  node: CanvasNode
  selected: boolean
  /** 窗口解析的 LOD 档位（落到节点元素 `data-lod`）。 */
  lod: RenderLod
  /** 提交位姿的缩放（B1 起由 canvas-page 传 `committed.scale`）：只做阈值/档位判定，逆缩放走 CSS 变量。 */
  scale: number
  drag: NodeDragApi
  resize: NodeResizeApi
  connection: ConnectionChrome
  onSelect(nodeId: string, mode: 'single' | 'toggle' | 'subtract'): void
  onOpenPanel(nodeId: string): void
  onContextMenu(nodeId: string, clientX: number, clientY: number): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  /** 工具条命令（未下传时对应按钮不渲染）：删除 / 创建副本 / 视口居中。 */
  onDeleteNode?(nodeId: string): void
  onDuplicateNode?(nodeId: string): void
  onViewNode?(nodeId: string): void
}): JSX.Element {
  const { node, selected, lod, scale, drag, resize, connection } = props
  const locked = node.fields['locked'] === true
  const [hovered, setHovered] = useState(false)

  const offset = drag.offsetFor(node.id)
  const preview = resize.previewFor(node.id)
  const dragging = drag.dragging

  const geo = renderedRect(node, defaultSizeFor(node.type), offset, preview)

  const childCount = useCanvasStore((state) => selectScopeChildCount(state, node.id))

  const statusKind = inferNodeStatusKind(node)
  const badgeKind: 'loading' | 'error' | null =
    statusKind === 'loading' || statusKind === 'error' ? statusKind : null

  const handlePointerDown = (event: React.PointerEvent<HTMLElement>) => {
    const mode =
      event.metaKey || event.ctrlKey || event.shiftKey
        ? 'toggle'
        : event.altKey
          ? 'subtract'
          : 'single'
    props.onSelect(node.id, mode)

    const target = event.target as HTMLElement
    // `[data-no-drag]` 是内容体自己接管指针的区域（如 draw 的落笔面）：选中照旧，但不拖动节点。
    if (target.closest('textarea,input,button,[data-resize-handle],[data-no-drag]')) return
    // 锁定节点不可拖，但按下即绑定面板（老 selection-controller 对 locked 节点直接 onNodeClick）。
    if (locked) {
      props.onOpenPanel(node.id)
      return
    }
    drag.onPointerDown(event, node)
  }

  const handleContextMenu = (event: React.MouseEvent<HTMLElement>) => {
    event.preventDefault()
    props.onContextMenu(node.id, event.clientX, event.clientY)
  }

  // 容器（frame / submap）自带外壳、标题栏与缩放手柄，早返回，不再套通用外壳。
  // 容器不是创作节点：**不参与单击唤出面板**（老项目背板单击只切选中），双击仍可查看声明字段。
  if (isContainerType(node.type)) {
    const containerProps = {
      node,
      childCount,
      selected,
      scale,
      locked,
      geometry: { x: geo.x, y: geo.y, width: geo.width, height: geo.height },
      resize,
      connection,
      onPointerDown: handlePointerDown,
      onPointerMove: drag.onPointerMove,
      onPointerUp: drag.onPointerUp,
      onDoubleClick: () => props.onOpenPanel(node.id),
      onContextMenu: handleContextMenu,
      onCommitField: props.onCommitField,
    }
    return node.type === 'frame' ? <FrameNode {...containerProps} /> : <SubmapNode {...containerProps} />
  }

  const shellZ = selected ? (node.type === 'video' ? 'z-node-toolbar' : 'z-node-active') : 'z-node'
  const portVisible = !connection.isConnecting && (hovered || selected || node.id === connection.targetNodeId)

  return (
    <div
      data-node
      data-node-id={node.id}
      data-lod={lod}
      className={cn(
        // 外壳照老 `.canvas-node-shell`：圆角 12px、1px 透明描边占位（不画环，只切阴影档位）、
        // hover 与选中都升到 `--canvas-node-hover-shadow`。
        'absolute flex flex-col rounded-[var(--node-radius)] border border-transparent bg-node text-node-text transition-shadow duration-[var(--motion-dur-fast)] ease-out-soft hover:shadow-[var(--canvas-node-hover-shadow)]',
        selected ? `${shellZ} shadow-[var(--canvas-node-hover-shadow)]` : `${shellZ} shadow-[var(--canvas-node-shadow)]`,
        locked ? 'cursor-default' : dragging ? 'cursor-grabbing' : 'cursor-grab',
      )}
      style={{ left: geo.x, top: geo.y, width: geo.width, height: geo.height }}
      onPointerDown={handlePointerDown}
      onPointerMove={drag.onPointerMove}
      onPointerUp={drag.onPointerUp}
      onPointerCancel={drag.onPointerUp}
      onPointerEnter={() => setHovered(true)}
      onPointerLeave={() => setHovered(false)}
      onContextMenu={handleContextMenu}
    >
      {scale >= NODE_HEADER_MIN_SCALE ? (
        <NodeHeader node={node} scale={scale} selected={selected} />
      ) : null}
      <ResizeHandles node={node} scale={scale} resize={resize} hidden={!selected && !hovered} />
      <div className="relative min-h-0 flex-1">
        {badgeKind !== null ? (
          <>
            <NodeBody node={node} onCommitField={props.onCommitField} />
            <NodeStatusBadge kind={badgeKind} />
          </>
        ) : statusKind !== null ? (
          <NodeStatusContent node={node} />
        ) : (
          <NodeBody node={node} onCommitField={props.onCommitField} />
        )}
      </div>
      <NodeToolbar
        node={node}
        scale={scale}
        dragging={dragging}
        actions={{
          onOpenPanel: props.onOpenPanel,
          onCommitField: props.onCommitField,
          onDelete: props.onDeleteNode,
          onDuplicate: props.onDuplicateNode,
          onView: props.onViewNode,
        }}
      />
      <ConnectionPort
        side="target"
        nodeId={node.id}
        scale={scale}
        visible={portVisible}
        onPointerDown={connection.onPortPointerDown}
      />
      <ConnectionPort
        side="source"
        nodeId={node.id}
        scale={scale}
        visible={portVisible}
        onPointerDown={connection.onPortPointerDown}
      />
    </div>
  )
}
