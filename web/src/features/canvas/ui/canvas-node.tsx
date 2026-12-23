import { memo, useCallback, useState, type JSX } from 'react'
import { cn } from '@/shared/ui/cn'
import type { NodeResizeApi } from '../hooks/use-node-resize'
import { ConnectionPort, type ConnectionChrome } from './connection-port'
import { isContainerType } from '../model/field-declarations'
import { defaultSizeFor, descriptorFor } from '../model/registry'
import { inferNodeStatusKind } from '../model/node-status'
import type { RenderLod } from '../model/render-budget'
import { selectScopeChildCount } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { CanvasNode as CanvasNodeModel, FieldValue } from '../model/types'
import { renderedRect } from '../model/geometry'
import type { ViewportController } from '../model/viewport-controller'
import { FrameNode } from './nodes/frame-node'
import { NodeBody } from './nodes/node-body'
import { SubmapNode } from './nodes/submap-node'
import { NodeHeader } from './node-header'
import { NodeStatusBadge, NodeStatusContent } from './node-status-content'
import { NodeToolbar } from './node-toolbar'
import { ResizeHandles } from './resize-handles'

interface NodeDragApi {
  offsetFor(nodeId: string): { dx: number; dy: number } | undefined
  dragging: boolean
  onPointerDown(event: React.PointerEvent<HTMLElement>, node: CanvasNodeModel): void
  onPointerMove(event: React.PointerEvent<HTMLElement>): void
  onPointerUp(event: React.PointerEvent<HTMLElement>): void
}

/**
 * 节点壳（节点粒度订阅）：自己按 `nodeId` 订阅本节点对象与选中布尔值。
 *
 * 其它节点或后端事件修改别的内容时，本节点的选择器结果引用不变 → 不重渲染；
 * 只有本节点对象 / 选中态 / 窗口 LOD / 标题阈值变化才进入渲染。
 * 缩放只在跨过标题阈值时由父层切换 `showHeader`，不把完整 scale 传进内容层。
 */
export const CanvasNode = memo(function CanvasNode(props: {
  nodeId: string
  /** 窗口解析的 LOD 档位（落到节点元素 `data-lod`）。 */
  lod: RenderLod
  /** 提交位姿是否高于标题栏显示阈值（父层布尔订阅，不逐节点订阅完整 scale）。 */
  showHeader: boolean
  controller: ViewportController
  drag: NodeDragApi
  resize: NodeResizeApi
  connection: ConnectionChrome
  onSelect(nodeId: string, mode: 'single' | 'toggle' | 'subtract'): void
  onOpenPanel(nodeId: string): void
  /** 双击可编辑内容节点（`editableContent`）：打开独立居中编辑弹窗（不是 data-node-panel）。 */
  onOpenTextEditor(nodeId: string): void
  onContextMenu(nodeId: string, clientX: number, clientY: number): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  /** 工具条命令（未下传时对应按钮不渲染）：删除 / 创建副本 / 视口居中。 */
  onDeleteNode?(nodeId: string): void
  onDuplicateNode?(nodeId: string): void
  onViewNode?(nodeId: string): void
}): JSX.Element | null {
  const { nodeId, lod, showHeader, controller, drag, resize, connection } = props
  const node = useCanvasStore(
    useCallback((state) => state.document.nodes[nodeId], [nodeId]),
  )
  const selected = useCanvasStore(
    useCallback((state) => state.selection.includes(nodeId), [nodeId]),
  )
  const childCount = useCanvasStore((state) => selectScopeChildCount(state, nodeId))
  const [hovered, setHovered] = useState(false)

  if (!node) return null

  const locked = node.fields['locked'] === true
  const offset = drag.offsetFor(nodeId)
  const preview = resize.previewFor(nodeId)
  const dragging = drag.dragging

  const geo = renderedRect(node, defaultSizeFor(node.type), offset, preview)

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
    props.onSelect(nodeId, mode)

    const target = event.target as HTMLElement
    // `[data-no-drag]` 是内容体自己接管指针的区域（如 draw 的落笔面）：选中照旧，但不拖动节点。
    if (target.closest('textarea,input,button,[data-resize-handle],[data-no-drag]')) return
    // 锁定节点不可拖，但按下即绑定面板（老 selection-controller 对 locked 节点直接 onNodeClick）。
    if (locked) {
      props.onOpenPanel(nodeId)
      return
    }
    drag.onPointerDown(event, node)
  }

  const handleContextMenu = (event: React.MouseEvent<HTMLElement>) => {
    event.preventDefault()
    props.onContextMenu(nodeId, event.clientX, event.clientY)
  }

  // 容器（frame / submap）自带外壳、标题栏与缩放手柄，早返回，不再套通用外壳。
  // 容器不是创作节点：**不参与单击唤出面板**（老项目背板单击只切选中），双击仍可查看声明字段。
  if (isContainerType(node.type)) {
    const containerProps = {
      node,
      childCount,
      selected,
      locked,
      geometry: { x: geo.x, y: geo.y, width: geo.width, height: geo.height },
      resize,
      connection,
      onPointerDown: handlePointerDown,
      onPointerMove: drag.onPointerMove,
      onPointerUp: drag.onPointerUp,
      onDoubleClick: () => props.onOpenPanel(nodeId),
      onContextMenu: handleContextMenu,
      onCommitField: props.onCommitField,
    }
    return descriptorFor(node.type)?.containerChrome === 'frame' ? (
      <FrameNode {...containerProps} />
    ) : (
      <SubmapNode {...containerProps} />
    )
  }

  const shellZ = selected ? (descriptorFor(node.type)?.selectedShellZ ?? 'z-node-active') : 'z-node'
  const portVisible = !connection.isConnecting && (hovered || selected || nodeId === connection.targetNodeId)

  return (
    <div
      data-node
      data-node-id={nodeId}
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
      onDoubleClick={(event) => {
        // 双击可编辑文本节点 → 独立居中编辑弹窗（不进入节点内联编辑、不冒泡到容器）。
        if (descriptorFor(node.type)?.editableContent !== true) return
        event.stopPropagation()
        props.onOpenTextEditor(nodeId)
      }}
      onContextMenu={handleContextMenu}
    >
      {showHeader ? <NodeHeader node={node} selected={selected} /> : null}
      <ResizeHandles node={node} resize={resize} hidden={!selected && !hovered} />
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
      {selected ? (
        <NodeToolbar
          node={node}
          controller={controller}
          dragging={dragging}
          actions={{
            onOpenPanel: props.onOpenPanel,
            onCommitField: props.onCommitField,
            onDelete: props.onDeleteNode,
            onDuplicate: props.onDuplicateNode,
            onView: props.onViewNode,
          }}
        />
      ) : null}
      <ConnectionPort
        side="target"
        nodeId={nodeId}
        visible={portVisible}
        onPointerDown={connection.onPortPointerDown}
      />
      <ConnectionPort
        side="source"
        nodeId={nodeId}
        visible={portVisible}
        onPointerDown={connection.onPortPointerDown}
      />
    </div>
  )
})