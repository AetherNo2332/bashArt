import { useMemo } from 'react'
import type { NodeDragApi } from '../hooks/use-node-drag'
import type { NodeResizeApi } from '../hooks/use-node-resize'
import { useViewportCommitted } from '../hooks/use-viewport-committed'
import { renderedRect, worldToScreen, type Size } from '../model/geometry'
import { defaultSizeFor } from '../model/registry'
import { useCanvasStore } from '../model/store'
import type { FieldValue } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { NodePanelOverlay } from './node-panel-overlay'

/**
 * 浮动节点面板宿主（仅面板打开时挂载）：
 * - 自己按 nodeId 订阅节点对象，订阅视口提交位姿计算锚点（缩放提交只重渲染面板本身）；
 * - 面板关闭后不订阅任何视口/节点状态，故普通缩放与节点编辑不会触发页面级渲染。
 */
export function FloatingNodePanel(props: {
  nodeId: string
  controller: ViewportController
  origin: { left: number; top: number }
  viewportSize: Size
  drag: Pick<NodeDragApi, 'offsetFor' | 'onPointerDown'>
  resize: Pick<NodeResizeApi, 'previewFor'>
  onClose(): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  onClearField(nodeId: string, path: string): void
}) {
  const { nodeId, controller, origin, viewportSize, drag, resize, onClose, onCommitField, onClearField } = props
  const node = useCanvasStore((state) => state.document.nodes[nodeId])
  const pose = useViewportCommitted(controller, (committed) => committed)

  const anchor = useMemo(() => {
    if (!node) return null
    const rect = renderedRect(node, defaultSizeFor(node.type), drag.offsetFor(nodeId), resize.previewFor(nodeId))
    const topLeft = worldToScreen(pose, origin, { x: rect.x, y: rect.y })
    return {
      x: topLeft.x - origin.left,
      y: topLeft.y - origin.top,
      width: rect.width * pose.scale,
      height: rect.height * pose.scale,
    }
  }, [node, nodeId, drag, resize, pose, origin])

  if (!node || !anchor) return null

  return (
    <NodePanelOverlay
      nodeId={nodeId}
      anchor={anchor}
      viewportSize={viewportSize}
      onClose={onClose}
      onCommitField={onCommitField}
      onClearField={onClearField}
      onHeaderPointerDown={(event) => {
        const current = useCanvasStore.getState().document.nodes[nodeId]
        if (current) drag.onPointerDown(event, current)
      }}
    />
  )
}