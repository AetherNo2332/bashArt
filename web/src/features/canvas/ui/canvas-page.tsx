import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useShallow } from 'zustand/react/shallow'
import { LazyMotion, MotionConfig, domAnimation } from 'motion/react'
import { useT } from '@/i18n/react'
import { useCanvasClipboard } from '../hooks/use-canvas-clipboard'
import { useCanvasCommands } from '../hooks/use-canvas-commands'
import { useCanvasContextMenu } from '../hooks/use-canvas-context-menu'
import { useCanvasKeyboard } from '../hooks/use-canvas-keyboard'
import { useCanvasMarquee } from '../hooks/use-canvas-marquee'
import { useCanvasSelection } from '../hooks/use-canvas-selection'
import { useCanvasSession } from '../hooks/use-canvas-session'
import { useCanvasViewport } from '../hooks/use-canvas-viewport'
import { useConflictActions } from '../hooks/use-conflict-actions'
import { useConnectionDrag } from '../hooks/use-connection-drag'
import { useContainerSize } from '../hooks/use-container-size'
import { useCreatedNodeSelection } from '../hooks/use-created-node-selection'
import { useFrameScheduler } from '../hooks/use-frame-scheduler'
import { useAutoDowngrade } from '../hooks/use-auto-downgrade'
import { useNodeDrag } from '../hooks/use-node-drag'
import { useNodePanel } from '../hooks/use-node-panel'
import { useNodeResize } from '../hooks/use-node-resize'
import { usePerfProbe } from '../hooks/use-perf-probe'
import { useSceneWindow } from '../hooks/use-scene-window'
import { useThemeSignature } from '../hooks/use-theme-signature'
import { useViewportPreference } from '../hooks/use-viewport-preference'
import { declarationsFor, isContainerType } from '../model/field-declarations'
import { boundsOfNodes, boundsOfNodesById, nodeRect, renderedRect, screenToWorld, worldToScreen } from '../model/geometry'
import { activePerfMetrics } from '../model/perf-metrics'
import type { CanvasSessionPorts } from '../model/ports'
import { panelHasEditableFields } from '../model/panel-fields'
import { descriptorFor, defaultSizeFor } from '../model/registry'
import { selectEdges, selectNodeList } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { CanvasNode, FieldRecord, KnownNodeType } from '../model/types'
import type { GridMode } from '../model/viewport'
import { CanvasMiniMap } from './canvas-mini-map'
import { CanvasTaskPanel } from './canvas-task-panel'
import { CanvasToolbar } from './canvas-toolbar'
import { CanvasTopBar } from './canvas-top-bar'
import { CanvasViewport } from './canvas-viewport'
import { CanvasWorkspacePanel } from './canvas-workspace-panel'
import { CanvasZoomControls } from './canvas-zoom-controls'
import { ConflictBar } from './conflict-bar'
import { CanvasContextMenu } from './context-menu'
import { ConnectionDraftLayer, EdgeLayer } from './edge-layer'
import { NodeLayer } from './node-layer'
import { NodePanelOverlay } from './node-panel-overlay'
import { PerfHud } from './perf-hud'
import { SelectionLayer } from './selection-layer'

/**
 * 画布页面：只做编排。
 * - 真源在 store，写入只经 commands，冲突动作只经 useConflictActions；
 * - 视口状态、框选、拖拽、缩放手势都在 hooks（页面不装窗口监听、不做几何换算）；
 * - 布局 = 全幅视口 + 浮层（顶栏 / 左轨 / dock / 缩放条 / 小地图 / 浮动节点面板 / 任务面板）。
 * - 浮动节点面板的唤出照老项目：**单击（未越过拖动阈值）或拖动松手**都把面板绑到该节点，
 *   多选修饰键与空白点击关面板；三条规则都落在本文件的接线回调里，判定本身在 hook。
 */
