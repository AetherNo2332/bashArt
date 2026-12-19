import { memo, useMemo, type PointerEvent as ReactPointerEvent, type RefObject } from 'react'
import { useShallow } from 'zustand/react/shallow'
import type { ConnectionDragApi } from '../hooks/use-connection-drag'
import { useFrameScheduler } from '../hooks/use-frame-scheduler'
import type { NodeResizeApi } from '../hooks/use-node-resize'
import { useSceneWindow } from '../hooks/use-scene-window'
import { selectEdges, selectNodeList } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { CanvasNode as CanvasNodeModel, FieldValue } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import type { Size } from '../model/geometry'
import type { ConnectionChrome } from './connection-port'
import { ConnectionDraftLayer, EdgeLayer } from './edge-layer'
import { NodeLayer } from './node-layer'
import { SelectionLayer } from './selection-layer'

/**
 * 画布内容层（节点 / 边 / 草稿连线 / 选中框）：自持文档与选区订阅。
 *
 * - 页面不订阅 nodes / edges / selection：文档事件只重渲染本层，工具条 / 顶栏 / 面板不跟着提交；
 * - 节点层每个 `CanvasNode` 再按 id 订阅自己的节点对象与选中布尔值，
 *   所以单节点编辑只重渲染目标节点，兄弟节点不重渲染（节点粒度隔离）；
 * - 边层每条边按端点几何矩形订阅（`useNodeRect`），端点内容编辑不重算路径；
 * - scene window（挂载集合 / LOD）的 React 状态只存在于本组件。
 */
export const CanvasScene = memo(function CanvasScene(props: {
  controller: ViewportController
  containerSize: Size
  showHeaders: boolean
  panelNodeId: string | null
  drag: {
    offsetFor(nodeId: string): { dx: number; dy: number } | undefined
    dragging: boolean
    onPointerDown(event: ReactPointerEvent<HTMLElement>, node: CanvasNodeModel): void
    onPointerMove(event: ReactPointerEvent<HTMLElement>): void
    onPointerUp(event: ReactPointerEvent<HTMLElement>): void
  }
  resize: NodeResizeApi
  connection: ConnectionDragApi
  /** 草稿/选中框辅助线引用（常驻元素，帧任务直写）。 */
  marqueeSurfaceRef: RefObject<HTMLDivElement | null>
  guideXRef: RefObject<HTMLDivElement | null>
  guideYRef: RefObject<HTMLDivElement | null>
  onSelect(nodeId: string, mode: 'single' | 'toggle' | 'subtract'): void
  onOpenPanel(nodeId: string): void
  onOpenTextEditor(nodeId: string): void
  onContextMenu(nodeId: string, clientX: number, clientY: number): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  onDeleteNode?(nodeId: string): void
  onDuplicateNode?(nodeId: string): void
  onViewNode?(nodeId: string): void
}) {
  const {
    controller,
    containerSize,
    showHeaders,
    panelNodeId,
    drag,
    resize,
    connection,
    marqueeSurfaceRef,
    guideXRef,
    guideYRef,
    onSelect,
    onOpenPanel,
    onOpenTextEditor,
    onContextMenu,
    onCommitField,
    onDeleteNode,
    onDuplicateNode,
    onViewNode,
  } = props

  const scheduler = useFrameScheduler()
  const nodes = useCanvasStore(useShallow(selectNodeList))
  const edges = useCanvasStore(useShallow(selectEdges))
  const selection = useCanvasStore((state) => state.selection)
  const performanceMode = useCanvasStore((state) => state.performanceMode)

  // pinned：选中集合 + 面板绑定节点（强制留 hot 区，不随离屏卸载）。
  const pinnedIds = useMemo(() => {
    const set = new Set<string>(selection)
    if (panelNodeId !== null) set.add(panelNodeId)
    return set
  }, [selection, panelNodeId])

  // 场景窗口：文档快照 × live 位姿 → 挂载集合 / LOD（唯一双读接缝，D8）。
  const sceneWindow = useSceneWindow({
    nodes,
    edges,
    controller,
    containerSize,
    budgetKey: performanceMode,
    pinnedIds,
    scheduler,
  })

  // 只把节点层需要的最小连接态切出来，避免整份 connection API 变化牵动所有节点。
  const chrome = useMemo<ConnectionChrome>(
    () => ({
      isConnecting: connection.isConnecting,
      targetNodeId: connection.targetNodeId,
      onPortPointerDown: connection.onPortPointerDown,
    }),
    [connection.isConnecting, connection.targetNodeId, connection.onPortPointerDown],
  )
  const draftSurface = connection.surface

  return (
    <>
      <EdgeLayer
        edges={edges}
        edgeIds={sceneWindow.edgeIds}
        draftSourceNodeId={connection.draftSourceNodeId}
        draftTargetNodeId={connection.draftTargetNodeId}
      />
      <NodeLayer
        nodes={nodes}
        nodeIds={sceneWindow.nodeIds}
        lodById={sceneWindow.lodById}
        showHeaders={showHeaders}
        controller={controller}
        drag={drag}
        resize={resize}
        connection={chrome}
        onSelect={onSelect}
        onOpenPanel={onOpenPanel}
        onOpenTextEditor={onOpenTextEditor}
        onContextMenu={onContextMenu}
        onCommitField={onCommitField}
        onDeleteNode={onDeleteNode}
        onDuplicateNode={onDuplicateNode}
        onViewNode={onViewNode}
      />
      <ConnectionDraftLayer surface={draftSurface} />
      <SelectionLayer marqueeRef={marqueeSurfaceRef} guideXRef={guideXRef} guideYRef={guideYRef} />
    </>
  )
})