export function CanvasPage(props: {
  canvasId: string
  ports: CanvasSessionPorts
  /** 产品级控件（主题 / 语言等），由 app 装配层注入顶栏右簇。 */
  headerActions?: ReactNode
}) {
  const { canvasId, ports, headerActions } = props
  const t = useT()
  const { retry } = useCanvasSession(canvasId, ports)
  const commands = useCanvasCommands(canvasId, ports)
  const conflicts = useConflictActions(canvasId, ports)
  const nodes = useCanvasStore(useShallow(selectNodeList))
  const edges = useCanvasStore(useShallow(selectEdges))
  const selection = useCanvasStore((state) => state.selection)
  const setSelection = useCanvasStore((state) => state.setSelection)
  const performanceMode = useCanvasStore((state) => state.performanceMode)

  const containerRef = useRef<HTMLDivElement | null>(null)
  const containerSize = useContainerSize(containerRef)
  // 视口相机本机偏好（不落库）：挂载注入初始 pose，提交帧写回；数据/主题变化不重置视口。
  const viewportPreference = useViewportPreference(ports, canvasId)
  const viewport = useCanvasViewport(containerRef, viewportPreference)
  // 性能探针：仅 `?canvasPerf=1` 时开启帧耗时采集（B4 HUD 消费快照）。
  usePerfProbe()
  const selectionApi = useCanvasSelection()
  const contextMenu = useCanvasContextMenu()
  const clipboard = useCanvasClipboard()
  const themeSignature = useThemeSignature()
  const [gridMode, setGridMode] = useState<GridMode>('dots')
  // 默认 hand：空白左键平移、按住修饰键框选（用户选定口径，对齐老项目 hand 工具的
  // resolveCanvasPointerIntent 分流）；点工具栏 select 后恢复无修饰框选。
  const [panMode, setPanMode] = useState<'select' | 'hand'>('hand')
  const panel = useNodePanel()
  const panelNodeId = panel.panelNodeId

  const created = useCreatedNodeSelection(
    nodes,
    useCallback(
      (nodeId: string) => {
        setSelection([nodeId])
        // 新建 / 粘贴 / 复制出来的节点：选中 + 绑面板（老 createNode 同口径）。
        panel.open(nodeId)
      },
      [panel, setSelection],
    ),
  )

  const marquee = useCanvasMarquee({
    containerRef,
    viewport,
    nodes,
    onSelect: (ids) => {
      // hook 已按老项目四策略一次算出**最终选区**（replace/add/subtract/toggle 含按下锁定的
      // 初始快照），这里只做落盘 + 视觉收尾，禁止再做增量 patch——否则 subtract 会被二次扣减。
      // 空白单击（未拉出框）仅 replace 传空集：取消选择 + 关面板（老 `handleCanvasDeselect`）；
      // 其余策略传回初始选区快照（非空），不关面板。
      if (ids.length === 0) panel.close()
      selectionApi.selectMany(ids)
    },
  })

  const drag = useNodeDrag({
    controller: viewport.controller,
    nodes,
    selection,
    onCommit: (moves) => commands.moveNodes(moves),
    onActivate: panel.activate,
  })

  const resize = useNodeResize({
    controller: viewport.controller,
    onCommit: (nodeId, next) =>
      commands.commitFields(nodeId, {
        x: next.x,
        y: next.y,
        width: next.width,
        height: next.height,
      }),
  })

  const connection = useConnectionDrag({
    nodes,
    controller: viewport.controller,
    origin: viewport.origin,
    projection: ports.projection,
    accountScope: ports.accountScope,
    canvasId,
  })

  // 全画布共享唯一调度器（与视口表面 / 手势 hook 同一实例，D2）。
  const scheduler = useFrameScheduler()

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
    controller: viewport.controller,
    containerSize,
    budgetKey: performanceMode,
    pinnedIds,
    scheduler,
  })

  // 自动降级：滑动窗口 P95 连续超阈 → 降一档；手动切换后由 store 锁定，本会话不再自动改回。
  useAutoDowngrade(scheduler)

  useCanvasKeyboard({
    viewport,
    selection,
    nodes,
    onDelete: (ids) => {
      if (connection.selectedEdgeId !== null) {
        connection.deleteSelectedEdge()
        return
      }
      commands.deleteNodes(ids)
      selectionApi.clear()
    },
    // Escape：先关浮层（右键菜单 → 浮动节点面板），都没有才清空选中。
    onEscape: () => {
      if (contextMenu.target !== null) {
        contextMenu.close()
        return
      }
      if (panelNodeId !== null) {
        panel.close()
        return
      }
      selectionApi.clear()
    },
    onSelectAll: () => selectionApi.selectAll(nodes.map((node) => node.id)),
  })

  const createAt = useCallback(
    (type: KnownNodeType, world: { x: number; y: number }) => {
      const descriptor = descriptorFor(type)
      const width = descriptor?.defaultWidth ?? 340
      const height = descriptor?.defaultHeight ?? 240
      commands.createNode(type, { x: world.x - width / 2, y: world.y - height / 2, width, height })
      created.markPending()
    },
    [commands, created],
  )

  const createAtViewportCenter = useCallback(
    (type: KnownNodeType) => {
      // 事件换算读 live 位姿（双通道：交互侧换算世界坐标，命令只拿纯值）。
      const center = screenToWorld(viewport.controller.getPose(), viewport.origin, {
        clientX: viewport.origin.left + containerSize.width / 2,
        clientY: viewport.origin.top + containerSize.height / 2,
      })
      createAt(type, center)
    },
    [containerSize.height, containerSize.width, createAt, viewport.controller, viewport.origin],
  )

  const deleteSelection = useCallback(() => {
    if (connection.selectedEdgeId !== null) {
      connection.deleteSelectedEdge()
      return
    }
    if (selection.length === 0) return
    commands.deleteNodes(selection)
    selectionApi.clear()
    panel.close()
  }, [connection, commands, selection, selectionApi, panel])

  const duplicateNode = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node) return
      const rect = nodeRect(node)
      // 按声明复制：只带 content / setting 域且 `user` 可写的字段；结构域与运行域不复制，
      // 复制出来的节点不归属任何容器（不带 scopeId）。
      const fields: FieldRecord = {}
      for (const declaration of declarationsFor(node.type)) {
        if (declaration.domain !== 'content' && declaration.domain !== 'setting') continue
        if (!declaration.writers.includes('user')) continue
        const value = node.settings[declaration.key] ?? node.fields[declaration.key]
        if (value === undefined) continue
        fields[declaration.key] = value
      }
      commands.createNode(node.type === 'unknown' ? 'text' : node.type, {
        x: rect.x + 24,
        y: rect.y + 24,
        width: rect.width,
        height: rect.height,
        fields,
      })
      created.markPending()
    },
    [commands, created],
  )

  const panelNode = useCanvasStore((state) =>
    panelNodeId === null ? undefined : state.document.nodes[panelNodeId],
  )

  // 工具条"查看"：把视口中心对到节点中心（命令本体是 viewport.centerOn，不另造一套）。
  const viewNode = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node) return
      const rect = nodeRect(node)
      viewport.centerOn({ x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 })
    },
    [viewport],
  )

  // 面板锚点：绑定节点的**渲染几何**（含拖拽偏移 / 缩放预览）换算成容器内屏幕矩形。
  // 面板靠它做"下方居中 / 上方翻转 / 视口夹取"，所以拖动过程中面板会跟着节点走，
  // 而不是等松手落库后跳到新位置（老 `CanvasNodePanelOverlay` 用同一套跟随订阅）。
  const panelAnchor = useMemo(() => {
    const node: CanvasNode | undefined = panelNode
    if (!node) return null
    const rect = renderedRect(
      node,
      defaultSizeFor(node.type),
      drag.offsetFor(node.id),
      resize.previewFor(node.id),
    )
    const topLeft = worldToScreen(viewport.committed, viewport.origin, { x: rect.x, y: rect.y })
    return {
      x: topLeft.x - viewport.origin.left,
      y: topLeft.y - viewport.origin.top,
      width: rect.width * viewport.committed.scale,
      height: rect.height * viewport.committed.scale,
    }
  }, [panelNode, drag, resize, viewport.origin, viewport.committed])

  const selectionBounds = useMemo(
    () => (selection.length > 0 ? boundsOfNodesById(nodes, selection) : null),
    [nodes, selection],
  )

  return (
    <LazyMotion features={domAnimation} strict>
      <MotionConfig reducedMotion="user">
        <div className="relative h-full min-h-0 overflow-hidden bg-canvas">
          <CanvasViewport
            viewport={viewport}
            gridMode={gridMode}
            panMode={panMode}
            marquee={marquee}
            onBackgroundContextMenu={(world, client) => contextMenu.openCanvas(world, client)}
          >
            <EdgeLayer
              edges={edges}
              nodes={nodes}
              edgeIds={sceneWindow.edgeIds}
              draftSourceNodeId={connection.draftSourceNodeId}
              draftTargetNodeId={connection.draftTargetNodeId}
              selectedEdgeId={connection.selectedEdgeId}
              onSelectEdge={connection.selectEdge}
            />
            <NodeLayer
              nodes={nodes}
              nodeIds={sceneWindow.nodeIds}
              lodById={sceneWindow.lodById}
              selection={selection}
              scale={viewport.committed.scale}
              drag={drag}
              resize={resize}
              connection={connection}
              onSelect={(nodeId, mode) => {
                connection.selectEdge(null)
                if (mode === 'single') {
                  // 老 project.tsx/controller :187-190：无修饰点击**已在选区**的节点时保留整组，
                  // 不清空——否则「点已选节点拖整组」会被折叠成单选。仅点击未选节点才清为单选。
                  if (!selectionApi.isSelected(nodeId)) selectionApi.selectSingle(nodeId)
                  return
                }
                // 多选 / 减选手势不绑面板，并先关掉已打开的那个（老 `handleNodeInteractionStart`）。
                panel.close()
                if (mode === 'toggle') selectionApi.toggle(nodeId)
                else selectionApi.subtract(nodeId)
              }}
              onOpenPanel={panel.open}
              onContextMenu={(nodeId, clientX, clientY) => {
                // 右键节点：关面板（老同路径 `setDialogNodeId(null)`），只留右键菜单。
                panel.close()
                contextMenu.openNode(
                  nodeId,
                  screenToWorld(viewport.controller.getPose(), viewport.origin, { clientX, clientY }),
                  { x: clientX, y: clientY },
                )
              }}
              onCommitField={(nodeId, path, value) => commands.commitField(nodeId, path, value)}
              onDeleteNode={(nodeId) => {
                commands.deleteNodes([nodeId])
                panel.closeIfNode(nodeId)
              }}
              onDuplicateNode={duplicateNode}
              onViewNode={viewNode}
            />
            <ConnectionDraftLayer surface={connection.surface} />
            <SelectionLayer
              nodes={nodes}
              selection={selection}
              marqueeRef={marquee.surfaceRef}
              guideXRef={drag.guideXRef}
              guideYRef={drag.guideYRef}
            />
          </CanvasViewport>

          {/* 空画布提示：渲染在视口外层（不随世界坐标缩放/平移），只做引导，不接指针。 */}
          {nodes.length === 0 ? (
            <div className="pointer-events-none absolute inset-0 grid place-items-center">
              <p className="text-ui text-muted">{t('canvas.empty.hint')}</p>
            </div>
          ) : null}

          <CanvasTopBar
            canvasId={canvasId}
            headerActions={headerActions}
            onCreateText={() => createAtViewportCenter('text')}
            onDeleteSelected={deleteSelection}
            onResetView={viewport.reset}
            onRetryConnection={retry}
          />

          <CanvasWorkspacePanel onCreate={createAtViewportCenter} />

          <CanvasToolbar
            scale={viewport.committed.scale}
            selectionCount={selection.length}
            panMode={panMode}
            onPanModeChange={setPanMode}
            onCreate={createAtViewportCenter}
            onDeleteSelected={deleteSelection}
            onZoomIn={viewport.zoomIn}
            onZoomOut={viewport.zoomOut}
            onReset={viewport.reset}
            onFit={() => viewport.fit(boundsOfNodes(nodes))}
            gridMode={gridMode}
            onGridModeChange={setGridMode}
          />

          <CanvasZoomControls
            scale={viewport.committed.scale}
            gridMode={gridMode}
            onZoomIn={viewport.zoomIn}
            onZoomOut={viewport.zoomOut}
            onReset={viewport.reset}
            onFit={() => viewport.fit(boundsOfNodes(nodes))}
            onFitSelection={() => viewport.fitSelection(selectionBounds)}
            onGridModeChange={setGridMode}
          />

          <CanvasMiniMap
            nodes={nodes}
            selection={selection}
            controller={viewport.controller}
            containerSize={containerSize}
            themeSignature={themeSignature}
            onDragViewport={(dxWorld, dyWorld) => {
              const liveScale = viewport.controller.getPose().scale
              viewport.panBy(-dxWorld * liveScale, -dyWorld * liveScale)
            }}
            onCenterAt={(world) => viewport.centerOn(world)}
          />

          <div className="absolute right-inset-x top-topbar-offset z-panel-floating w-[var(--canvas-panel-width)]">
            <CanvasTaskPanel />
          </div>

          {panelNodeId === null || panelAnchor === null ? null : (
            <NodePanelOverlay
              nodeId={panelNodeId}
              anchor={panelAnchor}
              viewportSize={containerSize}
              onClose={panel.close}
              onCommitField={(nodeId, path, value) => commands.commitField(nodeId, path, value)}
              onClearField={(nodeId, path) => commands.clearField(nodeId, path)}
              onHeaderPointerDown={(event) => {
                const node = useCanvasStore.getState().document.nodes[panelNodeId]
                if (node) drag.onPointerDown(event, node)
              }}
            />
          )}

          <CanvasContextMenu
            target={contextMenu.target}
            selectionCount={selection.length}
            onClose={contextMenu.close}
            onDuplicate={duplicateNode}
            onDelete={deleteSelection}
            onCopyText={(nodeId) => {
              const node = useCanvasStore.getState().document.nodes[nodeId]
              const content = node?.fields['content']
              if (typeof content === 'string') void clipboard.copyText(content)
            }}
            onCreateAt={(type, world) => createAt(type, world)}
          />

          <ConflictBar conflicts={conflicts} />

          <PerfHud />
        </div>
      </MotionConfig>
    </LazyMotion>
  )
}